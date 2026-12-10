// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package handlers

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"

	"github.com/forkbombeu/credimi/pkg/internal/apierror"
	"github.com/forkbombeu/credimi/pkg/internal/claudebilling"
	"github.com/forkbombeu/credimi/pkg/internal/middlewares"
	"github.com/forkbombeu/credimi/pkg/internal/onetime"
	"github.com/forkbombeu/credimi/pkg/internal/pbutils"
	"github.com/forkbombeu/credimi/pkg/internal/routing"
	"github.com/forkbombeu/credimi/pkg/workflowengine"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/hook"
	"github.com/pocketbase/pocketbase/tools/types"
)

// Results of a link in the claude_link parameter of the callback's redirect.
const (
	claudeLinkResultLinked = "linked"
	claudeLinkResultError  = "error"
)

// claudeLinkCookie binds a pending link to the browser that started it; it
// is sent only to the callback.
const claudeLinkCookie = "credimi_claude_link"

// claudeCallbackIssuer is the iss Anthropic's authorization server sends to
// the link callback.
const claudeCallbackIssuer = "https://identity.anthropic.com/users"

// claudeLinkStatusInterval is how long linkActive trusts Anthropic's answer
// for a profile.
const claudeLinkStatusInterval = 5 * time.Minute

// claudeUsageMaxDays bounds the usage window; claudeUsageSessions is the
// number of sessions the usage lists.
const (
	claudeUsageDefaultDays = 30
	claudeUsageMaxDays     = 90
	claudeUsageSessions    = 50
)

// ClaudeBillingRoutes link an organization to its Claude organization and
// manage the budget of the sessions billed to it.
var ClaudeBillingRoutes = routing.RouteGroup{
	BaseURL:                "/api/claude-billing",
	AuthenticationRequired: true,
	Middlewares: []*hook.Handler[*core.RequestEvent]{
		{Func: middlewares.ErrorHandlingMiddleware},
	},
	Routes: []routing.RouteDefinition{
		{
			Method:         http.MethodGet,
			Path:           "",
			Handler:        HandleClaudeBillingStatus,
			OperationID:    "claudeBilling.status",
			Summary:        "Read the caller's organization Claude link",
			Description:    "The Claude linked billing state of the caller's organization: status (linked, unlinked or error), who linked it and when, the last link error, the daily token budget (0: no limit) and the tokens billed today (UTC). 404 not_enabled when this Credimi has no Claude linked billing.",
			ResponseSchema: ClaudeBillingStatusResponse{},
		},
		{
			Method:         http.MethodPost,
			Path:           "/link",
			Handler:        HandleClaudeBillingLink,
			OperationID:    "claudeBilling.link",
			Summary:        "Start linking the caller's organization to a Claude organization",
			Description:    "Owners only. Answers the Claude page (redirect) where the owner approves billing Credimi's sessions to their Claude organization; Claude then returns to GET /api/claude-billing/callback.",
			ResponseSchema: ClaudeBillingLinkResponse{},
		},
		{
			Method:         http.MethodPost,
			Path:           "/unlink",
			Handler:        HandleClaudeBillingUnlink,
			OperationID:    "claudeBilling.unlink",
			Summary:        "Unlink the caller's organization from its Claude organization",
			Description:    "Owners only. Revokes Credimi's link to the organization's Claude organization.",
			ResponseSchema: ClaudeBillingUnlinkResponse{},
		},
		{
			Method:         http.MethodPut,
			Path:           "/budget",
			Handler:        HandleClaudeBillingBudget,
			OperationID:    "claudeBilling.setBudget",
			Summary:        "Set the organization's daily Claude token budget",
			Description:    "Owners only. daily_tokens is the organization's daily budget of tokens billed to its Claude organization (0: no limit). Answers as GET /api/claude-billing.",
			RequestSchema:  ClaudeBillingBudgetRequest{},
			ResponseSchema: ClaudeBillingStatusResponse{},
		},
		{
			Method:         http.MethodGet,
			Path:           "/usage",
			Handler:        HandleClaudeBillingUsage,
			OperationID:    "claudeBilling.usage",
			Summary:        "Read the tokens billed to the organization's Claude organization",
			Description:    "Owners only. The tokens billed per UTC day of the last days days (1-90, default 30), newest first, and the 50 sessions billed last in that window.",
			ResponseSchema: ClaudeBillingUsageResponse{},
			QuerySearchAttributes: []routing.QuerySearchAttribute{
				{Name: "days", Description: "Days of the window, 1-90 (default 30)."},
			},
		},
	},
}

