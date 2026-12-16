// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package handlers

import (
	"encoding/json"
	"io"
	"net/http"
	"path"
	"strings"
	"testing"
	"time"

	"github.com/forkbombeu/credimi/pkg/internal/actionauthor"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"
	"github.com/stretchr/testify/require"
)

// autoSavedRole is the role whose action the review tests mark as saved
// automatically; autoSavedOldCode the code of the version it replaced.
const (
	autoSavedRole    = "fcaf-reset-and-onboard"
	autoSavedOldCode = "appId: eu.wallet\n---\n- launchApp\n- tapOn: Reset\n"
)

// autoSavedAt is the saved_at of the action saved automatically.
const autoSavedAt = "2026-12-01T10:00:00Z"

// autoSaveSessionBody starts an FCAF session with auto-save on the admin
// runner's emulator.
func autoSaveSessionBody(mode string) string {
	return `{"device_id":"` + authoringAdminRunner + `/android-emulator",` +
		`"wallet_version_identifier":"` + authoringAndroidVersion + `",` +
		`"mode":"` + mode + `","fcaf_auto_save":true}`
}

// setupAutoSavedApp is setupActionAuthorApp with a current FCAF action of
// every role on the authoring wallet, the one of autoSavedRole saved
// automatically and not reviewed: created by the save, or, with replaced,
// replacing a version named "Old reset" with autoSavedOldCode.
func setupAutoSavedApp(t testing.TB, replaced bool) *tests.TestApp {
	t.Helper()
	app := setupActionAuthorApp(t)
	wallet, err := app.FindFirstRecordByData("wallets", "name", "Authoring handler wallet")
	require.NoError(t, err)
	action := saveFCAFActions(t, app, wallet.GetString("owner"), wallet.Id)[autoSavedRole]
	var provenance actionauthor.Provenance
	require.NoError(
		t,
		json.Unmarshal([]byte(action.GetString("authoring_provenance")), &provenance),
	)
	provenance.YAMLSHA256 = actionauthor.CodeSHA256(action.GetString("code"))
	provenance.Unreviewed = true
	provenance.ApproverID = "session-actor"
	provenance.SavedAt = autoSavedAt
	if replaced {
		old, err := json.Marshal(actionauthor.Provenance{
			FCAFRole:   autoSavedRole,
			YAMLSHA256: actionauthor.CodeSHA256(autoSavedOldCode),
		})
		require.NoError(t, err)
		provenance.ReplacedCodeSHA256 = actionauthor.CodeSHA256(autoSavedOldCode)
		provenance.Previous = &actionauthor.PreviousVersion{
			Name:       "Old reset",
			Code:       autoSavedOldCode,
			Category:   "onboarding",
			Tags:       []string{"mine", "fcaf"},
			Provenance: old,
		}
	}
	action.Set("authoring_provenance", provenance)
	require.NoError(t, app.Save(action))
	return app
}

// autoSavedAction returns the action of autoSavedRole on the authoring wallet.
func autoSavedAction(t testing.TB, app core.App) *core.Record {
	t.Helper()
	wallet, err := app.FindFirstRecordByData("wallets", "name", "Authoring handler wallet")
	require.NoError(t, err)
	record, err := app.FindFirstRecordByFilter(
		"wallet_actions",
		"wallet = {:wallet} && name = {:name}",
		map[string]any{"wallet": wallet.Id, "name": autoSavedRole},
	)
	require.NoError(t, err)
	return record
}

// autoSavedActionBody is the keep or discard request of the action of
// autoSavedRole, whose canonified name is the role's.
const autoSavedActionBody = `{"action":"` + authoringWalletPath + "/" + autoSavedRole + `"}`

// fcafReviewScenario posts body to the keep or discard endpoint as user.
func fcafReviewScenario(
	t *testing.T,
	name, endpoint, user, body string,
	factory func(testing.TB) *tests.TestApp,
	status int,
	content []string,
	after func(testing.TB, *tests.TestApp, *http.Response),
) {
	t.Helper()
	(&tests.ApiScenario{
		Name:   name,
		Method: http.MethodPost,
		URL:    "/api/action-author/fcaf-actions/" + endpoint,
		Body:   strings.NewReader(body),
		Headers: map[string]string{
			"Authorization": "Bearer " + authoringToken(t, user),
			"Content-Type":  "application/json",
		},
		ExpectedStatus:  status,
		ExpectedContent: content,
		TestAppFactory:  factory,
		AfterTestFunc:   after,
	}).Test(t)
}

