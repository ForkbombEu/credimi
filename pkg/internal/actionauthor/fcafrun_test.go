// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package actionauthor

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/forkbombeu/credimi/pkg/fcaf/walletroles"
	"github.com/forkbombeu/credimi/pkg/internal/errorcodes"
	"github.com/forkbombeu/credimi/pkg/internal/pipeline"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"
	"github.com/pocketbase/pocketbase/tools/filesystem"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const fcafRunPrefix = "acme/wallet/"

func fcafRunStep(id string, linkedTo string, with map[string]any) pipeline.StepDefinition {
	return pipeline.StepDefinition{
		StepSpec: pipeline.StepSpec{
			ID:   id,
			Use:  StepUseMobileAutomation,
			With: pipeline.StepInputs{Payload: with},
		},
		LinkedTo: linkedTo,
	}
}

func composed(ids ...string) map[string]any {
	actions := make([]any, len(ids))
	for i, id := range ids {
		actions[i] = map[string]any{"id": fcafRunPrefix + id}
	}
	return map[string]any{"actions": actions}
}

// TestFCAFRoleOutcomesOf reads a run where the prelude completed, a composed
// flow failed (CRE315) in its second action, a step linked after a failed
// producer never ran and a step failed for another reason than its flow.
func TestFCAFRoleOutcomesOf(t *testing.T) {
	definition := &pipeline.WorkflowDefinition{Steps: []pipeline.StepDefinition{
		fcafRunStep("onboard-reference-wallet", "", map[string]any{
			"action_id":  fcafRunPrefix + "fcaf-reset-and-onboard",
			"version_id": fcafRunPrefix + "1-0",
		}),
		{StepSpec: pipeline.StepSpec{ID: "haip-vp-12345678-create", Use: "http-request"}},
		fcafRunStep("haip-vp-12345678-present", "", composed(
			"fcaf-reset-and-onboard", "fcaf-issue-pid", "fcaf-engagement-haip-vp", "fcaf-share",
		)),
		{StepSpec: pipeline.StepSpec{ID: "dc-api-abcdef01-create", Use: "http-request"}},
		fcafRunStep("dc-api-abcdef01-present", "dc-api-abcdef01-create", map[string]any{
			"action_id": fcafRunPrefix + "fcaf-share",
		}),
		fcafRunStep("dc-api-abcdef01-again", "", map[string]any{
			"action_id": fcafRunPrefix + "fcaf-engagement-haip-vp",
		}),
		// Another wallet's action is not this wallet's.
		fcafRunStep("other-step", "", map[string]any{"action_id": "other/wallet/fcaf-share"}),
	}}
	stdout := "Running on emulator-5554\n" +
		" > Flow composed\n" +
		"action " + fcafRunPrefix + "fcaf-reset-and-onboard...\n" +
		"  Launch app \"eu.wallet\"... COMPLETED\n" +
		"action " + fcafRunPrefix + "fcaf-reset-and-onboard... COMPLETED\n" +
		"action " + fcafRunPrefix + "fcaf-issue-pid...\n" +
		"  Tap on \"Accept\"... FAILED\n" +
		"action " + fcafRunPrefix + "fcaf-issue-pid... FAILED\n"
	results := map[string]FCAFStepResult{
		"onboard-reference-wallet": {Completed: true},
		"haip-vp-12345678-create":  {Completed: true},
		"haip-vp-12345678-present": {
			Failed: true,
			Code:   errorcodes.MobileAutomationStepError,
			Stdout: stdout,
		},
		"dc-api-abcdef01-create": {Failed: true, Code: "CRE101"},
		"dc-api-abcdef01-again":  {Failed: true, Code: "CRE228"},
		"other-step":             {Completed: true},
	}
	scenarios := map[string]string{
		"haip-vp-12345678": "fcaf-haip-vp.yaml",
		"dc-api-abcdef01":  "fcaf-dc-api.yaml",
	}

	// The share action's saved role differs from its path's base name.
	roleOf := func(action string) string {
		if action == fcafRunPrefix+"fcaf-share" {
			return "fcaf-z-share"
		}
		return ""
	}
	outcomes := FCAFRoleOutcomesOf(definition, results, scenarios, roleOf, nil, nil, nil)
	require.NotNil(t, outcomes)
	assert.Equal(t, fcafRunPrefix, outcomes.WalletPrefix)
	assert.Equal(t, []FCAFStepOutcome{
		{
			StepID: "onboard-reference-wallet", Action: fcafRunPrefix + "fcaf-reset-and-onboard",
			Role: "fcaf-reset-and-onboard", Status: FCAFRunOK,
		},
		{
			StepID:    "haip-vp-12345678-present",
			Action:    fcafRunPrefix + "fcaf-reset-and-onboard",
			Role:      "fcaf-reset-and-onboard",
			FixtureID: "fcaf-haip-vp.yaml#present",
			Status:    FCAFRunOK,
		},
		{
			StepID: "haip-vp-12345678-present", Action: fcafRunPrefix + "fcaf-issue-pid",
			Role: "fcaf-issue-pid", FixtureID: "fcaf-haip-vp.yaml#present",
			Status: FCAFRunFailing, FailedCommand: `Tap on "Accept"`, Stop: FCAFStopInteraction,
		},
		{
			StepID: "haip-vp-12345678-present", Action: fcafRunPrefix + "fcaf-engagement-haip-vp",
			Role: "fcaf-engagement-haip-vp", FixtureID: "fcaf-haip-vp.yaml#present",
			Status: FCAFRunNotRun,
		},
		{
			StepID: "haip-vp-12345678-present", Action: fcafRunPrefix + "fcaf-share",
			Role: "fcaf-z-share", FixtureID: "fcaf-haip-vp.yaml#present", Status: FCAFRunNotRun,
		},
		{
			StepID: "dc-api-abcdef01-present", Action: fcafRunPrefix + "fcaf-share",
			Role: "fcaf-z-share", FixtureID: "fcaf-dc-api.yaml#present", Status: FCAFRunNotRun,
		},
		{
			StepID: "dc-api-abcdef01-again", Action: fcafRunPrefix + "fcaf-engagement-haip-vp",
			Role: "fcaf-engagement-haip-vp", FixtureID: "fcaf-dc-api.yaml#again",
			Status: FCAFRunNotRun,
		},
	}, outcomes.Steps)
	assert.Equal(t, []FCAFRoleOutcome{
		{
			Action: fcafRunPrefix + "fcaf-engagement-haip-vp",
			Role:   "fcaf-engagement-haip-vp", Status: FCAFRunNotRun, NotRun: 2,
		},
		{
			Action: fcafRunPrefix + "fcaf-issue-pid",
			Role:   "fcaf-issue-pid", Status: FCAFRunFailing, Failing: 1,
			FailedCommand: `Tap on "Accept"`, FixtureID: "fcaf-haip-vp.yaml#present",
			StepID: "haip-vp-12345678-present",
		},
		{
			Action: fcafRunPrefix + "fcaf-reset-and-onboard",
			Role:   "fcaf-reset-and-onboard", Status: FCAFRunOK, OK: 2,
		},
		{
			Action: fcafRunPrefix + "fcaf-share",
			Role:   "fcaf-z-share", Status: FCAFRunNotRun, NotRun: 2,
		},
	}, outcomes.Roles)
}

func TestFCAFRoleOutcomesOfASingleActionAndAnUnlabeledFlow(t *testing.T) {
	definition := &pipeline.WorkflowDefinition{Steps: []pipeline.StepDefinition{
		fcafRunStep("single", "", map[string]any{"action_id": fcafRunPrefix + "fcaf-share"}),
		fcafRunStep("unlabeled", "", composed("fcaf-issue-pid", "fcaf-share")),
	}}
	failed := FCAFStepResult{
		Failed: true,
		Code:   errorcodes.MobileAutomationStepError,
		Stdout: "Assert that \"Shared\" is visible... FAILED\n",
	}
	outcomes := FCAFRoleOutcomesOf(
		definition,
		map[string]FCAFStepResult{"single": failed, "unlabeled": failed},
		nil,
		nil,
		nil,
		nil,
		nil,
	)
	require.Len(t, outcomes.Steps, 3)
	// A single action owns its flow's failure.
	assert.Equal(t, FCAFRunFailing, outcomes.Steps[0].Status)
	assert.Equal(t, `Assert that "Shared" is visible`, outcomes.Steps[0].FailedCommand)
	// Without a label nothing says which action failed.
	assert.Equal(t, FCAFRunNotRun, outcomes.Steps[1].Status)
	assert.Equal(t, FCAFRunNotRun, outcomes.Steps[2].Status)
	assert.Nil(t, FCAFRoleOutcomesOf(&pipeline.WorkflowDefinition{}, nil, nil, nil, nil, nil, nil))
}

