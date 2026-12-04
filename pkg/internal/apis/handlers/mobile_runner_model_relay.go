// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package handlers

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/forkbombeu/credimi/pkg/internal/actionauthor"
	"github.com/forkbombeu/credimi/pkg/internal/apierror"
	"github.com/forkbombeu/credimi/pkg/internal/claudebilling"
	"github.com/forkbombeu/credimi/pkg/internal/middlewares"
	"github.com/forkbombeu/credimi/pkg/internal/observability"
	"github.com/forkbombeu/credimi/pkg/internal/routing"
	"github.com/forkbombeu/credimi/pkg/workflowengine/activities"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/hook"
)

const (
	// modelRelayRunnerHeader names the runner calling the relay.
	modelRelayRunnerHeader = "X-Credimi-Runner-Id"
	// modelRelaySessionHeader names the session a model call is made for.
	modelRelaySessionHeader = "X-Credimi-Action-Author-Session"
	// modelRelaySessionTTL is how long a checked session is trusted without
	// asking Temporal again.
	modelRelaySessionTTL = 60 * time.Second
	// modelRelayMaxEntries bounds the session cache and the refusals: past
	// it they are cleared.
	modelRelayMaxEntries = 4096
	// modelRelayTimeout bounds one forwarded model call.
	modelRelayTimeout = 11 * time.Minute
	// modelRelayModelsBodyMax caps a forwarded models reply.
	modelRelayModelsBodyMax = 1 << 20

	modelRelayOrgBudgetUsed     = "your organization's daily Claude budget is used; it resets at 00:00 UTC"
	modelRelaySessionBudgetUsed = "this session's Claude budget is used"
)

// modelRelayRefusalMessages maps the error codes Anthropic refuses a linked
// call with to what the session is told from then on.
var modelRelayRefusalMessages = map[string]string{
	"linked_organization_spend_limit_reached": "your Claude organization's spend limit for Credimi is reached; raise it in the Claude Console",
	"linked_organization_billing_unavailable": "your Claude organization cannot be billed",
	"user_profile_billing_not_authorized":     "your Claude organization is no longer linked to Credimi",
	"user_profile_not_billable":               "your Claude organization is no longer linked to Credimi",
}

// modelRelayUnlinkCodes are the refusals that mean the link is gone.
var modelRelayUnlinkCodes = map[string]bool{
	"user_profile_billing_not_authorized": true,
	"user_profile_not_billable":           true,
}

// modelRelayBillingPolicy bills a forwarded call to the user profile.
var modelRelayBillingPolicy = json.RawMessage(`{"type":"billing_policy","bill_to":"user_profile"}`)

// modelRelaySession is a session runningRunnerSession accepted.
type modelRelaySession struct {
	ref     activities.ActionAuthorSessionRef
	orgID   string
	expires time.Time
}

// modelRelayState holds the relay's in-process state: checked sessions,
// Anthropic's refusals per session, and the tokens reserved by calls in
// flight per organization and per session.
type modelRelayState struct {
	mu          sync.Mutex
	sessions    map[string]modelRelaySession
	refusals    map[string]string
	reservedOrg map[string]int64
	reservedSes map[string]int64
}

var modelRelay = newModelRelayState()

func newModelRelayState() *modelRelayState {
	return &modelRelayState{
		sessions:    map[string]modelRelaySession{},
		refusals:    map[string]string{},
		reservedOrg: map[string]int64{},
		reservedSes: map[string]int64{},
	}
}

// resetModelRelayState drops the relay's in-process state. Tests only.
func resetModelRelayState() {
	modelRelay = newModelRelayState()
}

func (s *modelRelayState) session(key string, now time.Time) (modelRelaySession, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cached, ok := s.sessions[key]
	if !ok || now.After(cached.expires) {
		return modelRelaySession{}, false
	}
	return cached, true
}

func (s *modelRelayState) storeSession(key string, session modelRelaySession) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.sessions) >= modelRelayMaxEntries {
		clear(s.sessions)
	}
	s.sessions[key] = session
}