// ClaudeBillingCallbackRoutes receive Claude's answer to a link: the browser
// arrives without Credimi's auth header, and the pending link's state
// identifies it.
var ClaudeBillingCallbackRoutes = routing.RouteGroup{
	BaseURL:                "/api/claude-billing",
	AuthenticationRequired: false,
	Middlewares: []*hook.Handler[*core.RequestEvent]{
		{Func: middlewares.ErrorHandlingMiddleware},
	},
	Routes: []routing.RouteDefinition{
		{
			Method:      http.MethodGet,
			Path:        "/callback",
			Handler:     HandleClaudeBillingCallback,
			OperationID: "claudeBilling.callback",
			Summary:     "Complete a Claude link",
			Description: "Claude's OAuth redirect after an owner approved or refused a link. Redirects (303) to /my/organization?claude_link=linked, or claude_link=error with reason denied, expired, already_linked_elsewhere, invalid_callback or anthropic_error.",
		},
	},
}

// ClaudeBillingStatusResponse is an organization's Claude link.
type ClaudeBillingStatusResponse struct {
	Status       string `json:"status"`
	LinkedByName string `json:"linked_by_name"`
	// LinkedAt is RFC 3339, empty when never linked.
	LinkedAt    string `json:"linked_at"`
	Error       string `json:"error"`
	DailyTokens int    `json:"daily_tokens"`
	UsedToday   int64  `json:"used_today"`
}

// ClaudeBillingLinkResponse is the Claude page the owner approves the link on.
type ClaudeBillingLinkResponse struct {
	Redirect string `json:"redirect"`
}

// ClaudeBillingUnlinkResponse confirms an unlink.
type ClaudeBillingUnlinkResponse struct {
	Status string `json:"status"`
}

// ClaudeBillingBudgetRequest sets the organization's daily token budget.
type ClaudeBillingBudgetRequest struct {
	DailyTokens int `json:"daily_tokens" validate:"min=0,max=100000000"`
}

// ClaudeBillingUsageDay is the tokens billed on one UTC day.
type ClaudeBillingUsageDay struct {
	Day      string `json:"day"`
	Tokens   int64  `json:"tokens"`
	Requests int64  `json:"requests"`
}

// ClaudeBillingUsageSession is the tokens billed for one session.
type ClaudeBillingUsageSession struct {
	SessionID string `json:"session_id"`
	ActorName string `json:"actor_name"`
	Model     string `json:"model"`
	FirstAt   string `json:"first_at"`
	LastAt    string `json:"last_at"`
	Tokens    int64  `json:"tokens"`
	Requests  int64  `json:"requests"`
}

// ClaudeBillingUsageResponse is the organization's billed usage.
type ClaudeBillingUsageResponse struct {
	Days     []ClaudeBillingUsageDay     `json:"days"`
	Sessions []ClaudeBillingUsageSession `json:"sessions"`
}

// claudeBillingPending holds the links started by POST /link until Claude
// calls back.
var claudeBillingPending = claudebilling.NewPendingLinks()

// claudeProfileMu serializes the creation of organizations' user profiles,
// which Anthropic does not deduplicate.
var claudeProfileMu sync.Mutex

// errClaudeProfileCreate marks Anthropic's failure to create a user profile.
var errClaudeProfileCreate = errors.New("create user profile")

// claudeLinkCheck is Anthropic's last answer about a profile's link, while
// the organization held connection connectionID: an answer about an earlier
// connection never applies to a newer link.
type claudeLinkCheck struct {
	connectionID string
	state        claudebilling.LinkState
	checkedAt    time.Time
}

// claudeLinkStatuses caches claudeLinkCheck by profile id.
var claudeLinkStatuses sync.Map

// claudeBillingEnabled reports whether this Credimi has Claude linked billing.
func claudeBillingEnabled() bool {
	_, enabled := claudebilling.Default()
	return enabled
}