func TestActionAuthorStartQueuesAnAutoSaveSession(t *testing.T) {
	token := authoringToken(t, "userA")
	enqueued := stubActionAuthorQueue(t, true)
	(&tests.ApiScenario{
		Name:            "auto-save without the fcaf mode",
		Method:          http.MethodPost,
		URL:             "/api/action-author/sessions",
		Body:            strings.NewReader(autoSaveSessionBody("chat")),
		Headers:         map[string]string{"Authorization": "Bearer " + token},
		ExpectedStatus:  http.StatusBadRequest,
		ExpectedContent: []string{`"invalid_request"`, "fcaf_auto_save needs mode fcaf"},
		TestAppFactory:  setupActionAuthorApp,
	}).Test(t)
	require.Empty(t, enqueued.TicketID)

	var response ActionAuthorStartResponse
	(&tests.ApiScenario{
		Name:            "auto-save session",
		Method:          http.MethodPost,
		URL:             "/api/action-author/sessions",
		Body:            strings.NewReader(autoSaveSessionBody("fcaf")),
		Headers:         map[string]string{"Authorization": "Bearer " + token},
		ExpectedStatus:  http.StatusAccepted,
		ExpectedContent: []string{`"status":"queued"`},
		TestAppFactory:  setupActionAuthorApp,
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
				Organization:            "usera-s-organization",
				DeviceID:                authoringAdminRunner + "/android-emulator",
				Platform:                "android",
				WalletVersionIdentifier: authoringAndroidVersion,
				ActorID:                 user.Id,
				Mode:                    actionauthor.SessionModeFCAF,
				FCAFSuite:               actionauthor.FCAFRelyingPartySuite,
				FCAFAutoSave:            true,
			}
			ticketGrant, _ := enqueued.ActionAuthor["ticket_grant"].(string)
			require.NoError(t, actionauthor.VerifyTicket(app, ticketGrant, want))
			// The ticket of an auto-save session is not a reviewed session's.
			reviewed := want
			reviewed.FCAFAutoSave = false
			require.ErrorIs(
				t,
				actionauthor.VerifyTicket(app, ticketGrant, reviewed),
				actionauthor.ErrForbidden,
			)
		},
	}).Test(t)
	require.Equal(t, true, enqueued.ActionAuthor["fcaf_auto_save"])
}

func TestActionAuthorFCAFCoverageMarksUnreviewedActions(t *testing.T) {
	var response ActionAuthorFCAFCoverageResponse
	(&tests.ApiScenario{
		Name:            "an action saved automatically",
		Method:          http.MethodGet,
		URL:             "/api/action-author/fcaf-coverage?wallet=" + authoringWalletPath,
		Headers:         map[string]string{"Authorization": "Bearer " + authoringToken(t, "userA")},
		ExpectedStatus:  http.StatusOK,
		ExpectedContent: []string{`"unreviewed":true`, `"discard_restores":true`},
		TestAppFactory:  func(t testing.TB) *tests.TestApp { return setupAutoSavedApp(t, true) },
		AfterTestFunc: func(t testing.TB, _ *tests.TestApp, res *http.Response) {
			decodeBody(t, res, &response)
		},
	}).Test(t)
	require.NotEmpty(t, response.Roles)
	for _, role := range response.Roles {
		marked := role.Role == autoSavedRole
		require.Equal(t, marked, role.Unreviewed, role.Role)
		require.Equal(t, marked, role.DiscardRestores, role.Role)
	}
}

func TestActionAuthorKeepFCAFAction(t *testing.T) {
	created := func(t testing.TB) *tests.TestApp { return setupAutoSavedApp(t, false) }
	fcafReviewScenario(t, "member who is not an owner", "keep", "userA", autoSavedActionBody,
		func(t testing.TB) *tests.TestApp {
			app := created(t)
			demoteToMember(t, app, "userA@example.org")
			return app
		},
		http.StatusForbidden,
		[]string{`"reason":"forbidden"`},
		func(t testing.TB, app *tests.TestApp, _ *http.Response) {
			require.Contains(
				t,
				autoSavedAction(t, app).GetString("authoring_provenance"),
				"unreviewed",
			)
		},
	)
	fcafReviewScenario(t, "another organization's action", "keep", "userB", autoSavedActionBody,
		created,
		http.StatusNotFound,
		[]string{`"reason":"action_not_found"`, "no such action of your organization"},
		nil,
	)
	fcafReviewScenario(t, "no such action", "keep", "userA",
		`{"action":"`+authoringWalletPath+`/none"}`,
		created,
		http.StatusNotFound,
		[]string{`"reason":"action_not_found"`},
		nil,
	)
	fcafReviewScenario(t, "owner keeps the action", "keep", "userA", autoSavedActionBody,
		func(t testing.TB) *tests.TestApp { return setupAutoSavedApp(t, true) },
		http.StatusOK,
		[]string{`"result":"kept"`},
		func(t testing.TB, app *tests.TestApp, _ *http.Response) {
			record := autoSavedAction(t, app)
			var provenance actionauthor.Provenance
			require.NoError(t, json.Unmarshal(
				[]byte(record.GetString("authoring_provenance")),
				&provenance,
			))
			require.False(t, provenance.Unreviewed)
			require.Nil(t, provenance.Previous)
			keeper, err := app.FindAuthRecordByEmail("users", "userA@example.org")
			require.NoError(t, err)
			require.Equal(t, keeper.Id, provenance.ApproverID)
			require.NotEmpty(t, provenance.ApprovedAt)
			require.Equal(t, autoSavedRole, provenance.FCAFRole)
			require.Equal(t, autoSavedAt, provenance.SavedAt, "keeping is no save")
			require.Equal(t, "appId: eu.wallet\n---\n- launchApp\n", record.GetString("code"))
		},
	)
	// A kept action (or any action not saved automatically) waits for no review.
	fcafReviewScenario(t, "second keep", "keep", "userA", autoSavedActionBody,
		func(t testing.TB) *tests.TestApp {
			app := created(t)
			org, err := app.FindFirstRecordByData("organizations", "name", "userA's organization")
			require.NoError(t, err)
			require.NoError(t, actionauthor.KeepFCAFAction(
				app, org.Id, authoringWalletPath+"/"+autoSavedRole, "keeper",
			))
			return app
		},
		http.StatusConflict,
		[]string{`"reason":"action_reviewed"`, "this action is not waiting for review"},
		nil,
	)
}

