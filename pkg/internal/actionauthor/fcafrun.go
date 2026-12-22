// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package actionauthor

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/forkbombeu/credimi/pkg/fcaf/aggregate"
	"github.com/forkbombeu/credimi/pkg/fcaf/validators"
	"github.com/forkbombeu/credimi/pkg/fcaf/walletroles"
	"github.com/forkbombeu/credimi/pkg/internal/canonify"
	"github.com/forkbombeu/credimi/pkg/internal/errorcodes"
	"github.com/forkbombeu/credimi/pkg/internal/pipeline"
	"github.com/forkbombeu/credimi/pkg/workflowengine/maestroflow"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/types"
)

// How a wallet action did in an FCAF pipeline run.
const (
	// FCAFRunOK: the step running the action completed, or failed in a later
	// action of its flow.
	FCAFRunOK = "ok"
	// FCAFRunFailing: the step failed in a Maestro command of this action
	// (its flow report's failed command, or an openLink no app handles).
	FCAFRunFailing = "failing"
	// FCAFRunNotRun: the action did not run, or its step failed without a
	// Maestro command of its own (FCAFStepOutcome.NotRunReason says which).
	FCAFRunNotRun = "not_run"
)

// Why a wallet action is not_run (FCAFStepOutcome.NotRunReason).
const (
	// FCAFNotRunNotReached: the step never ran: skipped, or after a failed
	// step of its linked block.
	FCAFNotRunNotReached = "not_reached"
	// FCAFNotRunDeviceDisconnected: the device was lost during the flow
	// (CRE316).
	FCAFNotRunDeviceDisconnected = "device_disconnected"
	// FCAFNotRunNoMaestroCommand: the step failed without a Maestro command
	// to name: an activity timeout, a lost result, an unhandled link of no
	// parameter.
	FCAFNotRunNoMaestroCommand = "no_maestro_command"
	// FCAFNotRunEarlierAction: an earlier action of the step's composed flow
	// failed.
	FCAFNotRunEarlierAction = "earlier_action_failed"
	// FCAFNotRunKeyAttestation: the action failed in a scenario that keeps
	// key attestation, in a run that issued jwt-proof credentials.
	FCAFNotRunKeyAttestation = "key_attestation_required"
)

// fcafRunStatuses and fcafNotRunReasons are the values a step outcome may hold.
var (
	fcafRunStatuses   = []string{FCAFRunOK, FCAFRunFailing, FCAFRunNotRun}
	fcafNotRunReasons = []string{
		FCAFNotRunNotReached,
		FCAFNotRunDeviceDisconnected,
		FCAFNotRunNoMaestroCommand,
		FCAFNotRunEarlierAction,
		FCAFNotRunKeyAttestation,
	}
)

// fcafPipelineNamePrefix names a wallet's FCAF relying-party pipeline.
const fcafPipelineNamePrefix = "FCAF relying-party validation - "

// fcafRunScanLimit is how many of the newest pipeline results of a wallet's
// FCAF records ReadFCAFLastRun reads.
const fcafRunScanLimit = 20

// FCAFPipelineName is the name of the pipeline record that runs the FCAF
// relying-party validation of the wallet walletPath (FCAFWalletPath): one
// per wallet, and for a subset (scenarios, its scenario file names, not
// empty) one per set of scenarios, suffixed " - scenarios <hash>" (the first
// 8 hex digits of the sha256 of the sorted names joined by newlines), so a
// subset never replaces the wallet's complete pipeline nor another subset.
func FCAFPipelineName(walletPath string, scenarios []string) string {
	name := fcafPipelineNamePrefix + walletPath
	if len(scenarios) > 0 {
		sorted := slices.Sorted(slices.Values(scenarios))
		sum := sha256.Sum256([]byte(strings.Join(sorted, "\n")))
		name += fcafSubsetInfix + hex.EncodeToString(sum[:])[:8]
	}
	return name
}

// fcafSubsetInfix follows the wallet path in a subset pipeline's name.
const fcafSubsetInfix = " - scenarios "

// FCAFWalletPath is "<owner>/<wallet>" of the selection's wallet, canonified.
func FCAFWalletPath(selection Selection) string {
	return selection.WalletOwner.GetString("canonified_name") + "/" +
		selection.Wallet.GetString("canonified_name")
}

// FCAFStepResult is how a main step of a pipeline run ended: Completed, or
// failed with the failure's Code. A step that did not run has neither.
// Output is a completed step's output (the session record a Capture fetch
// read, for one). Flow is the Maestro flow report of a mobile step (nil:
// unknown).
type FCAFStepResult struct {
	Completed bool
	Failed    bool
	Code      string
	Output    any
	Flow      *maestroflow.Report
}