// TestFCAFRoleOutcomesOfARunnerFlowFailure pins the shape the runner reports
// a failed Maestro flow in: CRE301 with Maestro's output. The action whose
// label failed is failing; a CRE301 without a FAILED Maestro command (the
// runner could not run the flow at all) is not the action's.
func TestFCAFRoleOutcomesOfARunnerFlowFailure(t *testing.T) {
	definition := &pipeline.WorkflowDefinition{Steps: []pipeline.StepDefinition{
		fcafRunStep("present", "", composed("fcaf-issue-pid", "fcaf-share")),
		fcafRunStep("unreachable", "", map[string]any{"action_id": fcafRunPrefix + "fcaf-share"}),
	}}
	stdout := "action " + fcafRunPrefix + "fcaf-issue-pid... COMPLETED\n" +
		"  Assert that \"Closed and archived\" is visible... FAILED\n" +
		"action " + fcafRunPrefix + "fcaf-share... FAILED\n"
	outcomes := FCAFRoleOutcomesOf(
		definition,
		map[string]FCAFStepResult{
			"present": {Failed: true, Code: errorcodes.CommandExecutionFailed, Stdout: stdout},
			"unreachable": {
				Failed: true,
				Code:   errorcodes.CommandExecutionFailed,
				Stdout: "adb: device offline\n",
			},
		},
		nil,
		nil,
		nil,
		nil,
		nil,
	)
	require.Len(t, outcomes.Steps, 3)
	assert.Equal(t, FCAFRunOK, outcomes.Steps[0].Status)
	assert.Equal(t, FCAFRunFailing, outcomes.Steps[1].Status)
	assert.Equal(t, `Assert that "Closed and archived" is visible`, outcomes.Steps[1].FailedCommand)
	assert.Equal(t, FCAFRunNotRun, outcomes.Steps[2].Status)
}

// TestFCAFRoleOutcomesOfAStepFailureWithoutAFailedCommand pins that a CRE315
// without a FAILED Maestro command (an activity timeout, a lost result) is
// not the action's failure.
func TestFCAFRoleOutcomesOfAStepFailureWithoutAFailedCommand(t *testing.T) {
	definition := &pipeline.WorkflowDefinition{Steps: []pipeline.StepDefinition{
		fcafRunStep("single", "", map[string]any{"action_id": fcafRunPrefix + "fcaf-share"}),
	}}
	outcomes := FCAFRoleOutcomesOf(
		definition,
		map[string]FCAFStepResult{"single": {
			Failed: true,
			Code:   errorcodes.MobileAutomationStepError,
		}},
		nil,
		nil,
		nil,
		nil,
		nil,
	)
	require.Len(t, outcomes.Steps, 1)
	assert.Equal(t, FCAFRunNotRun, outcomes.Steps[0].Status)
	assert.Empty(t, outcomes.Steps[0].FailedCommand)
}

// TestFCAFRoleOutcomesOfARepeatedAction pins that a composed flow running an
// action twice blames the run of it that failed: the labels completed before
// the failed one count the actions that ran.
func TestFCAFRoleOutcomesOfARepeatedAction(t *testing.T) {
	definition := &pipeline.WorkflowDefinition{Steps: []pipeline.StepDefinition{
		fcafRunStep("present", "", composed("fcaf-issue-pid", "fcaf-issue-pid", "fcaf-share")),
	}}
	stdout := "action " + fcafRunPrefix + "fcaf-issue-pid...\n" +
		"action " + fcafRunPrefix + "fcaf-issue-pid... COMPLETED\n" +
		"action " + fcafRunPrefix + "fcaf-issue-pid...\n" +
		"  Tap on \"Accept\"... FAILED\n" +
		"action " + fcafRunPrefix + "fcaf-issue-pid... FAILED\n"
	outcomes := FCAFRoleOutcomesOf(definition, map[string]FCAFStepResult{"present": {
		Failed: true,
		Code:   errorcodes.MobileAutomationStepError,
		Stdout: stdout,
	}}, nil, nil, nil, nil, nil)
	require.NotNil(t, outcomes)
	statuses := make([]string, 0, len(outcomes.Steps))
	for _, step := range outcomes.Steps {
		statuses = append(statuses, step.Status)
	}
	assert.Equal(t, []string{FCAFRunOK, FCAFRunFailing, FCAFRunNotRun}, statuses)
	assert.Equal(t, `Tap on "Accept"`, outcomes.Steps[1].FailedCommand)
}

// TestFCAFRoleOutcomesOfInjectedSteps pins the fixture of the steps the
// generator injects: a DC API presentation's separate PID issuance and its
// issuer session are the presentation's fixture, and a separate wallet reset
// the fixture of the step it precedes.
func TestFCAFRoleOutcomesOfInjectedSteps(t *testing.T) {
	definition := &pipeline.WorkflowDefinition{Steps: []pipeline.StepDefinition{
		fcafRunStep("onboard-reference-wallet", "", map[string]any{
			"action_id": fcafRunPrefix + "fcaf-reset-and-onboard",
		}),
		{StepSpec: pipeline.StepSpec{ID: "dc-api-abcdef01-create", Use: "http-request"}},
		{StepSpec: pipeline.StepSpec{
			ID:  "dc-api-abcdef01-present-issue-pid-session",
			Use: "http-request",
		}},
		fcafRunStep("dc-api-abcdef01-present-issue-pid", "", composed(
			"fcaf-reset-and-onboard", "fcaf-issue-pid",
		)),
		{StepSpec: pipeline.StepSpec{
			ID:  "dc-api-abcdef01-present-issue-pid-2-session",
			Use: "http-request",
		}},
		fcafRunStep("dc-api-abcdef01-present-issue-pid-2", "", map[string]any{
			"action_id": fcafRunPrefix + "fcaf-issue-pid",
		}),
		fcafRunStep("dc-api-abcdef01-present", "", map[string]any{
			"action_id": fcafRunPrefix + "fcaf-share",
		}),
		fcafRunStep("browser-12345678-reset-wallet", "", map[string]any{
			"action_id": fcafRunPrefix + "fcaf-reset-and-onboard",
		}),
		fcafRunStep("browser-12345678-open", "", map[string]any{
			"action_id": fcafRunPrefix + "fcaf-share",
		}),
	}}
	results := map[string]FCAFStepResult{}
	for _, step := range definition.Steps {
		results[step.ID] = FCAFStepResult{Completed: true}
	}
	outcomes := FCAFRoleOutcomesOf(definition, results, map[string]string{
		"dc-api-abcdef01":  "fcaf-dc-api.yaml",
		"browser-12345678": "fcaf-browser.yaml",
	}, nil, nil, nil, nil)
	require.NotNil(t, outcomes)
	fixtures := map[string][]string{}
	for _, step := range outcomes.Steps {
		fixtures[step.StepID] = append(fixtures[step.StepID], step.FixtureID)
	}
	assert.Equal(t, map[string][]string{
		"onboard-reference-wallet": {""},
		"dc-api-abcdef01-present-issue-pid": {
			"fcaf-dc-api.yaml#present", "fcaf-dc-api.yaml#present",
		},
		"dc-api-abcdef01-present-issue-pid-2": {"fcaf-dc-api.yaml#present"},
		"dc-api-abcdef01-present":             {"fcaf-dc-api.yaml#present"},
		"browser-12345678-reset-wallet":       {"fcaf-browser.yaml#open"},
		"browser-12345678-open":               {"fcaf-browser.yaml#open"},
	}, fixtures)
}

// attachFCAFRun stores a pipeline result of owner for pipeline, with an
// fcaf_report when report is not nil.
func attachFCAFRun(
	t *testing.T,
	app *tests.TestApp,
	owner string,
	pipelineRecord *core.Record,
	workflowID string,
	report any,
) {
	t.Helper()
	collection, err := app.FindCollectionByNameOrId("pipeline_results")
	require.NoError(t, err)
	if collection.Fields.GetByName("fcaf_report") == nil {
		collection.Fields.Add(&core.FileField{Name: "fcaf_report", MaxSelect: 1, MaxSize: 1 << 20})
		require.NoError(t, app.Save(collection))
	}
	record := core.NewRecord(collection)
	record.Set("owner", owner)
	record.Set("pipeline", pipelineRecord.Id)
	record.Set("workflow_id", workflowID)
	record.Set("run_id", "run-"+workflowID)
	if report != nil {
		data, err := json.Marshal(report)
		require.NoError(t, err)
		file, err := filesystem.NewFileFromBytes(data, "fcaf-assessment.json")
		require.NoError(t, err)
		record.Set("fcaf_report", []*filesystem.File{file})
	}
	require.NoError(t, app.Save(record))
	// created has millisecond precision: keep the runs apart.
	time.Sleep(5 * time.Millisecond)
}

// fcafRunFixture is a wallet selection of userA's organization with its FCAF
// pipeline records (complete and two subsets) and its current actions of
// three roles.
type fcafRunFixture struct {
	app       *tests.TestApp
	selection Selection
	scope     *FCAFScope
	namespace string
	complete  *core.Record
	subset    *core.Record
	other     *core.Record
	prefix    string
	actions   map[string]string // role → action path
}

func newFCAFRunFixture(t *testing.T) fcafRunFixture {
	t.Helper()
	app, request, namespace := authoringFixture(t)
	selection, err := Select(app, namespace, request)
	require.NoError(t, err)
	return fcafRunFixtureOf(t, app, selection, namespace)
}

