// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package handlers

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/forkbombeu/credimi/pkg/internal/actionauthor"
	"github.com/forkbombeu/credimi/pkg/internal/claudebilling"
	"github.com/forkbombeu/credimi/pkg/internal/signedtoken"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"
	"github.com/pocketbase/pocketbase/tools/router"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	enumspb "go.temporal.io/api/enums/v1"
)

// stubClaudeBilling makes claudeBilling a service that calls a fake of
// Anthropic, which issues the access token "cust-token".
func stubClaudeBilling(t *testing.T) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/user_profiles":
			_, _ = w.Write([]byte(`{"id":"uprof_1"}`))
		case "/v1/oauth/par":
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"request_uri":"urn:req:1"}`))
		case "/v1/oauth/token":
			_, _ = w.Write([]byte(`{"connection_id":"conn_1","access_token":"cust-token",` +
				`"refresh_token":"refresh-new","expires_in":3600}`))
		case "/v1/oauth/revoke":
			_, _ = w.Write([]byte(`{}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	der, err := x509.MarshalPKCS8PrivateKey(priv)
	require.NoError(t, err)
	key := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
	t.Setenv("CREDIMI_CLAUDE_CLIENT_ID", "client-1")
	t.Setenv("CREDIMI_CLAUDE_ASSERTION_AUDIENCE", "aud")
	t.Setenv("CREDIMI_CLAUDE_API_KEY", "sk-dev")
	t.Setenv("CREDIMI_CLAUDE_JWT_KEY", base64.StdEncoding.EncodeToString(key))
	t.Setenv("CREDIMI_CLAUDE_API_URL", srv.URL)
	t.Setenv("CREDIMI_CLAUDE_AUTH_URL", srv.URL)
	cfg, on, err := claudebilling.LoadConfig()
	require.NoError(t, err)
	require.True(t, on)
	b := claudebilling.New(cfg)
	old := claudeBilling
	claudeBilling = func() *claudebilling.Billing { return b }
	t.Cleanup(func() { claudeBilling = old })
}

// linkClaudeOrg stores a Claude link of orgID.
func linkClaudeOrg(t testing.TB, app core.App, orgID string) {
	t.Helper()
	collection, err := app.FindCollectionByNameOrId(claudebilling.Collection)
	require.NoError(t, err)
	row := core.NewRecord(collection)
	row.Set("organization", orgID)
	row.Set("profile_id", "uprof_1")
	row.Set("connection_id", "conn_1")
	row.Set("refresh_token", "refresh-old")
	require.NoError(t, app.Save(row))
}

func claudeBillingEvent(
	app core.App,
	auth *core.Record,
	method, target string,
	cookie *http.Cookie,
) *core.RequestEvent {
	req := httptest.NewRequest(method, target, nil)
	if cookie != nil {
		req.AddCookie(cookie)
	}
	return &core.RequestEvent{
		App:   app,
		Auth:  auth,
		Event: router.Event{Request: req, Response: httptest.NewRecorder()},
	}
}

func TestClaudeBillingLinkIsForOwners(t *testing.T) {
	stubClaudeBilling(t)
	app := setupActionAuthorApp(t)
	defer app.Cleanup()
	app.Settings().Meta.AppURL = "https://credimi.test/"
	user, err := app.FindAuthRecordByEmail("users", "userA@example.org")
	require.NoError(t, err)

	event := claudeBillingEvent(app, user, http.MethodPost, "/api/claude-billing/link", nil)
	require.NoError(t, HandleClaudeBillingLink()(event))
	recorder := responseRecorder(t, event)
	require.Equal(t, http.StatusOK, recorder.Code)
	redirect := decodeJSONBody(t, recorder)["redirect"].(string)
	assert.Contains(t, redirect, "request_uri="+url.QueryEscape("urn:req:1"))
	cookies := recorder.Result().Cookies()
	require.Len(t, cookies, 1)
	assert.Equal(t, claudeLinkCookie, cookies[0].Name)
	assert.Equal(t, "/api/claude-billing/callback", cookies[0].Path)
	assert.True(t, cookies[0].HttpOnly)
	assert.True(t, cookies[0].Secure)
	var link linkCookie
	require.NoError(t, signedtoken.Verify(app, claudeLinkCookieLabel, cookies[0].Value, &link))
	assert.Equal(t, "https://credimi.test/api/claude-billing/callback", link.RedirectURI)
	assert.Equal(t, user.Id, link.UserID)

	demoteToMember(t, app, "userA@example.org")
	event = claudeBillingEvent(app, user, http.MethodPost, "/api/claude-billing/link", nil)
	requireRegistrationAPIError(
		t,
		HandleClaudeBillingLink()(event),
		http.StatusForbidden,
		"claude_billing",
		"forbidden",
	)
}

