// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package handlers

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/forkbombeu/credimi/pkg/internal/actionauthor"
	"github.com/forkbombeu/credimi/pkg/internal/claudebilling"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"
	"github.com/pocketbase/pocketbase/tools/router"
	"github.com/stretchr/testify/require"
	enumspb "go.temporal.io/api/enums/v1"
)

// relayCall is a model call the fake Anthropic received.
type relayCall struct {
	path   string
	header http.Header
	body   map[string]any
}

// relayAnthropic answers the relay's calls as Anthropic would: the service
// account token, then status and reply after delay for every model call,
// running beforeAnswer, when set, just before answering.
type relayAnthropic struct {
	mu           sync.Mutex
	calls        []relayCall
	status       int
	reply        string
	delay        time.Duration
	beforeAnswer func()
}

func (a *relayAnthropic) answer(status int, reply string) {
	a.answerAfter(0, status, reply)
}

func (a *relayAnthropic) answerAfter(delay time.Duration, status int, reply string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.delay, a.status, a.reply = delay, status, reply
}

func (a *relayAnthropic) modelCalls() []relayCall {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]relayCall(nil), a.calls...)
}

type relayFixture struct {
	registrationFixture
	anthropic *relayAnthropic
}

const relayReply = `{"id":"msg_1","model":"claude-sonnet-4-6","usage":{"input_tokens":100,` +
	`"output_tokens":20,"cache_creation_input_tokens":3,"cache_read_input_tokens":4}}`

// setupRelayFixture links userA's organization with dailyTokens and makes
// the lab runner accept linked sessions against a fake Anthropic.
func setupRelayFixture(t *testing.T, dailyTokens int) relayFixture {
	t.Helper()
	f := setupRegistrationFixture(t)
	f.poolTestRunner(t)
	f.setRunnerField(t, "agent_linked_billing", true)
	linkUserAOrganization(t, f.app, dailyTokens)

	fake := &relayAnthropic{status: http.StatusOK, reply: relayReply}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/v1/oauth/token" {
			_, _ = io.WriteString(w, `{"access_token":"sa-token","expires_in":3600}`)
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		fake.mu.Lock()
		fake.calls = append(
			fake.calls,
			relayCall{path: r.URL.Path, header: r.Header.Clone(), body: body},
		)
		status, reply, delay, beforeAnswer := fake.status, fake.reply, fake.delay, fake.beforeAnswer
		fake.mu.Unlock()
		time.Sleep(delay)
		if beforeAnswer != nil {
			beforeAnswer()
		}
		w.Header().Set("Request-Id", "req_1")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, reply)
	}))
	t.Cleanup(srv.Close)
	cfg, err := claudebilling.NewTestConfig(srv.URL, srv.URL)
	require.NoError(t, err)
	t.Cleanup(claudebilling.SetDefaultForTest(cfg, true))
	resetModelRelayState()
	t.Cleanup(resetModelRelayState)
	t.Cleanup(func() { claudeLinkStatuses.Clear() })
	return relayFixture{registrationFixture: f, anthropic: fake}
}

// linkedSession fakes a running linked session of userA's organization on
// the lab runner with budget.
func (f relayFixture) linkedSession(t *testing.T, budget int) string {
	t.Helper()
	runner := f.poolTestRunner(t)
	return f.startBilledPoolSession(
		t,
		runner.Id,
		f.orgID,
		enumspb.WORKFLOW_EXECUTION_STATUS_RUNNING,
		actionauthor.BillingLinked,
		budget,
	)
}

// call runs handler on a relay request of the lab runner's model proxy.
func (f relayFixture) call(
	t *testing.T,
	handler func() func(*core.RequestEvent) error,
	method, target, sessionID, body string,
) (*httptest.ResponseRecorder, error) {
	t.Helper()
	return f.callContext(t, context.Background(), handler, method, target, sessionID, body)
}

