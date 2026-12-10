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
	"net/url"
	"path"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/forkbombeu/credimi/pkg/internal/actionauthor"
	"github.com/forkbombeu/credimi/pkg/internal/claudebilling"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"
	"github.com/stretchr/testify/require"
)

const claudeTestProfile = "uprof_usera"

// fakeAnthropic answers the Anthropic calls of linking as a profile with
// connectionStatus (connected when empty) would, and records the paths it
// served, the state of the last pushed authorization request and the
// redirect URIs of the link requests and code exchanges, in order.
type fakeAnthropic struct {
	mu               sync.Mutex
	calls            []string
	connectionStatus string
	parState         string
	redirectURIs     []string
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
			fake.mu.Lock()
			redirectURI, _ := body["redirect_uri"].(string)
			fake.redirectURIs = append(fake.redirectURIs, redirectURI)
			fake.mu.Unlock()
			_, _ = io.WriteString(w, `{"access_token":"discarded","connection_id":"conn_1"}`)
		case r.URL.Path == "/v1/oauth/token":
			_, _ = io.WriteString(w, `{"access_token":"sa-token","expires_in":3600}`)
		case r.URL.Path == "/v1/user_profiles" && r.Method == http.MethodPost:
			_, _ = io.WriteString(w, `{"id":"`+claudeTestProfile+`"}`)
		case strings.HasPrefix(r.URL.Path, "/v1/user_profiles/"):
			fake.mu.Lock()
			status := fake.connectionStatus
			fake.mu.Unlock()
			if status == "" {
				status = "connected"
			}
			_, _ = io.WriteString(w, `{"connection_status":{"type":"`+status+`"}}`)
		case r.URL.Path == "/v1/oauth/par":
			fake.mu.Lock()
			fake.parState, _ = body["state"].(string)
			redirectURI, _ := body["redirect_uri"].(string)
			fake.redirectURIs = append(fake.redirectURIs, redirectURI)
			fake.mu.Unlock()
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"request_uri":"urn:ietf:params:oauth:request_uri:abc"}`)
		case r.URL.Path == "/v1/oauth/revoke":
			_, _ = io.WriteString(w, `{"revoked_connection_ids":["conn_1"]}`)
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

// claudeLinkCallbackURL is Claude's callback for state with the query values
// in params.
func claudeLinkCallbackURL(state string, params url.Values) string {
	query := url.Values{"state": {state}}
	for key, values := range params {
		query[key] = values
	}
	return "/api/claude-billing/callback?" + query.Encode()
}

// issueUserALink starts, as userA, a pending link of userA's organization in
// the browser holding nonce, and returns its state.
func issueUserALink(t *testing.T, nonce string) string {
	t.Helper()
	setup, err := tests.NewTestApp(testDataDir)
	require.NoError(t, err)
	defer setup.Cleanup()
	user, err := setup.FindAuthRecordByEmail("users", "userA@example.org")
	require.NoError(t, err)
	state, err := claudeBillingPending.Issue(claudebilling.PendingLink{
		OrganizationID: userAOrganization(t, setup).Id,
		UserID:         user.Id,
		Verifier:       "verifier",
		BrowserNonce:   nonce,
		Expires:        time.Now().Add(claudebilling.PendingLinkTTL),
	}, time.Now())
	require.NoError(t, err)
	return state
}

// claudeLinkCookieHeader is the Cookie header of the browser holding nonce.
func claudeLinkCookieHeader(nonce string) map[string]string {
	return map[string]string{"Cookie": claudeLinkCookie + "=" + nonce}
}

// claudeLinkLocation asserts the callback redirected to want and cleared the
// link cookie.
func claudeLinkLocation(t testing.TB, res *http.Response, want string) {
	t.Helper()
	require.Equal(t, want, res.Header.Get("Location"))
	var cleared bool
	for _, cookie := range res.Cookies() {
		if cookie.Name == claudeLinkCookie && cookie.MaxAge < 0 {
			cleared = true
		}
	}
	require.True(t, cleared, "the callback clears the link cookie")
}

func TestClaudeBillingLinkAndCallback(t *testing.T) {
	fake := useFakeAnthropic(t)
	token := authoringToken(t, "userA")

	var nonce, redirectURI string
	(&tests.ApiScenario{
		Name:            "owner starts a link",
		Method:          http.MethodPost,
		URL:             "/api/claude-billing/link",
		Headers:         map[string]string{"Authorization": "Bearer " + token},
		ExpectedStatus:  http.StatusOK,
		ExpectedContent: []string{`"redirect":"http://127.0.0.1`, "request_uri=urn"},
		TestAppFactory:  setupClaudeBillingApp,
		AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
			redirectURI = app.Settings().Meta.AppURL + claudebilling.CallbackPath
			require.Equal(
				t,
				claudeTestProfile,
				userAOrganization(t, app).GetString("claude_user_profile_id"),
			)
			var cookie *http.Cookie
			for _, c := range res.Cookies() {
				if c.Name == claudeLinkCookie {
					cookie = c
				}
			}
			require.NotNil(t, cookie)
			require.NotEmpty(t, cookie.Value)
			nonce = cookie.Value
			require.Equal(t, claudebilling.CallbackPath, cookie.Path)
			require.True(t, cookie.HttpOnly)
			require.True(t, cookie.Secure)
			require.Equal(t, http.SameSiteLaxMode, cookie.SameSite)
		},
	}).Test(t)
	require.True(t, fake.called("POST /v1/oauth/par"))

	approve := url.Values{"iss": {claudeCallbackIssuer}, "code": {"code-1"}}
	fake.mu.Lock()
	state := fake.parState
	fake.mu.Unlock()
	require.NotEmpty(t, state)
	(&tests.ApiScenario{
		Name:           "Claude approves the link",
		Method:         http.MethodGet,
		URL:            claudeLinkCallbackURL(state, approve),
		Headers:        claudeLinkCookieHeader(nonce),
		ExpectedStatus: http.StatusSeeOther,
		TestAppFactory: setupClaudeBillingApp,
		AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
			claudeLinkLocation(t, res, "/my/organization?claude_link=linked")
			org := userAOrganization(t, app)
			user, err := app.FindAuthRecordByEmail("users", "userA@example.org")
			require.NoError(t, err)
			require.Equal(t, "linked", org.GetString("claude_link_status"))
			require.Equal(t, "conn_1", org.GetString("claude_connection_id"))
			require.Equal(t, user.Id, org.GetString("claude_linked_by"))
			require.False(t, org.GetDateTime("claude_linked_at").IsZero())
		},
	}).Test(t)
	// The code exchange repeats the redirect URI of the link request, built
	// from Credimi's Application URL.
	fake.mu.Lock()
	require.Equal(t, []string{redirectURI, redirectURI}, fake.redirectURIs)
	fake.mu.Unlock()

	(&tests.ApiScenario{
		Name:           "a link without an Application URL",
		Method:         http.MethodPost,
		URL:            "/api/claude-billing/link",
		Headers:        map[string]string{"Authorization": "Bearer " + token},
		ExpectedStatus: http.StatusServiceUnavailable,
		ExpectedContent: []string{
			`"app_url_missing"`,
			"Credimi's Application URL is not set in its settings",
		},
		TestAppFactory: func(t testing.TB) *tests.TestApp {
			app := setupClaudeBillingApp(t)
			app.Settings().Meta.AppURL = ""
			return app
		},
	}).Test(t)

	(&tests.ApiScenario{
		Name:           "a state used once",
		Method:         http.MethodGet,
		URL:            claudeLinkCallbackURL(state, approve),
		Headers:        claudeLinkCookieHeader(nonce),
		ExpectedStatus: http.StatusSeeOther,
		TestAppFactory: setupClaudeBillingApp,
		AfterTestFunc: func(t testing.TB, _ *tests.TestApp, res *http.Response) {
			claudeLinkLocation(t, res, "/my/organization?claude_link=error&reason=expired")
		},
	}).Test(t)

	state = issueUserALink(t, "n2")
	(&tests.ApiScenario{
		Name:   "a callback from another issuer",
		Method: http.MethodGet,
		URL: claudeLinkCallbackURL(state, url.Values{
			"iss":  {"https://attacker.example"},
			"code": {"code-1"},
		}),
		Headers:        claudeLinkCookieHeader("n2"),
		ExpectedStatus: http.StatusSeeOther,
		TestAppFactory: setupClaudeBillingApp,
		AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
			claudeLinkLocation(t, res, "/my/organization?claude_link=error&reason=invalid_callback")
			require.Empty(t, userAOrganization(t, app).GetString("claude_link_status"))
		},
	}).Test(t)
}

