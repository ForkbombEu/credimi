// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package actionauthor

import (
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/forkbombeu/credimi/pkg/fcaf/engine"
	"github.com/forkbombeu/credimi/pkg/fcaf/validators"
	"github.com/forkbombeu/credimi/pkg/fcaf/walletroles"
	"github.com/forkbombeu/credimi/pkg/internal/pipeline"
	"github.com/forkbombeu/credimi/pkg/workflowengine/maestroflow"
)

// Where a failed action stopped (FCAFStepOutcome.Stop); "" for an action
// that passed or did not run.
const (
	// FCAFStopWalletCheck: the failed command is one of the action's wallet
	// checks (WalletCheckFailureCommands of the code that ran).
	FCAFStopWalletCheck = "wallet_check"
	// FCAFStopBeforeDelivery: the action opens a link and failed before its
	// link was delivered (fcafLinkDelivered).
	FCAFStopBeforeDelivery = "before_delivery"
	// FCAFStopUnhandledLink: the action's openLink of its own link parameter
	// ended because no app on the device handles the link (Android: "unable
	// to resolve Intent"): the wallet under test does not register the
	// link's scheme.
	FCAFStopUnhandledLink = "unhandled_link"
	// FCAFStopCheck: the failed command is an assertion ("Assert that ").
	FCAFStopCheck = "check"
	// FCAFStopInteraction: any other failed command (tap, input, swipe,
	// scroll, back, launch).
	FCAFStopInteraction = "interaction"
)

// The verdict of one wallet step (FCAFStepOutcome.Verdict).
const (
	FCAFStepWorks         = "works"
	FCAFStepWalletFinding = "wallet_finding"
	FCAFStepBroken        = "broken"
	FCAFStepUnjudged      = "unjudged"
)

// The `use` of the steps that create and read back a Capture session.
const (
	httpRequestUse = "http-request"
)

// maestroAssertionPrefix starts what Maestro prints for an assertion
// (assertVisible, assertNotVisible, extendedWaitUntil, assertTrue).
const maestroAssertionPrefix = "Assert that "

// FCAFStepFacts are what one ok or failing wallet step of an action shows:
// its role's Outcome and whether the role opens a link (Link: the role has
// parameters), whether it Passed, the FailedCommand and the WalletChecks
// (WalletCheckFailureCommands of the code that ran) of a failed step,
// Capture (DescribeCaptureSession of the session the link opened), the
// links the step opened (OpenedLinks, nil: unknown) under the step
// parameter LinkKey, whether the run's wallet notified credential_accepted
// for another issuer session (RunNotifies; always false for a replay) and
// whether the failed step ended at an openLink of its own link no app
// handles (UnhandledLink).
type FCAFStepFacts struct {
	Outcome       walletroles.Outcome
	Link          bool
	Passed        bool
	FailedCommand string
	WalletChecks  []string
	Capture       validators.CaptureFacts
	OpenedLinks   map[string]maestroflow.OpenedLink
	LinkKey       string
	RunNotifies   bool
	UnhandledLink bool
}

// FCAFStepJudgement is the judged step: Wallet what Capture proves the
// wallet did, Stop where a failed step stopped ("" for a pass), Verdict.
type FCAFStepJudgement struct {
	Wallet  validators.CaptureWallet
	Stop    string
	Verdict string
}

// JudgeFCAFStep judges one wallet step from its facts: the report
// (FCAFRoleOutcomesOf) and the authoring replay (Read action author capture
// session) both call it, so the same facts give the same verdict. An issued
// credential without a notification is silent (received, never
// acknowledged) when RunNotifies, else unknown; it proves delivery either way.
func JudgeFCAFStep(f FCAFStepFacts) FCAFStepJudgement {
	var j FCAFStepJudgement
	delivered := false
	if f.Link {
		opened, known := fcafLinkOpened(f.OpenedLinks, f.LinkKey, f.Passed, f.Capture)
		j.Wallet = fcafLinkWallet(f.Capture, opened)
		delivered = fcafLinkDelivered(opened || !known, j.Wallet)
		if j.Wallet == validators.CaptureWalletIssued {
			j.Wallet = validators.CaptureWalletUnknown
			if f.RunNotifies {
				j.Wallet = validators.CaptureWalletSilent
			}
		}
	}
	if !f.Passed {
		j.Stop = fcafStopOf(f.FailedCommand, f.WalletChecks, f.Link, delivered)
		if f.UnhandledLink && f.Link {
			j.Stop = FCAFStopUnhandledLink
		}
	}
	j.Verdict = judgeFCAFStep(f.Outcome, f.Link, f.Passed, j.Stop, j.Wallet)
	return j
}