// linkActive reports whether org is linked to its Claude organization. It
// asks Anthropic at most once per claudeLinkStatusInterval per profile; a
// link revoked in the Claude Console unlinks org. When Anthropic cannot
// answer, org's stored state stands: the relay still sees a revoked link in
// Anthropic's refusals.
func linkActive(ctx context.Context, app core.App, org *core.Record) (bool, error) {
	if org.GetString("claude_link_status") != claudebilling.LinkStatusLinked {
		return false, nil
	}
	profileID := org.GetString("claude_user_profile_id")
	connectionID := org.GetString("claude_connection_id")
	client, enabled := claudebilling.DefaultClient()
	if profileID == "" || !enabled {
		return false, nil
	}
	now := time.Now()
	check, cached := claudeLinkStatuses.Load(profileID)
	var state claudebilling.LinkState
	if cached && check.(claudeLinkCheck).connectionID == connectionID &&
		now.Sub(check.(claudeLinkCheck).checkedAt) < claudeLinkStatusInterval {
		state = check.(claudeLinkCheck).state
	} else {
		var err error
		state, err = client.LinkStatus(ctx, profileID)
		if err != nil {
			app.Logger().Warn(
				"claude link status unavailable; keeping it linked",
				"organization", org.Id,
				"error", err,
			)
			state = claudebilling.LinkUnknown
		} else if state == claudebilling.LinkUnknown {
			app.Logger().
				Warn("claude link state unknown; keeping it linked", "organization", org.Id)
		}
		claudeLinkStatuses.Store(profileID, claudeLinkCheck{
			connectionID: connectionID,
			state:        state,
			checkedAt:    now,
		})
	}
	switch state {
	case claudebilling.LinkDisconnected, claudebilling.LinkNotConnected:
		_, err := pbutils.UpdateOrganization(app, org.Id, func(stored *core.Record) bool {
			if stored.GetString("claude_link_status") != claudebilling.LinkStatusLinked ||
				stored.GetString("claude_connection_id") != connectionID {
				return false
			}
			stored.Set("claude_link_status", claudebilling.LinkStatusUnlinked)
			stored.Set("claude_link_error", claudebilling.LinkErrorUnlinkedInConsole)
			return true
		})
		return false, err
	}
	return true, nil
}

// usedToday returns the tokens billed for orgID since today's 00:00 UTC.
func usedToday(app core.App, orgID string) (int64, error) {
	var row struct {
		Total int64 `db:"total"`
	}
	err := app.DB().NewQuery(
		"SELECT COALESCE(SUM(total_tokens), 0) AS total FROM claude_billing_usage" +
			" WHERE organization = {:org} AND created >= {:from}",
	).Bind(dbx.Params{
		"org":  orgID,
		"from": claudebilling.StoredTime(claudebilling.DayStart(time.Now())),
	}).One(&row)
	return row.Total, err
}

// claudeBillingOrganization checks the caller every claude-billing handler
// serves and returns their organization: a user (403 otherwise), member of an
// organization (403), on a Credimi with Claude linked billing (404).
func claudeBillingOrganization(e *core.RequestEvent) (*core.Record, *apierror.APIError) {
	if e.Auth == nil {
		return nil, apierror.New(
			http.StatusForbidden,
			"claude_billing",
			"forbidden",
			"you are not a member of any organization",
		)
	}
	if apiErr := requireAuthoringUser(e.Auth); apiErr != nil {
		return nil, apiErr
	}
	org, err := pbutils.GetUserOrganization(e.App, e.Auth.Id)
	if err != nil {
		return nil, apierror.New(
			http.StatusForbidden,
			"claude_billing",
			"forbidden",
			"you are not a member of any organization",
		)
	}
	if !claudeBillingEnabled() {
		return nil, apierror.New(
			http.StatusNotFound,
			"claude_billing",
			"not_enabled",
			"Claude linked billing is not enabled on this Credimi",
		)
	}
	return org, nil
}

// claudeBillingOwnerOrganization is claudeBillingOrganization for owners of
// the organization only.
func claudeBillingOwnerOrganization(e *core.RequestEvent) (*core.Record, *apierror.APIError) {
	org, apiErr := claudeBillingOrganization(e)
	if apiErr != nil {
		return nil, apiErr
	}
	owner, err := isOrganizationOwner(e.App, e.Auth.Id, org.Id)
	if err != nil {
		return nil, claudeBillingInternalError(e, "check organization owner", err)
	}
	if !owner {
		return nil, apierror.New(
			http.StatusForbidden,
			"claude_billing",
			"forbidden",
			"only owners of your organization can do this",
		)
	}
	return org, nil
}

