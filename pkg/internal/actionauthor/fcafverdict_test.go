// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package actionauthor

import (
	"slices"
	"testing"

	"github.com/forkbombeu/credimi/pkg/fcaf/validators"
	"github.com/forkbombeu/credimi/pkg/fcaf/walletroles"
	"github.com/forkbombeu/credimi/pkg/internal/errorcodes"
	"github.com/forkbombeu/credimi/pkg/internal/pipeline"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// verifierRecord is a Capture verifier session record delivered by
// reference.
func verifierRecord(status string) map[string]any {
	return map[string]any{
		"session_id":       "v1",
		"status":           status,
		"request_delivery": "by_reference",
	}
}

// issuerRecord is a Capture issuance session record with the wallet requests
// Capture attributed to it.
func issuerRecord(status string, requests ...map[string]any) map[string]any {
	recorded := make([]any, len(requests))
	for i, request := range requests {
		recorded[i] = request
	}
	return map[string]any{
		"session_id":        "i1",
		"status":            status,
		"issuer_identifier": "https://issuer.example",
		"raw":               map[string]any{"oid4vci_requests": recorded},
	}
}

// acceptedIssuance is an issued credential the wallet notified as accepted.
func acceptedIssuance() map[string]any {
	record := issuerRecord("credential_issued")
	record["events"] = []any{map[string]any{
		"type":   "notification_received",
		"detail": map[string]any{"event": "credential_accepted"},
	}}
	return record
}

func TestJudgeFCAFStep(t *testing.T) {
	const (
		success   = walletroles.OutcomeSuccess
		rejection = walletroles.OutcomeRejection
		tolerant  = walletroles.OutcomeTolerant
		wait      = walletroles.OutcomeWait
	)
	type wallet = validators.CaptureWallet
	const (
		completed   = validators.CaptureWalletCompleted
		declined    = validators.CaptureWalletDeclined
		silent      = validators.CaptureWalletSilent
		notReceived = validators.CaptureWalletNotReceived
		unknown     = validators.CaptureWalletUnknown
		issued      = validators.CaptureWalletIssued
	)
	cases := []struct {
		name    string
		outcome walletroles.Outcome
		link    bool
		passed  bool
		stop    string
		wallet  wallet
		want    string
	}{
		{"success passed", success, true, true, "", completed, FCAFStepWorks},
		{"success passed, declined", success, true, true, "", declined, FCAFStepWorks},
		{"success passed, not received", success, true, true, "", notReceived, FCAFStepBroken},
		{"success passed, unknown", success, true, true, "", unknown, FCAFStepWorks},
		{
			"success wallet check",
			success,
			true,
			false,
			FCAFStopWalletCheck,
			unknown,
			FCAFStepWalletFinding,
		},
		{
			"success before delivery",
			success,
			true,
			false,
			FCAFStopBeforeDelivery,
			declined,
			FCAFStepBroken,
		},
		{
			"success check, completed",
			success,
			true,
			false,
			FCAFStopCheck,
			completed,
			FCAFStepBroken,
		},
		{
			"success check, declined",
			success,
			true,
			false,
			FCAFStopCheck,
			declined,
			FCAFStepWalletFinding,
		},
		{
			"success check, silent",
			success,
			true,
			false,
			FCAFStopCheck,
			silent,
			FCAFStepWalletFinding,
		},
		{
			"success check, not received",
			success,
			true,
			false,
			FCAFStopCheck,
			notReceived,
			FCAFStepUnjudged,
		},
		{"success check, unknown", success, true, false, FCAFStopCheck, unknown, FCAFStepUnjudged},
		{"success check, issued", success, true, false, FCAFStopCheck, issued, FCAFStepUnjudged},
		{
			"success interaction, completed",
			success,
			true,
			false,
			FCAFStopInteraction,
			completed,
			FCAFStepBroken,
		},
		{
			"success interaction, declined",
			success,
			true,
			false,
			FCAFStopInteraction,
			declined,
			FCAFStepWalletFinding,
		},
		{
			"success interaction, silent",
			success,
			true,
			false,
			FCAFStopInteraction,
			silent,
			FCAFStepBroken,
		},
		{
			"success interaction, not received",
			success,
			true,
			false,
			FCAFStopInteraction,
			notReceived,
			FCAFStepUnjudged,
		},
		{"rejection passed", rejection, true, true, "", declined, FCAFStepWorks},
		{"rejection passed, completed", rejection, true, true, "", completed, FCAFStepBroken},
		{
			"rejection wallet check",
			rejection,
			true,
			false,
			FCAFStopWalletCheck,
			declined,
			FCAFStepWalletFinding,
		},
		{
			"rejection before delivery",
			rejection,
			true,
			false,
			FCAFStopBeforeDelivery,
			unknown,
			FCAFStepBroken,
		},
		{
			"rejection check, completed",
			rejection,
			true,
			false,
			FCAFStopCheck,
			completed,
			FCAFStepWalletFinding,
		},
		{
			"rejection check, declined",
			rejection,
			true,
			false,
			FCAFStopCheck,
			declined,
			FCAFStepBroken,
		},
		{"rejection check, silent", rejection, true, false, FCAFStopCheck, silent, FCAFStepBroken},
		{
			"rejection check, not received",
			rejection,
			true,
			false,
			FCAFStopCheck,
			notReceived,
			FCAFStepUnjudged,
		},
		{
			"rejection interaction, completed",
			rejection,
			true,
			false,
			FCAFStopInteraction,
			completed,
			FCAFStepWalletFinding,
		},
		{"tolerant passed", tolerant, true, true, "", notReceived, FCAFStepWorks},
		{
			"tolerant wallet check",
			tolerant,
			true,
			false,
			FCAFStopWalletCheck,
			completed,
			FCAFStepWalletFinding,
		},
		{
			"tolerant check, completed",
			tolerant,
			true,
			false,
			FCAFStopCheck,
			completed,
			FCAFStepBroken,
		},
		{
			"tolerant check, declined",
			tolerant,
			true,
			false,
			FCAFStopCheck,
			declined,
			FCAFStepBroken,
		},
		{
			"tolerant check, unknown",
			tolerant,
			true,
			false,
			FCAFStopCheck,
			unknown,
			FCAFStepUnjudged,
		},
		{"wait check, silent", wait, true, false, FCAFStopCheck, silent, FCAFStepBroken},
		{"no link, passed", success, false, true, "", unknown, FCAFStepWorks},
		{"no link, failed", success, false, false, FCAFStopCheck, unknown, FCAFStepBroken},
		{"no link wait, failed", wait, false, false, FCAFStopInteraction, unknown, FCAFStepBroken},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(
				t,
				tc.want,
				JudgeFCAFStep(tc.outcome, tc.link, tc.passed, tc.stop, tc.wallet),
			)
		})
	}
}