func fcafRunFixtureOf(
	t *testing.T,
	app *tests.TestApp,
	selection Selection,
	namespace string,
) fcafRunFixture {
	t.Helper()
	fixture := fcafRunFixture{
		app:       app,
		selection: selection,
		scope:     fcafTestScope(t),
		namespace: namespace,
		prefix:    FCAFWalletPath(selection) + "/",
		actions:   map[string]string{},
	}
	fixture.complete = fixture.pipeline(t, FCAFPipelineName(FCAFWalletPath(selection), nil))
	fixture.subset = fixture.pipeline(t, FCAFPipelineName(FCAFWalletPath(selection),
		[]string{"a.yaml", "b.yaml", "c.yaml"}))
	fixture.other = fixture.pipeline(t, FCAFPipelineName(FCAFWalletPath(selection),
		[]string{"d.yaml", "e.yaml", "f.yaml"}))
	for _, role := range []string{"fcaf-reset-and-onboard", "fcaf-issue-pid", "fcaf-engagement-haip-vp"} {
		fixture.actions[role] = saveFCAFRunAction(t, app, selection.Organization.Id,
			selection.Wallet.Id, fixture.scope, role)
	}
	return fixture
}

// saveFCAFRunAction saves owner's current FCAF action of role on the wallet
// and returns its path.
func saveFCAFRunAction(
	t *testing.T,
	app *tests.TestApp,
	owner, walletID string,
	scope *FCAFScope,
	roleName string,
) string {
	t.Helper()
	role, ok := scope.Contract.Role(roleName)
	require.True(t, ok, roleName)
	collection, err := app.FindCollectionByNameOrId("wallet_actions")
	require.NoError(t, err)
	action := core.NewRecord(collection)
	action.Set("owner", owner)
	action.Set("wallet", walletID)
	action.Set("name", roleName)
	action.Set("code", "appId: eu.wallet\n---\n- launchApp\n")
	action.Set("category", role.Category)
	action.Set(
		"authoring_provenance",
		Provenance{FCAFRole: roleName, FCAFRoleSHA256: role.SHA256()},
	)
	require.NoError(t, app.Save(action))
	path, err := walletActionPath(app, action)
	require.NoError(t, err)
	return path
}

// outcome is how the fixture's action of role did.
func (f fcafRunFixture) outcome(role, status string, counts ...int) FCAFRoleOutcome {
	outcome := FCAFRoleOutcome{Action: f.actions[role], Role: role, Status: status}
	switch status {
	case FCAFRunFailing:
		outcome.Failing = 1
	case FCAFRunOK:
		outcome.OK = 1
	}
	if len(counts) > 0 && status == FCAFRunFailing {
		outcome.Failing = counts[0]
	}
	return outcome
}

func (f fcafRunFixture) pipeline(t *testing.T, name string) *core.Record {
	t.Helper()
	pipelines, err := f.app.FindCollectionByNameOrId("pipelines")
	require.NoError(t, err)
	record := core.NewRecord(pipelines)
	record.Set("owner", f.selection.Organization.Id)
	record.Set("name", name)
	record.Set("description", name)
	record.Set("yaml", "name: x\n")
	require.NoError(t, f.app.Save(record))
	return record
}

func (f fcafRunFixture) report(pass int, prefix string, outcomes ...FCAFRoleOutcome) any {
	return map[string]any{
		"summary": map[string]any{"pass": pass, "fail": 2, "blocked": 1},
		"role_outcomes": FCAFRoleOutcomes{
			WalletPrefix: prefix,
			Roles:        outcomes,
			Steps:        []FCAFStepOutcome{},
		},
	}
}

func (f fcafRunFixture) coverage(
	t *testing.T,
	state FCAFRunStateFunc,
) (map[string]FCAFRoleCoverage, *FCAFLastRun) {
	t.Helper()
	coverage, _, lastRun, err := FCAFCoverageWithRun(f.app, f.selection, f.scope, state)
	require.NoError(t, err)
	byRole := map[string]FCAFRoleCoverage{}
	for _, entry := range coverage {
		byRole[entry.Role] = entry
	}
	return byRole, lastRun
}

// TestFCAFCoverageReadsOnlyTheWalletsOwnRuns pins that coverage reads the
// newest finished run of the organization on the wallet's records: another
// organization's row on the same record, a record of another wallet with the
// same display name and a report of another wallet's actions are ignored,
// and a failing run changes neither status nor result.
func TestFCAFCoverageReadsOnlyTheWalletsOwnRuns(t *testing.T) {
	f := newFCAFRunFixture(t)
	orgID := f.selection.Organization.Id
	failing := f.outcome("fcaf-issue-pid", FCAFRunFailing, 2)
	failing.FailedCommand, failing.FixtureID = `Tap on "Accept"`, "f.yaml#present"
	attachFCAFRun(t, f.app, orgID, f.complete, "own", f.report(7, f.prefix,
		f.outcome("fcaf-reset-and-onboard", FCAFRunOK), failing,
	))

	// Another organization queued its own YAML on this record.
	other, err := f.app.FindFirstRecordByData("organizations", "name", "userB's organization")
	require.NoError(t, err)
	attachFCAFRun(t, f.app, other.Id, f.complete, "intruder", f.report(99, f.prefix))
	// A wallet with the same display name has its own record.
	wallets, err := f.app.FindCollectionByNameOrId("wallets")
	require.NoError(t, err)
	twin := core.NewRecord(wallets)
	twin.Set("owner", orgID)
	twin.Set("name", f.selection.Wallet.GetString("name"))
	require.NoError(t, f.app.Save(twin))
	twinPath := f.selection.WalletOwner.GetString("canonified_name") + "/" +
		twin.GetString("canonified_name")
	require.NotEqual(t, FCAFWalletPath(f.selection), twinPath)
	attachFCAFRun(t, f.app, orgID, f.pipeline(t, FCAFPipelineName(twinPath, nil)), "twin",
		f.report(50, twinPath+"/"))
	// A report of the twin's actions on this wallet's record.
	attachFCAFRun(t, f.app, orgID, f.complete, "foreign-actions", f.report(40, twinPath+"/"))
	// A run still going has no report and is not finished.
	attachFCAFRun(t, f.app, orgID, f.complete, "running", nil)

	byRole, lastRun := f.coverage(t, func(string, string) (FCAFRunState, error) {
		return FCAFRunState{Status: "running"}, nil
	})
	require.NotNil(t, lastRun)
	assert.Equal(t, 7, lastRun.Summary.Pass)
	assert.Equal(t, 10, lastRun.Summary.Total)
	assert.Equal(
		t,
		f.namespace+"/"+f.complete.GetString("canonified_name"),
		lastRun.Summary.Pipeline,
	)
	assert.Contains(t, lastRun.RunURL, "/my/tests/runs/own/run-own")
	require.NotNil(t, byRole["fcaf-issue-pid"].Run)
	assert.Equal(t, FCAFRoleRun{
		Status:           FCAFRunFailing,
		Verdict:          FCAFRunFailing,
		FailedSteps:      2,
		FailedCommand:    `Tap on "Accept"`,
		FixtureID:        "f#present",
		FailedFixtures:   []string{},
		FindingFixtures:  []string{},
		UnjudgedFixtures: []string{},
		StepsRun:         2,
		FailedTests:      []string{},
		RunURL:           lastRun.RunURL,
	}, *byRole["fcaf-issue-pid"].Run)
	assert.Equal(t, FCAFRunFailing, byRole["fcaf-issue-pid"].Verdict)
	assert.Equal(t, FCAFVerdictFromPipeline, byRole["fcaf-issue-pid"].VerdictSource)
	assert.Equal(t, FCAFCurrent, byRole["fcaf-issue-pid"].Status)
	assert.Nil(t, byRole["fcaf-engagement-haip-vp"].Run)
	assert.Nil(t, byRole["fcaf-expect-request-rejected"].Run, "a role without an action")
}