// FCAFStepOutcome is how one wallet action of a pipeline step did: the
// role it runs, the step, the scenario fixture the step belongs to
// (<scenario file>#<scenario step id>), its status, the Maestro command a
// failing action stopped at, why a not_run action did not run, whether a
// failing action stopped at an openLink no app on the device handles
// (UnhandledLink: the wallet does not register the link's scheme), and Wallet,
// what Capture recorded the wallet doing with the session the action's
// parameters open (validators.DescribeCaptureSession of its first completed
// read-back; empty without one, or when Capture cannot tell).
type FCAFStepOutcome struct {
	StepID        string `json:"step_id"`
	Action        string `json:"action"`
	Role          string `json:"role"`
	FixtureID     string `json:"fixture_id"`
	Status        string `json:"status"`
	FailedCommand string `json:"failed_command,omitempty"`
	NotRunReason  string `json:"not_run_reason,omitempty"`
	UnhandledLink bool   `json:"unhandled_link,omitempty"`
	Wallet        string `json:"wallet,omitempty"`
}

// FCAFRoleOutcomes is the role_outcomes of a stored FCAF report: how each
// action of the pipeline's wallet did in the run, per step.
type FCAFRoleOutcomes struct {
	// WalletPrefix is "<org>/<wallet>/" of the wallet the pipeline runs.
	WalletPrefix string            `json:"wallet_prefix"`
	Steps        []FCAFStepOutcome `json:"steps"`
}

// injectedIssuance is the step ID, after its scenario prefix, of a PID
// issuance the generator injects for a scenario step (aggregate's
// pidIssuance): "<step id>-issue-pid[-N]", its issuer session
// "<step id>-issue-pid[-N]-session" and the session's read-back
// "<step id>-issue-pid[-N]-fetch".
var injectedIssuance = regexp.MustCompile(`^(.+)-issue-pid(?:-[0-9]+)?(?:-session|-fetch)?$`)

// injectedReset is the step ID, after its scenario prefix, of the wallet
// reset the generator injects before a scenario's next step (aggregate's
// walletResetStep).
const injectedReset = "reset-wallet"

// FCAFRoleOutcomesOf reads, from a pipeline definition and how its steps
// ended, how every action of the pipeline's wallet did. The wallet is the
// one of the first mobile-automation step's first action (the prelude's
// reset); its actions are those under the same "<org>/<wallet>/" prefix.
// roleOf names an action's FCAF role ("" or a nil roleOf: the path's base
// name). scenarioFiles maps a scenario's step ID prefix
// (aggregate.ScenarioPrefix) to its file name. Each action gets its status
// and not-run reason (actionStatuses), the failed command of a failing one
// (FCAFFlowStop) and the wallet fact Capture recorded for the session its
// parameters open. It returns nil when no step runs a wallet action.
func FCAFRoleOutcomesOf(
	definition *pipeline.WorkflowDefinition,
	results map[string]FCAFStepResult,
	scenarioFiles map[string]string,
	roleOf func(action string) string,
) *FCAFRoleOutcomes {
	if definition == nil {
		return nil
	}
	prefix := ""
	for _, step := range definition.Steps {
		if ids := stepActionIDs(step); len(ids) > 0 {
			prefix = path.Dir(ids[0]) + "/"
			break
		}
	}
	if prefix == "" {
		return nil
	}
	outcomes := &FCAFRoleOutcomes{
		WalletPrefix: prefix,
		Steps:        []FCAFStepOutcome{},
	}
	roles := map[string]string{}
	role := func(action string) string {
		name, known := roles[action]
		if !known {
			if roleOf != nil {
				name = roleOf(action)
			}
			if name == "" {
				name = path.Base(action)
			}
			roles[action] = name
		}
		return name
	}
	fixtures := stepFixtures(definition.Steps, scenarioFiles)
	fetches := fcafSessionFetchIndex(definition.Steps)
	for index, step := range definition.Steps {
		ids := stepActionIDs(step)
		if len(ids) == 0 {
			continue
		}
		result := results[step.ID]
		statuses, reasons := actionStatuses(ids, result)
		parameters := stepActionParameters(step)
		for i, id := range ids {
			if path.Dir(id)+"/" != prefix {
				continue
			}
			outcome := FCAFStepOutcome{
				StepID:       step.ID,
				Action:       id,
				Role:         role(id),
				FixtureID:    fixtures[index],
				Status:       statuses[i],
				NotRunReason: reasons[i],
			}
			if outcome.Status == FCAFRunFailing {
				outcome.FailedCommand, _ = FCAFFlowStop(result.Flow)
				outcome.UnhandledLink = result.Flow.FailedCommand == "" &&
					result.Flow.UnhandledLink != nil
			}
			if record := fcafStepRecord(fetches, results, parameters[i]); record != nil {
				outcome.Wallet = string(validators.DescribeCaptureSession(record).Wallet)
			}
			outcomes.Steps = append(outcomes.Steps, outcome)
		}
	}
	return outcomes
}

// stepActionIDs lists the wallet actions a mobile-automation step runs, in
// order: its action_id or the id of each of its actions.
func stepActionIDs(step pipeline.StepDefinition) []string {
	if step.Use != StepUseMobileAutomation || step.With.Payload == nil {
		return nil
	}
	if id := strings.TrimSpace(stringValue(step.With.Payload[mobileActionIDKey])); id != "" {
		return []string{id}
	}
	entries, _ := step.With.Payload[mobileActionsKey].([]any)
	ids := make([]string, 0, len(entries))
	for _, entry := range entries {
		fields, _ := entry.(map[string]any)
		ids = append(ids, strings.TrimSpace(stringValue(fields["id"])))
	}
	return ids
}

