// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package actionauthor

import (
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
	"github.com/forkbombeu/credimi/pkg/workflowengine/maestroflow"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"
	"github.com/pocketbase/pocketbase/tools/filesystem"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Reports keep the values of the code that wrote them: older ones lack a not-run reason, and a
// renamed value must not reach the coverage sheet.
func TestStoredStepOutcomeKeepsKnownValues(t *testing.T) {
	for _, tc := range []struct {
		name         string
		stored, want FCAFStepOutcome
	}{
		{
			name: "current values stay",
			stored: FCAFStepOutcome{
				Status: FCAFRunNotRun, NotRunReason: FCAFNotRunEarlierAction, Wallet: "silent",
			},
			want: FCAFStepOutcome{
				Status: FCAFRunNotRun, NotRunReason: FCAFNotRunEarlierAction, Wallet: "silent",
			},
		},
		{
			name:   "older report without a reason",
			stored: FCAFStepOutcome{Status: FCAFRunNotRun},
			want:   FCAFStepOutcome{Status: FCAFRunNotRun},
		},
		{
			name:   "unknown values",
			stored: FCAFStepOutcome{Status: "skipped", NotRunReason: "gone", Wallet: "refused"},
			want:   FCAFStepOutcome{Status: FCAFRunNotRun},
		},
		{
			name:   "a reason only for a step that did not run",
			stored: FCAFStepOutcome{Status: FCAFRunFailing, NotRunReason: FCAFNotRunNotReached},
			want:   FCAFStepOutcome{Status: FCAFRunFailing},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.stored
			got.keepKnownValues()
			assert.Equal(t, tc.want, got)
		})
	}
}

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

// label is the top-level row of the runFlow block of action id
// (fcafRunPrefix + id) in a composed flow's report.
func label(id, status string) maestroflow.Command {
	return maestroflow.Command{
		Description: pipeline.ActionFlowLabelPrefix + fcafRunPrefix + id,
		Status:      status,
	}
}

// failedFlow is the report of a flow that failed at command, after rows.
func failedFlow(command string, rows ...maestroflow.Command) *maestroflow.Report {
	return &maestroflow.Report{Commands: rows, FailedCommand: command}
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
	flow := failedFlow(
		`Tap on "Accept"`,
		label("fcaf-reset-and-onboard", maestroflow.StatusCompleted),
		maestroflow.Command{
			Description: `Launch app "eu.wallet"`,
			Status:      maestroflow.StatusCompleted,
			Depth:       1,
		},
		label("fcaf-issue-pid", maestroflow.StatusFailed),
		maestroflow.Command{
			Description: `Tap on "Accept"`,
			Status:      maestroflow.StatusFailed,
			Depth:       1,
		},
	)
	results := map[string]FCAFStepResult{
		"onboard-reference-wallet": {Completed: true},
		"haip-vp-12345678-create":  {Completed: true},
		"haip-vp-12345678-present": {
			Failed: true,
			Code:   errorcodes.MobileAutomationStepError,
			Flow:   flow,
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
	outcomes := FCAFRoleOutcomesOf(definition, results, scenarios, roleOf)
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
			Status: FCAFRunFailing, FailedCommand: `Tap on "Accept"`,
		},
		{
			StepID: "haip-vp-12345678-present", Action: fcafRunPrefix + "fcaf-engagement-haip-vp",
			Role: "fcaf-engagement-haip-vp", FixtureID: "fcaf-haip-vp.yaml#present",
			Status: FCAFRunNotRun, NotRunReason: FCAFNotRunEarlierAction,
		},
		{
			StepID: "haip-vp-12345678-present", Action: fcafRunPrefix + "fcaf-share",
			Role: "fcaf-z-share", FixtureID: "fcaf-haip-vp.yaml#present", Status: FCAFRunNotRun,
			NotRunReason: FCAFNotRunEarlierAction,
		},
		{
			StepID: "dc-api-abcdef01-present", Action: fcafRunPrefix + "fcaf-share",
			Role: "fcaf-z-share", FixtureID: "fcaf-dc-api.yaml#present", Status: FCAFRunNotRun,
			NotRunReason: FCAFNotRunNotReached,
		},
		{
			StepID: "dc-api-abcdef01-again", Action: fcafRunPrefix + "fcaf-engagement-haip-vp",
			Role: "fcaf-engagement-haip-vp", FixtureID: "fcaf-dc-api.yaml#again",
			Status: FCAFRunNotRun, NotRunReason: FCAFNotRunNoMaestroCommand,
		},
	}, outcomes.Steps)
}

// sessionSteps are the http-request steps that create Capture session id
// and read it back (id-fetch).
func sessionSteps(id string) []pipeline.StepDefinition {
	return []pipeline.StepDefinition{
		{StepSpec: pipeline.StepSpec{ID: id, Use: httpRequestUse}},
		{StepSpec: pipeline.StepSpec{
			ID:  id + "-fetch",
			Use: httpRequestUse,
			With: pipeline.StepInputs{Payload: map[string]any{
				"method": "GET",
				"url":    "https://capture.test/openid4vp/sessions/${{ " + id + ".outputs.body.session_id }}",
			}},
		}},
	}
}

