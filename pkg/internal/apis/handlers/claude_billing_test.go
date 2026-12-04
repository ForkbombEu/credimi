// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package handlers

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/forkbombeu/credimi/pkg/internal/actionauthor"
	"github.com/forkbombeu/credimi/pkg/internal/claudebilling"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"
	"github.com/stretchr/testify/require"
)

const claudeTestProfile = "uprof_usera"

// fakeAnthropic answers the Anthropic calls of linking as a connected
// profile would, and records the paths it served.
type fakeAnthropic struct {
	mu    sync.Mutex
	calls []string
}

func (f *fakeAnthropic) called(p string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.calls {
		if c == p {
			return true
		}
	}
	return false
}

// useFakeAnthropic turns Claude linked billing on against a fake Anthropic.
func useFakeAnthropic(t *testing.T) *fakeAnthropic {
	t.Helper()
	fake := &fakeAnthropic{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fake.mu.Lock()
		fake.calls = append(fake.calls, r.Method+" "+r.URL.Path)
		fake.mu.Unlock()
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/v1/oauth/token" && body["grant_type"] == "authorization_code":
			_, _ = io.WriteString(w, `{"access_token":"discarded","connection_id":"conn_1"}`)
		case r.URL.Path == "/v1/oauth/token":
			_, _ = io.WriteString(w, `{"access_token":"sa-token","expires_in":3600}`)
		case r.URL.Path == "/v1/user_profiles" && r.Method == http.MethodPost:
			_, _ = io.WriteString(w, `{"id":"`+claudeTestProfile+`"}`)
		case strings.HasPrefix(r.URL.Path, "/v1/user_profiles/"):
			_, _ = io.WriteString(w, `{"connection_status":{"type":"connected"}}`)
		case r.URL.Path == "/v1/oauth/par":
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"request_uri":"urn:ietf:params:oauth:request_uri:abc"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	cfg, err := claudebilling.NewTestConfig(srv.URL, srv.URL)
	require.NoError(t, err)
	t.Cleanup(claudebilling.SetDefaultForTest(cfg, true))
	t.Cleanup(func() { claudeLinkStatuses.Clear() })
	return fake
}

func setupClaudeBillingApp(t testing.TB) *tests.TestApp {
	app := setupActionAuthorApp(t)
	ClaudeBillingRoutes.Add(app)
	ClaudeBillingCallbackRoutes.Add(app)
	return app
}

// userAOrganization returns userA's organization.
func userAOrganization(t testing.TB, app core.App) *core.Record {
	t.Helper()
	org, err := app.FindFirstRecordByData("organizations", "name", "userA's organization")
	require.NoError(t, err)
	return org
}

// linkUserAOrganization stores userA's organization as linked.
func linkUserAOrganization(t testing.TB, app core.App, dailyTokens int) {
	t.Helper()
	org := userAOrganization(t, app)
	org.Set("claude_user_profile_id", claudeTestProfile)
	org.Set("claude_connection_id", "conn_1")
	org.Set("claude_link_status", "linked")
	org.Set("claude_daily_tokens", dailyTokens)
	require.NoError(t, app.Save(org))
}

// acceptLinkedBilling makes the admin runner accept linked sessions.
func acceptLinkedBilling(t testing.TB, app core.App) {
	t.Helper()
	runner, err := app.FindFirstRecordByData("mobile_runners", "name", "admin-runner")
	require.NoError(t, err)
	runner.Set("agent_linked_billing", true)
	runner.Set("agent_provider", "anthropic")
	runner.Set("agent_model", "claude-sonnet-4-6")
	require.NoError(t, app.Save(runner))
}

// billClaudeTokens adds a ledger row of tokens for userA's organization.
func billClaudeTokens(t testing.TB, app core.App, tokens int) {
	t.Helper()
	collection, err := app.FindCollectionByNameOrId("claude_billing_usage")
	require.NoError(t, err)
	row := core.NewRecord(collection)
	row.Set("organization", userAOrganization(t, app).Id)
	row.Set("session_id", "ActionAuthorSession-earlier")
	row.Set("model", "claude-sonnet-4-6")
	row.Set("total_tokens", tokens)
	require.NoError(t, app.Save(row))
}

// linkedSessionBody starts a linked session on the admin runner's emulator
// with the default session budget.
func linkedSessionBody() string {
	return `{"device_id":"` + authoringAdminRunner + `/android-emulator",` +
		`"wallet_version_identifier":"` + authoringAndroidVersion + `","billing":"linked"}`
}

func TestClaudeBillingLinkAndCallback(t *testing.T) {
	fake := useFakeAnthropic(t)
	token := authoringToken(t, "userA")

	(&tests.ApiScenario{
		Name:            "owner starts a link",
		Method:          http.MethodPost,
		URL:             "/api/claude-billing/link",
		Headers:         map[string]string{"Authorization": "Bearer " + token},
		ExpectedStatus:  http.StatusOK,
		ExpectedContent: []string{`"redirect":"http://127.0.0.1`, "request_uri=urn"},
		TestAppFactory:  setupClaudeBillingApp,
		AfterTestFunc: func(t testing.TB, app *tests.TestApp, _ *http.Response) {
			require.Equal(
				t,
				claudeTestProfile,
				userAOrganization(t, app).GetString("claude_user_profile_id"),
			)
		},
	}).Test(t)
	require.True(t, fake.called("POST /v1/oauth/par"))

	setup, err := tests.NewTestApp(testDataDir)
	require.NoError(t, err)
	orgID := userAOrganization(t, setup).Id
	user, err := setup.FindAuthRecordByEmail("users", "userA@example.org")
	require.NoError(t, err)
	setup.Cleanup()

	state, err := claudeBillingPending.Issue(claudebilling.PendingLink{
		OrganizationID: orgID,
		UserID:         user.Id,
		Verifier:       "verifier",
	}, time.Now())
	require.NoError(t, err)
	callback := func(state, iss string) string {
		return "/api/claude-billing/callback?" + url.Values{
			"state": {state},
			"iss":   {iss},
			"code":  {"code-1"},
		}.Encode()
	}
	location := func(want string) func(testing.TB, *tests.TestApp, *http.Response) {
		return func(t testing.TB, _ *tests.TestApp, res *http.Response) {
			require.Equal(t, want, res.Header.Get("Location"))
		}
	}

	(&tests.ApiScenario{
		Name:           "Claude approves the link",
		Method:         http.MethodGet,
		URL:            callback(state, claudeCallbackIssuer),
		ExpectedStatus: http.StatusSeeOther,
		TestAppFactory: setupClaudeBillingApp,
		AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
			location("/my/organization?claude_link=linked")(t, app, res)
			org := userAOrganization(t, app)
			require.Equal(t, "linked", org.GetString("claude_link_status"))
			require.Equal(t, "conn_1", org.GetString("claude_connection_id"))
			require.Equal(t, user.Id, org.GetString("claude_linked_by"))
			require.False(t, org.GetDateTime("claude_linked_at").IsZero())
		},
	}).Test(t)

	(&tests.ApiScenario{
		Name:           "a state used once",
		Method:         http.MethodGet,
		URL:            callback(state, claudeCallbackIssuer),
		ExpectedStatus: http.StatusSeeOther,
		TestAppFactory: setupClaudeBillingApp,
		AfterTestFunc:  location("/my/organization?claude_link=error&reason=expired"),
	}).Test(t)

	state, err = claudeBillingPending.Issue(claudebilling.PendingLink{
		OrganizationID: orgID,
		UserID:         user.Id,
		Verifier:       "verifier",
	}, time.Now())
	require.NoError(t, err)
	(&tests.ApiScenario{
		Name:           "a callback from another issuer",
		Method:         http.MethodGet,
		URL:            callback(state, "https://attacker.example"),
		ExpectedStatus: http.StatusSeeOther,
		TestAppFactory: setupClaudeBillingApp,
		AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
			location("/my/organization?claude_link=error&reason=invalid_callback")(t, app, res)
			require.Empty(t, userAOrganization(t, app).GetString("claude_link_status"))
		},
	}).Test(t)
}