// FCAFEvidenceTest is an FCAF test run on an authoring replay: its ID,
// Status and Message, and its Problems, the assertions that did not pass.
type FCAFEvidenceTest struct {
	ID       string
	Status   validators.Status
	Message  string
	Problems []FCAFEvidenceProblem
}

// FCAFEvidenceProblem is an assertion that did not pass: its Validator,
// Status and Message, and the Screenshot an evidence.screenshot_named
// assertion did not find (validators.DetailScreenshot).
type FCAFEvidenceProblem struct {
	Validator  string
	Status     validators.Status
	Message    string
	Screenshot string
}

// FCAFScreenCheck is a while-screen verdict screenshot of a tolerant role
// the replay did not take, and the screen its role names.
type FCAFScreenCheck struct {
	Screenshot string `json:"screenshot"`
	Screen     string `json:"screen"`
}

// FCAFEvidenceJudgement is the verdict of a passed authoring replay's FCAF
// evidence (JudgeFCAFEvidence): Verdict FCAFStepWorks, FCAFStepWalletFinding
// or FCAFStepBroken; Findings ("<test> <status>: <message>") the wallet's
// failed assertions; Defects ("<test>: <message>") the action's missing or
// misnamed screenshots; ScreenCheck the tolerant role's while-screen
// screenshots not taken, once each, and Unseen ("<test>: <message>") their
// failed assertions; Blocked the IDs of the blocked or inconclusive tests,
// once each. Lists are never nil.
type FCAFEvidenceJudgement struct {
	Verdict     string            `json:"verdict"`
	Findings    []string          `json:"findings"`
	Defects     []string          `json:"defects"`
	ScreenCheck []FCAFScreenCheck `json:"screen_check"`
	Unseen      []string          `json:"unseen"`
	Blocked     []string          `json:"blocked"`
}