// TestFCAFFixCoverageMarksTheRolesFailingInTheLastRun pins that a fix
// session fixes the roles whose action failed in the last run, with the
// contract fixtures of its failing steps; that a role saved since that run
// stays fixed only when the session saved it; and that a fix scope accepts
// replays of those fixtures outside the authoring set.
func TestFCAFFixCoverageMarksTheRolesFailingInTheLastRun(t *testing.T) {
	f := newFCAFRunFixture(t)
	const role = "fcaf-engagement-haip-vp"
	set, err := f.scope.Contract.AuthoringSet(f.scope.Root, f.scope.Suite, role)
	require.NoError(t, err)
	all, err := f.scope.Contract.Fixtures(f.scope.Root, f.scope.Suite, role)
	require.NoError(t, err)
	idx := slices.IndexFunc(all, func(fixture walletroles.Fixture) bool {
		return !slices.ContainsFunc(set, func(s walletroles.Fixture) bool {
			return s.ID == fixture.ID
		})
	})
	require.GreaterOrEqual(t, idx, 0, "the role has a fixture outside its authoring set")
	extra := all[idx]
	reported := strings.Replace(extra.ID, "#", ".yaml#", 1)
	failing := f.outcome(role, FCAFRunFailing, 2)
	failing.FailedCommand, failing.FixtureID = `Tap on "Share"`, reported
	step := func(status, fixture string) FCAFStepOutcome {
		step := FCAFStepOutcome{
			Action:    f.actions[role],
			Role:      role,
			FixtureID: fixture,
			Status:    status,
		}
		if status == FCAFRunFailing {
			step.FailedCommand = `Tap on "Share"`
		}
		return step
	}
	attachFCAFRun(t, f.app, f.selection.Organization.Id, f.complete, "fix", map[string]any{
		"summary": map[string]any{"pass": 1},
		"role_outcomes": FCAFRoleOutcomes{
			WalletPrefix: f.prefix,
			Roles: []FCAFRoleOutcome{
				f.outcome("fcaf-reset-and-onboard", FCAFRunOK),
				f.outcome("fcaf-issue-pid", FCAFRunOK),
				failing,
			},
			Steps: []FCAFStepOutcome{
				step(FCAFRunOK, strings.Replace(set[0].ID, "#", ".yaml#", 1)),
				step(FCAFRunFailing, reported),
				step(FCAFRunFailing, reported),
				step(FCAFRunFailing, ""),
			},
		},
	})

	fixed := func(since time.Time) map[string]FCAFRoleCoverage {
		coverage, _, err := FCAFFixCoverage(f.app, f.selection, f.scope, nil, since)
		require.NoError(t, err)
		byRole := map[string]FCAFRoleCoverage{}
		for _, entry := range coverage {
			byRole[entry.Role] = entry
		}
		return byRole
	}
	start := time.Now()
	byRole := fixed(start)
	assert.True(t, byRole[role].Fix)
	assert.Equal(t, []string{extra.ID}, byRole[role].FixFixtures)
	assert.Equal(t, []string{extra.ID}, byRole[role].Run.FailedFixtures)
	assert.Equal(t, `Tap on "Share"`, byRole[role].FailedCommand)
	assert.False(t, byRole["fcaf-issue-pid"].Fix, "a role that passed")
	assert.False(t, byRole["fcaf-expect-request-rejected"].Fix, "a role without an action")
	fix := FCAFFixRoles(slices.Collect(maps.Values(byRole)))
	assert.Equal(t, map[string][]string{role: {extra.ID}}, fix)

	// Only a fix scope takes replays of the failed fixture.
	replays := []FCAFReplay{{Fixture: extra.ID, Class: extra.Class, Status: FCAFReplayFinding}}
	err = CheckFCAFReplays(f.scope, replays, role)
	require.ErrorIs(t, err, ErrInvalid)
	fixScope := *f.scope
	fixScope.Fix = fix
	require.NoError(t, CheckFCAFReplays(&fixScope, replays, role))
	// A fix session saves only its targets; other sessions enforce nothing.
	require.NoError(t, CheckFCAFFixRole(&fixScope, role))
	require.ErrorIs(t, CheckFCAFFixRole(&fixScope, "fcaf-issue-pid"), ErrForbidden)
	require.ErrorIs(t, CheckFCAFFixRole(&fixScope, ""), ErrForbidden)
	require.NoError(t, CheckFCAFFixRole(f.scope, "fcaf-issue-pid"))
	fixtures, err := FCAFFixFixtures(&fixScope, role)
	require.NoError(t, err)
	require.Len(t, fixtures, 1)
	assert.Equal(t, extra.ID, fixtures[0].ID)
	none, err := FCAFFixFixtures(&fixScope, "fcaf-issue-pid")
	require.NoError(t, err)
	assert.Empty(t, none)

	// Saved after the run: still fixed for the session that saved it, not
	// for a session started later.
	time.Sleep(5 * time.Millisecond)
	record, err := f.app.FindFirstRecordByData("wallet_actions", "name", role)
	require.NoError(t, err)
	record.Set("description", "fixed")
	require.NoError(t, f.app.Save(record))
	byRole = fixed(start)
	assert.NotEqual(t, FCAFVerdictFromPipeline, byRole[role].VerdictSource)
	assert.True(t, byRole[role].Fix)
	assert.False(t, fixed(time.Now())[role].Fix)
}

// TestFCAFCoverageReadsARunThatEndedWithoutAReport pins that a finished run
// without a report, such as one whose prelude failed, is the last run: every
// role is not run, except the reset role, failing when the prelude failed in
// a Maestro command.
func TestFCAFCoverageReadsARunThatEndedWithoutAReport(t *testing.T) {
	f := newFCAFRunFixture(t)
	orgID := f.selection.Organization.Id
	attachFCAFRun(t, f.app, orgID, f.complete, "older", f.report(7, f.prefix,
		f.outcome("fcaf-issue-pid", FCAFRunOK),
	))
	attachFCAFRun(t, f.app, orgID, f.complete, "prelude-failed", nil)
	attachFCAFRun(t, f.app, orgID, f.complete, "running", nil)
	states := map[string]FCAFRunState{
		"prelude-failed": {
			Finished: true,
			Status:   "failed",
			Failures: map[string]StepFailure{"onboard-reference-wallet": {
				Code:   errorcodes.MobileAutomationStepError,
				Stdout: "Launch app \"eu.wallet\"... FAILED\n",
			}},
		},
		"running": {Status: "running"},
	}
	byRole, lastRun := f.coverage(t, func(workflowID, _ string) (FCAFRunState, error) {
		return states[workflowID], nil
	})
	require.NotNil(t, lastRun)
	assert.Equal(t, "failed", lastRun.Summary.Status)
	assert.Zero(t, lastRun.Summary.Total)
	assert.Contains(t, lastRun.RunURL, "/prelude-failed/")
	assert.Equal(t, FCAFRoleRun{
		Status:           FCAFRunFailing,
		Verdict:          FCAFRunFailing,
		FailedSteps:      1,
		FailedCommand:    `Launch app "eu.wallet"`,
		FailedFixtures:   []string{},
		FindingFixtures:  []string{},
		UnjudgedFixtures: []string{},
		FailedTests:      []string{},
		RunURL:           lastRun.RunURL,
	}, *byRole["fcaf-reset-and-onboard"].Run)
	for name, role := range byRole {
		switch {
		case name == "fcaf-reset-and-onboard":
		case role.Action == "":
			assert.Nil(t, role.Run, name)
		default:
			require.NotNil(t, role.Run, name)
			assert.Equal(t, FCAFRunNotRun, role.Run.Status, name)
			assert.Equal(t, FCAFRunNotRun, role.Run.Verdict, name)
			assert.Empty(t, role.VerdictSource, name, "a role the run did not cover")
		}
	}

	// Without a state reader, the run without a report is left out.
	_, lastRun = f.coverage(t, nil)
	assert.Contains(t, lastRun.RunURL, "/older/")
}

// TestFCAFCoverageReadsAPreludeLostToInfrastructure pins that a prelude that
// failed without a Maestro command (a lost device) leaves the reset role not
// run, like every other role.
func TestFCAFCoverageReadsAPreludeLostToInfrastructure(t *testing.T) {
	f := newFCAFRunFixture(t)
	orgID := f.selection.Organization.Id
	attachFCAFRun(t, f.app, orgID, f.complete, "prelude-lost", nil)
	states := map[string]FCAFRunState{
		"prelude-lost": {
			Finished: true,
			Status:   "failed",
			Failures: map[string]StepFailure{"onboard-reference-wallet": {
				Code:   errorcodes.MobileDeviceDisconnected,
				Stdout: "adb: device offline\n",
			}},
		},
	}
	byRole, lastRun := f.coverage(t, func(workflowID, _ string) (FCAFRunState, error) {
		return states[workflowID], nil
	})
	require.NotNil(t, lastRun)
	assert.Contains(t, lastRun.RunURL, "/prelude-lost/")
	reset := byRole["fcaf-reset-and-onboard"].Run
	require.NotNil(t, reset)
	assert.Equal(t, FCAFRunNotRun, reset.Status)
	assert.Equal(t, FCAFRunNotRun, reset.Verdict)
	assert.Empty(t, reset.FailedCommand)
}

// TestFCAFCoverageKeepsTheCompleteRunUnderNewerSubsets pins that the summary
// comes from the newest complete run and a newer subset run replaces the
// outcome only of the roles it ran.
func TestFCAFCoverageKeepsTheCompleteRunUnderNewerSubsets(t *testing.T) {
	f := newFCAFRunFixture(t)
	orgID := f.selection.Organization.Id
	attachFCAFRun(t, f.app, orgID, f.subset, "subset-old", f.report(1, f.prefix,
		f.outcome("fcaf-engagement-haip-vp", FCAFRunFailing),
	))
	attachFCAFRun(t, f.app, orgID, f.complete, "complete", f.report(20, f.prefix,
		f.outcome("fcaf-reset-and-onboard", FCAFRunOK),
		f.outcome("fcaf-issue-pid", FCAFRunOK),
		f.outcome("fcaf-engagement-haip-vp", FCAFRunOK),
	))
	attachFCAFRun(t, f.app, orgID, f.subset, "subset-new", f.report(2, f.prefix,
		f.outcome("fcaf-issue-pid", FCAFRunFailing),
	))
	// Another, newer subset: both newer subsets count.
	attachFCAFRun(t, f.app, orgID, f.other, "other-new", f.report(3, f.prefix,
		f.outcome("fcaf-reset-and-onboard", FCAFRunFailing),
	))
	byRole, lastRun := f.coverage(t, nil)
	require.NotNil(t, lastRun)
	assert.Equal(t, 20, lastRun.Summary.Pass)
	assert.Contains(t, lastRun.RunURL, "/complete/")
	assert.Equal(t, FCAFRunFailing, byRole["fcaf-issue-pid"].Run.Status)
	assert.Contains(t, byRole["fcaf-issue-pid"].Run.RunURL, "/subset-new/")
	assert.Equal(t, FCAFRunFailing, byRole["fcaf-reset-and-onboard"].Run.Status)
	assert.Contains(t, byRole["fcaf-reset-and-onboard"].Run.RunURL, "/other-new/")
	// The subset older than the complete run changes nothing.
	assert.Equal(t, FCAFRunOK, byRole["fcaf-engagement-haip-vp"].Run.Status)
}