// actionStatuses returns the status of each of a step's actions and, for a
// not_run one, why. A completed step ran every action. A step that neither
// completed nor failed did not run (not_reached). A failed step lost its
// device (CRE316: device_disconnected), or, when its code can carry a
// Maestro failure (maestroStepError) and its flow report names a stop
// (FCAFFlowStop), failed in one action: a single action's, and in a composed
// flow the one failedAction finds; the actions before it ran, those after it
// did not (earlier_action_failed). Any other failure leaves every action
// not run (no_maestro_command).
func actionStatuses(ids []string, result FCAFStepResult) ([]string, []string) {
	statuses := make([]string, len(ids))
	reasons := make([]string, len(ids))
	fill := func(status, reason string) ([]string, []string) {
		for i := range statuses {
			statuses[i], reasons[i] = status, reason
		}
		return statuses, reasons
	}
	switch {
	case result.Completed:
		return fill(FCAFRunOK, "")
	case !result.Failed:
		return fill(FCAFRunNotRun, FCAFNotRunNotReached)
	case result.Code == errorcodes.MobileDeviceDisconnected:
		return fill(FCAFRunNotRun, FCAFNotRunDeviceDisconnected)
	}
	fill(FCAFRunNotRun, FCAFNotRunNoMaestroCommand)
	if _, stopped := FCAFFlowStop(result.Flow); !maestroStepError(result.Code) || !stopped {
		return statuses, reasons
	}
	index := 0
	if len(ids) > 1 {
		index = failedAction(ids, result.Flow.Commands)
	}
	if index < 0 {
		return statuses, reasons
	}
	for i := range ids {
		switch {
		case i < index:
			statuses[i], reasons[i] = FCAFRunOK, ""
		case i == index:
			statuses[i], reasons[i] = FCAFRunFailing, ""
		default:
			reasons[i] = FCAFNotRunEarlierAction
		}
	}
	return statuses, reasons
}

// FCAFFlowStop is the Maestro command a failed flow stopped at, from its
// flow report: the report's failed command, else the command of the openLink
// no app handles. ok is false when the report names neither (or is nil).
func FCAFFlowStop(flow *maestroflow.Report) (command string, ok bool) {
	switch {
	case flow == nil:
		return "", false
	case flow.FailedCommand != "":
		return flow.FailedCommand, true
	case flow.UnhandledLink != nil:
		return flow.UnhandledLink.Command, true
	}
	return "", false
}

// failedAction is the index, in ids, of the action of a composed flow that
// did not complete: its top-level runFlow block, labelled
// pipeline.ActionFlowLabelPrefix + id, is the first such label row that is
// not COMPLETED, at the index of the labels completed before it (so an action
// the flow runs twice is told apart), else the first entry of that action;
// -1 when there is no such row or it names no action.
func failedAction(ids []string, commands []maestroflow.Command) int {
	completed := 0
	for _, command := range commands {
		label, ok := strings.CutPrefix(command.Description, pipeline.ActionFlowLabelPrefix)
		if command.Depth != 0 || !ok {
			continue
		}
		if command.Status == maestroflow.StatusCompleted {
			completed++
			continue
		}
		if completed < len(ids) && ids[completed] == label {
			return completed
		}
		return slices.Index(ids, label)
	}
	return -1
}

// maestroStepError reports whether a failed mobile step's code can carry a
// Maestro failure: CRE301, the runner's code for a failed flow, or CRE315,
// the mobile workflow's code for a failure without its own code.
func maestroStepError(code string) bool {
	return code == errorcodes.MobileAutomationStepError || code == errorcodes.CommandExecutionFailed
}

// stepFixtures maps each step of a definition to its scenario fixture,
// "<scenario file>#<scenario step id>", or "" for a step of no scenario (the
// prelude). An injected PID issuance and its issuer session map to the
// scenario step they issue for, an injected wallet reset to the scenario
// step it precedes.
func stepFixtures(steps []pipeline.StepDefinition, scenarioFiles map[string]string) []string {
	stepIDs := make(map[string]bool, len(steps))
	for _, step := range steps {
		stepIDs[step.ID] = true
	}
	fixtures := make([]string, len(steps))
	// The fixture of each scenario's next step, walking backwards.
	next := map[string]string{}
	for index := len(steps) - 1; index >= 0; index-- {
		for prefix, file := range scenarioFiles {
			rest, ok := strings.CutPrefix(steps[index].ID, prefix+"-")
			if !ok {
				continue
			}
			fixture := file + "#" + rest
			match := injectedIssuance.FindStringSubmatch(rest)
			switch {
			case rest == injectedReset && next[prefix] != "":
				fixture = next[prefix]
			case match != nil && stepIDs[prefix+"-"+match[1]]:
				fixture = file + "#" + match[1]
			}
			fixtures[index], next[prefix] = fixture, fixture
			break
		}
	}
	return fixtures
}