func TestClaudeBillingCallbackErrors(t *testing.T) {
	useFakeAnthropic(t)
	denied := url.Values{"iss": {claudeCallbackIssuer}, "error": {"access_denied"}}

	state := issueUserALink(t, "n1")
	(&tests.ApiScenario{
		Name:           "the owner denies the link",
		Method:         http.MethodGet,
		URL:            claudeLinkCallbackURL(state, denied),
		Headers:        claudeLinkCookieHeader("n1"),
		ExpectedStatus: http.StatusSeeOther,
		TestAppFactory: setupClaudeBillingApp,
		AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
			claudeLinkLocation(t, res, "/my/organization?claude_link=error&reason=denied")
			org := userAOrganization(t, app)
			require.Equal(t, "error", org.GetString("claude_link_status"))
			require.Equal(t, "access_denied", org.GetString("claude_link_error"))
		},
	}).Test(t)

	state = issueUserALink(t, "n1")
	(&tests.ApiScenario{
		Name:           "a denied second link leaves the working link alone",
		Method:         http.MethodGet,
		URL:            claudeLinkCallbackURL(state, denied),
		Headers:        claudeLinkCookieHeader("n1"),
		ExpectedStatus: http.StatusSeeOther,
		TestAppFactory: func(t testing.TB) *tests.TestApp {
			app := setupClaudeBillingApp(t)
			linkUserAOrganization(t, app, 0)
			return app
		},
		AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
			claudeLinkLocation(t, res, "/my/organization?claude_link=error&reason=denied")
			org := userAOrganization(t, app)
			require.Equal(t, "linked", org.GetString("claude_link_status"))
			require.Empty(t, org.GetString("claude_link_error"))
		},
	}).Test(t)

	state = issueUserALink(t, "n1")
	(&tests.ApiScenario{
		Name:   "a callback in another browser",
		Method: http.MethodGet,
		URL: claudeLinkCallbackURL(state, url.Values{
			"iss":  {claudeCallbackIssuer},
			"code": {"code-1"},
		}),
		Headers:        claudeLinkCookieHeader("other"),
		ExpectedStatus: http.StatusSeeOther,
		TestAppFactory: setupClaudeBillingApp,
		AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
			claudeLinkLocation(t, res, "/my/organization?claude_link=error&reason=invalid_callback")
			org := userAOrganization(t, app)
			require.Empty(t, org.GetString("claude_link_status"))
			require.Empty(t, org.GetString("claude_connection_id"))
		},
	}).Test(t)

	state = issueUserALink(t, "n1")
	(&tests.ApiScenario{
		Name:           "a callback without the link cookie",
		Method:         http.MethodGet,
		URL:            claudeLinkCallbackURL(state, denied),
		ExpectedStatus: http.StatusSeeOther,
		TestAppFactory: setupClaudeBillingApp,
		AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
			claudeLinkLocation(t, res, "/my/organization?claude_link=error&reason=invalid_callback")
			require.Empty(t, userAOrganization(t, app).GetString("claude_link_status"))
		},
	}).Test(t)
}