func TestActionAuthorDiscardFCAFAction(t *testing.T) {
	fcafReviewScenario(t, "member who is not an owner", "discard", "userA", autoSavedActionBody,
		func(t testing.TB) *tests.TestApp {
			app := setupAutoSavedApp(t, false)
			demoteToMember(t, app, "userA@example.org")
			return app
		},
		http.StatusForbidden,
		[]string{`"reason":"forbidden"`},
		nil,
	)
	fcafReviewScenario(t, "an action the save created", "discard", "userA", autoSavedActionBody,
		func(t testing.TB) *tests.TestApp { return setupAutoSavedApp(t, false) },
		http.StatusOK,
		[]string{`"result":"deleted"`},
		func(t testing.TB, app *tests.TestApp, _ *http.Response) {
			wallet, err := app.FindFirstRecordByData("wallets", "name", "Authoring handler wallet")
			require.NoError(t, err)
			_, err = app.FindFirstRecordByFilter(
				"wallet_actions",
				"wallet = {:wallet} && name = {:name}",
				map[string]any{"wallet": wallet.Id, "name": autoSavedRole},
			)
			require.Error(t, err)
		},
	)
	var id string
	fcafReviewScenario(t, "an action that replaced a version", "discard", "userA",
		autoSavedActionBody,
		func(t testing.TB) *tests.TestApp {
			app := setupAutoSavedApp(t, true)
			id = autoSavedAction(t, app).Id
			return app
		},
		http.StatusOK,
		[]string{`"result":"restored"`},
		func(t testing.TB, app *tests.TestApp, _ *http.Response) {
			record, err := app.FindRecordById("wallet_actions", id)
			require.NoError(t, err)
			require.Equal(t, "Old reset", record.GetString("name"))
			require.Equal(t, autoSavedOldCode, record.GetString("code"))
			require.Equal(t, "onboarding", record.GetString("category"))
			require.Equal(t, "mine, fcaf", record.GetString("tags"))
			var provenance actionauthor.Provenance
			require.NoError(t, json.Unmarshal(
				[]byte(record.GetString("authoring_provenance")),
				&provenance,
			))
			require.Equal(t, actionauthor.CodeSHA256(autoSavedOldCode), provenance.YAMLSHA256)
			require.False(t, provenance.Unreviewed)
			savedAt, err := time.Parse(time.RFC3339Nano, provenance.SavedAt)
			require.NoError(t, err)
			require.WithinDuration(t, time.Now(), savedAt, time.Minute)
		},
	)
	fcafReviewScenario(t, "the previous name is taken", "discard", "userA", autoSavedActionBody,
		func(t testing.TB) *tests.TestApp {
			app := setupAutoSavedApp(t, true)
			taken := autoSavedAction(t, app)
			other := core.NewRecord(taken.Collection())
			other.Set("owner", taken.GetString("owner"))
			other.Set("wallet", taken.GetString("wallet"))
			other.Set("name", "Old reset")
			other.Set("code", autoSavedOldCode)
			other.Set("category", "onboarding")
			require.NoError(t, app.Save(other))
			return app
		},
		http.StatusConflict,
		[]string{`"reason":"conflict"`, "an action with this name already exists"},
		nil,
	)
	fcafReviewScenario(t, "the previous version was dropped", "discard", "userA",
		autoSavedActionBody,
		func(t testing.TB) *tests.TestApp {
			app := setupAutoSavedApp(t, false)
			record := autoSavedAction(t, app)
			var provenance actionauthor.Provenance
			require.NoError(t, json.Unmarshal(
				[]byte(record.GetString("authoring_provenance")),
				&provenance,
			))
			provenance.ReplacedCodeSHA256 = actionauthor.CodeSHA256(autoSavedOldCode)
			record.Set("authoring_provenance", provenance)
			require.NoError(t, app.Save(record))
			return app
		},
		http.StatusConflict,
		[]string{`"reason":"conflict"`, "the previous version was not kept"},
		nil,
	)
}