// verdictRun is a pipeline that creates a Capture session, runs one action
// of role on it and reads the session back; more appends other steps.
func verdictRun(role string, more ...pipeline.StepDefinition) *pipeline.WorkflowDefinition {
	steps := slices.Concat([]pipeline.StepDefinition{
		sessionCreate("create"),
		fcafRunStep("wallet", "", map[string]any{
			"action_id":  fcafRunPrefix + role,
			"parameters": map[string]any{"deeplink": "${{ create.outputs.body.deeplink }}"},
		}),
		sessionFetch("fetch", "create"),
	}, more)
	return &pipeline.WorkflowDefinition{Steps: steps}
}

func sessionCreate(id string) pipeline.StepDefinition {
	return pipeline.StepDefinition{StepSpec: pipeline.StepSpec{
		ID:  id,
		Use: "http-request",
		With: pipeline.StepInputs{
			Payload: map[string]any{"method": "POST", "url": "https://capture/sessions"},
		},
	}}
}

func sessionFetch(id, createID string) pipeline.StepDefinition {
	return pipeline.StepDefinition{StepSpec: pipeline.StepSpec{
		ID:  id,
		Use: "http-request",
		With: pipeline.StepInputs{Payload: map[string]any{
			"method": "GET",
			"url":    "https://capture/sessions/${{ " + createID + ".outputs.body.session_id }}",
		}},
	}}
}

