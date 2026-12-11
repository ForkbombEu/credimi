// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package actionauthor

import (
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"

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

// FCAFOpenedLink says that a completed Maestro openLink of a run opened
// exactly the value of a step parameter; Browser that it opened it only in
// the browser (a direct open wins).
type FCAFOpenedLink struct {
	Browser bool `json:"browser"`
}

// DecodeFCAFOpenedLinks reads the opened_links a mobile step returned
// (keyed by step parameter): nil (unknown) when raw is not an object, else
// one entry per key whose value is an object, so a present empty object
// says that no parameter's link opened.
func DecodeFCAFOpenedLinks(raw any) map[string]FCAFOpenedLink {
	switch value := raw.(type) {
	case map[string]FCAFOpenedLink:
		return value
	case map[string]any:
		links := make(map[string]FCAFOpenedLink, len(value))
		for key, entry := range value {
			fields, ok := entry.(map[string]any)
			if !ok {
				continue
			}
			browser, _ := fields["browser"].(bool)
			links[key] = FCAFOpenedLink{Browser: browser}
		}
		return links
	}
	return nil
}

// FCAFLinkOpened reports whether the link of step parameter key opened in
// the wallet, given the run's opened links, whether the action passed and
// the facts of the session it opens: a direct open always does; a browser
// open only for a DC API request, which the browser hands to the wallet.
// known is false when the run's opened links are unknown (nil); then an
// action that passed counts as having opened its link, since nothing
// contradicts it, so an unknown open fact never makes a step broken.
func FCAFLinkOpened(
	links map[string]FCAFOpenedLink,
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
	parameters map[string]any,
	composed bool,
	index int,
) string {
	name := fcafLinkName(contract, roleName, parameters)
	if name == "" || !composed {
		return name
	}
	return fmt.Sprintf("action_%d_%s", index, name)
}

// fcafLinkName is the name of the parameter that carries an action's link,
// as the action's code names it: its role's first parameter, else
// linkParameter; "" when the action has none.
func fcafLinkName(
	contract *walletroles.Contract,
	roleName string,
	parameters map[string]any,
) string {
	if contract != nil {
		if role, ok := contract.Role(roleName); ok && len(role.Parameters) > 0 {
			return role.Parameters[0]
		}
	}
	return linkParameter(parameters)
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

// linkScheme is the scheme of the link an action's parameters open, when
// that link is the deeplink its session-creating step returned (the link of
// every FCAF scenario's session); "" when that step did not complete or
// returned none, so an action whose link is another value never qualifies
// for unhandled_link.
func (j *fcafStepJudge) linkScheme(parameters map[string]any) string {
	createID := walletroles.SessionCreateStep(parameters)
	if createID == "" || !j.results[createID].Completed {
		return ""
	}
	output, _ := j.results[createID].Output.(map[string]any)
	body, _ := output["body"].(map[string]any)
	deeplink, _ := body["deeplink"].(string)
	scheme, _, found := strings.Cut(deeplink, ":")
	if !found {
		return ""
	}
	return scheme
}

// judge sets the facts and the verdict of an ok or failing outcome of an
// action with parameters, whose link is the step parameter key, given the
// links its step opened (nil: unknown, which never alone stops an action
// before delivery); unhandled says the failing action stopped at the
// openLink of its own link because no app on the device handles it.
func (j *fcafStepJudge) judge(
	outcome *FCAFStepOutcome,
	parameters map[string]any,
	key string,
	links map[string]FCAFOpenedLink,
	unhandled bool,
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
		opened, knownOpen := FCAFLinkOpened(links, key, passed, facts)
		wallet = FCAFLinkWallet(facts, opened)
		delivered = FCAFLinkDelivered(opened || !knownOpen, wallet)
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
		if unhandled && link {
			outcome.Stop = FCAFStopUnhandledLink
		}
	}
	outcome.Wallet = string(wallet)
	if !known {
		return
	}
	outcome.Verdict = JudgeFCAFStep(role.Outcome, link, passed, outcome.Stop, wallet)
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
// it opened (FCAFLinkOpened; callers pass true when that is unknown), or
// Capture shows the wallet answered, held or was issued the session (wallet,
// after FCAFLinkWallet and before an issued credential is read as accepted
// or refused, is completed, declined, silent or issued), so Capture's
// evidence wins over a missing open.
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
// received (silent) once the link opened (FCAFLinkOpened), since Capture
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