func TestClaudeBillingUnlink(t *testing.T) {
	fake := useFakeAnthropic(t)
	headers := map[string]string{"Authorization": "Bearer " + authoringToken(t, "userA")}

	(&tests.ApiScenario{
		Name:            "owner unlinks a linked organization",
		Method:          http.MethodPost,
		URL:             "/api/claude-billing/unlink",
		Headers:         headers,
		ExpectedStatus:  http.StatusOK,
		ExpectedContent: []string{`{"status":"unlinked"}`},
		TestAppFactory: func(t testing.TB) *tests.TestApp {
			app := setupClaudeBillingApp(t)
			linkUserAOrganization(t, app, 0)
			org := userAOrganization(t, app)
			org.Set("claude_link_error", "access_denied")
			require.NoError(t, app.Save(org))
			return app
		},
		AfterTestFunc: func(t testing.TB, app *tests.TestApp, _ *http.Response) {
			org := userAOrganization(t, app)
			require.Equal(t, "unlinked", org.GetString("claude_link_status"))
			require.Empty(t, org.GetString("claude_connection_id"))
			require.Empty(t, org.GetString("claude_link_error"))
			require.Equal(t, claudeTestProfile, org.GetString("claude_user_profile_id"))
		},
	}).Test(t)
	require.True(t, fake.called("POST /v1/oauth/revoke"))

	(&tests.ApiScenario{
		Name:            "an organization without a user profile",
		Method:          http.MethodPost,
		URL:             "/api/claude-billing/unlink",
		Headers:         headers,
		ExpectedStatus:  http.StatusConflict,
		ExpectedContent: []string{`"not_linked"`},
		TestAppFactory:  setupClaudeBillingApp,
	}).Test(t)
}