// JudgeFCAFEvidence judges the tests of a passed replay of role's action
// as FCAFRoleRun.judge counts a role's tests, by each test's own status
// (FCAFTestKind): a failed test is a finding, with its failed or errored
// assertions (its own message when none), a blocked or inconclusive one
// blocked. A failed evidence.screenshot_named assertion is the action's
// defect instead (the pipeline cannot see screenshots), except for a
// tolerant role's while-screen screenshot: the wallet may never show that
// screen, so it is a finding, with a screen check when it failed. Any defect
// makes the replay broken, else any finding a wallet finding, else it works.
func JudgeFCAFEvidence(role walletroles.Role, tests []FCAFEvidenceTest) FCAFEvidenceJudgement {
	j := FCAFEvidenceJudgement{
		Findings:    []string{},
		Defects:     []string{},
		ScreenCheck: []FCAFScreenCheck{},
		Unseen:      []string{},
		Blocked:     []string{},
	}
	screenshotNamed := validators.EvidenceScreenshotNamedValidator{}.ID()
	for _, test := range tests {
		kind := FCAFTestKind(engine.ExecutionStatus(test.Status))
		if kind != FCAFVerdictFinding && kind != FCAFVerdictBlocked {
			continue
		}
		screenshots := false
		var failures []string
		for _, p := range test.Problems {
			problemKind := FCAFTestKind(engine.ExecutionStatus(p.Status))
			if problemKind != FCAFVerdictFinding && problemKind != FCAFVerdictBlocked {
				continue
			}
			if p.Validator != screenshotNamed {
				if problemKind == FCAFVerdictFinding {
					failures = append(
						failures,
						fmt.Sprintf("%s %s: %s", test.ID, p.Status, p.Message),
					)
				}
				continue
			}
			screenshots = true
			shot, whileScreen := fcafWhileScreenShot(role, p.Screenshot)
			if !whileScreen {
				j.Defects = append(j.Defects, fmt.Sprintf("%s: %s", test.ID, p.Message))
				continue
			}
			j.Findings = append(j.Findings, fmt.Sprintf("%s %s: %s", test.ID, p.Status, p.Message))
			if p.Status != validators.StatusFail {
				continue
			}
			j.Unseen = append(j.Unseen, fmt.Sprintf("%s: %s", test.ID, p.Message))
			check := FCAFScreenCheck{Screenshot: shot.Name, Screen: shot.Screen}
			if !slices.Contains(j.ScreenCheck, check) {
				j.ScreenCheck = append(j.ScreenCheck, check)
			}
		}
		switch {
		case kind == FCAFVerdictBlocked:
			j.Blocked = append(j.Blocked, test.ID)
		case len(failures) > 0:
			j.Findings = append(j.Findings, failures...)
		case !screenshots:
			j.Findings = append(
				j.Findings,
				fmt.Sprintf("%s %s: %s", test.ID, test.Status, test.Message),
			)
		}
	}
	switch {
	case len(j.Defects) > 0:
		j.Verdict = FCAFStepBroken
	case len(j.Findings) > 0:
		j.Verdict = FCAFStepWalletFinding
	default:
		j.Verdict = FCAFStepWorks
	}
	return j
}

// fcafWhileScreenShot is the while-screen screenshot name of a tolerant
// role; ok is false for any other role or screenshot.
func fcafWhileScreenShot(role walletroles.Role, name string) (walletroles.Screenshot, bool) {
	if role.Outcome != walletroles.OutcomeTolerant || name == "" {
		return walletroles.Screenshot{}, false
	}
	for _, shot := range role.Screenshots {
		if shot.Name == name && shot.When == walletroles.ScreenshotWhileScreen {
			return shot, true
		}
	}
	return walletroles.Screenshot{}, false
}

// judgeFCAFStep is the verdict on one wallet step of an action whose role
// has outcome; link says the action opens a link (its role has parameters),
// passed that its step ran it to the end, stop where it failed and wallet
// what Capture proves the wallet did with the link's session.
//
// Principle: a step is broken only with evidence that the wallet did its
// part, or that the action failed before the request reached the wallet;
// without evidence it can't be judged.
func judgeFCAFStep(
	outcome walletroles.Outcome,
	link bool,
	passed bool,
	stop string,
	wallet validators.CaptureWallet,
) string {
	if !link {
		// Only the action touched the wallet's UI.
		if passed {
			return FCAFStepWorks
		}
		return FCAFStepBroken
	}
	if passed {
		switch {
		case outcome == walletroles.OutcomeSuccess && wallet == validators.CaptureWalletNotReceived,
			outcome == walletroles.OutcomeRejection && wallet == validators.CaptureWalletCompleted:
			// A pass the wallet's own record contradicts.
			return FCAFStepBroken
		}
		return FCAFStepWorks
	}
	switch stop {
	case FCAFStopWalletCheck, FCAFStopUnhandledLink:
		return FCAFStepWalletFinding
	case FCAFStopBeforeDelivery:
		return FCAFStepBroken
	}
	switch wallet {
	case validators.CaptureWalletNotReceived, validators.CaptureWalletUnknown:
		return FCAFStepUnjudged
	}
	switch outcome {
	case walletroles.OutcomeSuccess:
		switch wallet {
		case validators.CaptureWalletDeclined:
			return FCAFStepWalletFinding
		case validators.CaptureWalletSilent:
			// The screen the action waited for never came; a stop at a tap
			// or an input is the action's own.
			if stop == FCAFStopCheck {
				return FCAFStepWalletFinding
			}
			return FCAFStepBroken
		default:
			return FCAFStepBroken
		}
	case walletroles.OutcomeRejection:
		if wallet == validators.CaptureWalletCompleted {
			return FCAFStepWalletFinding
		}
		return FCAFStepBroken
	default:
		// Tolerant and wait roles accept any wallet answer.
		return FCAFStepBroken
	}
}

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