func fetched(record any) FCAFStepResult {
	return FCAFStepResult{Completed: true, Output: map[string]any{"body": record}}
}

// TestFCAFRoleOutcomesOfVerdicts pins the facts and the verdict recorded for
// a wallet step: the wallet fact from Capture's record of the session its
// link opened (with the run's adjustments), where the action stopped, and
// the verdict of its role's outcome; the wallet step and its session fetch
// are unreached when the verdict is unjudged or the action failed before its
// link was delivered.
func TestFCAFRoleOutcomesOfVerdicts(t *testing.T) {
	const (
		present  = "fcaf-engagement-haip-vp"
		offer    = "getcredential-generic-credential-without-authentication"
		rejected = "fcaf-expect-request-rejected"
		observe  = "fcaf-observe-request"
		opened   = "Open ${deeplink}... COMPLETED\n"
		review   = "Assert that \"Review the request\" is visible... FAILED\n"
		tapShare = "Tap on \"Share\"... FAILED\n"
		// What Maestro prints for a labelled command, an openLink included.
		labelled = "Open settings... COMPLETED\n"
		browser  = "Open ${deeplink} in browser... COMPLETED\n"
		// The code of an action that opens its link itself, and three that
		// may print the open line without opening it: a label, a runFlow
		// env that changes ${deeplink}, a label split by U+2028.
		openCode  = "appId: eu.example\n---\n- openLink: ${deeplink}\n"
		labelCode = openCode + "- tapOn:\n    text: Settings\n    label: Open ${deeplink}\n"
		envCode   = "appId: eu.example\n---\n- runFlow:\n    env:\n" +
			"      deeplink: https://example.org\n    commands:\n      - openLink: ${deeplink}\n"
		lsepCode = openCode + "- tapOn:\n    text: Settings\n" +
			"    label: \"x\\u2028Open ${deeplink}\"\n"
	)
	byValue := verifierRecord("created")
	byValue["request_delivery"] = "by_value"
	dcAPI := verifierRecord("created")
	dcAPI["dc_api"] = map[string]any{}
	tokenRejected := map[string]any{
		"path": "/token", "method": "POST", "at": "2026-12-01T10:00:00Z",
		"response": map[string]any{"status": 400.0},
	}
	// A second issuance in the run, notified as accepted.
	notified := []pipeline.StepDefinition{
		sessionCreate("create-2"),
		fcafRunStep("wallet-2", "", map[string]any{
			"action_id":  fcafRunPrefix + offer,
			"parameters": map[string]any{"deeplink": "${{ create-2.outputs.body.deeplink }}"},
		}),
		sessionFetch("fetch-2", "create-2"),
	}
	cases := []struct {
		name    string
		role    string
		more    []pipeline.StepDefinition
		record  any // the fetched record; nil: the fetch failed
		stdout  string
		code    string // the action's code; "": unknown
		passed  bool
		wallet  validators.CaptureWallet
		stop    string
		verdict string
	}{
		{
			name: "by value, received in the link", role: present, record: byValue,
			stdout: opened + review,
			wallet: validators.CaptureWalletSilent, stop: FCAFStopCheck,
			verdict: FCAFStepWalletFinding,
		},
		{
			name: "by value, link not opened", role: present, record: byValue,
			stdout: review,
			wallet: validators.CaptureWalletNotReceived, stop: FCAFStopBeforeDelivery,
			verdict: FCAFStepBroken,
		},
		{
			name: "by value, a labelled command is not the link", role: present, record: byValue,
			stdout: labelled + review,
			wallet: validators.CaptureWalletNotReceived, stop: FCAFStopBeforeDelivery,
			verdict: FCAFStepBroken,
		},
		{
			name: "by value, opened in the browser", role: present, record: byValue,
			stdout: browser + review,
			wallet: validators.CaptureWalletNotReceived, stop: FCAFStopBeforeDelivery,
			verdict: FCAFStepBroken,
		},
		{
			name: "DC API, opened in the browser", role: present, record: dcAPI,
			stdout: browser + tapShare,
			wallet: validators.CaptureWalletNotReceived, stop: FCAFStopInteraction,
			verdict: FCAFStepUnjudged,
		},
		{
			name: "by value, the code opens the link", role: present, record: byValue,
			stdout: opened + review, code: openCode,
			wallet: validators.CaptureWalletSilent, stop: FCAFStopCheck,
			verdict: FCAFStepWalletFinding,
		},
		{
			name: "by value, a label of the code prints the open line", role: present,
			record: byValue, stdout: opened + review, code: labelCode,
			wallet: validators.CaptureWalletNotReceived, stop: FCAFStopBeforeDelivery,
			verdict: FCAFStepBroken,
		},
		{
			name: "by value, a runFlow env sets the link", role: present, record: byValue,
			stdout: opened + review, code: envCode,
			wallet: validators.CaptureWalletNotReceived, stop: FCAFStopBeforeDelivery,
			verdict: FCAFStepBroken,
		},
		{
			name: "by value, a label line split by U+2028", role: present, record: byValue,
			stdout: "x\u2028Open ${deeplink}... COMPLETED\n" + review, code: lsepCode,
			wallet: validators.CaptureWalletNotReceived, stop: FCAFStopBeforeDelivery,
			verdict: FCAFStepBroken,
		},
		{
			name: "issued, a labelled openLink", role: offer,
			record: issuerRecord("credential_issued"), stdout: labelled + review,
			wallet: validators.CaptureWalletUnknown, stop: FCAFStopCheck,
			verdict: FCAFStepUnjudged,
		},
		{
			name: "retrieved, a labelled openLink", role: present,
			record: verifierRecord("request_retrieved"), stdout: labelled + review,
			wallet: validators.CaptureWalletSilent, stop: FCAFStopCheck,
			verdict: FCAFStepWalletFinding,
		},
		{
			name: "by reference, never retrieved", role: present, record: verifierRecord("created"),
			stdout: opened + review,
			wallet: validators.CaptureWalletNotReceived, stop: FCAFStopCheck,
			verdict: FCAFStepUnjudged,
		},
		{
			name: "retrieved, stopped at a check", role: present,
			record: verifierRecord("request_retrieved"), stdout: opened + review,
			wallet: validators.CaptureWalletSilent, stop: FCAFStopCheck,
			verdict: FCAFStepWalletFinding,
		},
		{
			name: "retrieved, stopped at a tap", role: present,
			record: verifierRecord("request_retrieved"), stdout: opened + tapShare,
			wallet: validators.CaptureWalletSilent, stop: FCAFStopInteraction,
			verdict: FCAFStepBroken,
		},
		{
			name: "validated, stopped at a tap", role: present,
			record: verifierRecord("presentation_validated"), stdout: opened + tapShare,
			wallet: validators.CaptureWalletCompleted, stop: FCAFStopInteraction,
			verdict: FCAFStepBroken,
		},
		{
			name: "no record", role: present, stdout: opened + review,
			stop: FCAFStopCheck, verdict: FCAFStepUnjudged,
		},
		{
			name: "issued, the run notifies elsewhere", role: offer, more: notified,
			record: issuerRecord("credential_issued"), stdout: opened + review,
			wallet: validators.CaptureWalletDeclined, stop: FCAFStopCheck,
			verdict: FCAFStepWalletFinding,
		},
		{
			name: "issued, the run never notifies", role: offer,
			record: issuerRecord("credential_issued"), stdout: opened + review,
			wallet: validators.CaptureWalletUnknown, stop: FCAFStopCheck,
			verdict: FCAFStepUnjudged,
		},
		{
			name: "issuer refused", role: offer,
			record: issuerRecord("created", tokenRejected), stdout: opened + review,
			wallet: validators.CaptureWalletDeclined, stop: FCAFStopCheck,
			verdict: FCAFStepWalletFinding,
		},
		{
			name: "rejection: validated", role: rejected,
			record: verifierRecord("presentation_validated"), stdout: opened + review,
			wallet: validators.CaptureWalletCompleted, stop: FCAFStopCheck,
			verdict: FCAFStepWalletFinding,
		},
		{
			name: "rejection: passed, validated", role: rejected, passed: true,
			record: verifierRecord("presentation_validated"), stdout: opened,
			wallet: validators.CaptureWalletCompleted, verdict: FCAFStepBroken,
		},
		{
			name: "success: passed, never received", role: present, passed: true,
			record: verifierRecord("created"), stdout: opened,
			wallet: validators.CaptureWalletNotReceived, verdict: FCAFStepBroken,
		},
		{
			name: "tolerant: retrieved", role: observe,
			record: verifierRecord("request_retrieved"), stdout: opened + review,
			wallet: validators.CaptureWalletSilent, stop: FCAFStopCheck,
			verdict: FCAFStepBroken,
		},
	}
	contract := fcafTestScope(t).Contract
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			definition := verdictRun(tc.role, tc.more...)
			results := map[string]FCAFStepResult{
				"create": {Completed: true},
				"wallet": {
					Failed: true,
					Code:   errorcodes.MobileAutomationStepError,
					Stdout: tc.stdout,
				},
				"fetch":    {Failed: true},
				"create-2": {Completed: true},
				"wallet-2": {Completed: true},
				"fetch-2":  fetched(acceptedIssuance()),
			}
			if tc.passed {
				results["wallet"] = FCAFStepResult{Completed: true, Stdout: tc.stdout}
			}
			if tc.record != nil {
				results["fetch"] = fetched(tc.record)
			}
			var code func(string) (string, bool)
			if tc.code != "" {
				code = func(action string) (string, bool) {
					require.Equal(t, fcafRunPrefix+tc.role, action)
					return tc.code, true
				}
			}
			outcomes := FCAFRoleOutcomesOf(definition, results, nil, nil, contract, nil, code)
			step := outcomes.Steps[0]
			assert.Equal(t, string(tc.wallet), step.Wallet)
			assert.Equal(t, tc.stop, step.Stop)
			assert.Equal(t, tc.verdict, step.Verdict)
			assert.Empty(t, step.Cause)

			// Without a contract no verdict; the facts stay those of the
			// open line alone.
			unjudged := FCAFRoleOutcomesOf(definition, results, nil, nil, nil, nil, nil).Steps[0]
			if tc.code == "" {
				assert.Equal(t, step.Stop, unjudged.Stop)
			}
			assert.Empty(t, unjudged.Verdict)

			unreached := FCAFUnreachedSteps(definition, outcomes)
			if !tc.passed && (tc.verdict == FCAFStepUnjudged || tc.stop == FCAFStopBeforeDelivery) {
				assert.Equal(t, map[string]string{"wallet": "wallet", "fetch": "wallet"}, unreached)
			} else {
				assert.Empty(t, unreached)
			}
		})
	}
}

