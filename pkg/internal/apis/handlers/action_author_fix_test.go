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

	"github.com/forkbombeu/credimi/pkg/internal/actionauthor"
	"github.com/forkbombeu/credimi/pkg/workflowengine/activities"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"
	"github.com/pocketbase/pocketbase/tools/filesystem"
	"github.com/stretchr/testify/require"
)

// authoringWalletPath is the path of the wallet of authoringAndroidVersion.
const authoringWalletPath = "usera-s-organization/authoring-handler-wallet"

// fixSessionBody starts an FCAF fix session of roles on the admin
// runner's emulator.
func fixSessionBody(mode string, roles ...string) string {
	encoded, _ := json.Marshal(roles)
	return `{"device_id":"` + authoringAdminRunner + `/android-emulator",` +
		`"wallet_version_identifier":"` + authoringAndroidVersion + `",` +
		`"mode":"` + mode + `","fcaf_fix_roles":` + string(encoded) + `}`
}

// setupFixSessionApp is setupActionAuthorApp with a current FCAF action of
// every role on the authoring wallet and, with failing, a finished run of
// the wallet's FCAF pipeline in which the action of the role failing failed.
func setupFixSessionApp(t testing.TB, failing string) *tests.TestApp {
	t.Helper()
	app := setupActionAuthorApp(t)
	wallet, err := app.FindFirstRecordByData("wallets", "name", "Authoring handler wallet")
	require.NoError(t, err)
	actions := saveFCAFActions(t, app, wallet.GetString("owner"), wallet.Id)
	pipelines, err := app.FindCollectionByNameOrId("pipelines")
	require.NoError(t, err)
	pipelineRecord := core.NewRecord(pipelines)
	pipelineRecord.Set("owner", wallet.GetString("owner"))
	pipelineRecord.Set("name", actionauthor.FCAFPipelineName(authoringWalletPath, nil))
	pipelineRecord.Set("description", "fcaf")
	pipelineRecord.Set("yaml", "name: x\n")
	require.NoError(t, app.Save(pipelineRecord))
	results, err := app.FindCollectionByNameOrId("pipeline_results")
	require.NoError(t, err)
	if results.Fields.GetByName("fcaf_report") == nil {
		results.Fields.Add(&core.FileField{Name: "fcaf_report", MaxSelect: 1, MaxSize: 1 << 20})
		require.NoError(t, app.Save(results))
	}
	outcomes := actionauthor.FCAFRoleOutcomes{WalletPrefix: authoringWalletPath + "/"}
	for role, action := range actions {
		step := actionauthor.FCAFStepOutcome{
			Action: authoringWalletPath + "/" + action.GetString("canonified_name"),
			Role:   role,
			Status: actionauthor.FCAFRunOK,
		}
		if role == failing {
			step.Status = actionauthor.FCAFRunFailing
			step.FailedCommand = `Assert that "Requested data" is visible`
			step.FixtureID = "fcaf-haip-vp.yaml#present"
		}
		outcomes.Steps = append(outcomes.Steps, step)
	}
	report, err := json.Marshal(map[string]any{"role_outcomes": outcomes})
	require.NoError(t, err)
	result := core.NewRecord(results)
	result.Set("owner", wallet.GetString("owner"))
	result.Set("pipeline", pipelineRecord.Id)
	result.Set("workflow_id", "Pipeline-fix")
	result.Set("run_id", "run-fix")
	file, err := filesystem.NewFileFromBytes(report, "fcaf-assessment.json")
	require.NoError(t, err)
	result.Set("fcaf_report", []*filesystem.File{file})
	require.NoError(t, app.Save(result))
	return app
}

// setupEditedFixSessionApp is setupFixSessionApp with the action of role edited by hand to code,
// as the wallet action hook records a person's edit.
func setupEditedFixSessionApp(t testing.TB, role, code string) *tests.TestApp {
	t.Helper()
	app := setupFixSessionApp(t, "fcaf-expect-request-rejected")
	scope, err := activities.LoadFCAFScope(actionauthor.FCAFRelyingPartySuite)
	require.NoError(t, err)
	contract, ok := scope.Contract.Role(role)
	require.True(t, ok)
	record, err := app.FindFirstRecordByData("wallet_actions", "name", role)
	require.NoError(t, err)
	record.Set("code", code)
	record.Set("authoring_provenance", actionauthor.Provenance{
		FCAFRole:       role,
		FCAFRoleSHA256: contract.SHA256(),
		PackageID:      "eu.europa.ec.euidi",
		YAMLSHA256:     actionauthor.CodeSHA256(code),
		HandEdited:     true,
	})
	require.NoError(t, app.Save(record))
	return app
}