// opensSession is the payload of a step running action with a deeplink to
// the Capture session id.
func opensSession(action, id string) map[string]any {
	return map[string]any{
		"action_id":  fcafRunPrefix + action,
		"parameters": map[string]any{"deeplink": "${{ " + id + ".outputs.body.deeplink }}"},
	}
}

// verifierSession is the read-back of a Capture verifier session in status.
func verifierSession(status string) FCAFStepResult {
	return FCAFStepResult{Completed: true, Output: map[string]any{"body": map[string]any{
		"session_id":       "s",
		"status":           status,
		"request_delivery": "by_reference",
	}}}
}

// TestFCAFRoleOutcomesOfRecordsTheWallet pins the facts of each action: its
// failed command, whether it stopped at an openLink no app handles, and
// what Capture recorded the wallet doing with the session its parameters
// open, as Capture describes it; empty without a read-back.
func TestFCAFRoleOutcomesOfRecordsTheWallet(t *testing.T) {
	definition := &pipeline.WorkflowDefinition{Steps: slices.Concat(
		sessionSteps("silent"),
		sessionSteps("unhandled"),
		sessionSteps("validated"),
		sessionSteps("lost"),
		[]pipeline.StepDefinition{
			fcafRunStep("tap", "", opensSession("fcaf-share", "silent")),
			fcafRunStep("link", "", opensSession("fcaf-engagement-haip-vp", "unhandled")),
			fcafRunStep("shared", "", opensSession("fcaf-share", "validated")),
			fcafRunStep("unread", "", opensSession("fcaf-share", "lost")),
			fcafRunStep("plain", "", map[string]any{"action_id": fcafRunPrefix + "fcaf-issue-pid"}),
		},
	)}
	maestroFailure := func(flow *maestroflow.Report) FCAFStepResult {
		return FCAFStepResult{Failed: true, Code: errorcodes.MobileAutomationStepError, Flow: flow}
	}
	results := map[string]FCAFStepResult{
		"silent-fetch":    verifierSession("request_retrieved"),
		"unhandled-fetch": verifierSession("created"),
		"validated-fetch": verifierSession("presentation_validated"),
		"lost-fetch":      {Failed: true, Code: "CRE101"},
		"tap":             maestroFailure(failedFlow(`Tap on "Share"`)),
		"link": maestroFailure(&maestroflow.Report{UnhandledLink: &maestroflow.UnhandledLink{
			Command:    "Open ${deeplink}",
			Parameters: []string{"deeplink"},
		}}),
		"shared": {Completed: true},
		"unread": maestroFailure(failedFlow(`Tap on "Share"`)),
		"plain":  maestroFailure(failedFlow(`Tap on "Accept"`)),
	}
	outcomes := FCAFRoleOutcomesOf(definition, results, nil, nil)
	require.NotNil(t, outcomes)
	type facts struct {
		status, command string
		unhandled       bool
		wallet          string
	}
	got := map[string]facts{}
	for _, step := range outcomes.Steps {
		got[step.StepID] = facts{step.Status, step.FailedCommand, step.UnhandledLink, step.Wallet}
	}
	assert.Equal(t, map[string]facts{
		"tap":    {FCAFRunFailing, `Tap on "Share"`, false, "silent"},
		"link":   {FCAFRunFailing, "Open ${deeplink}", true, "not_received"},
		"shared": {FCAFRunOK, "", false, "completed"},
		"unread": {FCAFRunFailing, `Tap on "Share"`, false, ""},
		"plain":  {FCAFRunFailing, `Tap on "Accept"`, false, ""},
	}, got)
}

// TestFCAFFlowStop pins where a failed flow stopped from its report: the
// failed command first, else the command of the openLink no app handles.
func TestFCAFFlowStop(t *testing.T) {
	unhandled := &maestroflow.UnhandledLink{
		Command:    "Open ${deeplink}",
		Parameters: []string{"deeplink"},
	}
	type stop struct {
		command string
		ok      bool
	}
	for _, tc := range []struct {
		name string
		flow *maestroflow.Report
		want stop
	}{
		{"failed command", &maestroflow.Report{FailedCommand: `Tap on "Share"`}, stop{`Tap on "Share"`, true}},
		{
			"failed command wins",
			&maestroflow.Report{FailedCommand: `Tap on "Share"`, UnhandledLink: unhandled},
			stop{`Tap on "Share"`, true},
		},
		{"unhandled link only", &maestroflow.Report{UnhandledLink: unhandled}, stop{"Open ${deeplink}", true}},
		{"neither", &maestroflow.Report{}, stop{}},
		{"nil report", nil, stop{}},
	} {
		var got stop
		got.command, got.ok = FCAFFlowStop(tc.flow)
		assert.Equal(t, tc.want, got, tc.name)
	}
}