// TestLinkOpened pins the openLink lines Maestro prints (cli-2.13.0
// OpenLinkCommand.description()) for the link parameter, direct or in the
// browser, and that a label, another parameter or a failed open never count.
func TestLinkOpened(t *testing.T) {
	type opened struct{ direct, inBrowser bool }
	for line, want := range map[string]opened{
		"Open ${deeplink}... COMPLETED":                                   {direct: true},
		"Open ${deeplink} in browser... COMPLETED":                        {inBrowser: true},
		"Open ${deeplink} with auto verification... COMPLETED":            {direct: true},
		"Open ${deeplink} with auto verification in browser... COMPLETED": {inBrowser: true},
		"Open ${deeplink}... FAILED":                                      {},
		"Open ${deeplink} in browser... FAILED":                           {},
		"Open ${deeplink}_2... COMPLETED":                                 {},
		"Open ${deeplink_2}... COMPLETED":                                 {},
		"Open ${deeplink} in settings... COMPLETED":                       {},
		"Open settings... COMPLETED":                                      {},
		"Open https://capture.example/sessions/x in browser... COMPLETED": {},
		"Tap\u2028Open ${deeplink}... COMPLETED":                          {direct: true},
		"Tap\rOpen ${deeplink} in browser... COMPLETED":                   {inBrowser: true},
	} {
		direct, inBrowser := linkOpened("Launch app... COMPLETED\n"+line+"\n", "deeplink")
		assert.Equal(t, want, opened{direct, inBrowser}, line)
	}
	direct, inBrowser := linkOpened("Open ${}... COMPLETED", "")
	assert.False(t, direct || inBrowser)
}