// claudeBillingInternalError logs err, which the response hides.
func claudeBillingInternalError(e *core.RequestEvent, op string, err error) *apierror.APIError {
	e.App.Logger().Error("claude billing "+op+" failed", "error", err)
	return apierror.New(
		http.StatusInternalServerError,
		"claude_billing",
		"operation_failed",
		"Claude billing operation failed",
	)
}

// claudeAnthropicUnavailable answers a refused or failed call to Anthropic.
func claudeAnthropicUnavailable(
	e *core.RequestEvent,
	op string,
	err error,
	message string,
) *apierror.APIError {
	e.App.Logger().Error("claude billing "+op+" failed", "error", err)
	return apierror.New(
		http.StatusBadGateway,
		"claude_billing",
		"anthropic_unavailable",
		message,
	)
}

// claudeBillingStatus describes org's link.
func claudeBillingStatus(app core.App, org *core.Record) (ClaudeBillingStatusResponse, error) {
	used, err := usedToday(app, org.Id)
	if err != nil {
		return ClaudeBillingStatusResponse{}, err
	}
	status := org.GetString("claude_link_status")
	if status == "" {
		status = claudebilling.LinkStatusUnlinked
	}
	response := ClaudeBillingStatusResponse{
		Status:      status,
		Error:       org.GetString("claude_link_error"),
		DailyTokens: org.GetInt("claude_daily_tokens"),
		UsedToday:   used,
	}
	if linkedAt := org.GetDateTime("claude_linked_at"); !linkedAt.IsZero() {
		response.LinkedAt = linkedAt.Time().UTC().Format(time.RFC3339)
	}
	if userID := org.GetString("claude_linked_by"); userID != "" {
		if user, err := app.FindRecordById("users", userID); err == nil {
			response.LinkedByName = user.GetString("name")
		}
	}
	return response, nil
}

// HandleClaudeBillingStatus answers the caller's organization's link.
func HandleClaudeBillingStatus() func(*core.RequestEvent) error {
	return func(e *core.RequestEvent) error {
		org, apiErr := claudeBillingOrganization(e)
		if apiErr != nil {
			return apiErr
		}
		response, err := claudeBillingStatus(e.App, org)
		if err != nil {
			return claudeBillingInternalError(e, "status", err)
		}
		return e.JSON(http.StatusOK, response)
	}
}

// claudeProfileID returns orgID's user profile, creating and storing it
// first when the organization has none. A failure of Anthropic wraps
// errClaudeProfileCreate.
func claudeProfileID(
	ctx context.Context,
	app core.App,
	client *claudebilling.Client,
	orgID string,
) (string, error) {
	claudeProfileMu.Lock()
	defer claudeProfileMu.Unlock()
	org, err := app.FindRecordById("organizations", orgID)
	if err != nil {
		return "", err
	}
	if profileID := org.GetString("claude_user_profile_id"); profileID != "" {
		return profileID, nil
	}
	profileID, err := client.CreateUserProfile(
		context.WithoutCancel(ctx),
		org.GetString("name"),
		org.Id,
	)
	if err != nil {
		return "", fmt.Errorf("%w: %w", errClaudeProfileCreate, err)
	}
	stored, err := pbutils.UpdateOrganization(app, orgID, func(org *core.Record) bool {
		if org.GetString("claude_user_profile_id") != "" {
			return false
		}
		org.Set("claude_user_profile_id", profileID)
		return true
	})
	if err != nil {
		return "", err
	}
	return stored.GetString("claude_user_profile_id"), nil
}

// claudeRandomToken returns 32 random bytes, base64url-encoded.
func claudeRandomToken() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