func TestClaudeBillingBudget(t *testing.T) {
	useFakeAnthropic(t)
	headers := map[string]string{"Authorization": "Bearer " + authoringToken(t, "userA")}

	(&tests.ApiScenario{
		Name:            "owner sets the daily budget",
		Method:          http.MethodPut,
		URL:             "/api/claude-billing/budget",
		Body:            strings.NewReader(`{"daily_tokens":50000}`),
		Headers:         headers,
		ExpectedStatus:  http.StatusOK,
		ExpectedContent: []string{`"daily_tokens":50000`},
		TestAppFactory:  setupClaudeBillingApp,
		AfterTestFunc: func(t testing.TB, app *tests.TestApp, _ *http.Response) {
			require.Equal(t, 50000, userAOrganization(t, app).GetInt("claude_daily_tokens"))
		},
	}).Test(t)

	(&tests.ApiScenario{
		Name:            "a negative budget",
		Method:          http.MethodPut,
		URL:             "/api/claude-billing/budget",
		Body:            strings.NewReader(`{"daily_tokens":-1}`),
		Headers:         headers,
		ExpectedStatus:  http.StatusBadRequest,
		ExpectedContent: []string{`"Validation failed"`},
		TestAppFactory:  setupClaudeBillingApp,
	}).Test(t)
}

// addClaudeUsageRow adds a ledger row of userA's organization for sessionID,
// created at created.
func addClaudeUsageRow(
	t testing.TB,
	app core.App,
	sessionID string,
	tokens int,
	created time.Time,
) {
	t.Helper()
	collection, err := app.FindCollectionByNameOrId("claude_billing_usage")
	require.NoError(t, err)
	row := core.NewRecord(collection)
	row.Set("organization", userAOrganization(t, app).Id)
	row.Set("session_id", sessionID)
	row.Set("model", "claude-sonnet-4-6")
	row.Set("total_tokens", tokens)
	require.NoError(t, app.Save(row))
	_, err = app.DB().Update(
		"claude_billing_usage",
		dbx.Params{"created": claudebilling.StoredTime(created)},
		dbx.HashExp{"id": row.Id},
	).Execute()
	require.NoError(t, err)
}

func TestClaudeBillingUsage(t *testing.T) {
	useFakeAnthropic(t)
	headers := map[string]string{"Authorization": "Bearer " + authoringToken(t, "userA")}
	now := time.Now().UTC()
	today := claudebilling.DayStart(now)

	(&tests.ApiScenario{
		Name:            "usage of the last 7 days",
		Method:          http.MethodGet,
		URL:             "/api/claude-billing/usage?days=7",
		Headers:         headers,
		ExpectedStatus:  http.StatusOK,
		ExpectedContent: []string{`"days":[`},
		TestAppFactory: func(t testing.TB) *tests.TestApp {
			app := setupClaudeBillingApp(t)
			addClaudeUsageRow(t, app, "session-today", 100, today)
			addClaudeUsageRow(t, app, "session-today", 200, now)
			addClaudeUsageRow(t, app, "session-old", 50, today.AddDate(0, 0, -3))
			return app
		},
		AfterTestFunc: func(t testing.TB, _ *tests.TestApp, res *http.Response) {
			var usage ClaudeBillingUsageResponse
			require.NoError(t, json.NewDecoder(res.Body).Decode(&usage))
			require.Len(t, usage.Days, 7)
			require.Equal(t, ClaudeBillingUsageDay{
				Day:      today.Format(time.DateOnly),
				Tokens:   300,
				Requests: 2,
			}, usage.Days[0])
			require.Equal(t, ClaudeBillingUsageDay{
				Day:      today.AddDate(0, 0, -3).Format(time.DateOnly),
				Tokens:   50,
				Requests: 1,
			}, usage.Days[3])
			require.Equal(t, today.AddDate(0, 0, -6).Format(time.DateOnly), usage.Days[6].Day)
			require.Len(t, usage.Sessions, 2)
			require.Equal(t, "session-today", usage.Sessions[0].SessionID)
			require.Equal(t, int64(300), usage.Sessions[0].Tokens)
			require.Equal(t, int64(2), usage.Sessions[0].Requests)
		},
	}).Test(t)

	for _, days := range []string{"0", "91"} {
		(&tests.ApiScenario{
			Name:            "days=" + days,
			Method:          http.MethodGet,
			URL:             "/api/claude-billing/usage?days=" + days,
			Headers:         headers,
			ExpectedStatus:  http.StatusBadRequest,
			ExpectedContent: []string{"days must be between 1 and 90"},
			TestAppFactory:  setupClaudeBillingApp,
		}).Test(t)
	}
}

