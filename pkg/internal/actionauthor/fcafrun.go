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
	"io"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/forkbombeu/credimi/pkg/fcaf/aggregate"
	"github.com/forkbombeu/credimi/pkg/fcaf/walletroles"
	"github.com/forkbombeu/credimi/pkg/internal/canonify"
	"github.com/forkbombeu/credimi/pkg/internal/errorcodes"
	"github.com/forkbombeu/credimi/pkg/internal/pipeline"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/types"
)

// How a wallet action did in an FCAF pipeline run.
const (
	// FCAFRunOK: the step running the action completed, or failed in a later
	// action of its flow.
	FCAFRunOK = "ok"
	// FCAFRunFailing: the step failed in a Maestro flow (maestroFlowFailed)
	// inside this action.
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
// failed with the failure's Code and the Maestro output (Stdout) of a mobile
// step. A step that did not run has neither. Output is a completed step's
// output (the session record a Capture fetch read, for one). OpenedLinks are
// the step parameters whose link a mobile step's flow opened (nil: unknown).
type FCAFStepResult struct {
	Completed   bool
	Failed      bool
	Code        string
	Stdout      string
	Output      any
	OpenedLinks map[string]FCAFOpenedLink
}

// FCAFStepOutcome is how one wallet action of a pipeline step did: the
// role it runs, the step, the scenario fixture the step belongs to
// (<scenario file>#<scenario step id>) and its status. For an ok or failing
// action, Wallet is what Capture proves the wallet did with the session its
// link opened (validators.CaptureWallet, after the run's adjustments), Stop
// where a failing action stopped (FCAFStop*), and Verdict the step's
// verdict (JudgeFCAFStep; empty without the role's contract). Cause is read
// only from reports stored before verdicts.
type FCAFStepOutcome struct {
	StepID        string `json:"step_id"`
	Action        string `json:"action"`
	Role          string `json:"role"`
	FixtureID     string `json:"fixture_id"`
	Status        string `json:"status"`
	FailedCommand string `json:"failed_command,omitempty"`
	Cause         string `json:"cause,omitempty"`
	Wallet        string `json:"wallet,omitempty"`
	Stop          string `json:"stop,omitempty"`
	Verdict       string `json:"verdict,omitempty"`
}

// FCAFRoleOutcome sums the step outcomes of one wallet action: failing when
// any step is failing, else ok when any is ok, else not_run. Action is the
// action's path, which coverage matches against the wallet's actions; Role
// is its FCAF role (the saved fcaf_role, else the path's base name).
// FailedCommand, FixtureID and StepID are those of its first failing step.
type FCAFRoleOutcome struct {
	Action        string `json:"action"`
	Role          string `json:"role"`
	Status        string `json:"status"`
	OK            int    `json:"ok"`
	Failing       int    `json:"failing"`
	NotRun        int    `json:"not_run"`
	FailedCommand string `json:"failed_command,omitempty"`
	FixtureID     string `json:"fixture_id,omitempty"`
	StepID        string `json:"step_id,omitempty"`
}

// FCAFRoleOutcomes is the role_outcomes of a stored FCAF report: how each
// action of the pipeline's wallet did in the run, per step and per role.
type FCAFRoleOutcomes struct {
	// WalletPrefix is "<org>/<wallet>/" of the wallet the pipeline runs.
	WalletPrefix string            `json:"wallet_prefix"`
	Roles        []FCAFRoleOutcome `json:"roles"`
	Steps        []FCAFStepOutcome `json:"steps"`
}

// maestroLabelFailed is the line Maestro prints when the `runFlow` block of
// an action of a composed flow failed (pipeline.ActionFlowLabelPrefix).
var maestroLabelFailed = regexp.MustCompile(
	`^\s*` + regexp.QuoteMeta(pipeline.ActionFlowLabelPrefix) + `(.+?)\.\.\. FAILED\s*$`,
)

// maestroLabelCompleted is the line Maestro prints when the `runFlow` block
// of an action of a composed flow completed.
var maestroLabelCompleted = regexp.MustCompile(
	`^\s*` + regexp.QuoteMeta(pipeline.ActionFlowLabelPrefix) + `(.+?)\.\.\. COMPLETED\s*$`,
)

// maestroCommandCrash is the line Maestro prints when a command ends in an
// exception instead of a result (cli-2.13.0: the command, "...", then the
// exception), such as AndroidDriver.openLink's
// maestro.android.AndroidOperationFailedException: the command, possibly
// empty (a label that ends in a line break).
var maestroCommandCrash = regexp.MustCompile(
	`^\s*(.*?)\.\.\.(?:[a-z][a-z0-9_]*\.)+[A-Z][A-Za-z0-9_]*(?:Exception|Error)\b`,
)

// maestroOpenParameter is how Maestro describes a direct openLink of a
// parameter: "Open ${<name>}", with its optional " with auto verification".
// An open in the browser is not the wallet's: the browser failing to start
// says nothing about the wallet's schemes.
var maestroOpenParameter = regexp.MustCompile(
	`^Open \$\{([A-Za-z0-9_]+)\}(?: with auto verification)?$`,
)

// androidNoHandler is the error of Android's `am start` when no installed
// app handles a VIEW intent, with the scheme of the link it could not open.
var androidNoHandler = regexp.MustCompile(
	`^Error: Activity not started, unable to resolve Intent \{ act=android\.intent\.action\.VIEW` +
		` dat=([A-Za-z][A-Za-z0-9+.-]*):`,
)

// maestroResultLine is any command result Maestro prints; none follows the
// crash that ends a flow.
var maestroResultLine = regexp.MustCompile(`\.\.\. (?:COMPLETED|FAILED|SKIPPED|WARNED)\s*$`)

// fcafUnhandledOpen is an openLink of a parameter that ended a flow because
// no app on the device handles the link (unhandledOpenLink): the command,
// the parameter's name and the scheme Android could not resolve.
type fcafUnhandledOpen struct {
	Command   string
	Parameter string
	Scheme    string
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
// comes from its step's OpenedLinks. It returns nil when no step runs a
// wallet action.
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
		Roles:        []FCAFRoleOutcome{},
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
	for index, step := range definition.Steps {
		ids := stepActionIDs(step)
		result := results[step.ID]
		statuses, failedCommand, unhandled := actionStatuses(ids, result)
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
			unhandledLink := false
			if outcome.Status == FCAFRunFailing && unhandled != nil {
				// Only the action's own link, whose scheme Android could not
				// resolve, proves the wallet lacks a handler; any other
				// unhandled open stays unexplained.
				unhandledLink = unhandled.Parameter ==
					fcafLinkName(contract, outcome.Role, parameters[i]) &&
					strings.EqualFold(unhandled.Scheme, judge.linkScheme(parameters[i]))
				if !unhandledLink {
					outcome.Status = FCAFRunNotRun
				}
			}
			if outcome.Status == FCAFRunFailing {
				outcome.FailedCommand = failedCommand
			}
			key := fcafOpenedLinkKey(contract, outcome.Role, parameters[i], composed, i)
			judge.judge(&outcome, parameters[i], key, result.OpenedLinks, unhandledLink)
			outcomes.Steps = append(outcomes.Steps, outcome)
		}
	}
	for _, step := range outcomes.Steps {
		index := slices.IndexFunc(outcomes.Roles, func(r FCAFRoleOutcome) bool {
			return r.Action == step.Action
		})
		if index < 0 {
			outcomes.Roles = append(outcomes.Roles, FCAFRoleOutcome{
				Action: step.Action,
				Role:   step.Role,
			})
			index = len(outcomes.Roles) - 1
		}
		role := &outcomes.Roles[index]
		switch step.Status {
		case FCAFRunFailing:
			if role.Failing == 0 {
				role.FailedCommand, role.FixtureID, role.StepID =
					step.FailedCommand, step.FixtureID, step.StepID
			}
			role.Failing++
		case FCAFRunOK:
			role.OK++
		default:
			role.NotRun++
		}
	}
	for i := range outcomes.Roles {
		role := &outcomes.Roles[i]
		switch {
		case role.Failing > 0:
			role.Status = FCAFRunFailing
		case role.OK > 0:
			role.Status = FCAFRunOK
		default:
			role.Status = FCAFRunNotRun
		}
	}
	slices.SortFunc(outcomes.Roles, func(a, b FCAFRoleOutcome) int {
		return cmp.Or(strings.Compare(a.Role, b.Role), strings.Compare(a.Action, b.Action))
	})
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

// actionStatuses returns the status of each of a step's actions, the
// Maestro command the failing one stopped at and, when that command is an
// openLink no installed app handles (unhandledOpenLink), that open. A
// completed step ran every action; a Maestro flow failure
// (maestroFlowFailed) of a single action is that action's, and in a composed
// flow it is the one whose label Maestro reports as FAILED, at the index of
// the labels reported COMPLETED before it (so an action the flow runs twice
// is told apart; the first entry of the failed action when that index names
// another): the actions before it ran, those after it did not. An unhandled
// openLink is the action's at the index of the labels completed before it,
// when those labels name the actions before it in order. Any other end
// leaves every action not run.
func actionStatuses(ids []string, result FCAFStepResult) ([]string, string, *fcafUnhandledOpen) {
	statuses := make([]string, len(ids))
	fill := func(status string) {
		for i := range statuses {
			statuses[i] = status
		}
	}
	switch {
	case result.Completed:
		fill(FCAFRunOK)
		return statuses, "", nil
	case !result.Failed || !maestroStepError(result.Code):
		fill(FCAFRunNotRun)
		return statuses, "", nil
	}
	fill(FCAFRunNotRun)
	if !maestroFlowFailed(result.Code, result.Stdout) {
		open, completed := unhandledOpenLink(result.Stdout)
		if open == nil || len(completed) >= len(ids) {
			return statuses, "", nil
		}
		for i, label := range completed {
			if ids[i] != "" && label != ids[i] {
				return statuses, "", nil
			}
		}
		for i := range completed {
			statuses[i] = FCAFRunOK
		}
		statuses[len(completed)] = FCAFRunFailing
		return statuses, open.Command, open
	}
	command := FailedMaestroCommand(result.Stdout)
	if len(ids) == 1 {
		statuses[0] = FCAFRunFailing
		return statuses, command, nil
	}
	failed, completed := "", 0
	for _, line := range strings.Split(result.Stdout, "\n") {
		line = strings.TrimRight(line, "\r")
		if maestroLabelCompleted.MatchString(line) {
			completed++
			continue
		}
		if match := maestroLabelFailed.FindStringSubmatch(line); match != nil {
			failed = strings.TrimSpace(match[1])
			break
		}
	}
	index := completed
	if index >= len(ids) || ids[index] != failed {
		index = slices.Index(ids, failed)
	}
	if index < 0 {
		return statuses, "", nil
	}
	for i := range index {
		statuses[i] = FCAFRunOK
	}
	statuses[index] = FCAFRunFailing
	return statuses, command, nil
}

// unhandledOpenLink finds, in the output of a Maestro flow that printed no
// FAILED command, the direct openLink of a parameter that ended the flow
// because no app on the device handles the link: the last command that
// crashed (maestroCommandCrash) is that open, Android's "unable to resolve
// Intent" (androidNoHandler) is on the very next line, and no command result
// follows, since Maestro stops at the crash (so text a flow printed earlier,
// an input or a label, cannot stand in for it). It returns the open and the
// action labels Maestro reported COMPLETED before it, in order; nil when
// there is none.
func unhandledOpenLink(stdout string) (*fcafUnhandledOpen, []string) {
	lines := strings.Split(stdout, "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], "\r")
	}
	crash := -1
	for i, line := range lines {
		if maestroCommandCrash.MatchString(line) {
			crash = i
		}
	}
	if crash < 0 || crash+1 >= len(lines) {
		return nil, nil
	}
	command := strings.TrimSpace(maestroCommandCrash.FindStringSubmatch(lines[crash])[1])
	name := maestroOpenParameter.FindStringSubmatch(command)
	scheme := androidNoHandler.FindStringSubmatch(lines[crash+1])
	if name == nil || scheme == nil {
		return nil, nil
	}
	for _, line := range lines[crash+1:] {
		if maestroResultLine.MatchString(line) {
			return nil, nil
		}
	}
	var completed []string
	for _, line := range lines[:crash] {
		if match := maestroLabelCompleted.FindStringSubmatch(line); match != nil {
			completed = append(completed, strings.TrimSpace(match[1]))
		}
	}
	return &fcafUnhandledOpen{Command: command, Parameter: name[1], Scheme: scheme[1]}, completed
}

// maestroStepError reports whether a failed mobile step's code can carry a
// Maestro failure: CRE301, the runner's code for a failed flow, or CRE315,
// the mobile workflow's code for a failure without its own code.
func maestroStepError(code string) bool {
	return code == errorcodes.MobileAutomationStepError || code == errorcodes.CommandExecutionFailed
}

// maestroFlowFailed reports whether a failed mobile step stopped in a Maestro
// command: the step's code can carry a Maestro failure (maestroStepError),
// which counts only when Maestro's output names a FAILED command.
func maestroFlowFailed(code, stdout string) bool {
	if !maestroStepError(code) {
		return false
	}
	for _, line := range strings.Split(stdout, "\n") {
		if maestroFailedLine.MatchString(strings.TrimRight(line, "\r")) {
			return true
		}
	}
	return false
}

// FailedMaestroCommand is the first command Maestro reports as FAILED that
// is not the label of an action's block (MaestroFailure).
func FailedMaestroCommand(stdout string) string {
	for _, line := range strings.Split(stdout, "\n") {
		match := maestroFailedLine.FindStringSubmatch(strings.TrimRight(line, "\r"))
		if match == nil {
			continue
		}
		command := strings.TrimSpace(match[1])
		if !strings.HasPrefix(command, pipeline.ActionFlowLabelPrefix) {
			return command
		}
	}
	command, _ := MaestroFailure(stdout)
	return command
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
// else of the first unjudged step, else of the stored outcome.
// FailedFixtures, FindingFixtures and UnjudgedFixtures are the contract
// fixture IDs (walletroles.Fixture.ID, FCAFContractFixture) of the broken,
// finding and unjudged steps, in step order, once each, at most
// MaxFCAFFailedFixtures, never nil. StepsRun is how many requests the action
// ran (ok or failing).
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
		switch statuses[id] {
		case "passed":
		case "failed":
			r.TestsFailed++
			if len(r.FailedTests) < MaxFCAFFailedTests {
				r.FailedTests = append(r.FailedTests, id)
			}
		case "blocked", "inconclusive":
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
// path was created at or after updated, the action record's last save:
// false when no run gave it an outcome, or when the action was saved since,
// so the run tested older code.
func (l *FCAFLastRun) RanAfter(path string, updated types.DateTime) bool {
	if l == nil {
		return false
	}
	ranAt, ran := l.ranAt[path]
	return ran && !updated.After(ranAt)
}

// evidence is the outcome of the action at path when the run that gave it
// ran the action after updated, its record's last save (RanAfter): only
// then is the pipeline's word on the action current. Nil otherwise, and for
// an action the run did not run (FCAFRunNotRun), which proves nothing.
func (l *FCAFLastRun) evidence(path string, updated types.DateTime) *fcafRunEvidence {
	run := l.Run(path)
	if run == nil || run.Status == FCAFRunNotRun || !l.RanAfter(path, updated) {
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
// for the action; its steps are judged by their stored verdict, or, in
// reports stored before verdicts, by legacyStepVerdict (the action's wallet
// checks, WalletCheckFailures, on contract's roles). A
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
	contract *walletroles.Contract,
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
	// Oldest first, so the newest run of each action and test wins.
	statuses := map[string]string{}
	roles := map[string]string{}
	walletChecks := WalletCheckFailures(app, contract)
	for i := len(runs) - 1; i >= 0; i-- {
		runs[i].apply(last, statuses, roles, resetAction, i == len(runs)-1, walletChecks, scenarios)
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
// for each in roles and the status of each test it ran in statuses; with
// base, a run without a report also leaves every other action not run.
// walletChecks gives the failed commands of an action's wallet checks
// (WalletCheckFailureCommands): a step failing at one is a finding step.
// scenarios are the suite's scenarios by base name (Contract.ScenarioNames).
func (r fcafFinishedRun) apply(
	last *FCAFLastRun,
	statuses, roles map[string]string,
	resetAction string,
	base bool,
	walletChecks func(action string) []string,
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
		for _, outcome := range r.report.RoleOutcomes.Roles {
			if outcome.Action == "" {
				continue
			}
			last.Actions[outcome.Action], last.brokenScenarios[outcome.Action] = roleRunOf(
				outcome,
				steps,
				walletChecks(outcome.Action),
				r.url,
				exempt,
			)
			roles[outcome.Action] = outcome.Role
			last.ranAt[outcome.Action] = r.result.GetDateTime("created")
		}
		return
	}
	if base {
		last.NotRun = &FCAFRoleRun{Status: FCAFRunNotRun, RunURL: r.url}
	}
	if failure, failed := r.state.Failures[aggregate.PreludeStepID]; failed && resetAction != "" &&
		maestroFlowFailed(failure.Code, failure.Stdout) {
		last.Actions[resetAction] = FCAFRoleRun{
			Status:        FCAFRunFailing,
			FailedSteps:   1,
			FailedCommand: FailedMaestroCommand(failure.Stdout),
			RunURL:        r.url,
		}
		last.ranAt[resetAction] = r.result.GetDateTime("created")
		delete(last.brokenScenarios, resetAction) // the prelude is no scenario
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

// roleRunOf is how an action did in a run, from its stored outcome and the
// run's steps: each step of the action that ran is judged by its stored
// verdict (FCAFStepOutcome.Verdict), or, in a report stored before
// verdicts, by legacyStepVerdict. The action is failing when a step is
// broken (a step that passed with verdict broken is a false pass, counted in
// FailedSteps and FalsePassSteps), else finding when one is a wallet
// finding, else unjudged when one is unjudged, else the outcome's status.
// Without stored steps for the action (a report written before steps were
// stored) the outcome's status and failure are kept. The second value lists
// the scenario base names of the broken steps, every one (FailedFixtures
// stops at MaxFCAFFailedFixtures), once each in step order, or of the
// unjudged steps of an unjudged action; without stored steps, the scenario
// of the outcome's fixture when failing. A failing step of a scenario in
// exempt (a jwt-proof run's scenarios that kept key attestation, which a
// wallet without it is expected to fail) counts neither as broken, nor as a
// finding or unjudged, nor as a step run; an action whose only failures are
// exempt is ok when another step passed, else not run.
func roleRunOf(
	outcome FCAFRoleOutcome,
	steps []FCAFStepOutcome,
	checks []string,
	url string,
	exempt []string,
) (FCAFRoleRun, []string) {
	run := FCAFRoleRun{
		Status:    outcome.Status,
		FixtureID: FCAFContractFixture(outcome.FixtureID),
		StepsRun:  outcome.OK + outcome.Failing,
		RunURL:    url,
	}
	isExempt := func(step FCAFStepOutcome) bool {
		if step.Status != FCAFRunFailing {
			return false
		}
		scenario, _, _ := strings.Cut(FCAFContractFixture(step.FixtureID), "#")
		return scenario != "" && slices.Contains(exempt, scenario)
	}
	verdictOf := func(step FCAFStepOutcome) string {
		if step.Verdict != "" {
			return step.Verdict
		}
		return legacyStepVerdict(step, checks)
	}
	var broken, finding, unjudged []FCAFStepOutcome
	exempted := 0
	for _, step := range steps {
		if step.Action != outcome.Action || step.Status == FCAFRunNotRun {
			continue
		}
		if isExempt(step) {
			exempted++
			continue
		}
		switch verdictOf(step) {
		case FCAFStepBroken:
			broken = append(broken, step)
			if step.Status == FCAFRunOK {
				run.FalsePassSteps++
			}
		case FCAFStepWalletFinding:
			finding = append(finding, step)
		case FCAFStepUnjudged:
			unjudged = append(unjudged, step)
		}
	}
	if !slices.ContainsFunc(steps, func(step FCAFStepOutcome) bool {
		return step.Action == outcome.Action
	}) {
		run.FailedSteps = outcome.Failing
		run.FailedCommand = outcome.FailedCommand
		if run.Status != FCAFRunFailing {
			return run, nil
		}
		return run, fixtureScenarios([]string{run.FixtureID})
	}
	fixturesOf := func(verdict string) []string {
		return failedFixtures(steps, outcome.Action, func(step FCAFStepOutcome) bool {
			return !isExempt(step) && verdictOf(step) == verdict
		})
	}
	run.FailedFixtures = fixturesOf(FCAFStepBroken)
	run.FindingFixtures = fixturesOf(FCAFStepWalletFinding)
	run.UnjudgedFixtures = fixturesOf(FCAFStepUnjudged)
	run.StepsRun -= exempted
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
	case exempted > 0 && run.Status == FCAFRunFailing:
		// Every failing step was exempt.
		run.FixtureID = ""
		run.Status = FCAFRunNotRun
		if outcome.OK > 0 {
			run.Status = FCAFRunOK
		}
	}
	fixtures := make([]string, len(named))
	for i, step := range named {
		fixtures[i] = FCAFContractFixture(step.FixtureID)
	}
	return run, fixtureScenarios(fixtures)
}

// legacyStepVerdict is the verdict of a step of a report stored before
// verdicts: a failing step is a wallet finding when it failed at one of
// checks (the action's wallet check failure commands) or its stored cause is
// FCAFCauseWallet, unjudged when its cause is FCAFCauseUnknown, else broken;
// a step that passed works.
func legacyStepVerdict(step FCAFStepOutcome, checks []string) string {
	switch {
	case step.Status != FCAFRunFailing:
		return FCAFStepWorks
	case slices.Contains(checks, step.FailedCommand) || step.Cause == FCAFCauseWallet:
		return FCAFStepWalletFinding
	case step.Cause == FCAFCauseUnknown:
		return FCAFStepUnjudged
	default:
		return FCAFStepBroken
	}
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
// FCAFActionRoles reads it; no outcome with a nil contract); nil when the
// path resolves to no wallet action. Each action is read once.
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
			if contract != nil {
				if role, ok := contract.Role(savedProvenance(record).FCAFRole); ok {
					outcome = role.Outcome
				}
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

// FCAFWrittenActions maps each role whose action is written and up to date
// (current or incomplete) to the action's path; a stale, missing or
// unmanaged role has none.
func FCAFWrittenActions(coverage []FCAFRoleCoverage) map[string]string {
	written := make(map[string]string, len(coverage))
	for _, role := range coverage {
		if role.Action != "" && (role.Status == FCAFCurrent || role.Status == FCAFIncomplete) {
			written[role.Role] = role.Action
		}
	}
	return written
}