// HandleClaudeBillingLink starts linking the caller's organization.
func HandleClaudeBillingLink() func(*core.RequestEvent) error {
	return func(e *core.RequestEvent) error {
		org, apiErr := claudeBillingOwnerOrganization(e)
		if apiErr != nil {
			return apiErr
		}
		if org.GetString("claude_link_status") == claudebilling.LinkStatusLinked {
			return apierror.New(
				http.StatusConflict,
				"claude_billing",
				"already_linked",
				"your organization is already linked to a Claude organization",
			)
		}
		// Anthropic sends the owner back to the callback under Credimi's
		// Application URL, the address registered in the Claude Console.
		appURL := workflowengine.AppURL(e.App)
		if appURL == "" {
			return apierror.New(
				http.StatusServiceUnavailable,
				"claude_billing",
				"app_url_missing",
				"Credimi's Application URL is not set in its settings",
			)
		}
		redirectURI := claudebilling.RedirectURI(appURL)
		client, _ := claudebilling.DefaultClient()
		ctx := e.Request.Context()
		profileID, err := claudeProfileID(ctx, e.App, client, org.Id)
		switch {
		case errors.Is(err, errClaudeProfileCreate):
			return claudeAnthropicUnavailable(
				e,
				"create user profile",
				err,
				"Anthropic did not accept the link request",
			)
		case err != nil:
			return claudeBillingInternalError(e, "user profile", err)
		}
		verifier, err := claudeRandomToken()
		if err != nil {
			return claudeBillingInternalError(e, "pkce verifier", err)
		}
		digest := sha256.Sum256([]byte(verifier))
		challenge := base64.RawURLEncoding.EncodeToString(digest[:])
		nonce, err := claudeRandomToken()
		if err != nil {
			return claudeBillingInternalError(e, "browser nonce", err)
		}
		now := time.Now()
		state, err := claudeBillingPending.Issue(claudebilling.PendingLink{
			OrganizationID: org.Id,
			UserID:         e.Auth.Id,
			Verifier:       verifier,
			BrowserNonce:   nonce,
			RedirectURI:    redirectURI,
			Expires:        now.Add(claudebilling.PendingLinkTTL),
		}, now)
		switch {
		case errors.Is(err, onetime.ErrOwnerFull):
			return apierror.New(
				http.StatusTooManyRequests,
				"claude_billing",
				"too_many_links",
				"you started too many links; finish one or try again in a few minutes",
			)
		case errors.Is(err, onetime.ErrFull):
			return apierror.New(
				http.StatusServiceUnavailable,
				"claude_billing",
				"too_many_links",
				"too many links are in progress; try again in a few minutes",
			)
		case err != nil:
			return claudeBillingInternalError(e, "issue link state", err)
		}
		requestURI, err := client.PushAuthorization(
			ctx,
			redirectURI,
			profileID,
			state,
			challenge,
		)
		if err != nil {
			claudeBillingPending.Discard(state)
			return claudeAnthropicUnavailable(
				e,
				"push authorization",
				err,
				"Anthropic did not accept the link request",
			)
		}
		e.SetCookie(&http.Cookie{
			Name:     claudeLinkCookie,
			Value:    nonce,
			Path:     claudebilling.CallbackPath,
			MaxAge:   int(claudebilling.PendingLinkTTL / time.Second),
			HttpOnly: true,
			Secure:   true,
			SameSite: http.SameSiteLaxMode,
		})
		return e.JSON(http.StatusOK, ClaudeBillingLinkResponse{
			Redirect: client.AuthorizeURL(requestURI),
		})
	}
}

// claudeLinkRedirect ends the callback on the organization page.
func claudeLinkRedirect(e *core.RequestEvent, result, reason string) error {
	query := url.Values{"claude_link": {result}}
	if reason != "" {
		query.Set("reason", reason)
	}
	return e.Redirect(http.StatusSeeOther, "/my/organization?"+query.Encode())
}

