// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package actionauthor

import (
	"regexp"
	"strings"

	"github.com/forkbombeu/credimi/pkg/fcaf/validators"
	"github.com/forkbombeu/credimi/pkg/fcaf/walletroles"
	"github.com/forkbombeu/credimi/pkg/internal/pipeline"
	"github.com/forkbombeu/credimi/pkg/internal/pipelineexpr"
)

// Why a wallet action's step failed (FCAFStepOutcome.Cause), from Capture's
// record of the session the action's parameter opened (fcafStepCause). An
// empty cause proves nothing: the step counts as broken, as before causes
// were recorded.
const (
	// FCAFCauseWallet: the wallet received the request or offer and did not
	// do what the role requires: a wallet finding.
	FCAFCauseWallet = "wallet"
	// FCAFCauseAction: the wallet did what the role requires and the action
	// did not recognize it: the action is broken.
	FCAFCauseAction = "action"
	// FCAFCauseUnknown: Capture records no wallet request at all, so the
	// wallet may never have received the request (the link was not opened,
	// the browser hid the page): the step cannot judge the wallet.
	FCAFCauseUnknown = "unknown"
)

// HTTP methods of the steps that create and read back a Capture session.
const (
	httpRequestUse  = "http-request"
	httpMethodGet   = "GET"
	sessionIDSuffix = ".outputs.body.session_id"
)

// fcafParameterSource is an action parameter taken from the response body of
// the step that created the session (group 1), as the scenarios pass it.
var fcafParameterSource = regexp.MustCompile(
	`^\$\{\{\s*([A-Za-z0-9_.-]+)\.outputs\.body\.[A-Za-z0-9_.]+\s*\}\}$`,
)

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

// fcafSessionCreateStep is the step that created the session an action's
// parameters open: the step whose response body a parameter is taken from;
// "" when no parameter is.
func fcafSessionCreateStep(parameters map[string]any) string {
	for _, value := range parameters {
		text, _ := value.(string)
		if match := fcafParameterSource.FindStringSubmatch(strings.TrimSpace(text)); match != nil {
			return match[1]
		}
	}
	return ""
}

// fcafSessionFetches returns the IDs of the steps that read back the session
// createID created: GET http-request steps whose URL holds exactly one
// expression, createID's session_id (walletroles' sessionFetches rule).
func fcafSessionFetches(steps []pipeline.StepDefinition, createID string) []string {
	if createID == "" {
		return nil
	}
	ref := createID + sessionIDSuffix
	var fetches []string
	for _, step := range steps {
		if step.Use != httpRequestUse || step.With.Payload == nil ||
			!strings.EqualFold(stringValue(step.With.Payload["method"]), httpMethodGet) {
			continue
		}
		url := stringValue(step.With.Payload["url"])
		if refs := pipelineexpr.ExpressionRefs(url); len(refs) == 1 && refs[0] == ref {
			fetches = append(fetches, step.ID)
		}
	}
	return fetches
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

// maestroAssertionPrefix starts what Maestro prints for an assertion
// (assertVisible, assertNotVisible, extendedWaitUntil, assertTrue).
const maestroAssertionPrefix = "Assert that "

// fcafCauseOf is the cause of a failing step of an action whose role has
// outcome, from what Capture recorded of its session and the Maestro command
// the action stopped at (failedCommand). A strict-success role fails the
// wallet when the wallet received the request, did not complete it and the
// action stopped at an assertion (the screen it waited for never came); a
// stop at a tap or an input is the action's own (its selector, a keyboard
// over the button), so it proves nothing. Its action fails when the exchange
// succeeded. A strict-rejection role fails the wallet only when the verifier
// validated a presentation it had to refuse (an issuer may refuse by design
// and still record the credential as issued); a tolerant role accepts any
// wallet answer, so a completed exchange fails the action. A session no
// wallet ever called is unknown, except for a strict-rejection role, whose
// wallet may refuse before retrieving anything.
func fcafCauseOf(
	capture validators.CaptureOutcome,
	outcome walletroles.Outcome,
	failedCommand string,
) string {
	switch outcome {
	case walletroles.OutcomeSuccess:
		switch capture {
		case validators.CapturePresentationValidated, validators.CaptureCredentialIssued:
			return FCAFCauseAction
		case validators.CaptureWalletStopped:
			if strings.HasPrefix(failedCommand, maestroAssertionPrefix) {
				return FCAFCauseWallet
			}
		case validators.CaptureNotReached:
			return FCAFCauseUnknown
		}
	case walletroles.OutcomeRejection:
		if capture == validators.CapturePresentationValidated {
			return FCAFCauseWallet
		}
	case walletroles.OutcomeTolerant:
		switch capture {
		case validators.CapturePresentationValidated, validators.CaptureCredentialIssued:
			return FCAFCauseAction
		case validators.CaptureNotReached:
			return FCAFCauseUnknown
		}
	}
	return ""
}

// fcafStepCause is the cause of a failing action whose parameters are
// parameters, whose FCAF role is role and that stopped at failedCommand:
// fcafCauseOf of the Capture record its session's fetch read
// (fcafSessionRecord) and of the role's outcome in contract. Empty without a
// contract, a known role or a fetched record.
func fcafStepCause(
	steps []pipeline.StepDefinition,
	results map[string]FCAFStepResult,
	parameters map[string]any,
	contract *walletroles.Contract,
	role string,
	failedCommand string,
) string {
	if contract == nil {
		return ""
	}
	definition, ok := contract.Role(role)
	if !ok {
		return ""
	}
	record := fcafSessionRecord(
		fcafSessionFetches(steps, fcafSessionCreateStep(parameters)),
		results,
	)
	if record == nil {
		return ""
	}
	return fcafCauseOf(
		validators.ClassifyCaptureSession(record),
		definition.Outcome,
		failedCommand,
	)
}

// FCAFUnreachedSteps names the steps whose evidence cannot judge the wallet
// because the wallet step stopped before the wallet received its request: for
// every wallet step with an action of outcomes that did not run, or that
// failed with cause action or unknown, the step itself and the session fetches
// of those actions, each mapped to the wallet step's ID.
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
			for _, fetch := range fcafSessionFetches(
				definition.Steps,
				fcafSessionCreateStep(parameters[i]),
			) {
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
		return outcome.Cause == FCAFCauseAction || outcome.Cause == FCAFCauseUnknown
	default:
		return false
	}
}