func TestClaudeBillingNotEnabled(t *testing.T) {
	t.Cleanup(claudebilling.SetDefaultForTest(claudebilling.Config{}, false))
	(&tests.ApiScenario{
		Name:            "Credimi without Claude linked billing",
		Method:          http.MethodGet,
		URL:             "/api/claude-billing",
		Headers:         map[string]string{"Authorization": "Bearer " + authoringToken(t, "userA")},
		ExpectedStatus:  http.StatusNotFound,
		ExpectedContent: []string{`"not_enabled"`},
		TestAppFactory:  setupClaudeBillingApp,
	}).Test(t)
}

func TestClaudeBillingActionAuthorStart(t *testing.T) {
	useFakeAnthropic(t)
	token := authoringToken(t, "userA")
	for _, tc := range []struct {
		name    string
		setup   func(testing.TB, *tests.TestApp)
		status  int
		content []string
	}{
		{
			name:    "runner that does not accept linked sessions",
			setup:   func(t testing.TB, app *tests.TestApp) { linkUserAOrganization(t, app, 0) },
			status:  http.StatusConflict,
			content: []string{`"billing_not_available"`, "this runner does not accept sessions paid by your Claude organization"},
		},
		{
			name:    "organization not linked",
			setup:   func(t testing.TB, app *tests.TestApp) { acceptLinkedBilling(t, app) },
			status:  http.StatusPaymentRequired,
			content: []string{`"link_required"`, "link your Claude organization in your organization settings first"},
		},
		{
			name: "session budget above what the organization has left today",
			setup: func(t testing.TB, app *tests.TestApp) {
				acceptLinkedBilling(t, app)
				linkUserAOrganization(t, app, 100000)
				billClaudeTokens(t, app, 95000)
			},
			status:  http.StatusUnprocessableEntity,
			content: []string{`"budget_too_large"`, "your organization has 5000 tokens left today"},
		},
		{
			name: "organization budget used today",
			setup: func(t testing.TB, app *tests.TestApp) {
				acceptLinkedBilling(t, app)
				linkUserAOrganization(t, app, 100000)
				billClaudeTokens(t, app, 100000)
			},
			status:  http.StatusTooManyRequests,
			content: []string{`"budget_exhausted"`},
		},
	} {
		enqueued := stubActionAuthorQueue(t, true)
		(&tests.ApiScenario{
			Name:            tc.name,
			Method:          http.MethodPost,
			URL:             "/api/action-author/sessions",
			Body:            strings.NewReader(linkedSessionBody()),
			Headers:         map[string]string{"Authorization": "Bearer " + token},
			ExpectedStatus:  tc.status,
			ExpectedContent: tc.content,
			TestAppFactory: func(t testing.TB) *tests.TestApp {
				app := setupClaudeBillingApp(t)
				tc.setup(t, app)
				return app
			},
		}).Test(t)
		require.Empty(t, enqueued.TicketID, tc.name)
	}
}