func TestClaudeBillingCallback(t *testing.T) {
	stubClaudeBilling(t)
	app := setupActionAuthorApp(t)
	defer app.Cleanup()
	user, err := app.FindAuthRecordByEmail("users", "userA@example.org")
	require.NoError(t, err)
	org, err := app.FindFirstRecordByData("organizations", "name", "userA's organization")
	require.NoError(t, err)
	_, err = claudeBilling().ProfileID(t.Context(), app, org)
	require.NoError(t, err)
	value, err := signedtoken.Sign(app, claudeLinkCookieLabel, linkCookie{
		OrganizationID: org.Id,
		UserID:         user.Id,
		State:          "state-1",
		Verifier:       "verifier-1",
		RedirectURI:    "https://credimi.test/api/claude-billing/callback",
		Expires:        time.Now().Add(time.Minute).Unix(),
	})
	require.NoError(t, err)
	cookie := &http.Cookie{Name: claudeLinkCookie, Value: value}
	callback := func(query string, cookie *http.Cookie) string {
		event := claudeBillingEvent(app, nil, http.MethodGet,
			"/api/claude-billing/callback?"+query, cookie)
		require.NoError(t, HandleClaudeBillingCallback()(event))
		recorder := responseRecorder(t, event)
		require.Equal(t, http.StatusSeeOther, recorder.Code)
		return recorder.Header().Get("Location")
	}
	iss := "&iss=" + url.QueryEscape(claudeCallbackIssuer)

	assert.Equal(t, "/my/organization?claude_link=error&reason=expired",
		callback("state=state-1&code=c"+iss, nil))
	assert.Equal(t, "/my/organization?claude_link=error&reason=invalid_callback",
		callback("state=other&code=c"+iss, cookie))
	assert.Equal(t, "/my/organization?claude_link=error&reason=invalid_callback",
		callback("state=state-1&code=c&iss=https://evil.example", cookie))
	assert.Equal(t, "/my/organization?claude_link=error&reason=denied",
		callback("state=state-1&error=access_denied"+iss, cookie))
	linked, err := claudeBilling().Linked(app, org.Id)
	require.NoError(t, err)
	require.False(t, linked)

	assert.Equal(t, "/my/organization?claude_link=linked",
		callback("state=state-1&code=c"+iss, cookie))
	row, err := app.FindFirstRecordByData(claudebilling.Collection, "organization", org.Id)
	require.NoError(t, err)
	assert.Equal(t, "conn_1", row.GetString("connection_id"))
	assert.Equal(t, "refresh-new", row.GetString("refresh_token"))
	assert.Equal(t, user.Id, row.GetString("linked_by"))

	event := claudeBillingEvent(app, user, http.MethodGet, "/api/claude-billing", nil)
	require.NoError(t, HandleClaudeBillingStatus()(event))
	status := decodeJSONBody(t, responseRecorder(t, event))
	assert.Equal(t, true, status["linked"])
	assert.NotEmpty(t, status["linked_by_name"])
	assert.NotEmpty(t, status["linked_at"])
}

func TestClaudeBillingNotEnabled(t *testing.T) {
	old := claudeBilling
	claudeBilling = func() *claudebilling.Billing { return nil }
	t.Cleanup(func() { claudeBilling = old })
	app := setupActionAuthorApp(t)
	defer app.Cleanup()
	user, err := app.FindAuthRecordByEmail("users", "userA@example.org")
	require.NoError(t, err)

	event := claudeBillingEvent(app, user, http.MethodGet, "/api/claude-billing", nil)
	requireRegistrationAPIError(
		t,
		HandleClaudeBillingStatus()(event),
		http.StatusNotFound,
		"claude_billing",
		"not_enabled",
	)
}

func (f registrationFixture) requestClaudeToken(
	t *testing.T,
	sessionID string,
) (*core.RequestEvent, error) {
	t.Helper()
	event := performMobileRunnerRequest(
		t,
		f.app,
		f.user,
		"/api/mobile-runner/claude-token",
		MobileRunnerClaudeTokenRequest{RunnerID: tokenTestRunnerID, SessionID: sessionID},
	)
	return event, HandleMobileRunnerClaudeToken()(event)
}