// TestFCAFUnreachedStepsFromFacts pins which wallet steps' evidence cannot
// judge the wallet: an action that did not run, or that failed while
// Capture recorded no request reaching the wallet; not one that stopped at
// an openLink no app handles (the wallet's own answer). Each unreached step
// names itself and its action's session read-back.
func TestFCAFUnreachedStepsFromFacts(t *testing.T) {
	cases := []struct {
		id      string
		facts   FCAFStepOutcome
		reached bool
	}{
		{
			"not-run",
			FCAFStepOutcome{Status: FCAFRunNotRun, NotRunReason: FCAFNotRunNotReached},
			false,
		},
		{"not-received", FCAFStepOutcome{Status: FCAFRunFailing, Wallet: "not_received"}, false},
		{"completed", FCAFStepOutcome{Status: FCAFRunFailing, Wallet: "completed"}, true},
		{"no-wallet", FCAFStepOutcome{Status: FCAFRunFailing}, false},
		{"unhandled", FCAFStepOutcome{Status: FCAFRunFailing, UnhandledLink: true}, true},
		{"ok", FCAFStepOutcome{Status: FCAFRunOK}, true},
	}
	definition := &pipeline.WorkflowDefinition{}
	outcomes := &FCAFRoleOutcomes{WalletPrefix: fcafRunPrefix}
	want := map[string]string{}
	for _, tc := range cases {
		session := tc.id + "-session"
		definition.Steps = append(definition.Steps, sessionSteps(session)...)
		definition.Steps = append(definition.Steps,
			fcafRunStep(tc.id, "", opensSession("fcaf-share", session)))
		outcome := tc.facts
		outcome.StepID, outcome.Action = tc.id, fcafRunPrefix+"fcaf-share"
		outcomes.Steps = append(outcomes.Steps, outcome)
		if !tc.reached {
			want[tc.id] = tc.id
			want[session+"-fetch"] = tc.id
		}
	}
	assert.Equal(t, want, FCAFUnreachedSteps(definition, outcomes))
}

// The wallet received the request whenever Capture recorded what it did with
// it: every wallet fact but none and not_received.
func TestFCAFWalletReached(t *testing.T) {
	for wallet, reached := range map[string]bool{
		"":             false,
		"not_received": false,
		"silent":       true,
		"declined":     true,
		"completed":    true,
		"issued":       true,
	} {
		assert.Equal(t, reached, FCAFWalletReached(wallet), wallet)
	}
}

func TestFCAFRoleOutcomesOfASingleActionAndAnUnlabeledFlow(t *testing.T) {
	definition := &pipeline.WorkflowDefinition{Steps: []pipeline.StepDefinition{
		fcafRunStep("single", "", map[string]any{"action_id": fcafRunPrefix + "fcaf-share"}),
		fcafRunStep("unlabeled", "", composed("fcaf-issue-pid", "fcaf-share")),
	}}
	failed := FCAFStepResult{
		Failed: true,
		Code:   errorcodes.MobileAutomationStepError,
		Flow:   failedFlow(`Assert that "Shared" is visible`),
	}
	outcomes := FCAFRoleOutcomesOf(
		definition,
		map[string]FCAFStepResult{"single": failed, "unlabeled": failed},
		nil,
		nil,
	)
	require.Len(t, outcomes.Steps, 3)
	// A single action owns its flow's failure.
	assert.Equal(t, FCAFRunFailing, outcomes.Steps[0].Status)
	assert.Equal(t, `Assert that "Shared" is visible`, outcomes.Steps[0].FailedCommand)
	// Without a label nothing says which action failed.
	for _, step := range outcomes.Steps[1:] {
		assert.Equal(t, FCAFRunNotRun, step.Status)
		assert.Equal(t, FCAFNotRunNoMaestroCommand, step.NotRunReason)
		assert.Empty(t, step.FailedCommand)
	}
	assert.Nil(t, FCAFRoleOutcomesOf(&pipeline.WorkflowDefinition{}, nil, nil, nil))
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
	flow := failedFlow(`Assert that "Closed and archived" is visible`,
		label("fcaf-issue-pid", maestroflow.StatusCompleted),
		label("fcaf-share", maestroflow.StatusFailed),
	)
	outcomes := FCAFRoleOutcomesOf(
		definition,
		map[string]FCAFStepResult{
			"present": {Failed: true, Code: errorcodes.CommandExecutionFailed, Flow: flow},
			// The runner could not run the flow at all: no failed command.
			"unreachable": {
				Failed: true,
				Code:   errorcodes.CommandExecutionFailed,
				Flow:   &maestroflow.Report{},
			},
		},
		nil,
		nil,
	)
	require.Len(t, outcomes.Steps, 3)
	assert.Equal(t, FCAFRunOK, outcomes.Steps[0].Status)
	assert.Equal(t, FCAFRunFailing, outcomes.Steps[1].Status)
	assert.Equal(t, `Assert that "Closed and archived" is visible`, outcomes.Steps[1].FailedCommand)
	assert.Equal(t, FCAFRunNotRun, outcomes.Steps[2].Status)
	assert.Equal(t, FCAFNotRunNoMaestroCommand, outcomes.Steps[2].NotRunReason)
}