// HandleClaudeBillingCallback completes or records the failure of a link.
func HandleClaudeBillingCallback() func(*core.RequestEvent) error {
	return func(e *core.RequestEvent) error {
		e.SetCookie(&http.Cookie{
			Name:     claudeLinkCookie,
			Path:     claudebilling.CallbackPath,
			MaxAge:   -1,
			HttpOnly: true,
			Secure:   true,
			SameSite: http.SameSiteLaxMode,
		})
		query := e.Request.URL.Query()
		link, ok := claudeBillingPending.Redeem(query.Get("state"), time.Now())
		if !ok {
			return claudeLinkRedirect(e, claudeLinkResultError, "expired")
		}
		cookie, err := e.Request.Cookie(claudeLinkCookie)
		if err != nil ||
			subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(link.BrowserNonce)) != 1 {
			return claudeLinkRedirect(e, claudeLinkResultError, "invalid_callback")
		}
		if query.Get("iss") != claudeCallbackIssuer {
			return claudeLinkRedirect(e, claudeLinkResultError, "invalid_callback")
		}
		client, _ := claudebilling.DefaultClient()
		if code := query.Get("error"); code != "" {
			reason := "anthropic_error"
			switch code {
			case "access_denied":
				reason = "denied"
			case "user_profile_already_linked":
				reason = "already_linked_elsewhere"
			default:
				e.App.Logger().Error(
					"claude link refused",
					"organization", link.OrganizationID,
					"error", code,
					"description", query.Get("error_description"),
				)
			}
			saveClaudeLinkFailure(e, link.OrganizationID, code)
			return claudeLinkRedirect(e, claudeLinkResultError, reason)
		}
		code := query.Get("code")
		if code == "" {
			return claudeLinkRedirect(e, claudeLinkResultError, "invalid_callback")
		}
		connectionID, err := client.ExchangeCode(
			context.WithoutCancel(e.Request.Context()),
			code,
			link.Verifier,
			link.RedirectURI,
		)
		if err != nil {
			var oauthErr *claudebilling.OAuthError
			if errors.As(err, &oauthErr) && oauthErr.Code == "user_profile_already_linked" {
				return claudeLinkRedirect(e, claudeLinkResultError, "already_linked_elsewhere")
			}
			e.App.Logger().Error(
				"claude link code exchange failed",
				"organization", link.OrganizationID,
				"error", err,
			)
			return claudeLinkRedirect(e, claudeLinkResultError, "anthropic_error")
		}
		_, err = pbutils.UpdateOrganization(
			e.App,
			link.OrganizationID,
			func(org *core.Record) bool {
				org.Set("claude_connection_id", connectionID)
				org.Set("claude_link_status", claudebilling.LinkStatusLinked)
				org.Set("claude_linked_by", link.UserID)
				org.Set("claude_linked_at", types.NowDateTime())
				org.Set("claude_link_error", "")
				return true
			},
		)
		if err != nil {
			e.App.Logger().Error(
				"claude link save failed",
				"organization", link.OrganizationID,
				"error", err,
			)
			return claudeLinkRedirect(e, claudeLinkResultError, "anthropic_error")
		}
		return claudeLinkRedirect(e, claudeLinkResultLinked, "")
	}
}

// saveClaudeLinkFailure records on organization orgID the error code Claude
// answered a link with, unless the organization is linked: a failed second
// link leaves a working one alone.
func saveClaudeLinkFailure(e *core.RequestEvent, orgID, code string) {
	_, err := pbutils.UpdateOrganization(e.App, orgID, func(org *core.Record) bool {
		if org.GetString("claude_link_status") == claudebilling.LinkStatusLinked {
			return false
		}
		org.Set("claude_link_status", claudebilling.LinkStatusError)
		org.Set("claude_link_error", code)
		return true
	})
	if err != nil {
		e.App.Logger().Error("claude link failure save failed", "organization", orgID, "error", err)
	}
}

// HandleClaudeBillingUnlink revokes the caller's organization's link.
func HandleClaudeBillingUnlink() func(*core.RequestEvent) error {
	return func(e *core.RequestEvent) error {
		org, apiErr := claudeBillingOwnerOrganization(e)
		if apiErr != nil {
			return apiErr
		}
		profileID := org.GetString("claude_user_profile_id")
		if profileID == "" {
			return apierror.New(
				http.StatusConflict,
				"claude_billing",
				"not_linked",
				"your organization is not linked to a Claude organization",
			)
		}
		client, _ := claudebilling.DefaultClient()
		if err := client.Unlink(context.WithoutCancel(e.Request.Context()), profileID); err != nil {
			return claudeAnthropicUnavailable(
				e,
				"unlink",
				err,
				"Anthropic did not accept the unlink request",
			)
		}
		_, err := pbutils.UpdateOrganization(e.App, org.Id, func(org *core.Record) bool {
			org.Set("claude_link_status", claudebilling.LinkStatusUnlinked)
			org.Set("claude_connection_id", "")
			org.Set("claude_link_error", "")
			return true
		})
		if err != nil {
			return claudeBillingInternalError(e, "unlink save", err)
		}
		return e.JSON(
			http.StatusOK,
			ClaudeBillingUnlinkResponse{Status: claudebilling.LinkStatusUnlinked},
		)
	}
}