func (s *modelRelayState) refusal(sessionID string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	message, ok := s.refusals[sessionID]
	return message, ok
}

func (s *modelRelayState) refuse(sessionID, message string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.refusals) >= modelRelayMaxEntries {
		clear(s.refusals)
	}
	s.refusals[sessionID] = message
}

// reserve reserves estimate tokens for a call of sessionID of orgID when the
// organization's daily budget (orgLimit, 0 for none; orgUsed spent today)
// and the session's budget (sessionLimit; sessionUsed spent) both leave room
// for it with the calls in flight. It returns the refusal message otherwise,
// and the release function of the reservation.
func (s *modelRelayState) reserve(
	orgID, sessionID string,
	estimate, orgLimit, orgUsed, sessionLimit, sessionUsed int64,
) (func(), string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if orgLimit > 0 && orgUsed+s.reservedOrg[orgID]+estimate > orgLimit {
		return nil, modelRelayOrgBudgetUsed
	}
	if sessionUsed+s.reservedSes[sessionID]+estimate > sessionLimit {
		return nil, modelRelaySessionBudgetUsed
	}
	s.reservedOrg[orgID] += estimate
	s.reservedSes[sessionID] += estimate
	var once sync.Once
	return func() {
		once.Do(func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			releaseTokens(s.reservedOrg, orgID, estimate)
			releaseTokens(s.reservedSes, sessionID, estimate)
		})
	}, ""
}

func releaseTokens(reserved map[string]int64, key string, tokens int64) {
	if left := reserved[key] - tokens; left > 0 {
		reserved[key] = left
		return
	}
	delete(reserved, key)
}

// modelRelayRoute is a relay route: the runner's model proxy calls it with
// the runner's key, like /action-author-session-pool.
func modelRelayRoute(
	method, path string,
	handler routing.HandlerFactory,
) routing.RouteDefinition {
	return routing.RouteDefinition{
		Method:  method,
		Path:    path,
		Handler: handler,
		Middlewares: []*hook.Handler[*core.RequestEvent]{
			{Func: observability.RunnerPreAuthLimit()},
			middlewares.RequireCachedAPIKey(),
		},
	}
}

// modelRelayRunner checks the runner calling the relay: named by
// X-Credimi-Runner-Id, managed by the caller's key, with its action author
// enabled and accepting linked sessions on a Credimi with linked billing.
func modelRelayRunner(e *core.RequestEvent) (*core.Record, *apierror.APIError) {
	runnerID := strings.TrimSpace(e.Request.Header.Get(modelRelayRunnerHeader))
	if runnerID == "" {
		return nil, apierror.New(
			http.StatusBadRequest,
			"mobile_runner",
			"invalid_request",
			modelRelayRunnerHeader+" is required",
		)
	}
	record, _, apiErr := authorizeRunnerKey(e, runnerID)
	if apiErr != nil {
		return nil, apiErr
	}
	if !record.GetBool("agent_enabled") {
		return nil, agentNotEnabledError()
	}
	if !record.GetBool("agent_linked_billing") || !claudeBillingEnabled() {
		return nil, apierror.New(
			http.StatusForbidden,
			"mobile_runner",
			"linked_billing_not_enabled",
			"this runner does not accept sessions paid by a linked Claude organization",
		)
	}
	return record, nil
}