// TestMaestroLines pins that Maestro output splits into lines as Python's
// str.splitlines() splits them in the runner.
func TestMaestroLines(t *testing.T) {
	assert.Equal(t,
		[]string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "", "l"},
		maestroLines("a\r\nb\rc\vd\fe\x1cf\x1dg\x1eh\u0085i\u2028j\u2029k\n\nl\n"),
	)
	assert.Empty(t, maestroLines(""))
	assert.Equal(t, []string{"\x85"}, maestroLines("\x85"), "a lone byte is no U+0085")
}

// TestCodeTrustsOpenLink pins when an open line of a parameter can only come
// from the code's own openLink of it.
func TestCodeTrustsOpenLink(t *testing.T) {
	const header = "appId: eu.example\n---\n"
	for name, tc := range map[string]struct {
		code, parameter string
		want            bool
	}{
		"string form":     {header + "- openLink: ${deeplink}\n", "deeplink", true},
		"map form":        {header + "- openLink:\n    link: ${deeplink}\n", "deeplink", true},
		"in a retry body": {header + "- retry:\n    commands:\n      - openLink: ${deeplink}\n", "deeplink", true},
		"another parameter": {
			header + "- openLink: ${deeplink_2}\n", "deeplink", false,
		},
		"a literal link":  {header + "- openLink: https://example.org\n", "deeplink", false},
		"no parameter":    {header + "- openLink: ${deeplink}\n", "", false},
		"no command list": {"appId: eu.example\n", "deeplink", false},
		"does not parse":  {header + "- openLink: [\n", "deeplink", false},
		"a label of another parameter": {
			header + "- openLink: ${deeplink}\n- back:\n    label: \"  Open ${x}\"\n",
			"deeplink", false,
		},
		"a nested label": {
			header + "- openLink: ${deeplink}\n- repeat:\n    times: 1\n    commands:\n" +
				"      - back:\n          label: \"x\\fOpen ${deeplink}\"\n",
			"deeplink", false,
		},
		"a label that only mentions it": {
			header + "- openLink: ${deeplink}\n- back:\n    label: Reopen ${deeplink}\n",
			"deeplink", true,
		},
		"a nested runFlow env": {
			header + "- openLink: ${deeplink}\n- retry:\n    commands:\n      - runFlow:\n" +
				"          env:\n            deeplink: x\n          commands:\n            - back\n",
			"deeplink", false,
		},
		"a runFlow env of another name": {
			header + "- runFlow:\n    env:\n      other: x\n    commands:\n      - openLink: ${deeplink}\n",
			"deeplink", true,
		},
	} {
		assert.Equal(t, tc.want, CodeTrustsOpenLink(tc.code, tc.parameter), name)
	}
}