// TestFCAFRoleOutcomesOfAStepFailureWithoutAFailedCommand pins why a failed
// step's action did not run when the failure names no Maestro command of
// its own: a CRE315 without a FAILED Maestro command (an activity timeout, a
// lost result) or another code, and a lost device whatever its flow says.
func TestFCAFRoleOutcomesOfAStepFailureWithoutAFailedCommand(t *testing.T) {
	definition := &pipeline.WorkflowDefinition{Steps: []pipeline.StepDefinition{
		fcafRunStep("single", "", map[string]any{"action_id": fcafRunPrefix + "fcaf-share"}),
	}}
	for name, tc := range map[string]struct {
		result FCAFStepResult
		reason string
	}{
		"no flow report": {
			FCAFStepResult{Failed: true, Code: errorcodes.MobileAutomationStepError},
			FCAFNotRunNoMaestroCommand,
		},
		"not a Maestro error": {
			FCAFStepResult{Failed: true, Code: "CRE228", Flow: failedFlow(`Tap on "Share"`)},
			FCAFNotRunNoMaestroCommand,
		},
		"device disconnected": {
			FCAFStepResult{
				Failed: true,
				Code:   errorcodes.MobileDeviceDisconnected,
				Flow:   failedFlow(`Tap on "Share"`),
			},
			FCAFNotRunDeviceDisconnected,
		},
	} {
		outcomes := FCAFRoleOutcomesOf(
			definition, map[string]FCAFStepResult{"single": tc.result}, nil, nil)
		require.Len(t, outcomes.Steps, 1, name)
		assert.Equal(t, FCAFRunNotRun, outcomes.Steps[0].Status, name)
		assert.Equal(t, tc.reason, outcomes.Steps[0].NotRunReason, name)
		assert.Empty(t, outcomes.Steps[0].FailedCommand, name)
	}
}

// TestFCAFRoleOutcomesOfARepeatedAction pins that a composed flow running an
// action twice blames the run of it that failed: the labels completed before
// the failed one count the actions that ran.
func TestFCAFRoleOutcomesOfARepeatedAction(t *testing.T) {
	definition := &pipeline.WorkflowDefinition{Steps: []pipeline.StepDefinition{
		fcafRunStep("present", "", composed("fcaf-issue-pid", "fcaf-issue-pid", "fcaf-share")),
	}}
	flow := failedFlow(`Tap on "Accept"`,
		label("fcaf-issue-pid", maestroflow.StatusCompleted),
		label("fcaf-issue-pid", maestroflow.StatusFailed),
	)
	outcomes := FCAFRoleOutcomesOf(definition, map[string]FCAFStepResult{"present": {
		Failed: true,
		Code:   errorcodes.MobileAutomationStepError,
		Flow:   flow,
	}}, nil, nil)
	require.NotNil(t, outcomes)
	statuses := make([]string, 0, len(outcomes.Steps))
	for _, step := range outcomes.Steps {
		statuses = append(statuses, step.Status)
	}
	assert.Equal(t, []string{FCAFRunOK, FCAFRunFailing, FCAFRunNotRun}, statuses)
	assert.Equal(t, `Tap on "Accept"`, outcomes.Steps[1].FailedCommand)
	assert.Equal(t, FCAFNotRunEarlierAction, outcomes.Steps[2].NotRunReason)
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
	}, nil)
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

// outcome is how the fixture's action of role did, as the steps a report
// stores: one step that completed (ok), counts[0] failing steps (default 1)
// or one step that did not run (not_run, not_reached).
func (f fcafRunFixture) outcome(role, status string, counts ...int) []FCAFStepOutcome {
	step := FCAFStepOutcome{Action: f.actions[role], Role: role, Status: status}
	switch status {
	case FCAFRunOK:
	case FCAFRunFailing:
		n := 1
		if len(counts) > 0 {
			n = counts[0]
		}
		steps := make([]FCAFStepOutcome, n)
		for i := range steps {
			steps[i] = step
		}
		return steps
	default:
		step.Status, step.NotRunReason = FCAFRunNotRun, FCAFNotRunNotReached
	}
	return []FCAFStepOutcome{step}
}

// runDate is the RFC 3339 created time of the fixture's run workflowID.
func (f fcafRunFixture) runDate(t *testing.T, workflowID string) string {
	t.Helper()
	result, err := f.app.FindFirstRecordByData("pipeline_results", "workflow_id", workflowID)
	require.NoError(t, err)
	return result.GetDateTime("created").Time().UTC().Format(time.RFC3339)
}