// modelRelaySessionOf returns sessionID, a running linked session of the
// runner record, and its organization; requireRelayLink then checks the
// organization's link.
func modelRelaySessionOf(
	e *core.RequestEvent,
	record *core.Record,
	sessionID string,
) (activities.ActionAuthorSessionRef, *core.Record, *apierror.APIError) {
	var none activities.ActionAuthorSessionRef
	if sessionID == "" {
		return none, nil, apierror.New(
			http.StatusBadRequest,
			"mobile_runner",
			"invalid_request",
			"the action author session is required",
		)
	}
	key := record.Id + "/" + sessionID
	now := time.Now()
	var ref activities.ActionAuthorSessionRef
	var org *core.Record
	if cached, ok := modelRelay.session(key, now); ok {
		var err error
		org, err = e.App.FindRecordById("organizations", cached.orgID)
		if errors.Is(err, sql.ErrNoRows) {
			return none, nil, runnerSessionNotFound()
		}
		if err != nil {
			return none, nil, claudeBillingInternalError(e, "relay organization lookup", err)
		}
		ref = cached.ref
	} else {
		var apiErr *apierror.APIError
		ref, org, apiErr = runningRunnerSession(e, record, sessionID)
		if apiErr != nil {
			return none, nil, apiErr
		}
		modelRelay.storeSession(key, modelRelaySession{
			ref:     ref,
			orgID:   org.Id,
			expires: now.Add(modelRelaySessionTTL),
		})
	}
	if ref.Billing != actionauthor.BillingLinked {
		return none, nil, apierror.New(
			http.StatusForbidden,
			"action_author",
			"session_not_linked",
			"this session is not billed to a linked Claude organization",
		)
	}
	return ref, org, nil
}

// requireRelayLink refuses org unless it is linked to a Claude organization.
func requireRelayLink(org *core.Record) *apierror.APIError {
	if org.GetString("claude_user_profile_id") == "" ||
		org.GetString("claude_link_status") != claudeLinkLinked {
		return apierror.New(
			http.StatusPaymentRequired,
			"claude_billing",
			"link_required",
			"link your Claude organization in your organization settings first",
		)
	}
	return nil
}

// sessionUsed returns the tokens billed for sessionID.
func sessionUsed(app core.App, sessionID string) (int64, error) {
	var row struct {
		Total int64 `db:"total"`
	}
	err := app.DB().NewQuery(
		"SELECT COALESCE(SUM(total_tokens), 0) AS total FROM claude_billing_usage" +
			" WHERE session_id = {:session}",
	).Bind(dbx.Params{"session": sessionID}).One(&row)
	return row.Total, err
}

// anthropicError answers status with Anthropic's error body.
func anthropicError(e *core.RequestEvent, status int, kind, message string) error {
	return e.JSON(status, map[string]any{
		"type":  "error",
		"error": map[string]string{"type": kind, "message": message},
	})
}