// TestFCAFRoleOutcomesOfAStoredCredentialOffer pins that the deeplink of a
// stored credential's offer step (${{ <step>.outputs }}, no Capture session
// to read back) counts as the action's link: once it opened, a stop at a
// check can't be judged; without the open line the action never delivered it.
func TestFCAFRoleOutcomesOfAStoredCredentialOffer(t *testing.T) {
	definition := &pipeline.WorkflowDefinition{Steps: []pipeline.StepDefinition{
		{StepSpec: pipeline.StepSpec{ID: "offer", Use: "credential-offer"}},
		fcafRunStep("wallet", "", map[string]any{
			"action_id":  fcafRunPrefix + "getcredential-generic-credential-without-authentication",
			"parameters": map[string]any{"deeplink": "${{ offer.outputs }}"},
		}),
	}}
	contract := fcafTestScope(t).Contract
	review := "Assert that \"Review the request\" is visible... FAILED\n"
	for _, tc := range []struct {
		name, stdout, stop, verdict string
	}{
		{"opened", "Open ${deeplink}... COMPLETED\n" + review, FCAFStopCheck, FCAFStepUnjudged},
		{"not opened", review, FCAFStopBeforeDelivery, FCAFStepBroken},
	} {
		t.Run(tc.name, func(t *testing.T) {
			results := map[string]FCAFStepResult{
				"offer": {Completed: true},
				"wallet": {
					Failed: true,
					Code:   errorcodes.MobileAutomationStepError,
					Stdout: tc.stdout,
				},
			}
			step := FCAFRoleOutcomesOf(definition, results, nil, nil, contract, nil, nil).Steps[0]
			assert.Equal(t, tc.stop, step.Stop)
			assert.Equal(t, tc.verdict, step.Verdict)
		})
	}
}