// failingAt sets the failed command and fixture of the failing steps.
func failingAt(steps []FCAFStepOutcome, command, fixture string) []FCAFStepOutcome {
	for i := range steps {
		if steps[i].Status == FCAFRunFailing {
			steps[i].FailedCommand, steps[i].FixtureID = command, fixture
		}
	}
	return steps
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

func (f fcafRunFixture) report(pass int, prefix string, outcomes ...[]FCAFStepOutcome) any {
	return map[string]any{
		"summary": map[string]any{"pass": pass, "fail": 2, "blocked": 1},
		"role_outcomes": FCAFRoleOutcomes{
			WalletPrefix: prefix,
			Steps:        append([]FCAFStepOutcome{}, slices.Concat(outcomes...)...),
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
	attachFCAFRun(t, f.app, orgID, f.complete, "own", f.report(
		7,
		f.prefix,
		f.outcome("fcaf-reset-and-onboard", FCAFRunOK),
		failingAt(
			f.outcome("fcaf-issue-pid", FCAFRunFailing, 2),
			`Tap on "Accept"`,
			"f.yaml#present",
		),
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
	failing := FCAFRunStep{
		TestIDs:       []string{},
		FixtureID:     "f#present",
		Scenario:      "f",
		Status:        FCAFRunFailing,
		FailedCommand: `Tap on "Accept"`,
	}
	assert.Equal(t, FCAFRoleRun{
		Status:       FCAFRunFailing,
		StepsFailing: 2,
		Steps:        []FCAFRunStep{failing, failing},
		RunURL:       lastRun.RunURL,
		RunDate:      f.runDate(t, "own"),
	}, *byRole["fcaf-issue-pid"].Run)
	assert.Equal(t, FCAFStateFailed, byRole["fcaf-issue-pid"].State)
	assert.Equal(t, FCAFCurrent, byRole["fcaf-issue-pid"].Status)
	assert.Equal(t, FCAFStateCompleted, byRole["fcaf-reset-and-onboard"].State)
	assert.Nil(t, byRole["fcaf-engagement-haip-vp"].Run)
	assert.Equal(t, FCAFStateNotRun, byRole["fcaf-engagement-haip-vp"].State)
	assert.Nil(t, byRole["fcaf-expect-request-rejected"].Run, "a role without an action")
	assert.Equal(t, FCAFStateToWrite, byRole["fcaf-expect-request-rejected"].State)
}

// TestFCAFFixScopeOfAFailedRole pins the fixtures a fix session fixes: the
// contract fixtures of the role's failing steps in the last run, also those
// outside its authoring set, once each; and that a fix session saves only
// its roles.
func TestFCAFFixScopeOfAFailedRole(t *testing.T) {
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
			Steps: slices.Concat(
				f.outcome("fcaf-reset-and-onboard", FCAFRunOK),
				f.outcome("fcaf-issue-pid", FCAFRunOK),
				[]FCAFStepOutcome{
					step(FCAFRunOK, strings.Replace(set[0].ID, "#", ".yaml#", 1)),
					step(FCAFRunFailing, reported),
					step(FCAFRunFailing, reported),
					step(FCAFRunFailing, ""),
				},
			),
		},
	})

	byRole, _ := f.coverage(t, nil)
	assert.Equal(t, FCAFStateFailed, byRole[role].State)
	assert.Equal(t, []string{extra.ID}, byRole[role].Run.FailedFixtures())
	assert.Equal(
		t,
		[]string{},
		byRole["fcaf-issue-pid"].Run.FailedFixtures(),
		"a role that completed",
	)

	fixScope := *f.scope
	fixScope.Fix = map[string][]string{role: byRole[role].Run.FailedFixtures()}
	// A fix session saves only its roles; other sessions enforce nothing.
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
				Code: errorcodes.MobileAutomationStepError,
				Flow: failedFlow(`Launch app "eu.wallet"`),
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
		Status:       FCAFRunFailing,
		StepsFailing: 1,
		Steps: []FCAFRunStep{{
			TestIDs:       []string{},
			Status:        FCAFRunFailing,
			FailedCommand: `Launch app "eu.wallet"`,
		}},
		RunURL:  lastRun.RunURL,
		RunDate: f.runDate(t, "prelude-failed"),
	}, *byRole["fcaf-reset-and-onboard"].Run)
	assert.Equal(t, FCAFStateFailed, byRole["fcaf-reset-and-onboard"].State)
	for name, role := range byRole {
		switch {
		case name == "fcaf-reset-and-onboard":
		case role.Action == "":
			assert.Nil(t, role.Run, name)
		default:
			require.NotNil(t, role.Run, name)
			assert.Equal(t, FCAFRunNotRun, role.Run.Status, name)
			assert.Equal(t, []FCAFRunStep{}, role.Run.Steps, name)
			assert.Equal(t, FCAFStateNotRun, role.State, name, "a role the run did not cover")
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
				Code: errorcodes.MobileDeviceDisconnected,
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
	assert.Equal(t, []FCAFRunStep{}, reset.Steps)
	assert.Equal(t, FCAFStateNotRun, byRole["fcaf-reset-and-onboard"].State)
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
	assert.False(t, lastRun.Summary.Subset)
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
	assert.True(t, lastRun.Summary.Subset)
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

func TestFCAFCoverageMapsOnlyTheExactActionFixture(t *testing.T) {
	f := newFCAFRunFixture(t)
	const role = "fcaf-present-claims-union"
	const fixture = "fcaf-wallet-solution-relying-party-dcql-claims-union.yaml#present-union"
	f.actions[role] = saveFCAFRunAction(
		t,
		f.app,
		f.selection.Organization.Id,
		f.selection.Wallet.Id,
		f.scope,
		role,
	)
	attachFCAFRun(
		t,
		f.app,
		f.selection.Organization.Id,
		f.complete,
		"related",
		f.report(1, f.prefix,
			failingAt(f.outcome(role, FCAFRunFailing), "Share", fixture),
			failingAt(f.outcome(role, FCAFRunFailing), "Share", fixture+"-other"),
			failingAt(f.outcome("fcaf-issue-pid", FCAFRunFailing), "Accept", fixture),
		),
	)
	roles, _ := f.coverage(t, nil)
	steps := roles[role].Run.Steps
	require.Len(t, steps, 2)
	assert.Equal(t, []string{"WS_RP_IA_MainInteraction__014"}, steps[0].TestIDs)
	assert.Equal(t, []string{}, steps[1].TestIDs)
	assert.Equal(t, []string{}, roles["fcaf-issue-pid"].Run.Steps[0].TestIDs)
}

// TestFCAFCoverageRerunsTheScenariosOfRolesSavedSinceTheirFailingRun pins
// the re-run list: every scenario of every broken step, uncapped, once each
// and sorted, of the failing actions saved since the run that gave their
// outcome; failing actions not saved since and passing ones add nothing, and
// without a save the list is empty, never nil.
func TestFCAFCoverageRerunsTheScenariosOfRolesSavedSinceTheirFailingRun(t *testing.T) {
	f := newFCAFRunFixture(t)
	const haip, pid, reset = "fcaf-engagement-haip-vp", "fcaf-issue-pid", "fcaf-reset-and-onboard"
	const scenarios, steps = 34, 40
	require.Greater(t, steps, MaxFCAFRunSteps)
	scenario := func(i int) string {
		return fmt.Sprintf("fcaf-wallet-solution-relying-party-s%02d", i%scenarios+1)
	}
	broken := make([]FCAFStepOutcome, 0, steps)
	for i := range steps {
		// Scenarios in descending order, so the list must be sorted.
		broken = append(broken, failingAt(f.outcome(haip, FCAFRunFailing),
			`Tap on "Share"`, scenario(2*scenarios-1-i)+".yaml#x")...)
	}
	attachFCAFRun(t, f.app, f.selection.Organization.Id, f.complete, "rerun", f.report(1, f.prefix,
		f.outcome(reset, FCAFRunOK),
		failingAt(f.outcome(pid, FCAFRunFailing), `Tap on "Accept"`,
			"fcaf-wallet-solution-relying-party-pid.yaml#x"),
		broken,
	))

	_, lastRun := f.coverage(t, nil)
	require.NotNil(t, lastRun)
	assert.NotNil(t, lastRun.RerunScenarios)
	assert.Empty(t, lastRun.RerunScenarios, "no action was saved since the run")
	assert.Equal(t, []string{}, lastRun.RerunActions)

	time.Sleep(5 * time.Millisecond)
	for _, role := range []string{haip, reset} {
		record, err := f.app.FindFirstRecordByData("wallet_actions", "name", role)
		require.NoError(t, err)
		saved := savedProvenance(record)
		saved.SavedAt = time.Now().UTC().Format(time.RFC3339Nano)
		record.Set("authoring_provenance", saved)
		require.NoError(t, f.app.Save(record))
	}
	_, lastRun = f.coverage(t, nil)
	want := make([]FCAFRerunScenario, scenarios)
	for i := range want {
		want[i] = FCAFRerunScenario{File: scenario(i), Name: fmt.Sprintf("s%02d", i+1)}
	}
	assert.Equal(t, want, lastRun.RerunScenarios)
	assert.Equal(t, []string{haip}, lastRun.RerunActions)
	byRole, _ := f.coverage(t, nil)
	haipRun := byRole[haip].Run
	require.NotNil(t, haipRun, "the run's outcome stays visible")
	assert.Equal(t, steps, haipRun.StepsFailing)
	assert.Len(t, haipRun.Steps, MaxFCAFRunSteps)
	assert.Equal(t, FCAFStateNotRun, byRole[haip].State, "saved since the run")
	assert.Equal(t, FCAFStateFailed, byRole[pid].State, "not saved since the run")
}

// TestFCAFCoverageFoldsStepFacts pins how coverage folds a run's steps of an
// action: failing when one failed, else ok when one completed, else not_run;
// each status counted, and the failing and not-run steps listed in step
// order with their facts.
func TestFCAFCoverageFoldsStepFacts(t *testing.T) {
	const role, tap = "fcaf-issue-pid", `Tap on "Accept"`
	ok := FCAFStepOutcome{FixtureID: "s.yaml#one", Status: FCAFRunOK}
	failing := FCAFStepOutcome{
		FixtureID: "s.yaml#two", Status: FCAFRunFailing, FailedCommand: tap, Wallet: "silent",
	}
	notRun := FCAFStepOutcome{
		FixtureID: "s.yaml#three", Status: FCAFRunNotRun, NotRunReason: FCAFNotRunEarlierAction,
	}
	failingStep := FCAFRunStep{
		TestIDs:   []string{},
		FixtureID: "s#two", Scenario: "s", Status: FCAFRunFailing, FailedCommand: tap,
		Wallet: "silent",
	}
	notRunStep := FCAFRunStep{
		TestIDs:   []string{},
		FixtureID: "s#three", Scenario: "s", Status: FCAFRunNotRun,
		NotRunReason: FCAFNotRunEarlierAction,
	}
	cases := []struct {
		name             string
		steps            []FCAFStepOutcome
		status, state    string
		okN, failN, notN int
		listed           []FCAFRunStep
	}{
		{"completed", []FCAFStepOutcome{ok, ok}, FCAFRunOK, FCAFStateCompleted, 2, 0, 0,
			[]FCAFRunStep{}},
		{"a failing step wins", []FCAFStepOutcome{notRun, ok, failing}, FCAFRunFailing,
			FCAFStateFailed, 1, 1, 1, []FCAFRunStep{notRunStep, failingStep}},
		{"completed with a step not run", []FCAFStepOutcome{ok, notRun}, FCAFRunOK,
			FCAFStateCompleted, 1, 0, 1, []FCAFRunStep{notRunStep}},
		{"not run", []FCAFStepOutcome{notRun}, FCAFRunNotRun, FCAFStateNotRun, 0, 0, 1,
			[]FCAFRunStep{notRunStep}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFCAFRunFixture(t)
			steps := slices.Clone(tc.steps)
			for i := range steps {
				steps[i].Action, steps[i].Role = f.actions[role], role
			}
			attachFCAFRun(t, f.app, f.selection.Organization.Id, f.complete, "run",
				map[string]any{
					"summary": map[string]any{"pass": 1},
					"role_outcomes": FCAFRoleOutcomes{
						WalletPrefix: f.prefix,
						Steps:        steps,
					},
				})

			byRole, lastRun := f.coverage(t, nil)
			assert.Equal(t, FCAFRoleRun{
				Status:       tc.status,
				StepsOK:      tc.okN,
				StepsFailing: tc.failN,
				StepsNotRun:  tc.notN,
				Steps:        tc.listed,
				RunURL:       lastRun.RunURL,
				RunDate:      f.runDate(t, "run"),
			}, *byRole[role].Run)
			assert.Equal(t, tc.state, byRole[role].State)
		})
	}
}

// A jwt-proof run's failing steps in the suite's scenarios that kept key
// attestation are not_run (key_attestation_required); the list of any other
// run, and an unknown scenario in it, are ignored.
func TestFCAFCoverageExemptsFailuresOfKeyAttestationScenarios(t *testing.T) {
	const role, tap = "fcaf-issue-pid", `Tap on "Accept"`
	const suiteScenario = "fcaf-wallet-solution-relying-party-callback-redirect"
	for name, tc := range map[string]struct {
		issuer   string
		scenario string
		passed   int
		status   string
		exempt   bool
	}{
		"with another passing step": {"jwt-proof", suiteScenario, 1, FCAFRunOK, true},
		"alone":                     {"jwt-proof", suiteScenario, 0, FCAFRunNotRun, true},
		"of a key-attestation run":  {"key-attestation", suiteScenario, 1, FCAFRunFailing, false},
		"of an unknown scenario":    {"jwt-proof", "key-attestation", 1, FCAFRunFailing, false},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFCAFRunFixture(t)
			steps := []FCAFStepOutcome{{
				Action:        f.actions[role],
				Role:          role,
				FixtureID:     tc.scenario + ".yaml#one",
				Status:        FCAFRunFailing,
				FailedCommand: tap,
				Wallet:        "silent",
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
						Steps:        steps,
					},
				})

			byRole, _ := f.coverage(t, nil)
			run := byRole[role].Run
			require.NotNil(t, run)
			assert.Equal(t, tc.status, run.Status)
			assert.Equal(t, tc.passed, run.StepsOK)
			require.Len(t, run.Steps, 1)
			step := run.Steps[0]
			assert.Equal(t, tc.scenario+"#one", step.FixtureID)
			assert.Equal(t, "silent", step.Wallet)
			if tc.exempt {
				assert.Equal(t, FCAFRunNotRun, step.Status)
				assert.Equal(t, FCAFNotRunKeyAttestation, step.NotRunReason)
				assert.Empty(t, step.FailedCommand)
				assert.Equal(t, 1, run.StepsNotRun)
				assert.Zero(t, run.StepsFailing)
				assert.Empty(t, run.FailedFixtures())
			} else {
				assert.Equal(t, FCAFRunFailing, step.Status)
				assert.Equal(t, tap, step.FailedCommand)
				assert.Equal(t, 1, run.StepsFailing)
				assert.Equal(t, []string{tc.scenario + "#one"}, run.FailedFixtures())
			}
		})
	}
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
		[]FCAFStepOutcome{{
			Action: ownersPath, Role: "fcaf-issue-pid", Status: FCAFRunOK,
		}},
	))
	byRole, lastRun := f.coverage(t, nil)
	require.NotNil(t, lastRun)
	require.Equal(t, f.actions["fcaf-issue-pid"], byRole["fcaf-issue-pid"].Action)
	require.NotNil(t, byRole["fcaf-issue-pid"].Run)
	assert.Equal(t, FCAFRunFailing, byRole["fcaf-issue-pid"].Run.Status)
	assert.Nil(t, byRole["fcaf-reset-and-onboard"].Run)
}

