// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package actionauthor

import (
	"slices"
	"strings"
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
// link opened (with the run's adjustments) and whether its step opened that
// link (OpenedLinks), where the action stopped, and the verdict of its
// role's outcome; the wallet step and its session fetch are unreached when
// the verdict is unjudged or the action failed before its link was
// delivered.
func TestFCAFRoleOutcomesOfVerdicts(t *testing.T) {
	const (
		present  = "fcaf-engagement-haip-vp"
		offer    = "getcredential-generic-credential-without-authentication"
		rejected = "fcaf-expect-request-rejected"
		observe  = "fcaf-observe-request"
		review   = "Assert that \"Review the request\" is visible... FAILED\n"
		tapShare = "Tap on \"Share\"... FAILED\n"
	)
	opened := map[string]FCAFOpenedLink{"deeplink": {}}
	browser := map[string]FCAFOpenedLink{"deeplink": {Browser: true}}
	none := map[string]FCAFOpenedLink{}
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
		name   string
		role   string
		more   []pipeline.StepDefinition
		record any // the fetched record; nil: the fetch failed
		stdout string
		// links the step opened; nil: unknown.
		links   map[string]FCAFOpenedLink
		passed  bool
		wallet  validators.CaptureWallet
		stop    string
		verdict string
	}{
		{
			name: "by value, received in the link", role: present, record: byValue,
			stdout: review, links: opened,
			wallet: validators.CaptureWalletSilent, stop: FCAFStopCheck,
			verdict: FCAFStepWalletFinding,
		},
		{
			name: "by value, link not opened", role: present, record: byValue,
			stdout: review, links: none,
			wallet: validators.CaptureWalletNotReceived, stop: FCAFStopBeforeDelivery,
			verdict: FCAFStepBroken,
		},
		{
			name: "by value, a link opened with another value is not the link", role: present,
			record: byValue, stdout: review,
			links:  map[string]FCAFOpenedLink{"other": {}},
			wallet: validators.CaptureWalletNotReceived, stop: FCAFStopBeforeDelivery,
			verdict: FCAFStepBroken,
		},
		{
			name: "by value, unknown open fact", role: present, record: byValue,
			stdout: review,
			wallet: validators.CaptureWalletNotReceived, stop: FCAFStopCheck,
			verdict: FCAFStepUnjudged,
		},
		{
			name: "by value, opened in the browser", role: present, record: byValue,
			stdout: review, links: browser,
			wallet: validators.CaptureWalletNotReceived, stop: FCAFStopBeforeDelivery,
			verdict: FCAFStepBroken,
		},
		{
			name: "DC API, opened in the browser", role: present, record: dcAPI,
			stdout: tapShare, links: browser,
			wallet: validators.CaptureWalletNotReceived, stop: FCAFStopInteraction,
			verdict: FCAFStepUnjudged,
		},
		{
			name: "issued, link not opened", role: offer,
			record: issuerRecord("credential_issued"), stdout: review, links: none,
			wallet: validators.CaptureWalletUnknown, stop: FCAFStopCheck,
			verdict: FCAFStepUnjudged,
		},
		{
			name: "retrieved, link not opened", role: present,
			record: verifierRecord("request_retrieved"), stdout: review, links: none,
			wallet: validators.CaptureWalletSilent, stop: FCAFStopCheck,
			verdict: FCAFStepWalletFinding,
		},
		{
			name: "by reference, never retrieved", role: present, record: verifierRecord("created"),
			stdout: review, links: opened,
			wallet: validators.CaptureWalletNotReceived, stop: FCAFStopCheck,
			verdict: FCAFStepUnjudged,
		},
		{
			name: "retrieved, stopped at a check", role: present,
			record: verifierRecord("request_retrieved"), stdout: review, links: opened,
			wallet: validators.CaptureWalletSilent, stop: FCAFStopCheck,
			verdict: FCAFStepWalletFinding,
		},
		{
			name: "retrieved, stopped at a tap", role: present,
			record: verifierRecord("request_retrieved"), stdout: tapShare, links: opened,
			wallet: validators.CaptureWalletSilent, stop: FCAFStopInteraction,
			verdict: FCAFStepBroken,
		},
		{
			name: "validated, stopped at a tap", role: present,
			record: verifierRecord("presentation_validated"), stdout: tapShare, links: opened,
			wallet: validators.CaptureWalletCompleted, stop: FCAFStopInteraction,
			verdict: FCAFStepBroken,
		},
		{
			name: "no record", role: present, stdout: review, links: opened,
			stop: FCAFStopCheck, verdict: FCAFStepUnjudged,
		},
		{
			name: "issued, the run notifies elsewhere", role: offer, more: notified,
			record: issuerRecord("credential_issued"), stdout: review, links: opened,
			wallet: validators.CaptureWalletDeclined, stop: FCAFStopCheck,
			verdict: FCAFStepWalletFinding,
		},
		{
			name: "issued, the run never notifies", role: offer,
			record: issuerRecord("credential_issued"), stdout: review, links: opened,
			wallet: validators.CaptureWalletUnknown, stop: FCAFStopCheck,
			verdict: FCAFStepUnjudged,
		},
		{
			name: "issuer refused", role: offer,
			record: issuerRecord("created", tokenRejected), stdout: review, links: opened,
			wallet: validators.CaptureWalletDeclined, stop: FCAFStopCheck,
			verdict: FCAFStepWalletFinding,
		},
		{
			name: "rejection: validated", role: rejected,
			record: verifierRecord("presentation_validated"), stdout: review, links: opened,
			wallet: validators.CaptureWalletCompleted, stop: FCAFStopCheck,
			verdict: FCAFStepWalletFinding,
		},
		{
			name: "rejection: passed, validated", role: rejected, passed: true,
			record: verifierRecord("presentation_validated"), links: opened,
			wallet: validators.CaptureWalletCompleted, verdict: FCAFStepBroken,
		},
		{
			name: "success: passed, never received", role: present, passed: true,
			record: verifierRecord("created"), links: opened,
			wallet: validators.CaptureWalletNotReceived, verdict: FCAFStepBroken,
		},
		{
			// Nothing contradicts a pass whose opened links are unknown: the
			// by-value request travelled in the link it ran.
			name: "success: passed by value, unknown open fact", role: present, passed: true,
			record: byValue,
			wallet: validators.CaptureWalletSilent, verdict: FCAFStepWorks,
		},
		{
			name: "tolerant: retrieved", role: observe,
			record: verifierRecord("request_retrieved"), stdout: review, links: opened,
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
					Failed:      true,
					Code:        errorcodes.MobileAutomationStepError,
					Stdout:      tc.stdout,
					OpenedLinks: tc.links,
				},
				"fetch":    {Failed: true},
				"create-2": {Completed: true},
				"wallet-2": {Completed: true},
				"fetch-2":  fetched(acceptedIssuance()),
			}
			if tc.passed {
				results["wallet"] = FCAFStepResult{Completed: true, OpenedLinks: tc.links}
			}
			if tc.record != nil {
				results["fetch"] = fetched(tc.record)
			}
			outcomes := FCAFRoleOutcomesOf(definition, results, nil, nil, contract, nil)
			step := outcomes.Steps[0]
			assert.Equal(t, string(tc.wallet), step.Wallet)
			assert.Equal(t, tc.stop, step.Stop)
			assert.Equal(t, tc.verdict, step.Verdict)

			// Without a contract no verdict; the link is the session link,
			// so the facts stay the same.
			unjudged := FCAFRoleOutcomesOf(definition, results, nil, nil, nil, nil).Steps[0]
			assert.Equal(t, step.Stop, unjudged.Stop)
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

// TestDecodeFCAFOpenedLinks pins how a step's opened_links read back from
// history: absent or malformed is unknown (nil), a present empty object
// says no link opened.
func TestDecodeFCAFOpenedLinks(t *testing.T) {
	assert.Nil(t, DecodeFCAFOpenedLinks(nil))
	assert.Nil(t, DecodeFCAFOpenedLinks("deeplink"))
	empty := DecodeFCAFOpenedLinks(map[string]any{})
	assert.NotNil(t, empty)
	assert.Empty(t, empty)
	assert.Equal(t,
		map[string]FCAFOpenedLink{"a": {}, "b": {Browser: true}},
		DecodeFCAFOpenedLinks(map[string]any{
			"a": map[string]any{"browser": false},
			"b": map[string]any{"browser": true},
			"c": true,
		}),
	)
}

// TestFCAFLinkOpened pins the open fact of a link: a direct open always
// opens it in the wallet, a browser open only for a DC API request, and
// unknown opened links are not known and count as opened only for an action
// that passed.
func TestFCAFLinkOpened(t *testing.T) {
	dcAPI := validators.CaptureFacts{Delivery: validators.CaptureDeliveryDCAPI}
	links := map[string]FCAFOpenedLink{"direct": {}, "browser": {Browser: true}}
	for _, tc := range []struct {
		name          string
		links         map[string]FCAFOpenedLink
		key           string
		passed        bool
		facts         validators.CaptureFacts
		opened, known bool
	}{
		{"direct", links, "direct", false, validators.CaptureFacts{}, true, true},
		{"browser, not DC API", links, "browser", false, validators.CaptureFacts{}, false, true},
		{"browser, DC API", links, "browser", false, dcAPI, true, true},
		{"another key", links, "other", true, dcAPI, false, true},
		{"no key", links, "", true, dcAPI, false, true},
		{"unknown, failed", nil, "direct", false, dcAPI, false, false},
		{"unknown, passed", nil, "direct", true, dcAPI, true, false},
	} {
		opened, known := FCAFLinkOpened(tc.links, tc.key, tc.passed, tc.facts)
		assert.Equal(t, tc.opened, opened, tc.name)
		assert.Equal(t, tc.known, known, tc.name)
	}
}

// TestFCAFRoleOutcomesOfAStoredCredentialOffer pins that the deeplink of a
// stored credential's offer step (${{ <step>.outputs }}, no Capture session
// to read back) counts as the action's link: once it opened, a stop at a
// check can't be judged; when the step opened no link the action never
// delivered it; when that is unknown it can't be judged.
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
		name          string
		links         map[string]FCAFOpenedLink
		stop, verdict string
	}{
		{"opened", map[string]FCAFOpenedLink{"deeplink": {}}, FCAFStopCheck, FCAFStepUnjudged},
		{"not opened", map[string]FCAFOpenedLink{}, FCAFStopBeforeDelivery, FCAFStepBroken},
		{"unknown", nil, FCAFStopCheck, FCAFStepUnjudged},
	} {
		t.Run(tc.name, func(t *testing.T) {
			results := map[string]FCAFStepResult{
				"offer": {Completed: true},
				"wallet": {
					Failed:      true,
					Code:        errorcodes.MobileAutomationStepError,
					Stdout:      review,
					OpenedLinks: tc.links,
				},
			}
			step := FCAFRoleOutcomesOf(definition, results, nil, nil, contract, nil).Steps[0]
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
	step := FCAFRoleOutcomesOf(definition, results, nil, nil, fcafTestScope(t).Contract, checks).Steps[0]
	assert.Equal(t, FCAFStopWalletCheck, step.Stop)
	assert.Equal(t, FCAFStepWalletFinding, step.Verdict)
}

// TestFCAFRoleOutcomesOfAComposedFlow pins that each action of a composed
// flow is judged on its own link (the step parameter action_<index>_<name>,
// composeMobileFlow): an action whose link its step did not open, on a
// session Capture records no request for, stopped before delivery (broken),
// even when an earlier action of the flow opened its own link, and actions
// without parameters (a reset) are judged without a link.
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
		"action " + fcafRunPrefix + "fcaf-issue-pid... COMPLETED\n" +
		"  Tap on \"Scan\"... FAILED\n" +
		"action " + fcafRunPrefix + "fcaf-engagement-haip-vp... FAILED\n"
	outcomes := FCAFRoleOutcomesOf(definition, map[string]FCAFStepResult{
		"present": {
			Failed:      true,
			Code:        errorcodes.MobileAutomationStepError,
			Stdout:      stdout,
			OpenedLinks: map[string]FCAFOpenedLink{"action_1_deeplink": {}},
		},
		"fetch":   fetched(verifierRecord("request_retrieved")),
		"fetch-2": fetched(verifierRecord("created")),
	}, nil, nil, fcafTestScope(t).Contract, nil)
	require.Len(t, outcomes.Steps, 3)
	assert.Equal(t, FCAFStepWorks, outcomes.Steps[0].Verdict)
	assert.Equal(t, FCAFStepWorks, outcomes.Steps[1].Verdict)
	assert.Equal(t, FCAFStopBeforeDelivery, outcomes.Steps[2].Stop)
	assert.Equal(t, FCAFStepBroken, outcomes.Steps[2].Verdict)
	assert.Equal(t, map[string]string{"present": "present", "fetch-2": "present"},
		FCAFUnreachedSteps(definition, outcomes))

	// The action's own link is action_2_deeplink; the step parameter
	// deeplink is not it.
	for key, stop := range map[string]string{
		"action_2_deeplink": FCAFStopInteraction,
		"deeplink":          FCAFStopBeforeDelivery,
	} {
		outcomes := FCAFRoleOutcomesOf(definition, map[string]FCAFStepResult{
			"present": {
				Failed:      true,
				Code:        errorcodes.MobileAutomationStepError,
				Stdout:      stdout,
				OpenedLinks: map[string]FCAFOpenedLink{key: {}},
			},
			"fetch":   fetched(verifierRecord("request_retrieved")),
			"fetch-2": fetched(verifierRecord("created")),
		}, nil, nil, fcafTestScope(t).Contract, nil)
		assert.Equal(t, stop, outcomes.Steps[2].Stop, key)
	}
}

// unhandledOpenStdout is what Maestro 2.13 prints when the openLink of
// parameter name finds no app that handles the link (production run of
// 11/12/2026, eu-eaap:// on the EUDI wallet): no FAILED line, the stack trace
// after Android's error.
func unhandledOpenStdout(labels []string, open string) string {
	var out strings.Builder
	for _, label := range labels {
		out.WriteString("action " + fcafRunPrefix + label + "... COMPLETED\n")
	}
	out.WriteString("  Launch app \"eu.europa.ec.euidi\"... COMPLETED\n")
	out.WriteString("  " + open + "...maestro.android.AndroidOperationFailedException: " +
		"shell command failed (exit 1): Starting: Intent { act=android.intent.action.VIEW " +
		"dat=eu-eaap:///... }\n")
	out.WriteString("Error: Activity not started, unable to resolve Intent " +
		"{ act=android.intent.action.VIEW dat=eu-eaap:///... flg=0x10000000 xflg=0x4 }\n\n")
	out.WriteString("\tat maestro.drivers.AndroidDriver.openLink(AndroidDriver.kt:562)\n")
	out.WriteString("\t... 12 more\n")
	return out.String()
}

// deeplinkOutput is the output of a session-creating step that returned link.
func deeplinkOutput(link string) FCAFStepResult {
	return FCAFStepResult{Completed: true, Output: map[string]any{
		"body": map[string]any{"session_id": "s", "deeplink": link},
	}}
}

// TestFCAFRoleOutcomesOfAnUnhandledLink pins that an action whose direct
// openLink of its own link ended the flow because no app on the device
// handles the link's scheme (Maestro prints no FAILED line) fails there as a
// wallet finding, in a composed flow after the actions that completed and in
// a single-action step, so its tests are not read as unreached; and that any
// other output (another parameter, another scheme, an open in the browser, a
// later crash or result, labels that do not name the actions before it, no
// Android error) changes nothing.
func TestFCAFRoleOutcomesOfAnUnhandledLink(t *testing.T) {
	contract := fcafTestScope(t).Contract
	definition := &pipeline.WorkflowDefinition{Steps: []pipeline.StepDefinition{
		sessionCreate("create"),
		sessionCreate("create-2"),
		fcafRunStep("invoke", "", map[string]any{"actions": []any{
			map[string]any{"id": fcafRunPrefix + "fcaf-reset-and-onboard"},
			map[string]any{
				"id":         fcafRunPrefix + "fcaf-issue-pid",
				"parameters": map[string]any{"deeplink": "${{ create.outputs.body.deeplink }}"},
			},
			map[string]any{
				"id":         fcafRunPrefix + "fcaf-engagement-eu-eaap",
				"parameters": map[string]any{"deeplink": "${{ create-2.outputs.body.deeplink }}"},
			},
		}}),
		sessionFetch("fetch", "create"),
		sessionFetch("fetch-2", "create-2"),
	}}
	labels := []string{"fcaf-reset-and-onboard", "fcaf-issue-pid"}
	results := func(stdout, link string) map[string]FCAFStepResult {
		return map[string]FCAFStepResult{
			"create":   deeplinkOutput("openid-credential-offer://?credential_offer=x"),
			"create-2": deeplinkOutput(link),
			"invoke": {
				Failed:      true,
				Code:        errorcodes.CommandExecutionFailed,
				Stdout:      stdout,
				OpenedLinks: map[string]FCAFOpenedLink{"action_1_deeplink": {}},
			},
			"fetch":   fetched(issuerRecord("credential_issued")),
			"fetch-2": fetched(verifierRecord("created")),
		}
	}
	statuses := func(outcomes *FCAFRoleOutcomes) []string {
		out := make([]string, len(outcomes.Steps))
		for i, step := range outcomes.Steps {
			out[i] = step.Status
		}
		return out
	}
	const eaap = "eu-eaap://?client_id=x"

	for name, open := range map[string]string{
		"direct":            "Open ${deeplink}",
		"auto verification": "Open ${deeplink} with auto verification",
	} {
		for _, newline := range []string{"\n", "\r\n"} {
			stdout := strings.ReplaceAll(unhandledOpenStdout(labels, open), "\n", newline)
			outcomes := FCAFRoleOutcomesOf(
				definition,
				results(stdout, eaap),
				nil,
				nil,
				contract,
				nil,
			)
			require.Len(t, outcomes.Steps, 3, name)
			assert.Equal(
				t,
				[]string{FCAFRunOK, FCAFRunOK, FCAFRunFailing},
				statuses(outcomes),
				name,
			)
			step := outcomes.Steps[2]
			assert.Equal(t, open, step.FailedCommand, name)
			assert.Equal(t, FCAFStopUnhandledLink, step.Stop, name)
			assert.Equal(t, FCAFStepWalletFinding, step.Verdict, name)
			assert.Empty(t, FCAFUnreachedSteps(definition, outcomes), name)
		}
	}

	completedLabels := "action " + fcafRunPrefix + "fcaf-reset-and-onboard... COMPLETED\n" +
		"action " + fcafRunPrefix + "fcaf-issue-pid... COMPLETED\n"
	forgedPair := completedLabels + "  Input text x\n  Open ${deeplink}...maestro.android." +
		"AndroidOperationFailedException: y\nError: Activity not started, unable to resolve " +
		"Intent { act=android.intent.action.VIEW dat=eu-eaap:///...\n"
	for name, tc := range map[string]struct {
		stdout, link string
		want         []string
	}{
		// The actions before it ran; the open of another parameter is not
		// the action's own link.
		"another parameter": {
			unhandledOpenStdout(labels, "Open ${other}"), eaap,
			[]string{FCAFRunOK, FCAFRunOK, FCAFRunNotRun},
		},
		// The action's link has another scheme: the open was not its link.
		"another scheme": {
			unhandledOpenStdout(labels, "Open ${deeplink}"), "haip-vp://?x",
			[]string{FCAFRunOK, FCAFRunOK, FCAFRunNotRun},
		},
		// The browser failing to start says nothing about the wallet.
		"in browser": {
			unhandledOpenStdout(labels, "Open ${deeplink} in browser"), eaap,
			[]string{FCAFRunNotRun, FCAFRunNotRun, FCAFRunNotRun},
		},
		"no android error": {
			strings.Replace(unhandledOpenStdout(labels, "Open ${deeplink}"),
				"unable to resolve Intent", "permission denied", 1), eaap,
			[]string{FCAFRunNotRun, FCAFRunNotRun, FCAFRunNotRun},
		},
		// Text printed earlier cannot stand in for the crash the flow
		// ended on: another command's crash, or a result after it.
		"later crash": {
			forgedPair +
				"  Clear state of eu.europa.ec.euidi...maestro.android." +
				"AndroidOperationFailedException: z\n",
			eaap,
			[]string{FCAFRunNotRun, FCAFRunNotRun, FCAFRunNotRun},
		},
		// A label ending in a line break prints its real crash with an empty
		// command; it is still the last crash.
		"empty crash command": {
			forgedPair + "...maestro.android.AndroidOperationFailedException: z dat=bogus:///... }\n" +
				"Error: Activity not started, unable to resolve Intent " +
				"{ act=android.intent.action.VIEW dat=bogus:///... }\n",
			eaap,
			[]string{FCAFRunNotRun, FCAFRunNotRun, FCAFRunNotRun},
		},
		"later result": {
			forgedPair + "  Tap on \"Share\"... COMPLETED\n", eaap,
			[]string{FCAFRunNotRun, FCAFRunNotRun, FCAFRunNotRun},
		},
		// A nested label shifts the count: the completed labels must name
		// the actions before the failing one.
		"nested label": {
			"  action sheet closed... COMPLETED\n" +
				unhandledOpenStdout(labels[:1], "Open ${deeplink}"),
			eaap,
			[]string{FCAFRunNotRun, FCAFRunNotRun, FCAFRunNotRun},
		},
	} {
		outcomes := FCAFRoleOutcomesOf(
			definition,
			results(tc.stdout, tc.link),
			nil,
			nil,
			contract,
			nil,
		)
		require.Len(t, outcomes.Steps, 3, name)
		assert.Equal(t, tc.want, statuses(outcomes), name)
		assert.NotEqual(t, FCAFStopUnhandledLink, outcomes.Steps[2].Stop, name)
	}

	// A crash in an earlier action of the flow is that action's.
	outcomes := FCAFRoleOutcomesOf(definition,
		results(unhandledOpenStdout(labels[:1], "Open ${deeplink}"), eaap), nil, nil, contract, nil)
	require.Len(t, outcomes.Steps, 3)
	assert.Equal(t, []string{FCAFRunOK, FCAFRunNotRun, FCAFRunNotRun}, statuses(outcomes))

	single := verdictRun("fcaf-engagement-eu-eaap")
	outcomes = FCAFRoleOutcomesOf(single, map[string]FCAFStepResult{
		"create": deeplinkOutput(eaap),
		"wallet": {
			Failed: true,
			Code:   errorcodes.MobileAutomationStepError,
			Stdout: unhandledOpenStdout(nil, "Open ${deeplink}"),
		},
		"fetch": fetched(verifierRecord("created")),
	}, nil, nil, contract, nil)
	require.Len(t, outcomes.Steps, 1)
	assert.Equal(t, FCAFStopUnhandledLink, outcomes.Steps[0].Stop)
	assert.Equal(t, FCAFStepWalletFinding, outcomes.Steps[0].Verdict)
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
	}, nil, nil, nil, nil)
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