// TestFCAFRoleOutcomesOfAWalletCheck pins that a failed command among the
// action's wallet checks stops at the wallet check, a wallet finding
// whatever Capture recorded.
func TestFCAFRoleOutcomesOfAWalletCheck(t *testing.T) {
	definition := verdictRun("fcaf-expect-request-rejected")
	results := map[string]FCAFStepResult{
		"wallet": {
			Failed: true,
			Code:   errorcodes.MobileAutomationStepError,
			Stdout: "Assert that \"Share\" is not visible... FAILED\n",
		},
		"fetch": fetched(verifierRecord("request_retrieved")),
	}
	checks := func(action string) []string {
		require.Equal(t, fcafRunPrefix+"fcaf-expect-request-rejected", action)
		return []string{`Assert that "Share" is not visible`}
	}
	step := FCAFRoleOutcomesOf(definition, results, nil, nil, fcafTestScope(t).Contract, checks, nil).Steps[0]
	assert.Equal(t, FCAFStopWalletCheck, step.Stop)
	assert.Equal(t, FCAFStepWalletFinding, step.Verdict)
}

// TestFCAFRoleOutcomesOfAComposedFlow pins that each action of a composed
// flow is judged on its own part of the output: an action that failed
// before its own "Open ${deeplink}... COMPLETED" line, on a session Capture
// records no request for, stopped before delivery (broken), even when an
// earlier action of the flow opened its link, and actions without
// parameters (a reset) are judged without a link.
func TestFCAFRoleOutcomesOfAComposedFlow(t *testing.T) {
	definition := &pipeline.WorkflowDefinition{Steps: []pipeline.StepDefinition{
		sessionCreate("create"),
		sessionCreate("create-2"),
		fcafRunStep("present", "", map[string]any{"actions": []any{
			map[string]any{"id": fcafRunPrefix + "fcaf-reset-and-onboard"},
			map[string]any{
				"id":         fcafRunPrefix + "fcaf-issue-pid",
				"parameters": map[string]any{"deeplink": "${{ create.outputs.body.deeplink }}"},
			},
			map[string]any{
				"id":         fcafRunPrefix + "fcaf-engagement-haip-vp",
				"parameters": map[string]any{"deeplink": "${{ create-2.outputs.body.deeplink }}"},
			},
		}}),
		sessionFetch("fetch", "create"),
		sessionFetch("fetch-2", "create-2"),
	}}
	stdout := "action " + fcafRunPrefix + "fcaf-reset-and-onboard... COMPLETED\n" +
		"  Open ${deeplink}... COMPLETED\n" +
		"action " + fcafRunPrefix + "fcaf-issue-pid... COMPLETED\n" +
		"  Tap on \"Scan\"... FAILED\n" +
		"action " + fcafRunPrefix + "fcaf-engagement-haip-vp... FAILED\n"
	outcomes := FCAFRoleOutcomesOf(definition, map[string]FCAFStepResult{
		"present": {Failed: true, Code: errorcodes.MobileAutomationStepError, Stdout: stdout},
		"fetch":   fetched(verifierRecord("request_retrieved")),
		"fetch-2": fetched(verifierRecord("created")),
	}, nil, nil, fcafTestScope(t).Contract, nil, nil)
	require.Len(t, outcomes.Steps, 3)
	assert.Equal(t, FCAFStepWorks, outcomes.Steps[0].Verdict)
	assert.Equal(t, FCAFStepWorks, outcomes.Steps[1].Verdict)
	assert.Equal(t, FCAFStopBeforeDelivery, outcomes.Steps[2].Stop)
	assert.Equal(t, FCAFStepBroken, outcomes.Steps[2].Verdict)
	assert.Equal(t, map[string]string{"present": "present", "fetch-2": "present"},
		FCAFUnreachedSteps(definition, outcomes))
}