func TestFCAFWrittenActions(t *testing.T) {
	assert.Equal(
		t,
		map[string]string{"a": "o/w/a", "b": "o/w/b-1", "c": "o/w/c", "f": "o/w/f"},
		FCAFWrittenActions(
			[]FCAFRoleCoverage{
				{Role: "a", Status: FCAFCurrent, Action: "o/w/a"},
				{Role: "b", Status: FCAFCurrent, Action: "o/w/b-1"},
				{Role: "c", Status: FCAFStale, Action: "o/w/c"},
				{Role: "d", Status: FCAFMissing},
				{Role: "e", Status: FCAFUnmanaged, Action: "o/w/e"},
				{Role: "f", Status: FCAFEdited, Action: "o/w/f"},
			},
		),
	)
}

// TestFCAFCoverageRerunsAnEditedActionSavedSinceItsFailingRun pins that an action a person
// edited since the run that failed it joins the validation to run again, as a session's save
// does.
func TestFCAFCoverageRerunsAnEditedActionSavedSinceItsFailingRun(t *testing.T) {
	f := newFCAFRunFixture(t)
	const haip, reset = "fcaf-engagement-haip-vp", "fcaf-reset-and-onboard"
	const scenario = "fcaf-wallet-solution-relying-party-s01"
	attachFCAFRun(t, f.app, f.selection.Organization.Id, f.complete, "edited", f.report(1, f.prefix,
		f.outcome(reset, FCAFRunOK),
		failingAt(f.outcome(haip, FCAFRunFailing), `Tap on "Share"`, scenario+".yaml#x"),
	))
	byRole, lastRun := f.coverage(t, nil)
	assert.Equal(t, FCAFStateFailed, byRole[haip].State)
	assert.Empty(t, lastRun.RerunActions, "not edited since the run")

	time.Sleep(5 * time.Millisecond)
	record, err := f.app.FindFirstRecordByData("wallet_actions", "name", haip)
	require.NoError(t, err)
	edited := savedProvenance(record)
	edited.HandEdited = true
	edited.HandEditedAt = time.Now().UTC().Format(time.RFC3339Nano)
	record.Set("authoring_provenance", edited)
	require.NoError(t, f.app.Save(record))

	byRole, lastRun = f.coverage(t, nil)
	assert.Equal(t, FCAFEdited, byRole[haip].Status)
	assert.Equal(t, FCAFStateNotRun, byRole[haip].State, "edited since the run")
	assert.Equal(t, []string{haip}, lastRun.RerunActions)
	assert.Equal(t, []FCAFRerunScenario{{File: scenario, Name: "s01"}}, lastRun.RerunScenarios)
}