// TestFCAFCoverageMergesSubsetsWithoutACompleteRun pins that, without a
// complete run, every finished subset run counts: roles run only by an older
// subset keep their outcome, a newer subset replaces the outcome of the
// roles it ran, and the summary and link are the newest subset run's.
func TestFCAFCoverageMergesSubsetsWithoutACompleteRun(t *testing.T) {
	f := newFCAFRunFixture(t)
	orgID := f.selection.Organization.Id
	attachFCAFRun(t, f.app, orgID, f.subset, "subset-old", f.report(1, f.prefix,
		f.outcome("fcaf-reset-and-onboard", FCAFRunOK),
		f.outcome("fcaf-engagement-haip-vp", FCAFRunFailing),
	))
	attachFCAFRun(t, f.app, orgID, f.other, "other", f.report(4, f.prefix,
		f.outcome("fcaf-issue-pid", FCAFRunOK),
	))
	byRole, lastRun := f.coverage(t, nil)
	require.NotNil(t, lastRun)
	assert.Equal(t, 4, lastRun.Summary.Pass)
	assert.Contains(t, lastRun.RunURL, "/other/")
	assert.Equal(
		t,
		f.namespace+"/"+f.other.GetString("canonified_name"),
		lastRun.Summary.Pipeline,
	)
	// Disjoint subsets: both outcomes are there.
	require.NotNil(t, byRole["fcaf-issue-pid"].Run)
	assert.Equal(t, FCAFRunOK, byRole["fcaf-issue-pid"].Run.Status)
	assert.Contains(t, byRole["fcaf-issue-pid"].Run.RunURL, "/other/")
	require.NotNil(t, byRole["fcaf-engagement-haip-vp"].Run)
	assert.Equal(t, FCAFRunFailing, byRole["fcaf-engagement-haip-vp"].Run.Status)
	assert.Contains(t, byRole["fcaf-engagement-haip-vp"].Run.RunURL, "/subset-old/")

	// A newer subset replaces the outcome of the roles it ran only.
	attachFCAFRun(t, f.app, orgID, f.subset, "subset-new", f.report(2, f.prefix,
		f.outcome("fcaf-engagement-haip-vp", FCAFRunOK),
	))
	byRole, lastRun = f.coverage(t, nil)
	assert.Equal(t, 2, lastRun.Summary.Pass)
	assert.Contains(t, lastRun.RunURL, "/subset-new/")
	assert.Equal(t, FCAFRunOK, byRole["fcaf-engagement-haip-vp"].Run.Status)
	assert.Contains(t, byRole["fcaf-engagement-haip-vp"].Run.RunURL, "/subset-new/")
	assert.Equal(t, FCAFRunOK, byRole["fcaf-reset-and-onboard"].Run.Status)
	assert.Contains(t, byRole["fcaf-reset-and-onboard"].Run.RunURL, "/subset-old/")
	assert.Contains(t, byRole["fcaf-issue-pid"].Run.RunURL, "/other/")
}

// TestFCAFCoverageJudgesRolesOnTheirTests pins the pipeline verdicts: a
// tolerant role whose action ran while one of its tests failed is a finding,
// a failing action is failing, a role whose tests all passed (skipped ones
// aside) passed, one with a blocked test is blocked, and a role the run did
// not cover keeps the agent's verdict as not verified yet. A newer subset
// replaces the status of the tests it ran.
func TestFCAFCoverageJudgesRolesOnTheirTests(t *testing.T) {
	f := newFCAFRunFixture(t)
	orgID := f.selection.Organization.Id
	roleTests, err := f.scope.Contract.RoleTests(f.scope.Root, f.scope.Suite)
	require.NoError(t, err)
	const tolerant, blocked, unverified = "fcaf-exercise-wallet-error", "fcaf-observe-request",
		"fcaf-expect-no-matching-document"
	for _, role := range []string{tolerant, blocked, unverified} {
		f.actions[role] = saveFCAFRunAction(t, f.app, orgID, f.selection.Wallet.Id, f.scope, role)
		require.NotEmpty(t, roleTests[role], role)
	}
	record, err := f.app.FindFirstRecordByFilter("wallet_actions", "owner = {:o} && name = {:n}",
		map[string]any{"o": orgID, "n": unverified})
	require.NoError(t, err)
	role, _ := f.scope.Contract.Role(unverified)
	record.Set("authoring_provenance", Provenance{
		FCAFRole:       unverified,
		FCAFRoleSHA256: role.SHA256(),
		FCAFResult:     &FCAFResult{Status: FCAFReplayPassed, Note: "shared nothing"},
	})
	require.NoError(t, f.app.Save(record))

	executed := []map[string]any{}
	add := func(status string, ids ...string) {
		for _, id := range ids {
			executed = append(executed, map[string]any{"test_id": id, "status": status})
		}
	}
	haip := roleTests["fcaf-engagement-haip-vp"]
	add("passed", haip[1:]...)
	add("skipped", haip[0])
	add("failed", roleTests[tolerant][0])
	add("passed", roleTests[tolerant][1:]...)
	add("blocked", roleTests[blocked][0])
	add("passed", roleTests[blocked][1:]...)
	add("failed", roleTests[unverified]...)
	report := func(pass int, outcomes ...FCAFRoleOutcome) map[string]any {
		r, _ := f.report(pass, f.prefix, outcomes...).(map[string]any)
		r["executed_tests"] = executed
		return r
	}
	attachFCAFRun(t, f.app, orgID, f.complete, "complete", report(9,
		f.outcome("fcaf-reset-and-onboard", FCAFRunOK),
		f.outcome("fcaf-issue-pid", FCAFRunFailing),
		f.outcome("fcaf-engagement-haip-vp", FCAFRunOK),
		f.outcome(tolerant, FCAFRunOK),
		f.outcome(blocked, FCAFRunOK),
	))
	byRole, _ := f.coverage(t, nil)

	finding := byRole[tolerant]
	require.NotNil(t, finding.Run)
	assert.Equal(t, FCAFRunOK, finding.Run.Status)
	assert.Equal(t, FCAFVerdictFinding, finding.Run.Verdict)
	assert.Equal(t, []string{roleTests[tolerant][0]}, finding.Run.FailedTests)
	assert.Equal(t, len(roleTests[tolerant]), finding.Run.TestsRun)
	assert.Equal(t, FCAFVerdictFinding, finding.Verdict)
	assert.Equal(t, FCAFVerdictFromPipeline, finding.VerdictSource)

	assert.Equal(t, FCAFRunFailing, byRole["fcaf-issue-pid"].Verdict)
	assert.Equal(t, FCAFVerdictPassed, byRole["fcaf-reset-and-onboard"].Verdict, "no tests")
	passed := byRole["fcaf-engagement-haip-vp"]
	assert.Equal(t, FCAFVerdictPassed, passed.Verdict)
	assert.Equal(t, len(haip)-1, passed.Run.TestsRun, "a skipped test does not count")
	assert.Empty(t, passed.Run.FailedTests)
	assert.Equal(t, FCAFVerdictBlocked, byRole[blocked].Verdict)

	notVerified := byRole[unverified]
	assert.Nil(t, notVerified.Run)
	assert.Equal(t, FCAFReplayPassed, notVerified.Verdict)
	assert.Equal(t, FCAFVerdictFromAuthoring, notVerified.VerdictSource)
	assert.Equal(t, "shared nothing", notVerified.Note)

	// A newer subset reran the tolerant role: its test now passes.
	executed = nil
	add("passed", roleTests[tolerant][0])
	attachFCAFRun(t, f.app, orgID, f.subset, "subset", report(1, f.outcome(tolerant, FCAFRunOK)))
	byRole, _ = f.coverage(t, nil)
	assert.Equal(t, FCAFVerdictPassed, byRole[tolerant].Verdict)
	assert.Equal(t, len(roleTests[tolerant]), byRole[tolerant].Run.TestsRun)
	assert.Equal(t, FCAFVerdictBlocked, byRole[blocked].Verdict, "kept from the complete run")

	// The blocked role's action is saved again after the runs: they tested
	// older code, so its verdict is the agent's until a run covers it again.
	record, err = f.app.FindFirstRecordByFilter("wallet_actions", "owner = {:o} && name = {:n}",
		map[string]any{"o": orgID, "n": blocked})
	require.NoError(t, err)
	role, _ = f.scope.Contract.Role(blocked)
	record.Set("authoring_provenance", Provenance{
		FCAFRole:       blocked,
		FCAFRoleSHA256: role.SHA256(),
		FCAFResult:     &FCAFResult{Status: FCAFReplayPassed, Note: "rewritten"},
	})
	require.NoError(t, f.app.Save(record))
	byRole, _ = f.coverage(t, nil)
	rewritten := byRole[blocked]
	require.NotNil(t, rewritten.Run, "the run's outcome stays visible")
	assert.Equal(t, FCAFVerdictBlocked, rewritten.Run.Verdict)
	assert.Equal(t, FCAFReplayPassed, rewritten.Verdict)
	assert.Equal(t, FCAFVerdictFromAuthoring, rewritten.VerdictSource)
	assert.Equal(t, FCAFVerdictFromPipeline, byRole[tolerant].VerdictSource)
}