func TestActionAuthorStartRefusesAFixWithNothingToFix(t *testing.T) {
	token := authoringToken(t, "userA")
	enqueued := stubActionAuthorQueue(t, true)
	const failing = "fcaf-expect-request-rejected"
	for _, scenario := range []struct {
		name   string
		body   string
		status int
		reason []string
	}{
		{
			name:   "fix roles without the fcaf mode",
			body:   fixSessionBody("", failing),
			status: http.StatusBadRequest,
			reason: []string{`"invalid_request"`, "fcaf_fix_roles needs mode fcaf"},
		},
		{
			name:   "unknown role",
			body:   fixSessionBody("fcaf", "fcaf-no-such-role"),
			status: http.StatusBadRequest,
			reason: []string{`"invalid_request"`, "unknown or repeated role fcaf-no-such-role"},
		},
		{
			name:   "repeated role",
			body:   fixSessionBody("fcaf", failing, failing),
			status: http.StatusBadRequest,
			reason: []string{`"invalid_request"`, "unknown or repeated role " + failing},
		},
		{
			name:   "a role that completed in the last run",
			body:   fixSessionBody("fcaf", failing, "fcaf-present-claims-union"),
			status: http.StatusUnprocessableEntity,
			reason: []string{
				`"fcaf_nothing_to_fix"`,
				"role fcaf-present-claims-union did not fail in the wallet's last FCAF pipeline run and has no code problems",
			},
		},
	} {
		(&tests.ApiScenario{
			Name:            scenario.name,
			Method:          http.MethodPost,
			URL:             "/api/action-author/sessions",
			Body:            strings.NewReader(scenario.body),
			Headers:         map[string]string{"Authorization": "Bearer " + token},
			ExpectedStatus:  scenario.status,
			ExpectedContent: scenario.reason,
			TestAppFactory: func(t testing.TB) *tests.TestApp {
				return setupFixSessionApp(t, failing)
			},
		}).Test(t)
	}
	require.Empty(t, enqueued.TicketID)
}

// TestActionAuthorStartFixesAnEditedActionOnlyWithCodeProblems pins that an action edited by hand
// is offered for a fix when its code has problems, and refused when it has none.
func TestActionAuthorStartFixesAnEditedActionOnlyWithCodeProblems(t *testing.T) {
	token := authoringToken(t, "userA")
	stubActionAuthorQueue(t, true)
	scope, err := activities.LoadFCAFScope(actionauthor.FCAFRelyingPartySuite)
	require.NoError(t, err)
	clean, ok := scope.Contract.Role("fcaf-present-claims-union")
	require.True(t, ok)
	for _, scenario := range []struct {
		name    string
		role    string
		code    string
		status  int
		content []string
	}{
		{
			name:    "code problems",
			role:    "fcaf-engagement-haip-vp",
			code:    "appId: eu.europa.ec.euidi\n---\n- launchApp\n",
			status:  http.StatusAccepted,
			content: []string{`"status":"queued"`},
		},
		{
			name:   "no code problems",
			role:   clean.Name,
			code:   clean.ReferenceCode,
			status: http.StatusUnprocessableEntity,
			content: []string{
				`"fcaf_nothing_to_fix"`,
				"role " + clean.Name + " did not fail in the wallet's last FCAF pipeline run and has no code problems",
			},
		},
	} {
		(&tests.ApiScenario{
			Name:            scenario.name,
			Method:          http.MethodPost,
			URL:             "/api/action-author/sessions",
			Body:            strings.NewReader(fixSessionBody("fcaf", scenario.role)),
			Headers:         map[string]string{"Authorization": "Bearer " + token},
			ExpectedStatus:  scenario.status,
			ExpectedContent: scenario.content,
			TestAppFactory: func(t testing.TB) *tests.TestApp {
				return setupEditedFixSessionApp(t, scenario.role, scenario.code)
			},
		}).Test(t)
	}
}

func TestActionAuthorStartQueuesAFixSession(t *testing.T) {
	token := authoringToken(t, "userA")
	enqueued := stubActionAuthorQueue(t, true)
	var response ActionAuthorStartResponse
	(&tests.ApiScenario{
		Name:            "fix session of a wallet with a failing role",
		Method:          http.MethodPost,
		URL:             "/api/action-author/sessions",
		Body:            strings.NewReader(fixSessionBody("fcaf", "fcaf-expect-request-rejected")),
		Headers:         map[string]string{"Authorization": "Bearer " + token},
		ExpectedStatus:  http.StatusAccepted,
		ExpectedContent: []string{`"status":"queued"`},
		TestAppFactory: func(t testing.TB) *tests.TestApp {
			return setupFixSessionApp(t, "fcaf-expect-request-rejected")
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
				Organization:            "usera-s-organization",
				DeviceID:                authoringAdminRunner + "/android-emulator",
				Platform:                "android",
				WalletVersionIdentifier: authoringAndroidVersion,
				ActorID:                 user.Id,
				Mode:                    actionauthor.SessionModeFCAF,
				FCAFSuite:               actionauthor.FCAFRelyingPartySuite,
				FCAFFixRoles:            []string{"fcaf-expect-request-rejected"},
			}
			ticketGrant, _ := enqueued.ActionAuthor["ticket_grant"].(string)
			require.NoError(t, actionauthor.VerifyTicket(app, ticketGrant, want))
			// The ticket of a fix session is not an authoring session's.
			authoring := want
			authoring.FCAFFixRoles = nil
			require.ErrorIs(
				t,
				actionauthor.VerifyTicket(app, ticketGrant, authoring),
				actionauthor.ErrForbidden,
			)
		},
	}).Test(t)
	require.Equal(
		t,
		[]any{"fcaf-expect-request-rejected"},
		enqueued.ActionAuthor["fcaf_fix_roles"],
	)
	require.Equal(t, actionauthor.SessionModeFCAF, enqueued.ActionAuthor["mode"])
}