// MaxFCAFRunSteps bounds FCAFRoleRun.Steps.
const MaxFCAFRunSteps = 32

// FCAFRoleRun is how a role's action did in the wallet's last FCAF run, as
// facts: Status is failing when one of its steps failed, else ok when one
// completed, else not_run; StepsOK, StepsFailing and StepsNotRun count its
// steps; Steps are its failing and not-run steps in step order (at most
// MaxFCAFRunSteps, never nil); RunURL and RunDate (the pipeline result's
// created, RFC 3339) name the run that gave the outcome.
type FCAFRoleRun struct {
	Status       string        `json:"status"`
	StepsOK      int           `json:"steps_ok"`
	StepsFailing int           `json:"steps_failing"`
	StepsNotRun  int           `json:"steps_not_run"`
	Steps        []FCAFRunStep `json:"steps"`
	RunURL       string        `json:"run_url"`
	RunDate      string        `json:"run_date"`
}

// FCAFRunStep is one failing or not-run step of a role's action: its
// contract fixture (FCAFContractFixture), the readable name of its scenario
// (walletroles Contract.ScenarioNames), its status and the facts of its
// FCAFStepOutcome.
type FCAFRunStep struct {
	FixtureID string `json:"fixture_id"`
	Scenario  string `json:"scenario"`
	// TestIDs are the FCAF tests that read the step's fixture.
	TestIDs       []string `json:"test_ids"`
	Status        string   `json:"status"`
	FailedCommand string   `json:"failed_command,omitempty"`
	NotRunReason  string   `json:"not_run_reason,omitempty"`
	Wallet        string   `json:"wallet,omitempty"`
}

// FailedFixtures are the contract fixtures of the run's failing steps, once
// each, in step order; never nil.
func (r *FCAFRoleRun) FailedFixtures() []string {
	fixtures := []string{}
	for _, step := range r.Steps {
		if step.Status == FCAFRunFailing && step.FixtureID != "" &&
			!slices.Contains(fixtures, step.FixtureID) {
			fixtures = append(fixtures, step.FixtureID)
		}
	}
	return fixtures
}

// FCAFContractFixture is the contract fixture ID (walletroles.Fixture.ID,
// "<scenario base name>#<step id>") of a step outcome's fixture_id
// ("<scenario file>#<step id>"); "" for a step of no scenario.
func FCAFContractFixture(fixtureID string) string {
	scenario, step, ok := strings.Cut(fixtureID, "#")
	if !ok || scenario == "" || step == "" {
		return ""
	}
	return strings.TrimSuffix(scenario, ".yaml") + "#" + step
}

// FCAFRunSummary is the test summary of the wallet's last finished FCAF run.
// Status is FCAFRunState.Status of a run that ended without a report
// (completed, failed, canceled, terminated, timed_out or continued_as_new),
// empty otherwise.
type FCAFRunSummary struct {
	Pass          int    `json:"pass"`
	Fail          int    `json:"fail"`
	Blocked       int    `json:"blocked"`
	Skipped       int    `json:"skipped"`
	Inconclusive  int    `json:"inconclusive"`
	NotApplicable int    `json:"not_applicable"`
	Error         int    `json:"error"`
	Total         int    `json:"total"`
	Pipeline      string `json:"pipeline"`
	Created       string `json:"created"`
	Status        string `json:"status"`
	// Subset: the summary is of a subset run, as the wallet has no finished
	// complete run among those read.
	Subset bool `json:"subset"`
}

// FCAFLastRun is the wallet's last finished FCAF run: its summary, link and
// the outcome of each wallet action it ran, keyed by the action's path.
// NotRun, set when the run ended without a report, is the outcome of every
// action Actions does not name.
type FCAFLastRun struct {
	Summary FCAFRunSummary
	RunURL  string
	Actions map[string]FCAFRoleRun
	NotRun  *FCAFRoleRun
	// ranAt is when the run that gave each outcome of Actions was created.
	ranAt map[string]types.DateTime
	// failedScenarios are, per action of Actions, the scenario base names
	// (FCAFContractFixture before "#") of all its failing steps, uncapped,
	// once each in step order (roleRunOf).
	failedScenarios map[string][]string
	// RerunScenarios are the scenarios to run again after a fix, set by
	// fcafCoverageWithRun: every scenario of a failing step (failedScenarios)
	// of each current action whose outcome is failing and that was saved
	// since the run that gave it (RanAfter false), once each, sorted by File;
	// never nil.
	RerunScenarios []FCAFRerunScenario
	// RerunActions are the names of the actions contributing to
	// RerunScenarios, sorted; an FCAF action is named after its role.
	RerunActions []string
}

// Run is how the wallet action at path did in the last run; nil when the
// run did not run it.
func (l *FCAFLastRun) Run(path string) *FCAFRoleRun {
	if l == nil || path == "" {
		return nil
	}
	if run, ran := l.Actions[path]; ran {
		run.Steps = slices.Clone(run.Steps)
		return &run
	}
	if l.NotRun != nil {
		run := *l.NotRun
		run.Steps = []FCAFRunStep{}
		return &run
	}
	return nil
}