// HandleModelRelayModels forwards a models lookup of the runner's agent to
// Anthropic as Credimi's service account; it needs no session.
func HandleModelRelayModels() func(*core.RequestEvent) error {
	return func(e *core.RequestEvent) error {
		if _, apiErr := modelRelayRunner(e); apiErr != nil {
			return apiErr
		}
		path := "/v1/models"
		if model := e.Request.PathValue("model"); model != "" {
			path += "/" + url.PathEscape(model)
		}
		if e.Request.URL.RawQuery != "" {
			path += "?" + e.Request.URL.RawQuery
		}
		client, _ := claudebilling.DefaultClient()
		resp, err := client.ForwardModels(e.Request.Context(), path)
		if err != nil {
			return claudeAnthropicUnavailable(e, "relay models", err, "Anthropic did not answer")
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(io.LimitReader(resp.Body, modelRelayModelsBodyMax))
		if err != nil {
			return claudeAnthropicUnavailable(e, "relay models", err, "Anthropic did not answer")
		}
		return e.Blob(resp.StatusCode, resp.Header.Get("Content-Type"), body)
	}
}

// HandleModelRelayMessages forwards a linked session's model call to
// Anthropic, billed to the session organization's Claude organization, and
// records its usage.
func HandleModelRelayMessages() func(*core.RequestEvent) error {
	return func(e *core.RequestEvent) error {
		return relayMessages(e, "/v1/messages", true)
	}
}

// HandleModelRelayCountTokens forwards a linked session's token count to
// Anthropic; it spends no budget.
func HandleModelRelayCountTokens() func(*core.RequestEvent) error {
	return func(e *core.RequestEvent) error {
		return relayMessages(e, "/v1/messages/count_tokens", false)
	}
}

// relayMessages forwards a model call to path; billed calls are checked
// against the budgets and recorded in the ledger.
func relayMessages(e *core.RequestEvent, path string, billed bool) error {
	record, apiErr := modelRelayRunner(e)
	if apiErr != nil {
		return apiErr
	}
	sessionID := strings.TrimSpace(e.Request.Header.Get(modelRelaySessionHeader))
	ref, org, apiErr := modelRelaySessionOf(e, record, sessionID)
	if apiErr != nil {
		return apiErr
	}
	// A refusal stands for the rest of the session, also once it unlinked
	// the organization.
	if refused, ok := modelRelay.refusal(sessionID); ok && billed {
		return anthropicError(e, http.StatusForbidden, "permission_error", refused)
	}
	if apiErr := requireRelayLink(org); apiErr != nil {
		return apiErr
	}
	raw, err := io.ReadAll(
		http.MaxBytesReader(e.Response, e.Request.Body, claudebilling.MaxRequestBody),
	)
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return anthropicError(
			e,
			http.StatusRequestEntityTooLarge,
			"request_too_large",
			"request body is too large",
		)
	}
	if err != nil {
		return anthropicError(
			e,
			http.StatusBadRequest,
			"invalid_request_error",
			"cannot read the request body",
		)
	}
	var body map[string]json.RawMessage
	if err := json.Unmarshal(raw, &body); err != nil || body == nil {
		return anthropicError(
			e,
			http.StatusBadRequest,
			"invalid_request_error",
			"request body must be a JSON object",
		)
	}
	model, maxTokens, message := checkRelayRequest(body, billed)
	if message != "" {
		return anthropicError(e, http.StatusBadRequest, "invalid_request_error", message)
	}
	if billed {
		orgUsed, err := usedToday(e.App, org.Id)
		if err != nil {
			return claudeBillingInternalError(e, "relay usage", err)
		}
		spent, err := sessionUsed(e.App, sessionID)
		if err != nil {
			return claudeBillingInternalError(e, "relay usage", err)
		}
		release, refused := modelRelay.reserve(
			org.Id,
			sessionID,
			maxTokens+int64(len(raw)/3),
			int64(org.GetInt("claude_daily_tokens")),
			orgUsed,
			int64(ref.BillingTokenBudget),
			spent,
		)
		if refused != "" {
			return anthropicError(e, http.StatusForbidden, "permission_error", refused)
		}
		defer release()
	}
	body["billing_policy"] = modelRelayBillingPolicy
	forwarded, err := json.Marshal(body)
	if err != nil {
		return claudeBillingInternalError(e, "relay encode", err)
	}
	if err := http.NewResponseController(e.Response).
		SetWriteDeadline(time.Time{}); errors.Is(
		err,
		http.ErrNotSupported,
	) {
		e.App.Logger().Warn("claude billing relay: SetWriteDeadline is not supported")
	} else if err != nil {
		return claudeBillingInternalError(e, "relay write deadline", err)
	}
	ctx, cancel := context.WithTimeout(e.Request.Context(), modelRelayTimeout)
	defer cancel()
	client, _ := claudebilling.DefaultClient()
	profileID := org.GetString("claude_user_profile_id")
	resp, err := client.ForwardMessages(ctx, path, profileID, e.Request.Header, forwarded)
	if err != nil {
		e.App.Logger().Error("claude billing relay failed", "session", sessionID, "error", err)
		return anthropicError(e, http.StatusBadGateway, "api_error", "Anthropic did not answer")
	}
	defer resp.Body.Close()
	reply, err := io.ReadAll(io.LimitReader(resp.Body, claudebilling.MaxResponseBody+1))
	if err == nil && len(reply) > claudebilling.MaxResponseBody {
		err = fmt.Errorf("reply larger than %d bytes", claudebilling.MaxResponseBody)
	}
	if err != nil {
		e.App.Logger().
			Error("claude billing relay reply failed", "session", sessionID, "error", err)
		return anthropicError(
			e,
			http.StatusBadGateway,
			"api_error",
			"Anthropic's reply could not be read",
		)
	}
	requestID := resp.Header.Get("Request-Id")
	switch {
	case billed && resp.StatusCode >= 200 && resp.StatusCode < 300:
		recordRelayUsage(
			e.App,
			org.Id,
			sessionID,
			ref.Session.ActorID,
			record.Id,
			model,
			requestID,
			reply,
		)
	case resp.StatusCode == http.StatusPaymentRequired || resp.StatusCode == http.StatusForbidden:
		recordRelayRefusal(e.App, org, sessionID, reply)
	}
	if requestID != "" {
		e.Response.Header().Set("Request-Id", requestID)
	}
	return e.Blob(resp.StatusCode, resp.Header.Get("Content-Type"), reply)
}