// TestFCAFCoverageReadsTrippedWalletChecksAsFindings pins that a request
// whose action failed at one of its wallet checks (assertTrue: false in a
// conditional runFlow, by Maestro's text or by its label, or an
// assertNotVisible of a strict-rejection role) is a wallet finding, not a
// broken action: the run is a finding and never a fix target; a request
// failing elsewhere, or at a labelled anchor before the branch's tap, keeps
// the action failing; a report without steps keeps its status.
func TestFCAFCoverageReadsTrippedWalletChecksAsFindings(t *testing.T) {
	const issuePID, rejected = "fcaf-issue-pid", "fcaf-expect-credential-rejected"
	const unlabelled = "appId: eu.wallet\n---\n- launchApp\n- runFlow:\n    when:\n" +
		"      visible: \"Accept\"\n    commands:\n      - assertTrue: false\n"
	const labelled = "appId: eu.wallet\n---\n- launchApp\n- runFlow:\n    when:\n" +
		"      visible: \"Accept\"\n    commands:\n      - assertTrue:\n" +
		"          condition: \"false\"\n          label: \"The wallet accepted it\"\n"
	const anchored = "appId: eu.wallet\n---\n- launchApp\n- runFlow:\n    when:\n" +
		"      visible: \"Accept\"\n    commands:\n      - assertVisible:\n" +
		"          text: \"Given Name\"\n          label: \"Consent lists the data\"\n" +
		"      - tapOn: \"Share\"\n      - assertTrue: false\n"
	const notVisible = "appId: eu.wallet\n---\n- launchApp\n- tapOn: \"Accept\"\n" +
		"- assertNotVisible: \"View details\"\n"
	const notVisibleText = `Assert that "View details" is not visible`
	const tap = `Tap on "Accept"`
	type request struct{ fixture, failedAt string }
	cases := []struct {
		name                    string
		role                    string
		code                    string
		requests                []request
		causes                  []string // the stored cause of each request, if any
		verdicts                []string // the stored verdict of each request, if any
		passed                  []bool   // whether each request's step passed
		falsePass               int
		noSteps                 bool
		status, verdict         string
		failedFixtures, finding []string
		unjudged                []string
		failedCommand           string
	}{
		{
			name: "unlabelled wallet check",
			code: unlabelled,
			requests: []request{
				{"s.yaml#one", WalletCheckFailureMaestroText},
				{"s.yaml#two", WalletCheckFailureMaestroText},
			},
			status: FCAFRunFinding, verdict: FCAFVerdictFinding,
			failedFixtures: []string{}, finding: []string{"s#one", "s#two"},
		},
		{
			name: "labelled wallet check",
			code: labelled,
			requests: []request{
				{"s.yaml#one", "The wallet accepted it"},
				{"s.yaml#two", "The wallet accepted it"},
			},
			status: FCAFRunFinding, verdict: FCAFVerdictFinding,
			failedFixtures: []string{}, finding: []string{"s#one", "s#two"},
		},
		{
			name:     "broken action",
			code:     unlabelled,
			requests: []request{{"s.yaml#one", tap}, {"s.yaml#two", tap}},
			status:   FCAFRunFailing, verdict: FCAFRunFailing,
			failedFixtures: []string{"s#one", "s#two"}, finding: []string{},
			failedCommand: tap,
		},
		{
			name: "one finding and one broken request",
			code: unlabelled,
			requests: []request{
				{"s.yaml#one", WalletCheckFailureMaestroText},
				{"s.yaml#two", tap},
			},
			status: FCAFRunFailing, verdict: FCAFRunFailing,
			failedFixtures: []string{"s#two"}, finding: []string{"s#one"},
			failedCommand: tap,
		},
		{
			name:     "report without steps",
			code:     unlabelled,
			requests: []request{{"s.yaml#one", WalletCheckFailureMaestroText}},
			noSteps:  true,
			status:   FCAFRunFailing, verdict: FCAFRunFailing,
			failedFixtures: []string{}, finding: []string{},
			failedCommand: WalletCheckFailureMaestroText,
		},
		{
			name: "labelled anchor before the tap",
			code: anchored,
			requests: []request{
				{"s.yaml#one", "Consent lists the data"},
				{"s.yaml#two", WalletCheckFailureMaestroText},
			},
			status: FCAFRunFailing, verdict: FCAFRunFailing,
			failedFixtures: []string{"s#one"}, finding: []string{"s#two"},
			failedCommand: "Consent lists the data",
		},
		{
			name: "assertNotVisible of a strict-rejection role",
			role: rejected,
			code: notVisible,
			requests: []request{
				{"s.yaml#one", notVisibleText},
				{"s.yaml#two", notVisibleText},
			},
			status: FCAFRunFinding, verdict: FCAFVerdictFinding,
			failedFixtures: []string{}, finding: []string{"s#one", "s#two"},
		},
		{
			name:     "assertNotVisible of another role",
			code:     notVisible,
			requests: []request{{"s.yaml#one", notVisibleText}},
			status:   FCAFRunFailing, verdict: FCAFRunFailing,
			failedFixtures: []string{"s#one"}, finding: []string{},
			failedCommand: notVisibleText,
		},
		{
			name:     "Capture shows the wallet received the request and stopped",
			code:     unlabelled,
			requests: []request{{"s.yaml#one", tap}, {"s.yaml#two", tap}},
			causes:   []string{FCAFCauseWallet, FCAFCauseWallet},
			status:   FCAFRunFinding, verdict: FCAFVerdictFinding,
			failedFixtures: []string{}, finding: []string{"s#one", "s#two"},
		},
		{
			name:     "Capture shows the exchange succeeded",
			code:     unlabelled,
			requests: []request{{"s.yaml#one", tap}},
			causes:   []string{FCAFCauseAction},
			status:   FCAFRunFailing, verdict: FCAFRunFailing,
			failedFixtures: []string{"s#one"}, finding: []string{},
			failedCommand: tap,
		},
		{
			name:     "the wallet may never have received the requests",
			code:     unlabelled,
			requests: []request{{"s.yaml#one", tap}, {"s.yaml#two", tap}},
			causes:   []string{FCAFCauseUnknown, FCAFCauseUnknown},
			status:   FCAFRunUnjudged, verdict: FCAFRunUnjudged,
			failedFixtures: []string{}, finding: []string{},
			unjudged: []string{"s#one", "s#two"},
		},
		{
			name:     "a broken request wins over an unjudged one",
			code:     unlabelled,
			requests: []request{{"s.yaml#one", tap}, {"s.yaml#two", tap}},
			causes:   []string{FCAFCauseUnknown, ""},
			status:   FCAFRunFailing, verdict: FCAFRunFailing,
			failedFixtures: []string{"s#two"}, finding: []string{},
			unjudged: []string{"s#one"}, failedCommand: tap,
		},
		{
			name: "a finding wins over an unjudged request",
			code: unlabelled,
			requests: []request{
				{"s.yaml#one", tap},
				{"s.yaml#two", WalletCheckFailureMaestroText},
			},
			causes: []string{FCAFCauseUnknown, ""},
			status: FCAFRunFinding, verdict: FCAFVerdictFinding,
			failedFixtures: []string{}, finding: []string{"s#two"},
			unjudged: []string{"s#one"},
		},
		{
			name:     "stored verdicts win over causes and wallet checks",
			code:     unlabelled,
			requests: []request{{"s.yaml#one", tap}, {"s.yaml#two", WalletCheckFailureMaestroText}},
			causes:   []string{FCAFCauseAction, ""},
			verdicts: []string{FCAFStepWalletFinding, FCAFStepUnjudged},
			status:   FCAFRunFinding, verdict: FCAFVerdictFinding,
			failedFixtures: []string{}, finding: []string{"s#one"},
			unjudged: []string{"s#two"},
		},
		{
			name:     "a step that passed with verdict broken is a false pass",
			code:     unlabelled,
			requests: []request{{"s.yaml#one", ""}, {"s.yaml#two", WalletCheckFailureMaestroText}},
			verdicts: []string{FCAFStepBroken, FCAFStepWalletFinding},
			passed:   []bool{true, false},
			status:   FCAFRunFailing, verdict: FCAFRunFailing,
			failedFixtures: []string{"s#one"}, finding: []string{"s#two"},
			falsePass: 1,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFCAFRunFixture(t)
			role := cmp.Or(tc.role, issuePID)
			if f.actions[role] == "" {
				f.actions[role] = saveFCAFRunAction(t, f.app, f.selection.Organization.Id,
					f.selection.Wallet.Id, f.scope, role)
			}
			record, err := f.app.FindFirstRecordByData("wallet_actions", "name", role)
			require.NoError(t, err)
			record.Set("code", tc.code)
			require.NoError(t, f.app.Save(record))
			time.Sleep(5 * time.Millisecond)

			outcome := f.outcome(role, FCAFRunFailing, len(tc.requests))
			outcome.FailedCommand = tc.requests[0].failedAt
			outcome.FixtureID = tc.requests[0].fixture
			steps := []FCAFStepOutcome{}
			if !tc.noSteps {
				for i, r := range tc.requests {
					step := FCAFStepOutcome{
						Action:        f.actions[role],
						Role:          role,
						FixtureID:     r.fixture,
						Status:        FCAFRunFailing,
						FailedCommand: r.failedAt,
					}
					if i < len(tc.causes) {
						step.Cause = tc.causes[i]
					}
					if i < len(tc.verdicts) {
						step.Verdict = tc.verdicts[i]
					}
					if i < len(tc.passed) && tc.passed[i] {
						step.Status = FCAFRunOK
					}
					steps = append(steps, step)
				}
			}
			attachFCAFRun(t, f.app, f.selection.Organization.Id, f.complete, "run",
				map[string]any{
					"summary": map[string]any{"pass": 1},
					"role_outcomes": FCAFRoleOutcomes{
						WalletPrefix: f.prefix,
						Roles:        []FCAFRoleOutcome{outcome},
						Steps:        steps,
					},
				})

			byRole, _ := f.coverage(t, nil)
			run := byRole[role].Run
			require.NotNil(t, run)
			assert.Equal(t, tc.status, run.Status)
			assert.Equal(t, tc.verdict, run.Verdict)
			assert.Equal(t, tc.verdict, byRole[role].Verdict)
			assert.Equal(t, tc.failedFixtures, run.FailedFixtures)
			assert.Equal(t, tc.finding, run.FindingFixtures)
			assert.Equal(t, len(tc.finding), run.FindingSteps)
			unjudged := tc.unjudged
			if unjudged == nil {
				unjudged = []string{}
			}
			assert.Equal(t, unjudged, run.UnjudgedFixtures)
			assert.Equal(t, len(tc.unjudged), run.UnjudgedSteps)
			assert.Equal(t, tc.failedCommand, run.FailedCommand)
			assert.Equal(t, tc.falsePass, run.FalsePassSteps)
			assert.Equal(t, len(tc.requests), run.StepsRun)
			// The first broken request, else the first finding, else the
			// first unjudged one.
			fixture := cmp.Or(
				slices.Concat(tc.failedFixtures, tc.finding, tc.unjudged, []string{"s#one"})...,
			)
			assert.Equal(t, fixture, run.FixtureID)
			if tc.status == FCAFRunUnjudged {
				assert.Equal(t, FCAFReadinessCannotJudge, byRole[role].Readiness)
				assert.Equal(t, len(tc.unjudged), byRole[role].ReadinessDetail.UnjudgedSteps)
				assert.NotEmpty(t, byRole[role].ReadinessDetail.RunURL)
			}

			fixes, _, err := FCAFFixCoverage(f.app, f.selection, f.scope, nil, time.Now())
			require.NoError(t, err)
			fixed := slices.ContainsFunc(fixes, func(entry FCAFRoleCoverage) bool {
				return entry.Role == role && entry.Fix
			})
			assert.Equal(t, tc.status == FCAFRunFailing, fixed)
		})
	}
}