// fcafLinkOpened reports whether the link of step parameter key opened in
// the wallet, given the run's opened links, whether the action passed and
// the facts of the session it opens: a direct open always does; a browser
// open only for a DC API request, which the browser hands to the wallet.
// known is false when the run's opened links are unknown (nil); then an
// action that passed counts as having opened its link, since nothing
// contradicts it, so an unknown open fact never makes a step broken.
func fcafLinkOpened(
	links map[string]maestroflow.OpenedLink,
	key string,
	passed bool,
	facts validators.CaptureFacts,
) (opened, known bool) {
	if links == nil {
		return passed, false
	}
	entry, found := links[key]
	return found && (!entry.Browser || facts.Delivery == validators.CaptureDeliveryDCAPI), true
}

// fcafOpenedLinkKey is the step parameter that carries the link of the
// action at index of a step: the action's link parameter (fcafLinkName), as
// `action_<index>_<name>` in a composed step (composeMobileFlow); "" when the
// action has none.
func fcafOpenedLinkKey(
	contract *walletroles.Contract,
	roleName string,
	composed bool,
	index int,
) string {
	name := fcafLinkName(contract, roleName)
	if name == "" || !composed {
		return name
	}
	return fmt.Sprintf("action_%d_%s", index, name)
}

// fcafLinkName is the name of the parameter that carries an action's link:
// its role's first parameter in the contract; "" when the role is unknown or
// has no parameters.
func fcafLinkName(contract *walletroles.Contract, roleName string) string {
	if contract == nil {
		return ""
	}
	if role, ok := contract.Role(roleName); ok && len(role.Parameters) > 0 {
		return role.Parameters[0]
	}
	return ""
}

// fcafStepJudge records the facts and the verdict of each wallet step of a
// run (FCAFRoleOutcomesOf).
type fcafStepJudge struct {
	// fetches: the session fetches of each session-creating step
	// (fcafSessionFetchIndex).
	fetches      map[string][]string
	results      map[string]FCAFStepResult
	contract     *walletroles.Contract
	walletChecks func(action string) []string
	// notifies: the run's wallet notified credential_accepted for an issuer
	// session.
	notifies bool
}

func newFCAFStepJudge(
	steps []pipeline.StepDefinition,
	results map[string]FCAFStepResult,
	prefix string,
	contract *walletroles.Contract,
	walletChecks func(action string) []string,
) *fcafStepJudge {
	judge := &fcafStepJudge{
		fetches:      fcafSessionFetchIndex(steps),
		results:      results,
		contract:     contract,
		walletChecks: walletChecks,
	}
	for _, step := range steps {
		ids := stepActionIDs(step)
		if len(ids) == 0 {
			continue
		}
		for i, parameters := range stepActionParameters(step) {
			if path.Dir(ids[i])+"/" != prefix {
				continue
			}
			record := judge.record(parameters)
			if validators.ClassifyCaptureSession(record) == validators.CaptureCredentialIssued &&
				validators.DescribeCaptureSession(
					record,
				).Wallet == validators.CaptureWalletCompleted {
				judge.notifies = true
				return judge
			}
		}
	}
	return judge
}

// record is the Capture record of the session an action's parameters open.
func (j *fcafStepJudge) record(parameters map[string]any) any {
	createID := walletroles.SessionCreateStep(parameters)
	if createID == "" {
		return nil
	}
	return fcafSessionRecord(j.fetches[createID], j.results)
}