// TestFCAFCoverageListsRunSteps pins the steps a failed role lists: its
// failing steps in step order, at most MaxFCAFRunSteps, each with its
// contract fixture and its scenario's readable name, while the counts stay
// uncapped; and the run's date.
func TestFCAFCoverageListsRunSteps(t *testing.T) {
	f := newFCAFRunFixture(t)
	const failed, tap = "fcaf-engagement-haip-vp", `Tap on "Share"`
	names, err := f.scope.Contract.ScenarioNames(f.scope.Root, f.scope.Suite)
	require.NoError(t, err)
	bases := slices.Sorted(maps.Keys(names))
	require.Greater(t, len(bases), MaxFCAFRunSteps+3)
	bases = bases[:MaxFCAFRunSteps+3]

	steps := make([]FCAFStepOutcome, 0, len(bases)+2)
	for _, base := range bases {
		steps = append(steps, FCAFStepOutcome{
			Action: f.actions[failed], Role: failed, FixtureID: base + ".yaml#present",
			Status: FCAFRunFailing, FailedCommand: tap, Wallet: "declined",
		})
	}
	for range 2 {
		steps = append(steps, FCAFStepOutcome{
			Action: f.actions[failed], Role: failed, FixtureID: bases[0] + ".yaml#again",
			Status: FCAFRunOK,
		})
	}
	attachFCAFRun(t, f.app, f.selection.Organization.Id, f.complete, "steps",
		map[string]any{
			"summary": map[string]any{"pass": 3},
			"role_outcomes": FCAFRoleOutcomes{
				WalletPrefix: f.prefix,
				Steps: slices.Concat(
					f.outcome("fcaf-reset-and-onboard", FCAFRunOK),
					steps,
				),
			},
		})

	byRole, lastRun := f.coverage(t, nil)
	run := byRole[failed].Run
	require.NotNil(t, run)
	want := make([]FCAFRunStep, MaxFCAFRunSteps)
	for i := range want {
		want[i] = FCAFRunStep{
			TestIDs:       []string{},
			FixtureID:     bases[i] + "#present",
			Scenario:      names[bases[i]],
			Status:        FCAFRunFailing,
			FailedCommand: tap,
			Wallet:        "declined",
		}
	}
	assert.Equal(t, FCAFRoleRun{
		Status:       FCAFRunFailing,
		StepsOK:      2,
		StepsFailing: len(bases),
		Steps:        want,
		RunURL:       lastRun.RunURL,
		RunDate:      f.runDate(t, "steps"),
	}, *run)
	assert.Equal(t, FCAFStateFailed, byRole[failed].State)
	assert.Equal(t, FCAFStateCompleted, byRole["fcaf-reset-and-onboard"].State)
	assert.Equal(t, map[string]int{
		FCAFStateFailed:    1,
		FCAFStateToWrite:   len(byRole) - 3,
		FCAFStateOutOfDate: 0,
		FCAFStateNotRun:    1,
		FCAFStateCompleted: 1,
	}, FCAFStateCounts(slices.Collect(maps.Values(byRole))))
}