// A jwt-proof run's failures in the suite's scenarios that kept key
// attestation never make an action broken; the list of any other run, and an
// unknown scenario in it, are ignored.
func TestFCAFCoverageIgnoresFailuresOfKeyAttestationScenarios(t *testing.T) {
	const role, tap = "fcaf-issue-pid", `Tap on "Accept"`
	const suiteScenario = "fcaf-wallet-solution-relying-party-callback-redirect"
	for name, tc := range map[string]struct {
		issuer   string
		scenario string
		passed   int
		status   string
	}{
		"with another passing step": {"jwt-proof", suiteScenario, 1, FCAFRunOK},
		"alone":                     {"jwt-proof", suiteScenario, 0, FCAFRunNotRun},
		"of a key-attestation run":  {"key-attestation", suiteScenario, 1, FCAFRunFailing},
		"of an unknown scenario":    {"jwt-proof", "key-attestation", 1, FCAFRunFailing},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFCAFRunFixture(t)
			outcome := f.outcome(role, FCAFRunFailing)
			outcome.OK = tc.passed
			outcome.FailedCommand = tap
			outcome.FixtureID = tc.scenario + ".yaml#one"
			steps := []FCAFStepOutcome{{
				Action:        f.actions[role],
				Role:          role,
				FixtureID:     tc.scenario + ".yaml#one",
				Status:        FCAFRunFailing,
				FailedCommand: tap,
			}}
			if tc.passed > 0 {
				steps = append(steps, FCAFStepOutcome{
					Action:    f.actions[role],
					Role:      role,
					FixtureID: "other.yaml#one",
					Status:    FCAFRunOK,
				})
			}
			attachFCAFRun(t, f.app, f.selection.Organization.Id, f.complete, "run",
				map[string]any{
					"summary":                   map[string]any{"pass": 1},
					"credential_issuer":         tc.issuer,
					"key_attestation_scenarios": []string{tc.scenario},
					"role_outcomes": FCAFRoleOutcomes{
						WalletPrefix: f.prefix,
						Roles:        []FCAFRoleOutcome{outcome},
						Steps:        steps,
					},
				})

			byRole, _ := f.coverage(t, nil)
			run := byRole[role].Run
			require.NotNil(t, run)
			assert.Equal(t, tc.status, run.Status)
			failing := tc.status == FCAFRunFailing
			if failing {
				assert.Equal(t, 1, run.FailedSteps)
				assert.Equal(t, []string{tc.scenario + "#one"}, run.FailedFixtures)
				assert.Equal(t, tc.passed+1, run.StepsRun)
			} else {
				assert.Zero(t, run.FailedSteps)
				assert.Empty(t, run.FailedFixtures)
				assert.Equal(t, tc.passed, run.StepsRun)
				assert.NotEqual(t, FCAFReadinessBroken, byRole[role].Readiness)
			}

			fixes, _, err := FCAFFixCoverage(f.app, f.selection, f.scope, nil, time.Now())
			require.NoError(t, err)
			assert.Equal(t, failing, slices.ContainsFunc(fixes, func(entry FCAFRoleCoverage) bool {
				return entry.Role == role && entry.Fix
			}))
		})
	}
}

func TestFCAFRoleRunJudgeBoundsFailedTests(t *testing.T) {
	tests := make([]string, 30)
	statuses := map[string]string{}
	for i := range tests {
		tests[i] = fmt.Sprintf("T%02d", i)
		statuses[tests[i]] = "failed"
	}
	run := FCAFRoleRun{Status: FCAFRunOK}
	run.judge(tests, statuses)
	assert.Equal(t, FCAFVerdictFinding, run.Verdict)
	assert.Len(t, run.FailedTests, MaxFCAFFailedTests)
	assert.Equal(t, 30, run.TestsRun)
	assert.Equal(t, 30, run.TestsFailed)
}

// TestFCAFCoverageReadsOnlyTheNewestResults pins that coverage reads only
// the fcafRunScanLimit newest results, asking Temporal about each at most
// once: a finished run older than them is not read.
func TestFCAFCoverageReadsOnlyTheNewestResults(t *testing.T) {
	f := newFCAFRunFixture(t)
	orgID := f.selection.Organization.Id
	attachFCAFRun(t, f.app, orgID, f.complete, "old", f.report(7, f.prefix,
		f.outcome("fcaf-issue-pid", FCAFRunOK),
	))
	for i := range fcafRunScanLimit {
		attachFCAFRun(t, f.app, orgID, f.subset, fmt.Sprintf("running-%d", i), nil)
	}
	asked := map[string]int{}
	byRole, lastRun := f.coverage(t, func(workflowID, _ string) (FCAFRunState, error) {
		asked[workflowID]++
		return FCAFRunState{Status: "running"}, nil
	})
	assert.Nil(t, lastRun)
	assert.Nil(t, byRole["fcaf-issue-pid"].Run)
	assert.Len(t, asked, fcafRunScanLimit)
	for workflowID, count := range asked {
		assert.Equal(t, 1, count, workflowID)
	}
}

// TestFCAFPipelineName pins the record names: the complete one, and a
// subset's named by its set of scenarios whatever their order.
func TestFCAFPipelineName(t *testing.T) {
	complete := FCAFPipelineName("org/wallet", nil)
	assert.Equal(t, "FCAF relying-party validation - org/wallet", complete)
	subset := FCAFPipelineName("org/wallet", []string{"b.yaml", "a.yaml"})
	assert.Regexp(t, `^`+regexp.QuoteMeta(complete)+` - scenarios [0-9a-f]{8}$`, subset)
	assert.Equal(t, subset, FCAFPipelineName("org/wallet", []string{"a.yaml", "b.yaml"}))
	assert.NotEqual(t, subset, FCAFPipelineName("org/wallet", []string{"a.yaml", "c.yaml"}))
	sum := sha256.Sum256([]byte("a.yaml\nb.yaml"))
	assert.Equal(t, complete+" - scenarios "+hex.EncodeToString(sum[:4]), subset)
}