// judge sets the facts and the verdict of an ok or failing outcome of an
// action of a role the contract knows (JudgeFCAFStep), whose link is the
// step parameter key, given the links its step opened (nil: unknown, which
// never alone stops an action before delivery); unhandled says the failing
// action stopped at the openLink of its own link because no app on the
// device handles it. A role the contract does not know gets no facts and no
// verdict.
func (j *fcafStepJudge) judge(
	outcome *FCAFStepOutcome,
	parameters map[string]any,
	key string,
	links map[string]maestroflow.OpenedLink,
	unhandled bool,
) {
	if (outcome.Status != FCAFRunOK && outcome.Status != FCAFRunFailing) || j.contract == nil {
		return
	}
	role, known := j.contract.Role(outcome.Role)
	if !known {
		return
	}
	facts := FCAFStepFacts{
		Outcome:       role.Outcome,
		Link:          len(role.Parameters) > 0,
		Passed:        outcome.Status == FCAFRunOK,
		FailedCommand: outcome.FailedCommand,
		OpenedLinks:   links,
		LinkKey:       key,
		RunNotifies:   j.notifies,
		UnhandledLink: unhandled,
	}
	if facts.Link {
		facts.Capture = validators.DescribeCaptureSession(j.record(parameters))
	}
	if !facts.Passed && j.walletChecks != nil {
		facts.WalletChecks = j.walletChecks(outcome.Action)
	}
	judged := JudgeFCAFStep(facts)
	outcome.Wallet, outcome.Stop, outcome.Verdict = string(
		judged.Wallet,
	), judged.Stop, judged.Verdict
}

// fcafStopOf is where a failed action stopped at failedCommand: one of
// checks (the wallet check failure commands of the code that ran), before
// its link was delivered (link and not delivered, fcafLinkDelivered), an
// assertion, or any other interaction.
func fcafStopOf(failedCommand string, checks []string, link, delivered bool) string {
	switch {
	case slices.Contains(checks, failedCommand):
		return FCAFStopWalletCheck
	case link && !delivered:
		return FCAFStopBeforeDelivery
	case strings.HasPrefix(failedCommand, maestroAssertionPrefix):
		return FCAFStopCheck
	default:
		return FCAFStopInteraction
	}
}

// fcafLinkDelivered reports whether an action's link reached the wallet:
// it opened (fcafLinkOpened; callers pass true when that is unknown), or
// Capture shows the wallet answered, held or was issued the session (wallet,
// after fcafLinkWallet and before an issued credential is read as accepted
// or refused, is completed, declined, silent or issued), so Capture's
// evidence wins over a missing open.
func fcafLinkDelivered(opened bool, wallet validators.CaptureWallet) bool {
	switch wallet {
	case validators.CaptureWalletCompleted,
		validators.CaptureWalletDeclined,
		validators.CaptureWalletSilent,
		validators.CaptureWalletIssued:
		return true
	}
	return opened
}

// fcafLinkWallet is what Capture proves the wallet did with the session an
// action's link opened: facts.Wallet, except that a verifier request carried
// in the link itself (any delivery but by_reference and dc_api) counts as
// received (silent) once the link opened (fcafLinkOpened), since Capture
// cannot see it received.
func fcafLinkWallet(facts validators.CaptureFacts, opened bool) validators.CaptureWallet {
	if facts.Wallet == validators.CaptureWalletNotReceived && opened &&
		facts.Delivery != "" &&
		facts.Delivery != validators.CaptureDeliveryByReference &&
		facts.Delivery != validators.CaptureDeliveryDCAPI {
		return validators.CaptureWalletSilent
	}
	return facts.Wallet
}

// FCAFUnreachedSteps names the steps whose evidence cannot judge the wallet
// because the wallet step stopped before the wallet received its request:
// for every wallet step with an action of outcomes that did not run, that
// failed before its link was delivered, or whose verdict is unjudged, the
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

func fcafStepUnreached(outcome FCAFStepOutcome) bool {
	switch outcome.Status {
	case FCAFRunNotRun:
		return true
	case FCAFRunFailing:
		return outcome.Verdict == FCAFStepUnjudged || outcome.Stop == FCAFStopBeforeDelivery
	default:
		return false
	}
}