// callContext is call with the request's context ctx.
func (f relayFixture) callContext(
	t *testing.T,
	ctx context.Context,
	handler func() func(*core.RequestEvent) error,
	method, target, sessionID, body string,
) (*httptest.ResponseRecorder, error) {
	t.Helper()
	req := httptest.NewRequestWithContext(
		ctx,
		method,
		"/api/mobile-runner/model"+target,
		strings.NewReader(body),
	)
	req.Header.Set(modelRelayRunnerHeader, tokenTestRunnerID)
	req.Header.Set(modelRelaySessionHeader, sessionID)
	req.Header.Set("Credimi-Api-Key", "runner-credimi-key")
	req.Header.Set("Authorization", "Bearer runner-secret")
	req.Header.Set("X-Api-Key", "sk-runner")
	req.Header.Set("Anthropic-User-Profile-Id", "uprof_someone_else")
	req.Header.Set("Anthropic-Beta", "tools-2024")
	if model, ok := strings.CutPrefix(target, "/v1/models/"); ok {
		req.SetPathValue("model", model)
	}
	rec := httptest.NewRecorder()
	event := &core.RequestEvent{
		App:   f.app,
		Auth:  f.user,
		Event: router.Event{Request: req, Response: rec},
	}
	return rec, handler()(event)
}

func (f relayFixture) messages(
	t *testing.T,
	sessionID, body string,
) (*httptest.ResponseRecorder, error) {
	t.Helper()
	return f.call(t, HandleModelRelayMessages, http.MethodPost, "/v1/messages", sessionID, body)
}

func (f relayFixture) usage(t *testing.T, sessionID string) map[string]any {
	t.Helper()
	rec, err := f.call(
		t,
		HandleModelRelayUsage,
		http.MethodGet,
		"/usage?session_id="+sessionID,
		"",
		"",
	)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, rec.Code)
	return decodeJSONBody(t, rec)
}

// billSession adds a ledger row of tokens for sessionID.
func (f relayFixture) billSession(t *testing.T, sessionID string, tokens int) {
	t.Helper()
	collection, err := f.app.FindCollectionByNameOrId("claude_billing_usage")
	require.NoError(t, err)
	row := core.NewRecord(collection)
	row.Set("organization", f.orgID)
	row.Set("session_id", sessionID)
	row.Set("total_tokens", tokens)
	require.NoError(t, f.app.Save(row))
}

func requireAnthropicError(
	t *testing.T,
	rec *httptest.ResponseRecorder,
	status int,
	kind, message string,
) {
	t.Helper()
	require.Equal(t, status, rec.Code, rec.Body.String())
	require.Equal(t, map[string]any{
		"type":  "error",
		"error": map[string]any{"type": kind, "message": message},
	}, decodeJSONBody(t, rec))
}

const relayMessage = `{"model":"claude-sonnet-4-6","max_tokens":1024,` +
	`"messages":[{"role":"user","content":"hi"}],` +
	`"billing_policy":{"type":"billing_policy","bill_to":"organization"}}`