func TestClaudeBillingOwnersOnly(t *testing.T) {
	useFakeAnthropic(t)
	headers := map[string]string{"Authorization": "Bearer " + authoringToken(t, "userA")}
	memberApp := func(t testing.TB) *tests.TestApp {
		app := setupClaudeBillingApp(t)
		demoteToMember(t, app, "userA@example.org")
		return app
	}

	for _, route := range []struct{ method, url, body string }{
		{http.MethodPost, "/api/claude-billing/link", ""},
		{http.MethodPost, "/api/claude-billing/unlink", ""},
		{http.MethodPut, "/api/claude-billing/budget", `{"daily_tokens":1000}`},
		{http.MethodGet, "/api/claude-billing/usage", ""},
	} {
		(&tests.ApiScenario{
			Name:            "a member on " + route.method + " " + route.url,
			Method:          route.method,
			URL:             route.url,
			Body:            strings.NewReader(route.body),
			Headers:         headers,
			ExpectedStatus:  http.StatusForbidden,
			ExpectedContent: []string{"only owners of your organization can do this"},
			TestAppFactory:  memberApp,
		}).Test(t)
	}

	(&tests.ApiScenario{
		Name:            "a member reads the link",
		Method:          http.MethodGet,
		URL:             "/api/claude-billing",
		Headers:         headers,
		ExpectedStatus:  http.StatusOK,
		ExpectedContent: []string{`"status":"unlinked"`},
		TestAppFactory:  memberApp,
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
		name string
		// body is the start request; empty means linkedSessionBody().
		body    string
		setup   func(testing.TB, *tests.TestApp)
		status  int
		content []string
	}{
		{
			name: "budget without linked billing",
			body: `{"device_id":"` + authoringAdminRunner + `/android-emulator",` +
				`"wallet_version_identifier":"` + authoringAndroidVersion + `",` +
				`"billing":"runner","billing_token_budget":50000}`,
			setup:   func(t testing.TB, app *tests.TestApp) { acceptLinkedBilling(t, app) },
			status:  http.StatusBadRequest,
			content: []string{`"invalid_request"`, "billing_token_budget needs billing linked"},
		},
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
		body := tc.body
		if body == "" {
			body = linkedSessionBody()
		}
		enqueued := stubActionAuthorQueue(t, true)
		(&tests.ApiScenario{
			Name:            tc.name,
			Method:          http.MethodPost,
			URL:             "/api/action-author/sessions",
			Body:            strings.NewReader(body),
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

func TestClaudeBillingLinkRevokedInConsole(t *testing.T) {
	fake := useFakeAnthropic(t)
	fake.mu.Lock()
	fake.connectionStatus = "disconnected"
	fake.mu.Unlock()

	t.Run("a linked session start unlinks the organization", func(t *testing.T) {
		claudeLinkStatuses.Clear()
		enqueued := stubActionAuthorQueue(t, true)
		(&tests.ApiScenario{
			Name:   "link revoked in the Claude Console",
			Method: http.MethodPost,
			URL:    "/api/action-author/sessions",
			Body:   strings.NewReader(linkedSessionBody()),
			Headers: map[string]string{
				"Authorization": "Bearer " + authoringToken(t, "userA"),
			},
			ExpectedStatus:  http.StatusPaymentRequired,
			ExpectedContent: []string{`"link_required"`},
			TestAppFactory: func(t testing.TB) *tests.TestApp {
				app := setupClaudeBillingApp(t)
				acceptLinkedBilling(t, app)
				linkUserAOrganization(t, app, 0)
				return app
			},
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, _ *http.Response) {
				org := userAOrganization(t, app)
				require.Equal(t, "unlinked", org.GetString("claude_link_status"))
				require.Equal(t, "unlinked_in_claude_console", org.GetString("claude_link_error"))
			},
		}).Test(t)
		require.Empty(t, enqueued.TicketID)
	})

	t.Run("a stale snapshot leaves a newer link alone", func(t *testing.T) {
		claudeLinkStatuses.Clear()
		app := setupClaudeBillingApp(t)
		defer app.Cleanup()
		linkUserAOrganization(t, app, 0)
		snapshot := userAOrganization(t, app).Clone()
		snapshot.Set("claude_connection_id", "conn_old")

		linked, err := linkActive(context.Background(), app, snapshot)
		require.NoError(t, err)
		require.False(t, linked)

		org := userAOrganization(t, app)
		require.Equal(t, "linked", org.GetString("claude_link_status"))
		require.Equal(t, "conn_1", org.GetString("claude_connection_id"))
		require.Empty(t, org.GetString("claude_link_error"))
	})

	t.Run("an answer about an earlier connection is not reused", func(t *testing.T) {
		claudeLinkStatuses.Clear()
		fake.mu.Lock()
		fake.connectionStatus = "connected"
		fake.mu.Unlock()
		t.Cleanup(func() {
			fake.mu.Lock()
			fake.connectionStatus = "disconnected"
			fake.mu.Unlock()
		})
		app := setupClaudeBillingApp(t)
		defer app.Cleanup()
		linkUserAOrganization(t, app, 0)
		// Anthropic said the previous connection was revoked, just before the
		// owner linked again.
		claudeLinkStatuses.Store(claudeTestProfile, claudeLinkCheck{
			connectionID: "conn_old",
			state:        claudebilling.LinkDisconnected,
			checkedAt:    time.Now(),
		})

		linked, err := linkActive(context.Background(), app, userAOrganization(t, app))
		require.NoError(t, err)
		require.True(t, linked)
		require.Equal(t, "linked", userAOrganization(t, app).GetString("claude_link_status"))
	})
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

// offerForeignRunner publishes userB's runner to other organizations with an
// allowance and linked billing.
func offerForeignRunner(t testing.TB, app core.App) {
	t.Helper()
	runner, err := app.FindFirstRecordByData("mobile_runners", "name", "foreign-admin-runner")
	require.NoError(t, err)
	runner.Set("published", true)
	runner.Set("agent_others_daily_tokens", 100000)
	runner.Set("agent_linked_billing", true)
	runner.Set("agent_provider", "anthropic")
	runner.Set("agent_model", "claude-sonnet-4-6")
	require.NoError(t, app.Save(runner))
}

func TestClaudeBillingLinkedOrganizationPaysOnOtherRunners(t *testing.T) {
	useFakeAnthropic(t)
	token := authoringToken(t, "userA")
	device := `{"device_id":"` + authoringForeignRunner + `/android-emulator",` +
		`"wallet_version_identifier":"` + authoringAndroidVersion + `"`
	factory := func(t testing.TB) *tests.TestApp {
		app := setupClaudeBillingApp(t)
		offerForeignRunner(t, app)
		linkUserAOrganization(t, app, 0)
		return app
	}

	enqueued := stubActionAuthorQueue(t, true)
	(&tests.ApiScenario{
		Name:            "runner billing on another organization's runner",
		Method:          http.MethodPost,
		URL:             "/api/action-author/sessions",
		Body:            strings.NewReader(device + `,"billing":"runner"}`),
		Headers:         map[string]string{"Authorization": "Bearer " + token},
		ExpectedStatus:  http.StatusConflict,
		ExpectedContent: []string{`"billing_not_available"`, "your organization is linked to Claude"},
		TestAppFactory:  factory,
	}).Test(t)
	require.Empty(t, enqueued.TicketID)

	enqueued = stubActionAuthorQueue(t, true)
	(&tests.ApiScenario{
		Name:            "no billing named",
		Method:          http.MethodPost,
		URL:             "/api/action-author/sessions",
		Body:            strings.NewReader(device + `}`),
		Headers:         map[string]string{"Authorization": "Bearer " + token},
		ExpectedStatus:  http.StatusAccepted,
		ExpectedContent: []string{`"status":"queued"`},
		TestAppFactory:  factory,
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