func TestClaudeBillingActionAuthorStartSignsLinkedSession(t *testing.T) {
	useFakeAnthropic(t)
	token := authoringToken(t, "userA")
	enqueued := stubActionAuthorQueue(t, true)
	var response ActionAuthorStartResponse
	(&tests.ApiScenario{
		Name:            "linked session within the organization's budget",
		Method:          http.MethodPost,
		URL:             "/api/action-author/sessions",
		Body:            strings.NewReader(linkedSessionBody()),
		Headers:         map[string]string{"Authorization": "Bearer " + token},
		ExpectedStatus:  http.StatusAccepted,
		ExpectedContent: []string{`"status":"queued"`},
		TestAppFactory: func(t testing.TB) *tests.TestApp {
			app := setupClaudeBillingApp(t)
			acceptLinkedBilling(t, app)
			linkUserAOrganization(t, app, 1000000)
			billClaudeTokens(t, app, 1000)
			// The runner's own pool is used up: linked sessions do not use it.
			setAuthoringLimits(t, app, 10, 0)
			reportAuthoringUsage(t, app, authoringToday(), 10, 0)
			return app
		},
		AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
			body, err := io.ReadAll(res.Body)
			require.NoError(t, err)
			require.NoError(t, json.Unmarshal(body, &response))
			runnerNamespace := authoringRunnerNamespace(t, app, path.Base(authoringAdminRunner))
			user, err := app.FindAuthRecordByEmail("users", "userA@example.org")
			require.NoError(t, err)
			want := actionauthor.SessionGrant{
				SessionWorkflowID: actionauthor.SessionWorkflowID(
					strings.TrimPrefix(runnerNamespace, "runner-"),
					response.TicketID,
				),
				Namespace:               runnerNamespace,
				Organization:            authoringNamespace,
				DeviceID:                authoringAdminRunner + "/android-emulator",
				Platform:                actionauthor.PlatformAndroid,
				WalletVersionIdentifier: authoringAndroidVersion,
				ActorID:                 user.Id,
				Billing:                 actionauthor.BillingLinked,
				BillingTokenBudget:      600000,
			}
			ticketGrant, _ := enqueued.ActionAuthor["ticket_grant"].(string)
			require.NoError(t, actionauthor.VerifyTicket(app, ticketGrant, want))
			runnerPaid := want
			runnerPaid.Billing = ""
			runnerPaid.BillingTokenBudget = 0
			require.ErrorIs(
				t,
				actionauthor.VerifyTicket(app, ticketGrant, runnerPaid),
				actionauthor.ErrForbidden,
			)
		},
	}).Test(t)
	require.Equal(t, "linked", enqueued.ActionAuthor["billing"])
}