func TestHandleMobileRunnerClaudeToken(t *testing.T) {
	t.Run("a session paid by the runner's key has no token", func(t *testing.T) {
		stubClaudeBilling(t)
		f := setupRegistrationFixture(t)
		runner := f.poolTestRunner(t)
		linkClaudeOrg(t, f.app, f.orgID)
		sessionID := f.startPoolSession(t, runner.Id, f.orgID,
			enumspb.WORKFLOW_EXECUTION_STATUS_RUNNING)

		_, err := f.requestClaudeToken(t, sessionID)
		requireRegistrationAPIError(t, err, http.StatusForbidden, "action_author",
			"session_not_linked")
	})

	t.Run("a runner that no longer calls Anthropic gets no token", func(t *testing.T) {
		stubClaudeBilling(t)
		f := setupRegistrationFixture(t)
		runner := f.poolTestRunner(t)
		linkClaudeOrg(t, f.app, f.orgID)
		sessionID := f.startBilledPoolSession(t, runner.Id, f.orgID,
			enumspb.WORKFLOW_EXECUTION_STATUS_RUNNING, actionauthor.BillingLinked)

		_, err := f.requestClaudeToken(t, sessionID)
		requireRegistrationAPIError(t, err, http.StatusForbidden, "action_author",
			"session_not_linked")
	})

	t.Run("a linked session gets its organization's token", func(t *testing.T) {
		stubClaudeBilling(t)
		f := setupRegistrationFixture(t)
		f.setRunnerField(t, "agent_linked_billing", true)
		runner := f.poolTestRunner(t)
		linkClaudeOrg(t, f.app, f.orgID)
		sessionID := f.startBilledPoolSession(t, runner.Id, f.orgID,
			enumspb.WORKFLOW_EXECUTION_STATUS_RUNNING, actionauthor.BillingLinked)

		event, err := f.requestClaudeToken(t, sessionID)
		require.NoError(t, err)
		recorder := responseRecorder(t, event)
		require.Equal(t, http.StatusOK, recorder.Code)
		body := decodeJSONBody(t, recorder)
		assert.Equal(t, "cust-token", body["access_token"])
		expires, err := time.Parse(time.RFC3339, body["expires_at"].(string))
		require.NoError(t, err)
		assert.WithinDuration(t, time.Now().Add(time.Hour), expires, time.Minute)
	})

	t.Run("a session whose organization unlinked must link again", func(t *testing.T) {
		stubClaudeBilling(t)
		f := setupRegistrationFixture(t)
		f.setRunnerField(t, "agent_linked_billing", true)
		runner := f.poolTestRunner(t)
		sessionID := f.startBilledPoolSession(t, runner.Id, f.orgID,
			enumspb.WORKFLOW_EXECUTION_STATUS_RUNNING, actionauthor.BillingLinked)

		_, err := f.requestClaudeToken(t, sessionID)
		requireRegistrationAPIError(t, err, http.StatusConflict, "claude_billing", "not_linked")
	})
}

func TestHandleMobileRunnerSessionPoolLinked(t *testing.T) {
	f := setupRegistrationFixture(t)
	runner := f.poolTestRunner(t)
	sessionID := f.startBilledPoolSession(t, runner.Id, f.otherOrg,
		enumspb.WORKFLOW_EXECUTION_STATUS_RUNNING, actionauthor.BillingLinked)

	event, err := f.requestSessionPool(t, f.user, sessionID)
	require.NoError(t, err)
	requireSessionPool(t, event, "linked")
}

func TestActionAuthorStartLinkedBilling(t *testing.T) {
	stubClaudeBilling(t)
	token := authoringToken(t, "userB")
	device := authoringAdminRunner + "/android-emulator"
	// userB's organization is linked; userA's admin-managed runner accepts
	// linked billing and its others pool is used up.
	factory := func(t testing.TB) *tests.TestApp {
		app := setupActionAuthorApp(t)
		shareAdminRunner(t, app)
		runner := authoringAdminRunnerRecord(t, app)
		runner.Set("admin_managed", true)
		runner.Set("agent_linked_billing", true)
		require.NoError(t, app.Save(runner))
		setAuthoringLimits(t, app, 0, 500)
		reportAuthoringUsage(t, app, authoringToday(), 0, 500)
		org, err := app.FindFirstRecordByData("organizations", "name", "userB's organization")
		require.NoError(t, err)
		linkClaudeOrg(t, app, org.Id)
		return app
	}
	body := func(billing string) string {
		payload := map[string]string{
			"device_id":                 device,
			"wallet_version_identifier": authoringForeignVersion,
		}
		if billing != "" {
			payload["billing"] = billing
		}
		encoded, err := json.Marshal(payload)
		require.NoError(t, err)
		return string(encoded)
	}

	enqueued := stubActionAuthorQueue(t, true)
	(&tests.ApiScenario{
		Name:            "a linked organization cannot pick the runner's key on a foreign runner",
		Method:          http.MethodPost,
		URL:             "/api/action-author/sessions",
		Body:            strings.NewReader(body(actionauthor.BillingRunner)),
		Headers:         map[string]string{"Authorization": "Bearer " + token},
		ExpectedStatus:  http.StatusConflict,
		ExpectedContent: []string{`"billing_not_available"`},
		TestAppFactory:  factory,
	}).Test(t)
	require.Empty(t, enqueued.TicketID)

	enqueued = stubActionAuthorQueue(t, true)
	(&tests.ApiScenario{
		Name:            "a linked session ignores the runner's used-up pool",
		Method:          http.MethodPost,
		URL:             "/api/action-author/sessions",
		Body:            strings.NewReader(body("")),
		Headers:         map[string]string{"Authorization": "Bearer " + token},
		ExpectedStatus:  http.StatusAccepted,
		ExpectedContent: []string{`"status":"queued"`},
		TestAppFactory:  factory,
	}).Test(t)
	require.Equal(t, actionauthor.BillingLinked, enqueued.ActionAuthor["billing"])
	ticketGrant, _ := enqueued.ActionAuthor["ticket_grant"].(string)
	require.NotEmpty(t, ticketGrant)
}