// checkRelayRequest checks a model call's body and returns its model and,
// for billed calls, max_tokens; message is the reason to refuse it.
func checkRelayRequest(
	body map[string]json.RawMessage,
	billed bool,
) (model string, maxTokens int64, message string) {
	if stream, ok := body["stream"]; ok && string(bytes.TrimSpace(stream)) != "false" {
		return "", 0, "streaming is not supported"
	}
	if err := json.Unmarshal(
		body["model"],
		&model,
	); err != nil ||
		!claudebilling.ModelSupported(model) {
		return "", 0, fmt.Sprintf(
			"model %s cannot be billed to a linked Claude organization",
			model,
		)
	}
	if billed {
		if err := json.Unmarshal(body["max_tokens"], &maxTokens); err != nil ||
			maxTokens < 1 || maxTokens > claudebilling.MaxReplyTokens {
			return "", 0, fmt.Sprintf(
				"max_tokens must be between 1 and %d",
				claudebilling.MaxReplyTokens,
			)
		}
	}
	if raw, ok := body["tools"]; ok {
		var tools []struct {
			Type string `json:"type"`
		}
		if err := json.Unmarshal(raw, &tools); err != nil {
			return "", 0, "tools must be a list of tools"
		}
		for _, tool := range tools {
			if strings.HasPrefix(tool.Type, "code_execution") {
				return "", 0, "code execution cannot be billed to a linked Claude organization"
			}
		}
	}
	return model, maxTokens, ""
}