func TestModelRelayMessages(t *testing.T) {
	t.Run("bills the session organization's profile and records the usage", func(t *testing.T) {
		f := setupRelayFixture(t, 0)
		sessionID := f.linkedSession(t, 600000)

		rec, err := f.messages(t, sessionID, relayMessage)
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.JSONEq(t, relayReply, rec.Body.String())
		require.Equal(t, "req_1", rec.Header().Get("Request-Id"))

		calls := f.anthropic.modelCalls()
		require.Len(t, calls, 1)
		call := calls[0]
		require.Equal(t, "/v1/messages", call.path)
		require.Equal(t, claudeTestProfile, call.header.Get("Anthropic-User-Profile-Id"))
		require.Equal(t, "Bearer sa-token", call.header.Get("Authorization"))
		require.Contains(t, call.header.Get("Anthropic-Beta"), claudebilling.BillingBeta)
		require.Contains(t, call.header.Get("Anthropic-Beta"), "tools-2024")
		require.Empty(t, call.header.Get("Credimi-Api-Key"))
		require.Empty(t, call.header.Get("X-Api-Key"))
		require.Empty(t, call.header.Get(modelRelayRunnerHeader))
		require.Equal(t, map[string]any{"type": "billing_policy", "bill_to": "user_profile"},
			call.body["billing_policy"])

		rows, err := f.app.FindAllRecords("claude_billing_usage")
		require.NoError(t, err)
		require.Len(t, rows, 1)
		row := rows[0]
		require.Equal(t, f.orgID, row.GetString("organization"))
		require.Equal(t, sessionID, row.GetString("session_id"))
		require.Equal(t, f.user.Id, row.GetString("actor"))
		require.Equal(t, "claude-sonnet-4-6", row.GetString("model"))
		require.Equal(t, 127, row.GetInt("total_tokens"))
		require.Equal(t, 100, row.GetInt("input_tokens"))
		require.Equal(t, "req_1", row.GetString("request_id"))
		require.Empty(t, modelRelay.reservedOrg)
		require.Empty(t, modelRelay.reservedSes)
	})

	t.Run("refuses requests the linked billing cannot serve", func(t *testing.T) {
		f := setupRelayFixture(t, 0)
		sessionID := f.linkedSession(t, 600000)
		cases := map[string]string{
			`{"model":"claude-sonnet-4-6","max_tokens":10,"stream":true}`:                                "streaming is not supported",
			`{"model":"gpt-4","max_tokens":10}`:                                                          "model gpt-4 cannot be billed to a linked Claude organization",
			`{"model":"claude-sonnet-4-6","max_tokens":20000}`:                                           "max_tokens must be between 1 and 8192",
			`{"model":"claude-sonnet-4-6","max_tokens":10,"tools":[{"type":"code_execution_20250825"}]}`: "code execution cannot be billed to a linked Claude organization",
		}
		for body, message := range cases {
			rec, err := f.messages(t, sessionID, body)
			require.NoError(t, err)
			requireAnthropicError(t, rec, http.StatusBadRequest, "invalid_request_error", message)
		}
		require.Empty(t, f.anthropic.modelCalls())
	})

	t.Run("a spend limit refuses the rest of the session", func(t *testing.T) {
		f := setupRelayFixture(t, 0)
		sessionID := f.linkedSession(t, 600000)
		limit := `{"type":"error","error":{"type":"permission_error","message":"limit",` +
			`"details":{"error_code":"linked_organization_spend_limit_reached"}}}`
		f.anthropic.answer(http.StatusPaymentRequired, limit)

		rec, err := f.messages(t, sessionID, relayMessage)
		require.NoError(t, err)
		require.Equal(t, http.StatusPaymentRequired, rec.Code)
		require.JSONEq(t, limit, rec.Body.String())

		message := "your Claude organization's spend limit for Credimi is reached; raise it in the Claude Console"
		rec, err = f.messages(t, sessionID, relayMessage)
		require.NoError(t, err)
		requireAnthropicError(t, rec, http.StatusForbidden, "permission_error", message)
		require.Len(t, f.anthropic.modelCalls(), 1)

		usage := f.usage(t, sessionID)
		require.Equal(t, true, usage["exhausted"])
		require.Equal(t, message, usage["message"])
	})

	t.Run("a refusal after a relink leaves the new link alone", func(t *testing.T) {
		f := setupRelayFixture(t, 0)
		sessionID := f.linkedSession(t, 600000)
		f.anthropic.answer(
			http.StatusForbidden,
			`{"type":"error","error":{"type":"permission_error",`+
				`"message":"no","details":{"error_code":"user_profile_billing_not_authorized"}}}`,
		)
		f.anthropic.mu.Lock()
		// The organization is relinked while the call is in flight.
		f.anthropic.beforeAnswer = func() {
			org, err := f.app.FindRecordById("organizations", f.orgID)
			if err == nil {
				org.Set("claude_connection_id", "conn_2")
				err = f.app.Save(org)
			}
			if err != nil {
				t.Errorf("relink: %v", err)
			}
		}
		f.anthropic.mu.Unlock()

		rec, err := f.messages(t, sessionID, relayMessage)
		require.NoError(t, err)
		require.Equal(t, http.StatusForbidden, rec.Code)

		org := userAOrganization(t, f.app)
		require.Equal(t, claudebilling.LinkStatusLinked, org.GetString("claude_link_status"))
		require.Equal(t, "conn_2", org.GetString("claude_connection_id"))
		require.Empty(t, org.GetString("claude_link_error"))

		rec, err = f.messages(t, sessionID, relayMessage)
		require.NoError(t, err)
		requireAnthropicError(
			t,
			rec,
			http.StatusForbidden,
			"permission_error",
			"your Claude organization is no longer linked to Credimi",
		)
		require.Len(t, f.anthropic.modelCalls(), 1)
	})

	t.Run("a revoked link unlinks the organization", func(t *testing.T) {
		f := setupRelayFixture(t, 0)
		sessionID := f.linkedSession(t, 600000)
		f.anthropic.answer(
			http.StatusForbidden,
			`{"type":"error","error":{"type":"permission_error",`+
				`"message":"no","details":{"error_code":"user_profile_billing_not_authorized"}}}`,
		)

		rec, err := f.messages(t, sessionID, relayMessage)
		require.NoError(t, err)
		require.Equal(t, http.StatusForbidden, rec.Code)

		org := userAOrganization(t, f.app)
		require.Equal(t, claudebilling.LinkStatusUnlinked, org.GetString("claude_link_status"))
		require.Equal(t, "user_profile_billing_not_authorized", org.GetString("claude_link_error"))

		message := "your Claude organization is no longer linked to Credimi"
		rec, err = f.messages(t, sessionID, relayMessage)
		require.NoError(t, err)
		requireAnthropicError(t, rec, http.StatusForbidden, "permission_error", message)
		require.Len(t, f.anthropic.modelCalls(), 1)
		require.Equal(t, map[string]any{
			"exhausted":        true,
			"tokens_remaining": float64(0),
			"message":          message,
		}, f.usage(t, sessionID))

		// Without a refusal of its own, a session of the unlinked
		// organization needs the link again.
		resetModelRelayState()
		_, err = f.messages(t, sessionID, relayMessage)
		requireRegistrationAPIError(
			t,
			err,
			http.StatusPaymentRequired,
			"claude_billing",
			"link_required",
		)
		_, err = f.call(
			t,
			HandleModelRelayUsage,
			http.MethodGet,
			"/usage?session_id="+sessionID,
			"",
			"",
		)
		requireRegistrationAPIError(
			t,
			err,
			http.StatusPaymentRequired,
			"claude_billing",
			"link_required",
		)
	})

	t.Run("the session's last call is admitted, then its budget is used", func(t *testing.T) {
		f := setupRelayFixture(t, 0)
		sessionID := f.linkedSession(t, 10000)
		f.billSession(t, sessionID, 9000)
		call := `{"model":"claude-sonnet-4-6","max_tokens":8192}`

		rec, err := f.messages(t, sessionID, call)
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.Len(t, f.anthropic.modelCalls(), 1)

		// 9000 billed before, 127 by the call: 873 more reach the budget.
		f.billSession(t, sessionID, 873)
		rec, err = f.messages(t, sessionID, call)
		require.NoError(t, err)
		message := "this session's Claude budget is used"
		requireAnthropicError(t, rec, http.StatusForbidden, "permission_error", message)
		require.Len(t, f.anthropic.modelCalls(), 1)
		require.Empty(t, modelRelay.reservedSes)
		require.Equal(t, map[string]any{
			"exhausted":        true,
			"tokens_remaining": float64(0),
			"message":          message,
		}, f.usage(t, sessionID))
	})

	t.Run("a call past the organization's daily budget is refused", func(t *testing.T) {
		f := setupRelayFixture(t, 5000)
		sessionID := f.linkedSession(t, 600000)
		f.billSession(t, "another-session", 5000)

		rec, err := f.messages(t, sessionID, `{"model":"claude-sonnet-4-6","max_tokens":8192}`)
		require.NoError(t, err)
		requireAnthropicError(t, rec, http.StatusForbidden, "permission_error",
			"your organization's daily Claude budget is used; it resets at 00:00 UTC")
		require.Empty(t, f.anthropic.modelCalls())
	})

	t.Run("a runner hanging up does not lose the call's usage", func(t *testing.T) {
		f := setupRelayFixture(t, 0)
		sessionID := f.linkedSession(t, 600000)
		f.anthropic.answerAfter(
			200*time.Millisecond,
			http.StatusOK,
			`{"model":"claude-sonnet-4-6","usage":{"input_tokens":400,"output_tokens":100}}`,
		)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		time.AfterFunc(50*time.Millisecond, cancel)

		_, err := f.callContext(
			t,
			ctx,
			HandleModelRelayMessages,
			http.MethodPost,
			"/v1/messages",
			sessionID,
			relayMessage,
		)
		require.NoError(t, err)
		require.ErrorIs(t, ctx.Err(), context.Canceled)

		rows, err := f.app.FindAllRecords("claude_billing_usage")
		require.NoError(t, err)
		require.Len(t, rows, 1)
		require.Equal(t, 500, rows[0].GetInt("total_tokens"))
	})

	t.Run("concurrent calls of a session are all recorded", func(t *testing.T) {
		f := setupRelayFixture(t, 0)
		sessionID := f.linkedSession(t, 20000)
		f.anthropic.answerAfter(
			100*time.Millisecond,
			http.StatusOK,
			`{"model":"claude-sonnet-4-6","usage":{"input_tokens":9000,"output_tokens":0}}`,
		)
		call := `{"model":"claude-sonnet-4-6","max_tokens":8192}`

		codes := make([]int, 2)
		errs := make([]error, 2)
		var wg sync.WaitGroup
		for i := range codes {
			wg.Go(func() {
				rec, err := f.messages(t, sessionID, call)
				codes[i], errs[i] = rec.Code, err
			})
		}
		wg.Wait()
		for i := range codes {
			require.NoError(t, errs[i])
			require.Equal(t, http.StatusOK, codes[i])
		}
		spent, err := sessionUsed(f.app, sessionID)
		require.NoError(t, err)
		require.Equal(t, int64(18000), spent)
		require.Empty(t, modelRelay.reservedSes)

		rec, err := f.messages(t, sessionID, call)
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.Len(t, f.anthropic.modelCalls(), 3)
	})

	t.Run("a session billed to the runner is refused", func(t *testing.T) {
		f := setupRelayFixture(t, 0)
		runner := f.poolTestRunner(t)
		sessionID := f.startPoolSession(
			t,
			runner.Id,
			f.orgID,
			enumspb.WORKFLOW_EXECUTION_STATUS_RUNNING,
		)

		_, err := f.messages(t, sessionID, relayMessage)
		requireRegistrationAPIError(
			t,
			err,
			http.StatusForbidden,
			"action_author",
			"session_not_linked",
		)
	})

	t.Run("a runner not accepting linked sessions is refused", func(t *testing.T) {
		f := setupRelayFixture(t, 0)
		sessionID := f.linkedSession(t, 600000)
		f.setRunnerField(t, "agent_linked_billing", false)

		_, err := f.messages(t, sessionID, relayMessage)
		requireRegistrationAPIError(
			t,
			err,
			http.StatusForbidden,
			"mobile_runner",
			"linked_billing_not_enabled",
		)
	})
}