// TestFCAFUnreachedStepsOfActionsThatDidNotRun pins that an action that did
// not run after an earlier action of its flow failed leaves its step and its
// session fetch unable to judge the wallet, and an action that completed does
// not.
func TestFCAFUnreachedStepsOfActionsThatDidNotRun(t *testing.T) {
	definition := &pipeline.WorkflowDefinition{Steps: []pipeline.StepDefinition{
		fcafRunStep("present", "", map[string]any{"actions": []any{
			map[string]any{"id": fcafRunPrefix + "fcaf-issue-pid"},
			map[string]any{
				"id":         fcafRunPrefix + "fcaf-engagement-haip-vp",
				"parameters": map[string]any{"deeplink": "${{ create.outputs.body.deeplink }}"},
			},
		}}),
		sessionFetch("fetch", "create"),
		fcafRunStep(
			"done",
			"",
			map[string]any{"action_id": fcafRunPrefix + "fcaf-engagement-haip-vp"},
		),
	}}
	stdout := "  Tap on \"Accept\"... FAILED\naction " + fcafRunPrefix + "fcaf-issue-pid... FAILED\n"
	outcomes := FCAFRoleOutcomesOf(definition, map[string]FCAFStepResult{
		"present": {Failed: true, Code: errorcodes.MobileAutomationStepError, Stdout: stdout},
		"done":    {Completed: true},
	}, nil, nil, nil, nil, nil)
	assert.Equal(t, map[string]string{"present": "present", "fetch": "present"},
		FCAFUnreachedSteps(definition, outcomes))
}

// TestFCAFUnreachedStepsOfFailingSteps pins that a failing wallet step is
// unreached, with its session fetch mapped to it, when its verdict is
// unjudged or it stopped before delivery, and not when its evidence judges
// the wallet.
func TestFCAFUnreachedStepsOfFailingSteps(t *testing.T) {
	const action = fcafRunPrefix + "fcaf-engagement-haip-vp"
	definition := verdictRun("fcaf-engagement-haip-vp")
	cases := []struct {
		name      string
		stop      string
		verdict   string
		unreached map[string]string
	}{
		{
			name: "unjudged", stop: FCAFStopCheck, verdict: FCAFStepUnjudged,
			unreached: map[string]string{"wallet": "wallet", "fetch": "wallet"},
		},
		{
			name: "before delivery", stop: FCAFStopBeforeDelivery, verdict: FCAFStepBroken,
			unreached: map[string]string{"wallet": "wallet", "fetch": "wallet"},
		},
		{
			name: "broken after delivery", stop: FCAFStopInteraction, verdict: FCAFStepBroken,
			unreached: map[string]string{},
		},
		{
			name: "wallet finding", stop: FCAFStopCheck, verdict: FCAFStepWalletFinding,
			unreached: map[string]string{},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			outcomes := &FCAFRoleOutcomes{Steps: []FCAFStepOutcome{{
				StepID:  "wallet",
				Action:  action,
				Status:  FCAFRunFailing,
				Stop:    tc.stop,
				Verdict: tc.verdict,
			}}}
			assert.Equal(t, tc.unreached, FCAFUnreachedSteps(definition, outcomes))
		})
	}
}

func TestSessionCreateStepIsDeterministic(t *testing.T) {
	parameters := map[string]any{
		"z": "${{ second.outputs.body.deeplink }}",
		"a": "https://capture/ui/sessions/${{ first.outputs.body.session_id }}/engage",
		"m": "literal",
	}
	for range 20 {
		assert.Equal(t, "first", walletroles.SessionCreateStep(parameters))
	}
}