// recordRelayUsage writes the ledger row of a billed reply.
func recordRelayUsage(
	app core.App,
	orgID, sessionID, actorID, runnerID, model, requestID string,
	reply []byte,
) {
	var parsed struct {
		Model string `json:"model"`
		Usage struct {
			InputTokens              int64 `json:"input_tokens"`
			OutputTokens             int64 `json:"output_tokens"`
			CacheCreationInputTokens int64 `json:"cache_creation_input_tokens"`
			CacheReadInputTokens     int64 `json:"cache_read_input_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(reply, &parsed); err != nil {
		slog.Error("claude billing ledger write failed",
			"organization", orgID, "session", sessionID, "request_id", requestID, "error", err)
		return
	}
	if parsed.Model != "" {
		model = parsed.Model
	}
	u := parsed.Usage
	total := u.InputTokens + u.OutputTokens + u.CacheCreationInputTokens + u.CacheReadInputTokens
	if err := saveRelayUsage(
		app,
		orgID,
		sessionID,
		actorID,
		runnerID,
		model,
		requestID,
		u.InputTokens,
		u.OutputTokens,
		u.CacheCreationInputTokens,
		u.CacheReadInputTokens,
		total,
	); err != nil {
		slog.Error("claude billing ledger write failed",
			"organization", orgID, "session", sessionID, "request_id", requestID, "error", err)
	}
	slog.Info("claude billed request",
		"organization", orgID, "session", sessionID, "tokens", total, "request_id", requestID)
}

func saveRelayUsage(
	app core.App,
	orgID, sessionID, actorID, runnerID, model, requestID string,
	input, output, cacheCreation, cacheRead, total int64,
) error {
	collection, err := app.FindCollectionByNameOrId("claude_billing_usage")
	if err != nil {
		return err
	}
	row := core.NewRecord(collection)
	row.Set("organization", orgID)
	row.Set("session_id", sessionID)
	row.Set("actor", actorID)
	row.Set("runner", runnerID)
	row.Set("model", model)
	row.Set("input_tokens", input)
	row.Set("output_tokens", output)
	row.Set("cache_creation_input_tokens", cacheCreation)
	row.Set("cache_read_input_tokens", cacheRead)
	row.Set("total_tokens", total)
	row.Set("request_id", requestID)
	return app.Save(row)
}

// recordRelayRefusal remembers, for the rest of the session, Anthropic's
// refusal to bill org; a refusal meaning the link is gone unlinks org.
func recordRelayRefusal(app core.App, org *core.Record, sessionID string, reply []byte) {
	var parsed struct {
		Error struct {
			Details struct {
				ErrorCode string `json:"error_code"`
			} `json:"details"`
		} `json:"error"`
	}
	if json.Unmarshal(reply, &parsed) != nil {
		return
	}
	code := parsed.Error.Details.ErrorCode
	message, ok := modelRelayRefusalMessages[code]
	if !ok {
		return
	}
	modelRelay.refuse(sessionID, message)
	if !modelRelayUnlinkCodes[code] {
		return
	}
	org.Set("claude_link_status", claudeLinkUnlinked)
	org.Set("claude_link_error", code)
	if err := app.Save(org); err != nil {
		app.Logger().
			Error("claude billing relay unlink failed", "organization", org.Id, "error", err)
	}
	forgetClaudeLinkStatus(org.GetString("claude_user_profile_id"))
}

// ModelRelayUsageResponse is what is left of a linked session's budgets.
type ModelRelayUsageResponse struct {
	Exhausted       bool    `json:"exhausted"`
	TokensRemaining int64   `json:"tokens_remaining"`
	Message         *string `json:"message"`
}

// HandleModelRelayUsage answers what is left of a linked session's budgets:
// the session's and its organization's daily one.
func HandleModelRelayUsage() func(*core.RequestEvent) error {
	return func(e *core.RequestEvent) error {
		record, apiErr := modelRelayRunner(e)
		if apiErr != nil {
			return apiErr
		}
		sessionID := strings.TrimSpace(e.Request.URL.Query().Get("session_id"))
		ref, org, apiErr := modelRelaySessionOf(e, record, sessionID)
		if apiErr != nil {
			return apiErr
		}
		if refused, ok := modelRelay.refusal(sessionID); ok {
			return e.JSON(http.StatusOK, ModelRelayUsageResponse{
				Exhausted: true,
				Message:   &refused,
			})
		}
		if apiErr := requireRelayLink(org); apiErr != nil {
			return apiErr
		}
		spent, err := sessionUsed(e.App, sessionID)
		if err != nil {
			return claudeBillingInternalError(e, "relay usage", err)
		}
		remaining := int64(ref.BillingTokenBudget) - spent
		var message *string
		if daily := int64(org.GetInt("claude_daily_tokens")); daily > 0 {
			orgUsed, err := usedToday(e.App, org.Id)
			if err != nil {
				return claudeBillingInternalError(e, "relay usage", err)
			}
			orgRemaining := daily - orgUsed
			remaining = min(remaining, orgRemaining)
			if message == nil && orgRemaining <= 0 {
				used := modelRelayOrgBudgetUsed
				message = &used
			}
		}
		if message == nil && int64(ref.BillingTokenBudget)-spent <= 0 {
			used := modelRelaySessionBudgetUsed
			message = &used
		}
		return e.JSON(http.StatusOK, ModelRelayUsageResponse{
			Exhausted:       message != nil,
			TokensRemaining: max(remaining, 0),
			Message:         message,
		})
	}
}