// RanAfter reports whether the run that gave the outcome of the action at
// path was created at or after savedAt, when the action's code last changed
// (fcafCoverage): false when no run gave it an outcome, or when the action
// was saved or edited since, so the run tested older code.
func (l *FCAFLastRun) RanAfter(path string, savedAt time.Time) bool {
	if l == nil {
		return false
	}
	ranAt, ran := l.ranAt[path]
	return ran && !savedAt.After(ranAt.Time())
}

// FCAFRunState is how a pipeline run stands in Temporal: Finished once it
// closed, its Status, the lowercase Temporal status (running, completed,
// failed, canceled, terminated, timed_out or continued_as_new) and, for a
// failed run, the step failures of its close failure by step ID.
type FCAFRunState struct {
	Finished bool
	Status   string
	Failures map[string]StepFailure
}

// FCAFRunStateFunc reads the state of the pipeline run workflowID/runID.
type FCAFRunStateFunc func(workflowID, runID string) (FCAFRunState, error)

// storedFCAFReport is the part of a stored fcaf_report coverage reads.
type storedFCAFReport struct {
	Summary          FCAFRunSummary    `json:"summary"`
	RoleOutcomes     *FCAFRoleOutcomes `json:"role_outcomes"`
	CredentialIssuer string            `json:"credential_issuer"`
	// KeyAttestationScenarios are the scenarios of a jwt-proof run that kept
	// key attestation: their failures say nothing about the wallet's actions.
	KeyAttestationScenarios []string `json:"key_attestation_scenarios"`
}

// fcafFinishedRun is a finished run of one of the wallet's FCAF pipelines:
// its report, or its Temporal state when it ended without one.
type fcafFinishedRun struct {
	result   *core.Record
	pipeline *core.Record
	subset   bool
	report   *storedFCAFReport
	state    FCAFRunState
	url      string
}