// HandleClaudeBillingBudget sets the organization's daily token budget.
func HandleClaudeBillingBudget() func(*core.RequestEvent) error {
	return func(e *core.RequestEvent) error {
		input, err := routing.GetValidatedInput[ClaudeBillingBudgetRequest](e)
		if err != nil {
			return err
		}
		org, apiErr := claudeBillingOwnerOrganization(e)
		if apiErr != nil {
			return apiErr
		}
		stored, err := pbutils.UpdateOrganization(e.App, org.Id, func(org *core.Record) bool {
			org.Set("claude_daily_tokens", input.DailyTokens)
			return true
		})
		if err != nil {
			return claudeBillingInternalError(e, "budget save", err)
		}
		response, err := claudeBillingStatus(e.App, stored)
		if err != nil {
			return claudeBillingInternalError(e, "status", err)
		}
		return e.JSON(http.StatusOK, response)
	}
}

// claudeUsageRFC3339 converts a stored date to RFC 3339.
func claudeUsageRFC3339(stored string) string {
	parsed, err := types.ParseDateTime(stored)
	if err != nil || parsed.IsZero() {
		return stored
	}
	return parsed.Time().UTC().Format(time.RFC3339)
}

// HandleClaudeBillingUsage answers the organization's billed usage.
func HandleClaudeBillingUsage() func(*core.RequestEvent) error {
	return func(e *core.RequestEvent) error {
		org, apiErr := claudeBillingOwnerOrganization(e)
		if apiErr != nil {
			return apiErr
		}
		days := claudeUsageDefaultDays
		if value := e.Request.URL.Query().Get("days"); value != "" {
			parsed, err := strconv.Atoi(value)
			if err != nil || parsed < 1 || parsed > claudeUsageMaxDays {
				return apierror.New(
					http.StatusBadRequest,
					"claude_billing",
					"invalid_request",
					"days must be between 1 and 90",
				)
			}
			days = parsed
		}
		today := claudebilling.DayStart(time.Now())
		from := today.AddDate(0, 0, 1-days)
		params := dbx.Params{"org": org.Id, "from": claudebilling.StoredTime(from)}

		var dayRows []ClaudeBillingUsageDay
		err := e.App.DB().NewQuery(
			"SELECT substr(created, 1, 10) AS day, COALESCE(SUM(total_tokens), 0) AS tokens," +
				" COUNT(*) AS requests FROM claude_billing_usage" +
				" WHERE organization = {:org} AND created >= {:from} GROUP BY day",
		).Bind(params).All(&dayRows)
		if err != nil {
			return claudeBillingInternalError(e, "usage days", err)
		}
		byDay := make(map[string]ClaudeBillingUsageDay, len(dayRows))
		for _, row := range dayRows {
			byDay[row.Day] = row
		}
		response := ClaudeBillingUsageResponse{
			Days:     make([]ClaudeBillingUsageDay, 0, days),
			Sessions: []ClaudeBillingUsageSession{},
		}
		for day := today; !day.Before(from); day = day.AddDate(0, 0, -1) {
			key := day.Format(time.DateOnly)
			entry := byDay[key]
			entry.Day = key
			response.Days = append(response.Days, entry)
		}

		err = e.App.DB().NewQuery(
			"SELECT u.session_id AS session_id, COALESCE(MAX(a.name), '') AS actor_name," +
				" COALESCE(MAX(u.model), '') AS model, MIN(u.created) AS first_at," +
				" MAX(u.created) AS last_at, COALESCE(SUM(u.total_tokens), 0) AS tokens," +
				" COUNT(*) AS requests FROM claude_billing_usage u" +
				" LEFT JOIN users a ON a.id = u.actor" +
				" WHERE u.organization = {:org} AND u.created >= {:from}" +
				" GROUP BY u.session_id ORDER BY last_at DESC LIMIT " +
				strconv.Itoa(claudeUsageSessions),
		).Bind(params).All(&response.Sessions)
		if err != nil {
			return claudeBillingInternalError(e, "usage sessions", err)
		}
		if response.Sessions == nil {
			response.Sessions = []ClaudeBillingUsageSession{}
		}
		for i := range response.Sessions {
			response.Sessions[i].FirstAt = claudeUsageRFC3339(response.Sessions[i].FirstAt)
			response.Sessions[i].LastAt = claudeUsageRFC3339(response.Sessions[i].LastAt)
		}
		return e.JSON(http.StatusOK, response)
	}
}