func TestClaudeBillingDevicesListBillingOptions(t *testing.T) {
	useFakeAnthropic(t)
	stubActionAuthorQueue(t, true)
	var response ActionAuthorDevicesResponse
	(&tests.ApiScenario{
		Name:            "runner accepting both billings, then only linked ones",
		Method:          http.MethodGet,
		URL:             "/api/action-author/devices",
		Headers:         map[string]string{"Authorization": "Bearer " + authoringToken(t, "userA")},
		ExpectedStatus:  http.StatusOK,
		ExpectedContent: []string{`"billing_options":["runner","linked"]`},
		TestAppFactory: func(t testing.TB) *tests.TestApp {
			app := setupClaudeBillingApp(t)
			acceptLinkedBilling(t, app)
			// A tenant runner without its own key accepts linked sessions only.
			runner, err := app.FindFirstRecordByData("mobile_runners", "name", "tenant-runner")
			require.NoError(t, err)
			runner.Set("agent_linked_billing", true)
			runner.Set("agent_no_runner_key", true)
			runner.Set("agent_provider", "anthropic")
			runner.Set("agent_model", "claude-opus-4-7")
			require.NoError(t, app.Save(runner))
			return app
		},
		AfterTestFunc: func(t testing.TB, _ *tests.TestApp, res *http.Response) {
			body, err := io.ReadAll(res.Body)
			require.NoError(t, err)
			require.NoError(t, json.Unmarshal(body, &response))
		},
	}).Test(t)
	byRunner := map[string][]string{}
	for _, device := range response.Devices {
		byRunner[device.RunnerName] = device.BillingOptions
	}
	require.Equal(t, map[string][]string{
		"admin-runner":  {actionauthor.BillingRunner, actionauthor.BillingLinked},
		"tenant-runner": {actionauthor.BillingLinked},
	}, byRunner)
}

func TestClaudeBillingRunnerSettings(t *testing.T) {
	app, err := tests.NewTestApp(testDataDir)
	require.NoError(t, err)
	defer app.Cleanup()
	collection, err := app.FindCollectionByNameOrId("mobile_runners")
	require.NoError(t, err)
	record := core.NewRecord(collection)
	noKey := false

	setRunnerActionAuthorSettings(record, &RunnerActionAuthorSettings{
		LinkedBilling: true,
		RunnerKey:     &noKey,
	})
	require.True(t, record.GetBool("agent_linked_billing"))
	require.True(t, record.GetBool("agent_no_runner_key"))

	// An older runner omits runner_key: the stored value stands.
	setRunnerActionAuthorSettings(record, &RunnerActionAuthorSettings{})
	require.False(t, record.GetBool("agent_linked_billing"))
	require.True(t, record.GetBool("agent_no_runner_key"))
}
