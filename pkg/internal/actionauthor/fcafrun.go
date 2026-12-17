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
	// FCAFRunNotRun: the step did not run, failed before or after this
	// action, or failed for another reason than its Maestro flow.
	FCAFRunNotRun = "not_run"
	// FCAFRunFinding: no step of the action is broken and one is a wallet
	// finding (FCAFStepWalletFinding). Only coverage sets it, when reading a
	// run; reports never store it.
	FCAFRunFinding = "finding"
	// FCAFRunUnjudged: no step of the action is broken or a wallet finding,
	// and one can't be judged (FCAFStepUnjudged). Only coverage sets it.
	FCAFRunUnjudged = "unjudged"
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
// (<scenario file>#<scenario step id>) and its status. For an ok or failing
// action, Wallet is what Capture proves the wallet did with the session its
// link opened (validators.CaptureWallet, after the run's adjustments), Stop
// where a failing action stopped (FCAFStop*), and Verdict the step's
// verdict (JudgeFCAFStep; all three empty for a role the contract does not
// know). A
// failing step is unjudged, whatever its facts, when an earlier wallet step
// of its scenario failed or did not run: the wallet's state is then unknown.
type FCAFStepOutcome struct {
	StepID        string `json:"step_id"`
	Action        string `json:"action"`
	Role          string `json:"role"`
	FixtureID     string `json:"fixture_id"`
	Status        string `json:"status"`
	FailedCommand string `json:"failed_command,omitempty"`
	Wallet        string `json:"wallet,omitempty"`
	Stop          string `json:"stop,omitempty"`
	Verdict       string `json:"verdict,omitempty"`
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
// (aggregate.ScenarioPrefix) to its file name. Each ok or failing action
// gets its facts and verdict (fcafStepJudge): walletChecks gives the failed
// commands of an action's wallet checks (nil: none), contract the outcome of
// its role (nil, or an unknown role: no verdict); whether its link opened
// comes from its step's OpenedLinks. A failing step with a verdict becomes
// unjudged when an earlier wallet step of its scenario (the fixture's
// scenario file; the prelude has none) is failing or not run. It returns nil
// when no step runs a wallet action.
func FCAFRoleOutcomesOf(
	definition *pipeline.WorkflowDefinition,
	results map[string]FCAFStepResult,
	scenarioFiles map[string]string,
	roleOf func(action string) string,
	contract *walletroles.Contract,
	walletChecks func(action string) []string,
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
	judge := newFCAFStepJudge(
		definition.Steps,
		results,
		prefix,
		contract,
		walletChecks,
	)
	// Scenario steps (fixture IDs) with an earlier wallet step that did not
	// succeed: a step's injected reset and PID issuances carry its fixture ID.
	unsettled := map[string]bool{}
	for index, step := range definition.Steps {
		ids := stepActionIDs(step)
		result := results[step.ID]
		statuses := actionStatuses(ids, result)
		_, composed := step.With.Payload[mobileActionsKey]
		composed = composed &&
			strings.TrimSpace(stringValue(step.With.Payload[mobileActionIDKey])) == ""
		fixture := fixtures[index]
		var parameters []map[string]any
		for i, id := range ids {
			if path.Dir(id)+"/" != prefix {
				continue
			}
			outcome := FCAFStepOutcome{
				StepID:    step.ID,
				Action:    id,
				Role:      role(id),
				FixtureID: fixture,
				Status:    statuses[i],
			}
			if parameters == nil {
				parameters = stepActionParameters(step)
			}
			key := fcafOpenedLinkKey(contract, outcome.Role, composed, i)
			unhandledLink := false
			if outcome.Status == FCAFRunFailing {
				var stopped bool
				outcome.FailedCommand, unhandledLink, stopped = FCAFFlowStop(result.Flow, key)
				if !stopped {
					// Only the action's own link proves the wallet lacks a
					// handler; any other unhandled open stays unexplained.
					outcome.Status = FCAFRunNotRun
				}
			}
			var links map[string]maestroflow.OpenedLink
			if result.Flow != nil {
				links = result.Flow.OpenedLinks
			}
			judge.judge(&outcome, parameters[i], key, links, unhandledLink)
			if fixture != "" {
				if unsettled[fixture] && outcome.Status == FCAFRunFailing &&
					outcome.Verdict != "" {
					outcome.Verdict = FCAFStepUnjudged
				}
				if outcome.Status != FCAFRunOK {
					unsettled[fixture] = true
				}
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

// actionStatuses returns the status of each of a step's actions. A
// completed step ran every action. A failed step whose code can carry a
// Maestro failure (maestroStepError) and whose flow report names a failed
// command or an unhandled openLink failed in one action: a single action's,
// and in a composed flow the one failedAction finds; the actions before it
// ran, those after it did not. Any other end leaves every action not run.
func actionStatuses(ids []string, result FCAFStepResult) []string {
	statuses := make([]string, len(ids))
	fill := func(status string) {
		for i := range statuses {
			statuses[i] = status
		}
	}
	if result.Completed {
		fill(FCAFRunOK)
		return statuses
	}
	fill(FCAFRunNotRun)
	flow := result.Flow
	if !result.Failed || !maestroStepError(result.Code) || flow == nil ||
		(flow.FailedCommand == "" && flow.UnhandledLink == nil) {
		return statuses
	}
	index := 0
	if len(ids) > 1 {
		index = failedAction(ids, flow.Commands)
	}
	if index < 0 {
		return statuses
	}
	for i := range index {
		statuses[i] = FCAFRunOK
	}
	statuses[index] = FCAFRunFailing
	return statuses
}

// FCAFFlowStop is where a failed wallet action stopped, from its run's flow
// report: the report's failed command, else the command of the openLink no
// app handles when that link is the action's own (linkKey, the step
// parameter of its link; "" for an action without one, which an unhandled
// link never names), with unhandled set. ok is false when the report gives
// the action no stop of its own (nil, neither a failed command nor an
// unhandled link, or an unhandled link of another parameter): a pipeline
// counts that action not run, and an authoring replay gets no verdict.
func FCAFFlowStop(flow *maestroflow.Report, linkKey string) (command string, unhandled, ok bool) {
	switch {
	case flow == nil:
		return "", false, false
	case flow.FailedCommand != "":
		return flow.FailedCommand, false, true
	case flow.UnhandledLink != nil && linkKey != "" &&
		slices.Contains(flow.UnhandledLink.Parameters, linkKey):
		return flow.UnhandledLink.Command, true, true
	}
	return "", false, false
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

// The verdict on a role from the wallet's FCAF runs (FCAFRoleRun.Verdict):
// FCAFRunFailing when its action failed in some step, FCAFRunNotRun when its
// steps did not run, else from the role's tests (walletroles RoleTests) that
// ran: FCAFVerdictFinding when one failed, FCAFVerdictBlocked when one is
// blocked or inconclusive, FCAFVerdictPassed otherwise (skipped and not
// applicable tests do not count).
const (
	FCAFVerdictPassed  = "passed"
	FCAFVerdictFinding = "finding"
	FCAFVerdictBlocked = "blocked"
)

// FCAFTestKind is what an executed FCAF test status (engine.ExecutionStatus)
// counts as in a verdict: FCAFVerdictFinding for failed, FCAFVerdictBlocked
// for blocked or inconclusive, FCAFVerdictPassed for passed; "" for skipped
// and not_applicable.
func FCAFTestKind(status string) string {
	switch status {
	case "failed":
		return FCAFVerdictFinding
	case "blocked", "inconclusive":
		return FCAFVerdictBlocked
	case "passed":
		return FCAFVerdictPassed
	}
	return ""
}

// MaxFCAFFailedTests bounds FCAFRoleRun.FailedTests, MaxFCAFFailedFixtures
// FCAFRoleRun.FailedFixtures.
const (
	MaxFCAFFailedTests    = 20
	MaxFCAFFailedFixtures = 32
)

// FCAFRoleRun is how a role's action did in the wallet's last FCAF run:
// Status is the action's outcome (ok, failing, finding, unjudged or
// not_run), Verdict the role's verdict from it and from the role's tests,
// FailedTests the IDs of the role's failed tests (sorted, at most
// MaxFCAFFailedTests, never nil), TestsFailed how many failed (uncapped) and
// TestsRun how many of the role's tests passed, failed, were blocked or
// inconclusive. Each step of the action that ran is a broken, finding,
// unjudged or working step by its verdict (roleRunOf): FailedSteps,
// FindingSteps and UnjudgedSteps count them (uncapped), FalsePassSteps the
// broken steps that passed (the wallet never received the request), and
// FailedCommand is the first broken step's that has one. FixtureID is the
// contract fixture of the first broken step, else of the first finding step,
// else of the first unjudged step, else empty.
// FailedFixtures, FindingFixtures and UnjudgedFixtures are the contract
// fixture IDs (walletroles.Fixture.ID, FCAFContractFixture) of the broken,
// finding and unjudged steps, in step order, once each, at most
// MaxFCAFFailedFixtures, never nil. StepsRun is how many of the action's
// steps ran (ok or failing) and carry a verdict.
type FCAFRoleRun struct {
	Status           string   `json:"status"`
	Verdict          string   `json:"verdict"`
	FailedSteps      int      `json:"failed_steps"`
	FalsePassSteps   int      `json:"false_pass_steps"`
	FindingSteps     int      `json:"finding_steps"`
	UnjudgedSteps    int      `json:"unjudged_steps"`
	FailedCommand    string   `json:"failed_command"`
	FixtureID        string   `json:"fixture_id"`
	FailedFixtures   []string `json:"failed_fixtures"`
	FindingFixtures  []string `json:"finding_fixtures"`
	UnjudgedFixtures []string `json:"unjudged_fixtures"`
	StepsRun         int      `json:"steps_run"`
	FailedTests      []string `json:"failed_tests"`
	TestsFailed      int      `json:"tests_failed"`
	TestsRun         int      `json:"tests_run"`
	RunURL           string   `json:"run_url"`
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

// failedFixtures returns the contract fixtures of the steps of action that
// ran (ok or failing) and that keep accepts, once each, in step order, at
// most MaxFCAFFailedFixtures.
func failedFixtures(
	steps []FCAFStepOutcome,
	action string,
	keep func(FCAFStepOutcome) bool,
) []string {
	fixtures := []string{}
	for _, step := range steps {
		fixture := FCAFContractFixture(step.FixtureID)
		if step.Action != action || step.Status == FCAFRunNotRun || fixture == "" ||
			!keep(step) || slices.Contains(fixtures, fixture) {
			continue
		}
		if len(fixtures) == MaxFCAFFailedFixtures {
			break
		}
		fixtures = append(fixtures, fixture)
	}
	return fixtures
}

// judge sets the run's Verdict, FailedTests, TestsFailed and TestsRun from
// its Status and the status (executed_tests, merged over the runs) of each
// of tests, the role's tests; a nil FailedFixtures, FindingFixtures or
// UnjudgedFixtures becomes empty.
func (r *FCAFRoleRun) judge(tests []string, statuses map[string]string) {
	if r.FailedFixtures == nil {
		r.FailedFixtures = []string{}
	}
	if r.FindingFixtures == nil {
		r.FindingFixtures = []string{}
	}
	if r.UnjudgedFixtures == nil {
		r.UnjudgedFixtures = []string{}
	}
	r.FailedTests = []string{}
	r.TestsFailed = 0
	r.TestsRun = 0
	blocked := false
	for _, id := range tests {
		switch FCAFTestKind(statuses[id]) {
		case FCAFVerdictPassed:
		case FCAFVerdictFinding:
			r.TestsFailed++
			if len(r.FailedTests) < MaxFCAFFailedTests {
				r.FailedTests = append(r.FailedTests, id)
			}
		case FCAFVerdictBlocked:
			blocked = true
		default:
			continue
		}
		r.TestsRun++
	}
	switch {
	case r.Status == FCAFRunFinding:
		r.Verdict = FCAFVerdictFinding
	case r.Status != FCAFRunOK:
		r.Verdict = r.Status
	case len(r.FailedTests) > 0:
		r.Verdict = FCAFVerdictFinding
	case blocked:
		r.Verdict = FCAFVerdictBlocked
	default:
		r.Verdict = FCAFVerdictPassed
	}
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
	// brokenScenarios are, per action of Actions, the scenario base names
	// (FCAFContractFixture before "#") of all its broken steps, or of all its
	// unjudged steps when it has none broken, uncapped, once each in step
	// order (roleRunOf).
	brokenScenarios map[string][]string
	// RerunScenarios are the scenarios to run again after a fix, set by
	// fcafCoverageWithRun: every scenario of a broken step (brokenScenarios,
	// uncapped) of each current or incomplete action whose outcome is failing
	// and that was saved since the run that gave it (RanAfter false), once
	// each, sorted by File; never nil.
	RerunScenarios []FCAFRerunScenario
}

// Run is how the wallet action at path did in the last run; nil when the
// run did not run it.
func (l *FCAFLastRun) Run(path string) *FCAFRoleRun {
	if l == nil || path == "" {
		return nil
	}
	if run, ran := l.Actions[path]; ran {
		return &run
	}
	if l.NotRun != nil {
		run := *l.NotRun
		return &run
	}
	return nil
}

// RanAfter reports whether the run that gave the outcome of the action at
// path was created at or after savedAt, the saved_at of the action's
// provenance: false when no run gave it an outcome, or when the action was
// saved since, so the run tested older code.
func (l *FCAFLastRun) RanAfter(path string, savedAt time.Time) bool {
	if l == nil {
		return false
	}
	ranAt, ran := l.ranAt[path]
	return ran && !savedAt.After(ranAt.Time())
}

// evidence is the outcome of the action at path when the run that gave it
// ran the action after savedAt, the saved_at of the action's provenance
// (RanAfter): only then is the pipeline's word on the action current. Nil
// otherwise, and for an action the run did not run (FCAFRunNotRun), which
// proves nothing.
func (l *FCAFLastRun) evidence(path string, savedAt time.Time) *fcafRunEvidence {
	run := l.Run(path)
	if run == nil || run.Status == FCAFRunNotRun || !l.RanAfter(path, savedAt) {
		return nil
	}
	return &fcafRunEvidence{
		run:             *run,
		ranAt:           l.ranAt[path],
		brokenScenarios: l.brokenScenarios[path],
	}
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
	ExecutedTests           []struct {
		TestID string `json:"test_id"`
		Status string `json:"status"`
	} `json:"executed_tests"`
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
// each action it ran; the status of each test (executed_tests) merges the
// same way. Each outcome is then judged (FCAFRoleRun.Verdict) on the tests
// roleTests (walletroles Contract.RoleTests) gives the role the run named
// for the action; its steps are judged by their stored verdict, and a step
// without one counts as not run. A
// jwt-proof report's key_attestation_scenarios exempt their failing steps
// (roleRunOf), keeping only base names of scenarios (scenarios, the suite's
// Contract.ScenarioNames); any other report's list is ignored. The
// summary and link are those of the newest finished
// complete run, else of the newest finished subset run. A run without a
// report leaves every action not_run when it is the starting run, except
// resetAction (the path of the wallet's reset action), failing when the
// prelude step failed. It returns nil when there is no finished run.
func ReadFCAFLastRun(
	app core.App,
	selection Selection,
	resetAction string,
	roleTests map[string][]string,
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
		brokenScenarios: map[string][]string{},
		RerunScenarios:  []FCAFRerunScenario{},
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
	// Oldest first, so the newest run of each action and test wins.
	statuses := map[string]string{}
	roles := map[string]string{}
	for i := len(runs) - 1; i >= 0; i-- {
		runs[i].apply(last, statuses, roles, resetAction, i == len(runs)-1, scenarios)
	}
	for action, run := range last.Actions {
		run.judge(roleTests[roles[action]], statuses)
		last.Actions[action] = run
	}
	if last.NotRun != nil {
		last.NotRun.judge(nil, statuses)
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

// apply sets the outcomes of the run's actions in last, the role it names
// for each in roles (that of the action's first step) and the status of
// each test it ran in statuses; with base, a run without a report also
// leaves every other action not run. scenarios are the suite's scenarios by
// base name (Contract.ScenarioNames).
func (r fcafFinishedRun) apply(
	last *FCAFLastRun,
	statuses, roles map[string]string,
	resetAction string,
	base bool,
	scenarios map[string]string,
) {
	if r.report != nil {
		for _, test := range r.report.ExecutedTests {
			statuses[test.TestID] = test.Status
		}
		if r.report.RoleOutcomes == nil {
			return
		}
		exempt := r.report.exemptScenarios(scenarios)
		steps := r.report.RoleOutcomes.Steps
		created := r.result.GetDateTime("created")
		seen := map[string]bool{}
		for _, step := range steps {
			if step.Action == "" || seen[step.Action] {
				continue
			}
			seen[step.Action] = true
			last.Actions[step.Action], last.brokenScenarios[step.Action] = roleRunOf(
				step.Action,
				steps,
				r.url,
				exempt,
			)
			roles[step.Action] = step.Role
			last.ranAt[step.Action] = created
		}
		return
	}
	if base {
		last.NotRun = &FCAFRoleRun{Status: FCAFRunNotRun, RunURL: r.url}
	}
	// The reset opens no link: only a failed command is its own stop.
	if failure, failed := r.state.Failures[aggregate.PreludeStepID]; failed && resetAction != "" &&
		maestroStepError(failure.Code) {
		if command, _, stopped := FCAFFlowStop(failure.Flow, ""); stopped {
			last.Actions[resetAction] = FCAFRoleRun{
				Status:        FCAFRunFailing,
				FailedSteps:   1,
				FailedCommand: command,
				RunURL:        r.url,
			}
			last.ranAt[resetAction] = r.result.GetDateTime("created")
			delete(last.brokenScenarios, resetAction) // the prelude is no scenario
		}
	}
}

// exemptScenarios is the report's key_attestation_scenarios that are base
// names of scenarios (the suite's Contract.ScenarioNames), when the run
// issued jwt-proof credentials; nil for any other run.
func (r *storedFCAFReport) exemptScenarios(scenarios map[string]string) []string {
	if r.CredentialIssuer != walletroles.CredentialIssuerJWTProof {
		return nil
	}
	var exempt []string
	for _, name := range r.KeyAttestationScenarios {
		if _, ok := scenarios[name]; ok {
			exempt = append(exempt, name)
		}
	}
	return exempt
}

// roleRunOf is how action did in a run, from the run's steps: each step of
// the action that ran (ok or failing) and carries a stored verdict
// (FCAFStepOutcome.Verdict) counts; a step without a verdict counts as not
// run. The action is failing when a step is broken (a step that passed with
// verdict broken is a false pass, counted in FailedSteps and
// FalsePassSteps), else finding when one is a wallet finding, else unjudged
// when one is unjudged, else ok when one works, else not_run. The second
// value lists the scenario base names of the broken steps, every one
// (FailedFixtures stops at MaxFCAFFailedFixtures), once each in step order,
// or of the unjudged steps of an unjudged action. A failing step of a
// scenario in exempt (a jwt-proof run's scenarios that kept key attestation,
// which a wallet without it is expected to fail) counts as not run.
func roleRunOf(
	action string,
	steps []FCAFStepOutcome,
	url string,
	exempt []string,
) (FCAFRoleRun, []string) {
	run := FCAFRoleRun{Status: FCAFRunNotRun, RunURL: url}
	isExempt := func(step FCAFStepOutcome) bool {
		if step.Status != FCAFRunFailing {
			return false
		}
		scenario, _, _ := strings.Cut(FCAFContractFixture(step.FixtureID), "#")
		return scenario != "" && slices.Contains(exempt, scenario)
	}
	counted := func(step FCAFStepOutcome) bool {
		return step.Action == action && step.Status != FCAFRunNotRun && step.Verdict != "" &&
			!isExempt(step)
	}
	var broken, finding, unjudged []FCAFStepOutcome
	works := 0
	for _, step := range steps {
		if !counted(step) {
			continue
		}
		run.StepsRun++
		switch step.Verdict {
		case FCAFStepBroken:
			broken = append(broken, step)
			if step.Status == FCAFRunOK {
				run.FalsePassSteps++
			}
		case FCAFStepWalletFinding:
			finding = append(finding, step)
		case FCAFStepUnjudged:
			unjudged = append(unjudged, step)
		case FCAFStepWorks:
			works++
		}
	}
	fixturesOf := func(verdict string) []string {
		return failedFixtures(steps, action, func(step FCAFStepOutcome) bool {
			return counted(step) && step.Verdict == verdict
		})
	}
	run.FailedFixtures = fixturesOf(FCAFStepBroken)
	run.FindingFixtures = fixturesOf(FCAFStepWalletFinding)
	run.UnjudgedFixtures = fixturesOf(FCAFStepUnjudged)
	run.FailedSteps = len(broken)
	run.FindingSteps = len(finding)
	run.UnjudgedSteps = len(unjudged)
	named := broken
	switch {
	case len(broken) > 0:
		run.Status = FCAFRunFailing
		for _, step := range broken {
			if step.FailedCommand != "" {
				run.FailedCommand = step.FailedCommand
				break
			}
		}
		run.FixtureID = FCAFContractFixture(broken[0].FixtureID)
	case len(finding) > 0:
		run.Status = FCAFRunFinding
		run.FixtureID = FCAFContractFixture(finding[0].FixtureID)
	case len(unjudged) > 0:
		run.Status = FCAFRunUnjudged
		run.FixtureID = FCAFContractFixture(unjudged[0].FixtureID)
		named = unjudged
	case works > 0:
		run.Status = FCAFRunOK
	}
	fixtures := make([]string, len(named))
	for i, step := range named {
		fixtures[i] = FCAFContractFixture(step.FixtureID)
	}
	return run, fixtureScenarios(fixtures)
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

// WalletCheckFailures gives the failed commands of the wallet checks
// (WalletCheckFailureCommands) of a wallet action path, for the outcome of
// the role the action was saved for (its fcaf_role in contract, as
// FCAFActionRoles reads it); nil when the path resolves to no wallet action.
// Each action is read once.
func WalletCheckFailures(
	app core.App,
	contract *walletroles.Contract,
) func(action string) []string {
	cache := map[string][]string{}
	return func(action string) []string {
		if checks, ok := cache[action]; ok {
			return checks
		}
		var checks []string
		record, err := canonify.Resolve(app, action)
		if err == nil && record != nil && record.Collection().Name == "wallet_actions" {
			var outcome walletroles.Outcome
			if role, ok := contract.Role(savedProvenance(record).FCAFRole); ok {
				outcome = role.Outcome
			}
			checks = WalletCheckFailureCommands(record.GetString("code"), outcome)
		}
		cache[action] = checks
		return checks
	}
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
	return report, nil
}

// FCAFWrittenActions maps each role whose action is written (current,
// incomplete or stale) to the action's path; a missing or unmanaged role has
// none. A stale action runs until a campaign writes it again; coverage keeps
// it out_of_date whatever the run shows.
func FCAFWrittenActions(coverage []FCAFRoleCoverage) map[string]string {
	written := make(map[string]string, len(coverage))
	for _, role := range coverage {
		switch role.Status {
		case FCAFCurrent, FCAFIncomplete, FCAFStale:
			written[role.Role] = role.Action
		}
	}
	return written
}
