// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package actionauthor

import (
	"maps"
	"path"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/forkbombeu/credimi/pkg/fcaf/validators"
	"github.com/forkbombeu/credimi/pkg/fcaf/walletroles"
	"github.com/forkbombeu/credimi/pkg/internal/pipeline"
	"github.com/forkbombeu/credimi/pkg/internal/pipelineexpr"
)

// Why a wallet action's step failed, as reports stored before verdicts
// recorded it (FCAFStepOutcome.Cause). Only coverage reads them, for those
// reports.
const (
	// FCAFCauseWallet: the wallet received the request or offer and did not
	// do what the role requires: a wallet finding.
	FCAFCauseWallet = "wallet"
	// FCAFCauseAction: the wallet did what the role requires and the action
	// did not recognize it: the action is broken.
	FCAFCauseAction = "action"
	// FCAFCauseUnknown: Capture records no wallet request at all: the step
	// cannot judge the wallet.
	FCAFCauseUnknown = "unknown"
)

// Where a failed action stopped (FCAFStepOutcome.Stop); "" for an action
// that passed or did not run.
const (
	// FCAFStopWalletCheck: the failed command is one of the action's wallet
	// checks (WalletCheckFailureCommands of the code that ran).
	FCAFStopWalletCheck = "wallet_check"
	// FCAFStopBeforeDelivery: the action opens a link and failed before its
	// link was delivered (FCAFLinkDelivered).
	FCAFStopBeforeDelivery = "before_delivery"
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

// JudgeFCAFStep is the verdict on one wallet step of an action whose role
// has outcome; link says the action opens a link (its role has parameters),
// passed that its step ran it to the end, stop where it failed and wallet
// what Capture proves the wallet did with the link's session.
//
// Principle: a step is broken only with evidence that the wallet did its
// part, or that the action failed before the request reached the wallet;
// without evidence it can't be judged.
func JudgeFCAFStep(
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
	if wallet == validators.CaptureWalletIssued {
		// Issued without a notification proves nothing on its own.
		wallet = validators.CaptureWalletUnknown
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
	case FCAFStopWalletCheck:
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

// actionOutputSegment is the part of a step's Maestro output that belongs
// to its action at index: the whole output for a single action; in a
// composed flow, the lines after the previous action's label line up to
// this action's label line (or the end of the output when the flow stopped
// before it); "" when the output never reaches the action.
func actionOutputSegment(stdout string, ids []string, index int) string {
	if len(ids) <= 1 {
		return stdout
	}
	lines := maestroLines(stdout)
	start, label := 0, 0
	for i, line := range lines {
		if !maestroLabelCompleted.MatchString(line) && !maestroLabelFailed.MatchString(line) {
			continue
		}
		if label == index {
			return strings.Join(lines[start:i+1], "\n")
		}
		label++
		start = i + 1
	}
	if label == index {
		return strings.Join(lines[start:], "\n")
	}
	return ""
}

// maestroLines splits Maestro output into lines as Python's
// str.splitlines() does, so Credimi and the runner read the same lines: on
// "\n", "\r\n", "\r", "\v", "\f", "\x1c", "\x1d", "\x1e", U+0085, U+2028
// and U+2029, without a last empty line.
func maestroLines(text string) []string {
	var lines []string
	start := 0
	for i := 0; i < len(text); {
		r, size := utf8.DecodeRuneInString(text[i:])
		switch r {
		case '\n', '\r', '\v', '\f', '\x1c', '\x1d', '\x1e', '\u0085', '\u2028', '\u2029':
			lines = append(lines, text[start:i])
			if r == '\r' && i+1 < len(text) && text[i+1] == '\n' {
				size++
			}
			start = i + size
		}
		i += size
	}
	if start < len(text) {
		lines = append(lines, text[start:])
	}
	return lines
}

// linkOpened reports whether an action's Maestro output shows the openLink of
// its link parameter completed (cli-2.13.0 OpenLinkCommand.description()):
// direct for "Open ${<parameter>}... COMPLETED" or its " with auto
// verification" form, inBrowser for the " in browser" forms. A labelled
// command prints its label instead, which can spell such a line: only code
// that passes CodeTrustsOpenLink makes the line the action's own open
// (fcafStepJudge.opened).
func linkOpened(segment, parameter string) (direct, inBrowser bool) {
	if parameter == "" {
		return false, false
	}
	link := "Open ${" + parameter + "}"
	for _, line := range maestroLines(segment) {
		rest, ok := strings.CutPrefix(strings.TrimSpace(line), link)
		if !ok {
			continue
		}
		rest = strings.TrimPrefix(rest, " with auto verification")
		switch rest {
		case "... COMPLETED":
			direct = true
		case " in browser... COMPLETED":
			inBrowser = true
		}
	}
	return direct, inBrowser
}

// FCAFLinkOpenedFor reports whether an action's link opened in the wallet,
// given its trusted open lines (linkOpened, CodeTrustsOpenLink) and the
// facts of the session it opened: a direct open always does; a browser open
// only for a DC API request, which the browser hands to the wallet.
func FCAFLinkOpenedFor(direct, inBrowser bool, facts validators.CaptureFacts) bool {
	return direct || inBrowser && facts.Delivery == validators.CaptureDeliveryDCAPI
}

// linkParameter is the parameter that carries an action's link: the session
// link (walletroles.SessionLink), else the first parameter, by sorted key,
// whose value is a pipeline expression, such as the deeplink a stored
// credential's offer step returns (${{ <step>.outputs }}).
func linkParameter(parameters map[string]any) string {
	if key, _ := walletroles.SessionLink(parameters); key != "" {
		return key
	}
	for _, key := range slices.Sorted(maps.Keys(parameters)) {
		text, _ := parameters[key].(string)
		if len(pipelineexpr.ExpressionRefs(text)) > 0 {
			return key
		}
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
	// actionCode: the code of an action, ok false when it is unknown.
	actionCode func(action string) (string, bool)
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
	actionCode func(action string) (string, bool),
) *fcafStepJudge {
	judge := &fcafStepJudge{
		fetches:      fcafSessionFetchIndex(steps),
		results:      results,
		contract:     contract,
		walletChecks: walletChecks,
		actionCode:   actionCode,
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
// action with parameters, whose output is segment.
func (j *fcafStepJudge) judge(
	outcome *FCAFStepOutcome,
	parameters map[string]any,
	segment string,
) {
	if outcome.Status != FCAFRunOK && outcome.Status != FCAFRunFailing {
		return
	}
	passed := outcome.Status == FCAFRunOK
	link := len(parameters) > 0
	var role walletroles.Role
	known := false
	if j.contract != nil {
		role, known = j.contract.Role(outcome.Role)
	}
	wallet := validators.CaptureWalletUnknown
	delivered := false
	if link {
		facts := validators.DescribeCaptureSession(j.record(parameters))
		opened := j.opened(outcome.Action, role, parameters, segment, facts)
		wallet = FCAFLinkWallet(facts, opened)
		delivered = FCAFLinkDelivered(opened, wallet)
		if wallet == validators.CaptureWalletIssued {
			// Issued without a notification is a refusal only when the
			// wallet notifies acceptance elsewhere in the run.
			wallet = validators.CaptureWalletUnknown
			if j.notifies {
				wallet = validators.CaptureWalletDeclined
			}
		}
	}
	if !passed {
		var checks []string
		if j.walletChecks != nil {
			checks = j.walletChecks(outcome.Action)
		}
		outcome.Stop = FCAFStopOf(outcome.FailedCommand, checks, link, delivered)
	}
	outcome.Wallet = string(wallet)
	if !known {
		return
	}
	outcome.Verdict = JudgeFCAFStep(role.Outcome, link, passed, outcome.Stop, wallet)
}

// opened reports whether action's link opened in the wallet
// (FCAFLinkOpenedFor): its output segment shows the openLink of its link
// parameter (the role's first parameter, else linkParameter) completed, and
// its code, when known, makes that line its own (CodeTrustsOpenLink).
func (j *fcafStepJudge) opened(
	action string,
	role walletroles.Role,
	parameters map[string]any,
	segment string,
	facts validators.CaptureFacts,
) bool {
	parameter := linkParameter(parameters)
	if len(role.Parameters) > 0 {
		parameter = role.Parameters[0]
	}
	direct, inBrowser := linkOpened(segment, parameter)
	if !direct && !inBrowser {
		return false
	}
	if j.actionCode != nil {
		if code, ok := j.actionCode(action); ok && !CodeTrustsOpenLink(code, parameter) {
			return false
		}
	}
	return FCAFLinkOpenedFor(direct, inBrowser, facts)
}

// FCAFStopOf is where a failed action stopped at failedCommand: one of
// checks (the wallet check failure commands of the code that ran), before
// its link was delivered (link and not delivered, FCAFLinkDelivered), an
// assertion, or any other interaction.
func FCAFStopOf(failedCommand string, checks []string, link, delivered bool) string {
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

// FCAFLinkDelivered reports whether an action's link reached the wallet:
// it opened (FCAFLinkOpenedFor), or Capture shows the wallet answered, held
// or was issued the session (wallet, after FCAFLinkWallet and before an
// issued credential is read as accepted or refused, is completed, declined,
// silent or issued), so Capture's evidence wins over a missing openLink
// line.
func FCAFLinkDelivered(opened bool, wallet validators.CaptureWallet) bool {
	switch wallet {
	case validators.CaptureWalletCompleted,
		validators.CaptureWalletDeclined,
		validators.CaptureWalletSilent,
		validators.CaptureWalletIssued:
		return true
	}
	return opened
}

// FCAFLinkWallet is what Capture proves the wallet did with the session an
// action's link opened: facts.Wallet, except that a verifier request carried
// in the link itself (any delivery but by_reference and dc_api) counts as
// received (silent) once the link opened (FCAFLinkOpenedFor), since Capture
// cannot see it received.
func FCAFLinkWallet(facts validators.CaptureFacts, opened bool) validators.CaptureWallet {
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