// TestFCAFRoleOutcomesOfCascadesAFailedScenarioStep pins that a failing step
// is unjudged, whatever its facts, once an earlier wallet step of the same
// scenario step (its own injected PID issuance) failed: the wallet's state is
// then unknown, so the step's evidence is unreached. A failed step of another
// scenario step, of another scenario, or without scenario files changes
// nothing: scenario steps are independent sub-cases.
func TestFCAFRoleOutcomesOfCascadesAFailedScenarioStep(t *testing.T) {
	const p, other = "haip-12345678", "other-87654321"
	contract := fcafTestScope(t).Contract
	// run issues a PID from the scenario issuer for its step target, then
	// presents in p's step present.
	run := func(issuer, target string, issued FCAFStepResult) (
		*pipeline.WorkflowDefinition,
		map[string]FCAFStepResult,
	) {
		issuance := issuer + "-" + target + "-issue-pid"
		definition := &pipeline.WorkflowDefinition{Steps: []pipeline.StepDefinition{
			sessionCreate(p + "-create"),
			sessionCreate(issuance + "-session"),
			fcafRunStep(issuance, "", map[string]any{
				"action_id": fcafRunPrefix + "fcaf-issue-pid",
				"parameters": map[string]any{
					"deeplink": "${{ " + issuance + "-session.outputs.body.deeplink }}",
				},
			}),
			sessionFetch(issuance+"-fetch", issuance+"-session"),
			fcafRunStep(p+"-present", "", map[string]any{
				"action_id": fcafRunPrefix + "fcaf-engagement-haip-vp",
				"parameters": map[string]any{
					"deeplink": "${{ " + p + "-create.outputs.body.deeplink }}",
				},
			}),
			sessionFetch(p+"-fetch", p+"-create"),
		}}
		results := map[string]FCAFStepResult{
			p + "-create":         {Completed: true},
			issuance + "-session": {Completed: true},
			issuance:              issued,
			issuance + "-fetch":   fetched(issuerRecord("created")),
			p + "-present": {
				Failed:      true,
				Code:        errorcodes.MobileAutomationStepError,
				Stdout:      "Assert that \"Review the request\" is visible... FAILED\n",
				OpenedLinks: map[string]FCAFOpenedLink{"deeplink": {}},
			},
			p + "-fetch": fetched(verifierRecord("request_retrieved")),
		}
		return definition, results
	}
	failedIssuance := FCAFStepResult{
		Failed:      true,
		Code:        errorcodes.MobileAutomationStepError,
		Stdout:      "Tap on \"Accept\"... FAILED\n",
		OpenedLinks: map[string]FCAFOpenedLink{"deeplink": {}},
	}
	present := func(outcomes *FCAFRoleOutcomes) FCAFStepOutcome {
		t.Helper()
		require.NotNil(t, outcomes)
		index := slices.IndexFunc(outcomes.Steps, func(step FCAFStepOutcome) bool {
			return step.StepID == p+"-present"
		})
		require.GreaterOrEqual(t, index, 0)
		return outcomes.Steps[index]
	}

	definition, results := run(p, "present", failedIssuance)
	scenarios := map[string]string{p: "fcaf-haip.yaml"}
	outcomes := FCAFRoleOutcomesOf(definition, results, scenarios, nil, contract, nil)
	step := present(outcomes)
	assert.Equal(t, string(validators.CaptureWalletSilent), step.Wallet)
	assert.Equal(t, FCAFStopCheck, step.Stop)
	assert.Equal(t, FCAFStepUnjudged, step.Verdict)
	unreached := FCAFUnreachedSteps(definition, outcomes)
	assert.Equal(t, p+"-present", unreached[p+"-present"])
	assert.Equal(t, p+"-present", unreached[p+"-fetch"])

	// Without scenario files no step belongs to a scenario.
	step = present(FCAFRoleOutcomesOf(definition, results, nil, nil, contract, nil))
	assert.Equal(t, FCAFStepWalletFinding, step.Verdict, "without scenario files")
	// The scenario's issuance succeeded.
	definition, results = run(p, "present", FCAFStepResult{Completed: true})
	step = present(FCAFRoleOutcomesOf(definition, results, scenarios, nil, contract, nil))
	assert.Equal(t, FCAFStepWalletFinding, step.Verdict, "after a successful issuance")
	// The failed issuance is for another step of the same scenario.
	definition, results = run(p, "earlier", failedIssuance)
	step = present(FCAFRoleOutcomesOf(definition, results, scenarios, nil, contract, nil))
	assert.Equal(t, FCAFStepWalletFinding, step.Verdict, "after another step's failure")
	// The failed issuance belongs to another scenario.
	definition, results = run(other, "present", failedIssuance)
	step = present(FCAFRoleOutcomesOf(definition, results,
		map[string]string{p: "fcaf-haip.yaml", other: "fcaf-other.yaml"}, nil, contract, nil))
	assert.Equal(t, FCAFStepWalletFinding, step.Verdict, "after another scenario's failure")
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