// ReadFCAFLastRun reads the wallet's last FCAF run from the
// fcafRunScanLimit newest pipeline results of the selection's organization
// for the wallet's FCAF pipeline records (FCAFPipelineName of
// FCAFWalletPath, complete or subset). A result with a stored report
// finished; one without asks state, and counts only once finished (a nil
// state skips it). A report of another wallet's actions
// (role_outcomes.wallet_prefix) is ignored. The outcomes start from the
// newest finished complete run, else from the oldest finished subset run,
// and every newer finished subset run, oldest first, replaces the outcome of
// each action it ran (roleRunOf). A jwt-proof report's
// key_attestation_scenarios turn their failing steps into not_run
// (exempted), keeping only base names of scenarios (scenarios, the suite's
// Contract.ScenarioNames); any other report's list is ignored. The summary
// and link are those of the newest finished complete run, else of the
// newest finished subset run. A run without a report leaves every action
// not_run when it is the starting run, except resetAction (the path of the
// wallet's reset action), failing when the prelude step failed in a Maestro
// command. It returns nil when there is no finished run.
func ReadFCAFLastRun(
	app core.App,
	selection Selection,
	resetAction string,
	scenarios map[string]string,
	state FCAFRunStateFunc,
) (*FCAFLastRun, error) {
	walletPath := FCAFWalletPath(selection)
	base := FCAFPipelineName(walletPath, nil)
	records, err := app.FindAllRecords(
		"pipelines",
		dbx.HashExp{"owner": selection.Organization.Id},
		dbx.Like("name", base).Match(false, true),
	)
	if err != nil {
		return nil, fmt.Errorf("list FCAF pipelines: %w", err)
	}
	pipelines := map[string]*core.Record{}
	ids := []any{}
	for _, record := range records {
		name := record.GetString("name")
		if name == base || strings.HasPrefix(name, base+fcafSubsetInfix) {
			pipelines[record.Id] = record
			ids = append(ids, record.Id)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	// Only the organization's own runs: another organization may run its own
	// YAML on this record. Newest first, and only the newest few, so a
	// wallet's history bounds neither the query nor the Temporal reads.
	results := []*core.Record{}
	err = app.RecordQuery("pipeline_results").
		AndWhere(dbx.In("pipeline", ids...)).
		AndWhere(dbx.HashExp{"owner": selection.Organization.Id}).
		OrderBy("created DESC").
		Limit(fcafRunScanLimit).
		All(&results)
	if err != nil {
		return nil, fmt.Errorf("list FCAF pipeline results: %w", err)
	}
	// The finished runs, newest first, down to the newest complete run.
	var runs []fcafFinishedRun
	for _, result := range results {
		run, finished, err := readFCAFFinishedRun(app, result, walletPath, state)
		if err != nil {
			return nil, err
		}
		if !finished {
			continue
		}
		run.pipeline = pipelines[result.GetString("pipeline")]
		run.subset = run.pipeline.GetString("name") != base
		runs = append(runs, run)
		if !run.subset {
			break
		}
	}
	if len(runs) == 0 {
		return nil, nil
	}
	// The newest complete run, else the newest subset run, gives the summary.
	shown := runs[len(runs)-1]
	if shown.subset {
		shown = runs[0]
	}
	last := &FCAFLastRun{
		RunURL:          shown.url,
		Actions:         map[string]FCAFRoleRun{},
		ranAt:           map[string]types.DateTime{},
		failedScenarios: map[string][]string{},
		RerunScenarios:  []FCAFRerunScenario{},
		RerunActions:    []string{},
	}
	if shown.report != nil {
		last.Summary = shown.report.Summary
	}
	summary := &last.Summary
	summary.Total = summary.Pass + summary.Fail + summary.Blocked + summary.Skipped +
		summary.Inconclusive + summary.NotApplicable + summary.Error
	summary.Pipeline = selection.Organization.GetString("canonified_name") + "/" +
		shown.pipeline.GetString("canonified_name")
	summary.Created = shown.result.GetDateTime("created").String()
	summary.Status = shown.state.Status
	summary.Subset = shown.subset
	// Oldest first, so the newest run of each action wins.
	for i := len(runs) - 1; i >= 0; i-- {
		runs[i].apply(last, resetAction, i == len(runs)-1, scenarios)
	}
	return last, nil
}

// readFCAFFinishedRun reads a pipeline result as a finished run; finished
// is false while it runs, when state cannot tell, or when its report is of
// another wallet.
func readFCAFFinishedRun(
	app core.App,
	result *core.Record,
	walletPath string,
	state FCAFRunStateFunc,
) (fcafFinishedRun, bool, error) {
	run := fcafFinishedRun{
		result: result,
		url: pipeline.RunPageURL(
			app.Settings().Meta.AppURL,
			result.GetString("workflow_id"),
			result.GetString("run_id"),
		),
	}
	if result.GetString("fcaf_report") != "" {
		report, err := readStoredFCAFReport(app, result)
		if err != nil {
			return run, false, err
		}
		if report.RoleOutcomes != nil && report.RoleOutcomes.WalletPrefix != walletPath+"/" {
			return run, false, nil
		}
		run.report = &report
		return run, true, nil
	}
	if state == nil {
		return run, false, nil
	}
	current, err := state(result.GetString("workflow_id"), result.GetString("run_id"))
	if err != nil || !current.Finished {
		// Coverage stays available when Temporal is not.
		return run, false, nil //nolint:nilerr // an unknown state is not finished
	}
	run.state = current
	return run, true, nil
}

// apply sets the outcomes of the run's actions in last; with base, a run
// without a report also leaves every other action not run. scenarios are
// the suite's scenarios by base name (Contract.ScenarioNames).
func (r fcafFinishedRun) apply(
	last *FCAFLastRun,
	resetAction string,
	base bool,
	scenarios map[string]string,
) {
	created := r.result.GetDateTime("created")
	if r.report != nil {
		if r.report.RoleOutcomes == nil {
			return
		}
		steps := r.report.exempted(scenarios)
		seen := map[string]bool{}
		for _, step := range steps {
			if step.Action == "" || seen[step.Action] {
				continue
			}
			seen[step.Action] = true
			last.Actions[step.Action], last.failedScenarios[step.Action] = roleRunOf(
				step.Action, steps, r.url, created)
			last.ranAt[step.Action] = created
		}
		return
	}
	if base {
		last.NotRun = &FCAFRoleRun{
			Status:  FCAFRunNotRun,
			Steps:   []FCAFRunStep{},
			RunURL:  r.url,
			RunDate: fcafRunDate(created),
		}
	}
	if failure, failed := r.state.Failures[aggregate.PreludeStepID]; failed && resetAction != "" &&
		maestroStepError(failure.Code) {
		if command, stopped := FCAFFlowStop(failure.Flow); stopped {
			last.Actions[resetAction] = FCAFRoleRun{
				Status:       FCAFRunFailing,
				StepsFailing: 1,
				Steps: []FCAFRunStep{{
					Status:        FCAFRunFailing,
					FailedCommand: command,
				}},
				RunURL:  r.url,
				RunDate: fcafRunDate(created),
			}
			last.ranAt[resetAction] = created
			delete(last.failedScenarios, resetAction) // the prelude is no scenario
		}
	}
}

// exempted is the report's step outcomes, where a failing step of a
// scenario in key_attestation_scenarios (only base names of scenarios, the
// suite's Contract.ScenarioNames) of a run that issued jwt-proof credentials
// is not_run (key_attestation_required): a wallet without key attestation
// is expected to fail it.
func (r *storedFCAFReport) exempted(scenarios map[string]string) []FCAFStepOutcome {
	steps := slices.Clone(r.RoleOutcomes.Steps)
	if r.CredentialIssuer != walletroles.CredentialIssuerJWTProof {
		return steps
	}
	var exempt []string
	for _, name := range r.KeyAttestationScenarios {
		if _, ok := scenarios[name]; ok {
			exempt = append(exempt, name)
		}
	}
	for i, step := range steps {
		scenario, _, _ := strings.Cut(FCAFContractFixture(step.FixtureID), "#")
		if step.Status == FCAFRunFailing && scenario != "" && slices.Contains(exempt, scenario) {
			steps[i].Status, steps[i].FailedCommand = FCAFRunNotRun, ""
			steps[i].NotRunReason = FCAFNotRunKeyAttestation
		}
	}
	return steps
}

// roleRunOf is how action did in a run created at created, from the run's
// steps (FCAFRoleRun): failing when one of its steps failed, else ok when
// one completed, else not_run. The second value lists the scenario base
// names of its failing steps, uncapped, once each in step order.
func roleRunOf(
	action string,
	steps []FCAFStepOutcome,
	url string,
	created types.DateTime,
) (FCAFRoleRun, []string) {
	run := FCAFRoleRun{
		Status:  FCAFRunNotRun,
		Steps:   []FCAFRunStep{},
		RunURL:  url,
		RunDate: fcafRunDate(created),
	}
	var failing []string
	for _, step := range steps {
		if step.Action != action {
			continue
		}
		switch step.Status {
		case FCAFRunOK:
			run.StepsOK++
			continue
		case FCAFRunFailing:
			run.StepsFailing++
			failing = append(failing, FCAFContractFixture(step.FixtureID))
		default:
			run.StepsNotRun++
		}
		if len(run.Steps) < MaxFCAFRunSteps {
			run.Steps = append(run.Steps, FCAFRunStep{
				FixtureID:     FCAFContractFixture(step.FixtureID),
				Status:        step.Status,
				FailedCommand: step.FailedCommand,
				NotRunReason:  step.NotRunReason,
				Wallet:        step.Wallet,
			})
		}
	}
	switch {
	case run.StepsFailing > 0:
		run.Status = FCAFRunFailing
	case run.StepsOK > 0:
		run.Status = FCAFRunOK
	}
	return run, fixtureScenarios(failing)
}

// fixtureScenarios returns the scenario base names of contract fixture IDs
// ("<scenario base name>#<step id>"), once each in order; an empty ID has
// none.
func fixtureScenarios(fixtures []string) []string {
	scenarios := []string{}
	for _, fixture := range fixtures {
		scenario, _, _ := strings.Cut(fixture, "#")
		if scenario != "" && !slices.Contains(scenarios, scenario) {
			scenarios = append(scenarios, scenario)
		}
	}
	return scenarios
}

// FCAFActionRoles names the FCAF role of a wallet action path: the saved
// fcaf_role of the action record, "" when the path resolves to none.
func FCAFActionRoles(app core.App) func(action string) string {
	return func(action string) string {
		record, err := canonify.Resolve(app, action)
		if err != nil || record == nil || record.Collection().Name != "wallet_actions" {
			return ""
		}
		return savedProvenance(record).FCAFRole
	}
}

func readStoredFCAFReport(app core.App, record *core.Record) (storedFCAFReport, error) {
	var report storedFCAFReport
	fsys, err := app.NewFilesystem()
	if err != nil {
		return report, fmt.Errorf("open files: %w", err)
	}
	defer fsys.Close()
	reader, err := fsys.GetReader(record.BaseFilesPath() + "/" + record.GetString("fcaf_report"))
	if err != nil {
		return report, fmt.Errorf("open FCAF report: %w", err)
	}
	defer reader.Close()
	data, err := io.ReadAll(reader)
	if err != nil {
		return report, fmt.Errorf("read FCAF report: %w", err)
	}
	if err := json.Unmarshal(data, &report); err != nil {
		return report, fmt.Errorf("decode FCAF report: %w", err)
	}
	if report.RoleOutcomes != nil {
		for i := range report.RoleOutcomes.Steps {
			report.RoleOutcomes.Steps[i].keepKnownValues()
		}
	}
	return report, nil
}

// keepKnownValues keeps a stored step outcome within the values the current code knows: a
// report keeps those of the code that wrote it, so an unknown or missing status reads as
// not_run, and an unknown or inapplicable not-run reason or wallet fact as absent.
func (s *FCAFStepOutcome) keepKnownValues() {
	if !slices.Contains(fcafRunStatuses, s.Status) {
		s.Status = FCAFRunNotRun
	}
	if s.Status != FCAFRunNotRun || !slices.Contains(fcafNotRunReasons, s.NotRunReason) {
		s.NotRunReason = ""
	}
	if !slices.Contains(validators.CaptureWallets, validators.CaptureWallet(s.Wallet)) {
		s.Wallet = ""
	}
}

// FCAFWrittenActions maps each role whose action is written (current, stale or
// edited by hand) to the action's path; a missing or unmanaged role has
// none. A stale action runs until a campaign writes it again; coverage keeps
// it out_of_date whatever the run shows. An edited action runs whatever problems
// its code has.
func FCAFWrittenActions(coverage []FCAFRoleCoverage) map[string]string {
	written := make(map[string]string, len(coverage))
	for _, role := range coverage {
		switch role.Status {
		case FCAFCurrent, FCAFStale, FCAFEdited:
			written[role.Role] = role.Action
		}
	}
	return written
}

// The `use` of the steps that create and read back a Capture session.
const httpRequestUse = "http-request"

// stepActionParameters returns the parameters of each action a
// mobile-automation step runs, in stepActionIDs order: the step's own
// parameters for an action_id step, each entry's for an actions step.
func stepActionParameters(step pipeline.StepDefinition) []map[string]any {
	ids := stepActionIDs(step)
	parameters := make([]map[string]any, len(ids))
	if len(ids) == 0 {
		return parameters
	}
	if _, many := step.With.Payload[mobileActionsKey]; !many {
		parameters[0], _ = step.With.Payload["parameters"].(map[string]any)
		return parameters
	}
	entries, _ := step.With.Payload[mobileActionsKey].([]any)
	for i, entry := range entries {
		fields, _ := entry.(map[string]any)
		parameters[i], _ = fields["parameters"].(map[string]any)
	}
	return parameters
}

// fcafSessionFetchIndex maps each step that created a Capture session to the
// IDs of the http-request steps that read it back
// (walletroles.SessionFetchCreateStep), in step order.
func fcafSessionFetchIndex(steps []pipeline.StepDefinition) map[string][]string {
	index := map[string][]string{}
	for _, step := range steps {
		if step.Use != httpRequestUse || step.With.Payload == nil {
			continue
		}
		createID := walletroles.SessionFetchCreateStep(
			stringValue(step.With.Payload["method"]),
			stringValue(step.With.Payload["url"]),
		)
		if createID != "" {
			index[createID] = append(index[createID], step.ID)
		}
	}
	return index
}

// fcafSessionRecord is the Capture session record of the first of fetches
// that completed with a response body; nil when none did.
func fcafSessionRecord(fetches []string, results map[string]FCAFStepResult) any {
	for _, id := range fetches {
		result := results[id]
		if !result.Completed {
			continue
		}
		output, _ := result.Output.(map[string]any)
		if body, ok := output["body"]; ok && body != nil {
			return body
		}
	}
	return nil
}

// fcafStepRecord is the Capture record of the session an action's
// parameters open (walletroles.SessionCreateStep), read back by the first of
// its fetches (fcafSessionFetchIndex) that completed; nil when none did.
func fcafStepRecord(
	fetches map[string][]string,
	results map[string]FCAFStepResult,
	parameters map[string]any,
) any {
	createID := walletroles.SessionCreateStep(parameters)
	if createID == "" {
		return nil
	}
	return fcafSessionRecord(fetches[createID], results)
}

// FCAFUnreachedSteps names the steps whose evidence cannot judge the wallet
// because the wallet step stopped before the wallet received its request:
// for every wallet step with an action of outcomes that did not run, that
// failed while Capture recorded no wallet request (fcafStepUnreached), the
// step itself and the session fetches of those actions, each mapped to the
// wallet step's ID.
func FCAFUnreachedSteps(
	definition *pipeline.WorkflowDefinition,
	outcomes *FCAFRoleOutcomes,
) map[string]string {
	unreached := map[string]string{}
	if definition == nil || outcomes == nil {
		return unreached
	}
	byID := make(map[string]pipeline.StepDefinition, len(definition.Steps))
	for _, step := range definition.Steps {
		byID[step.ID] = step
	}
	var fetches map[string][]string
	// The occurrence of each action in its step, as FCAFRoleOutcomesOf
	// records a step's actions in order.
	seen := map[[2]string]int{}
	for _, outcome := range outcomes.Steps {
		key := [2]string{outcome.StepID, outcome.Action}
		occurrence := seen[key]
		seen[key]++
		step, ok := byID[outcome.StepID]
		if !ok || !fcafStepUnreached(outcome) {
			continue
		}
		unreached[step.ID] = step.ID
		parameters := stepActionParameters(step)
		for i, id := range stepActionIDs(step) {
			if id != outcome.Action {
				continue
			}
			if occurrence > 0 {
				occurrence--
				continue
			}
			if fetches == nil {
				fetches = fcafSessionFetchIndex(definition.Steps)
			}
			for _, fetch := range fetches[walletroles.SessionCreateStep(parameters[i])] {
				unreached[fetch] = step.ID
			}
			break
		}
	}
	return unreached
}

// FCAFWalletReached reports whether a Capture wallet fact
// (validators.CaptureWallet) shows the wallet received the request: every
// fact but none (CaptureWalletUnknown, Capture cannot tell) and not_received.
func FCAFWalletReached(wallet string) bool {
	switch validators.CaptureWallet(wallet) {
	case validators.CaptureWalletUnknown, validators.CaptureWalletNotReceived:
		return false
	}
	return true
}

// fcafStepUnreached reports whether a wallet action's step stopped before
// the wallet received its request, as far as the facts show: it did not run,
// or it failed while Capture recorded no wallet request (FCAFWalletReached),
// unless it stopped at an openLink no app handles, which is the wallet's own
// answer to the request.
func fcafStepUnreached(outcome FCAFStepOutcome) bool {
	switch outcome.Status {
	case FCAFRunNotRun:
		return true
	case FCAFRunFailing:
		return !outcome.UnhandledLink && !FCAFWalletReached(outcome.Wallet)
	}
	return false
}