func TestModelRelayModels(t *testing.T) {
	f := setupRelayFixture(t, 0)
	f.anthropic.answer(http.StatusOK, `{"id":"claude-sonnet-4-6","type":"model"}`)

	rec, err := f.call(
		t,
		HandleModelRelayModels,
		http.MethodGet,
		"/v1/models/claude-sonnet-4-6",
		"",
		"",
	)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, rec.Code)
	require.JSONEq(t, `{"id":"claude-sonnet-4-6","type":"model"}`, rec.Body.String())
	calls := f.anthropic.modelCalls()
	require.Len(t, calls, 1)
	require.Equal(t, "/v1/models/claude-sonnet-4-6", calls[0].path)
	require.Equal(t, "Bearer sa-token", calls[0].header.Get("Authorization"))
}

func TestModelRelayUsage(t *testing.T) {
	f := setupRelayFixture(t, 100000)
	sessionID := f.linkedSession(t, 50000)
	f.billSession(t, sessionID, 30000)

	// A call in flight reserves its estimate until it settles.
	settle, refused, err := modelRelay.admit(
		f.app,
		userAOrganization(t, f.app).Id,
		sessionID,
		15000,
		100000,
		50000,
	)
	require.NoError(t, err)
	require.Empty(t, refused)
	require.Equal(t, map[string]any{
		"exhausted":        false,
		"tokens_remaining": float64(5000),
		"message":          nil,
	}, f.usage(t, sessionID))
	settle(nil)

	require.Equal(t, map[string]any{
		"exhausted":        false,
		"tokens_remaining": float64(20000),
		"message":          nil,
	}, f.usage(t, sessionID))

	f.billSession(t, sessionID, 25000)
	require.Equal(t, map[string]any{
		"exhausted":        true,
		"tokens_remaining": float64(0),
		"message":          "this session's Claude budget is used",
	}, f.usage(t, sessionID))
}

func TestModelRelayCountTokensIsGone(t *testing.T) {
	(&tests.ApiScenario{
		Method:          http.MethodPost,
		URL:             "/api/mobile-runner/model/v1/messages/count_tokens",
		Body:            strings.NewReader(relayMessage),
		ExpectedStatus:  http.StatusNotFound,
		ExpectedContent: []string{`"status":404`},
		TestAppFactory:  setupMobileRunnerApp,
	}).Test(t)
}

// resetModelRelayState drops the relay's in-process state.
func resetModelRelayState() {
	modelRelay = newModelRelayState()
}