// TestFCAFCoverageMatchesRunsByActionPath reads back a run of the caller's
// actions on another organization's published wallet: they live under the
// wallet owner's path with a suffix (the owner has actions of the same
// names), and coverage matches the run's outcomes by that path.
func TestFCAFCoverageMatchesRunsByActionPath(t *testing.T) {
	app, request, namespace := authoringFixture(t)
	owner, err := app.FindFirstRecordByData("organizations", "name", "userB's organization")
	require.NoError(t, err)
	wallets, err := app.FindCollectionByNameOrId("wallets")
	require.NoError(t, err)
	wallet := core.NewRecord(wallets)
	wallet.Set("owner", owner.Id)
	wallet.Set("name", "Published FCAF wallet")
	wallet.Set("published", true)
	require.NoError(t, app.Save(wallet))
	scope := fcafTestScope(t)
	ownersPath := saveFCAFRunAction(t, app, owner.Id, wallet.Id, scope, "fcaf-issue-pid")
	selection, err := SelectWallet(
		app,
		namespace,
		request.Actor,
		owner.GetString("canonified_name")+"/"+wallet.GetString("canonified_name"),
	)
	require.NoError(t, err)
	f := fcafRunFixtureOf(t, app, selection, namespace)
	require.NotEqual(t, ownersPath, f.actions["fcaf-issue-pid"])
	require.Equal(t, path.Dir(ownersPath), path.Dir(f.actions["fcaf-issue-pid"]))
	require.NotEqual(t, "fcaf-issue-pid", path.Base(f.actions["fcaf-issue-pid"]))

	attachFCAFRun(t, app, selection.Organization.Id, f.complete, "foreign", f.report(3, f.prefix,
		f.outcome("fcaf-issue-pid", FCAFRunFailing),
		// The owner's action of the same role is not the caller's.
		FCAFRoleOutcome{Action: ownersPath, Role: "fcaf-issue-pid", Status: FCAFRunOK, OK: 1},
	))
	byRole, lastRun := f.coverage(t, nil)
	require.NotNil(t, lastRun)
	require.Equal(t, f.actions["fcaf-issue-pid"], byRole["fcaf-issue-pid"].Action)
	require.NotNil(t, byRole["fcaf-issue-pid"].Run)
	assert.Equal(t, FCAFRunFailing, byRole["fcaf-issue-pid"].Run.Status)
	assert.Nil(t, byRole["fcaf-reset-and-onboard"].Run)
}

func TestFCAFWrittenActions(t *testing.T) {
	assert.Equal(t, map[string]string{"a": "o/w/a", "b": "o/w/b-1"}, FCAFWrittenActions(
		[]FCAFRoleCoverage{
			{Role: "a", Status: FCAFCurrent, Action: "o/w/a"},
			{Role: "b", Status: FCAFIncomplete, Action: "o/w/b-1"},
			{Role: "c", Status: FCAFStale, Action: "o/w/c"},
			{Role: "d", Status: FCAFMissing},
			{Role: "e", Status: FCAFUnmanaged, Action: "o/w/e"},
		},
	))
}

// TestFCAFCoverageReadiness pins the readiness of a run's roles: a broken
// action names every scenario it broke in (past the fixture cap) by its
// readable name and no fixture ID, an action that went through is ready, a
// finding included, an incomplete one counts its checked kinds of request,
// and a fix session fixes exactly the broken roles.
func TestFCAFCoverageReadiness(t *testing.T) {
	f := newFCAFRunFixture(t)
	const broken, tap = "fcaf-engagement-haip-vp", `Tap on "Share"`
	names, err := f.scope.Contract.ScenarioNames(f.scope.Root, f.scope.Suite)
	require.NoError(t, err)
	bases := slices.Sorted(maps.Keys(names))
	require.Greater(t, len(bases), MaxFCAFFailedFixtures+3)
	bases = bases[:MaxFCAFFailedFixtures+3]

	// A role with two kinds of request, replayed on the first only.
	var partly string
	var set []walletroles.Fixture
	for _, role := range fcafSuiteRoles(f.scope) {
		if _, saved := f.actions[role.Name]; saved || role.Injected != "" ||
			len(role.Parameters) == 0 {
			continue
		}
		set, err = f.scope.Contract.AuthoringSet(f.scope.Root, f.scope.Suite, role.Name)
		require.NoError(t, err)
		if len(set) >= 2 {
			partly = role.Name
			break
		}
	}
	require.NotEmpty(t, partly, "a role whose authoring set has two kinds of request")
	f.actions[partly] = saveFCAFRunAction(t, f.app, f.selection.Organization.Id,
		f.selection.Wallet.Id, f.scope, partly)
	record, err := f.app.FindFirstRecordByData("wallet_actions", "name", partly)
	require.NoError(t, err)
	role, _ := f.scope.Contract.Role(partly)
	record.Set("authoring_provenance", Provenance{
		FCAFRole:       partly,
		FCAFRoleSHA256: role.SHA256(),
		FCAFReplays: []FCAFReplay{
			{Fixture: set[0].ID, Class: set[0].Class, Status: FCAFReplayPassed},
		},
	})
	require.NoError(t, f.app.Save(record))
	time.Sleep(5 * time.Millisecond)

	steps := make([]FCAFStepOutcome, 0, len(bases)+2)
	for _, base := range bases {
		steps = append(steps, FCAFStepOutcome{
			Action: f.actions[broken], Role: broken, FixtureID: base + ".yaml#present",
			Status: FCAFRunFailing, FailedCommand: tap,
		})
	}
	for range 2 {
		steps = append(steps, FCAFStepOutcome{
			Action: f.actions[broken], Role: broken, FixtureID: bases[0] + ".yaml#again",
			Status: FCAFRunOK,
		})
	}
	failing := f.outcome(broken, FCAFRunFailing, len(bases))
	failing.OK, failing.FailedCommand = 2, tap
	attachFCAFRun(t, f.app, f.selection.Organization.Id, f.complete, "readiness",
		map[string]any{
			"summary": map[string]any{"pass": 3},
			"role_outcomes": FCAFRoleOutcomes{
				WalletPrefix: f.prefix,
				Roles: []FCAFRoleOutcome{
					f.outcome("fcaf-reset-and-onboard", FCAFRunOK),
					f.outcome("fcaf-issue-pid", FCAFRunFinding),
					failing,
				},
				Steps: steps,
			},
		})
	result, err := f.app.FindFirstRecordByData("pipeline_results", "workflow_id", "readiness")
	require.NoError(t, err)
	runDate := result.GetDateTime("created").Time().UTC().Format(time.RFC3339)

	byRole, lastRun := f.coverage(t, nil)
	readable := make([]string, len(bases))
	for i, base := range bases {
		readable[i] = names[base]
	}
	assert.Equal(t, FCAFReadinessBroken, byRole[broken].Readiness)
	assert.Len(t, byRole[broken].Run.FailedFixtures, MaxFCAFFailedFixtures)
	assert.Equal(t, FCAFReadinessDetail{
		FailedCommand: tap,
		BrokenSteps:   len(bases),
		StepsRun:      len(bases) + 2,
		Scenarios:     readable,
		RunURL:        lastRun.RunURL,
		RunDate:       runDate,
	}, byRole[broken].ReadinessDetail)
	for name, stepsRun := range map[string]int{"fcaf-reset-and-onboard": 1, "fcaf-issue-pid": 0} {
		assert.Equal(t, FCAFReadinessReady, byRole[name].Readiness, name)
		assert.Equal(t, FCAFReadinessDetail{
			StepsRun:  stepsRun,
			Scenarios: []string{}, RunURL: lastRun.RunURL, RunDate: runDate,
		}, byRole[name].ReadinessDetail, name)
	}
	assert.Equal(t, FCAFReadinessPartlyChecked, byRole[partly].Readiness)
	assert.Equal(t, FCAFReadinessDetail{
		Scenarios: []string{}, CheckedKinds: 1, TotalKinds: len(set),
	}, byRole[partly].ReadinessDetail)
	assert.Equal(t, FCAFReadinessToWrite, byRole["fcaf-expect-request-rejected"].Readiness)

	sample := map[string]any{}
	for _, name := range []string{broken, "fcaf-reset-and-onboard", partly} {
		data, err := json.Marshal(byRole[name].ReadinessDetail)
		require.NoError(t, err)
		assert.NotContains(t, string(data), "#", "no fixture ID in the readiness of %s", name)
		sample[name] = map[string]any{
			"readiness":        byRole[name].Readiness,
			"readiness_detail": byRole[name].ReadinessDetail,
		}
	}
	data, err := json.MarshalIndent(sample, "", "  ")
	require.NoError(t, err)
	t.Logf("readiness of three roles:\n%s", data)

	// The short scenario name the webapp shows finds the same readable name.
	short := strings.TrimPrefix(bases[0], "fcaf-wallet-solution-relying-party-")
	name, known := fcafScenarioNames(names, f.scope.Suite)(short)
	assert.True(t, known)
	assert.Equal(t, names[bases[0]], name)

	fixes, _, err := FCAFFixCoverage(f.app, f.selection, f.scope, nil, time.Now())
	require.NoError(t, err)
	for _, entry := range fixes {
		assert.Equal(t, entry.Readiness == FCAFReadinessBroken, entry.Fix, entry.Role)
	}
}
