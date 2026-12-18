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
	"github.com/forkbombeu/credimi/pkg/workflowengine/maestroflow"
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
				judgeFCAFStep(tc.outcome, tc.link, tc.passed, tc.stop, tc.wallet),
			)
		})
	}
}

// TestJudgeFCAFStepFacts pins how the facts of a step become its wallet,
// stop and verdict: an issued credential without a notification is silent
// when the run notifies elsewhere (a stop at a tap is then the action's) and
// unknown otherwise; an unhandled link of the action's own link is a wallet
// finding; a link that never opened, on a session Capture records no wallet
// request for, stopped before delivery.
func TestJudgeFCAFStepFacts(t *testing.T) {
	const (
		check = `Assert that "Credential added" is visible`
		tap   = `Tap on "Accept"`
	)
	issued := validators.CaptureFacts{Wallet: validators.CaptureWalletIssued}
	opened := map[string]maestroflow.OpenedLink{"deeplink": {}}
	facts := func(outcome walletroles.Outcome, capture validators.CaptureFacts, failed string,
		links map[string]maestroflow.OpenedLink, notifies, unhandled bool,
	) FCAFStepFacts {
		return FCAFStepFacts{
			Outcome:       outcome,
			Link:          true,
			FailedCommand: failed,
			Capture:       capture,
			OpenedLinks:   links,
			LinkKey:       "deeplink",
			RunNotifies:   notifies,
			UnhandledLink: unhandled,
		}
	}
	for _, tc := range []struct {
		name  string
		facts FCAFStepFacts
		want  FCAFStepJudgement
	}{
		{
			"issued, notifies, check",
			facts(walletroles.OutcomeSuccess, issued, check, opened, true, false),
			FCAFStepJudgement{validators.CaptureWalletSilent, FCAFStopCheck, FCAFStepWalletFinding},
		},
		{
			"issued, notifies, tap",
			facts(walletroles.OutcomeSuccess, issued, tap, opened, true, false),
			FCAFStepJudgement{validators.CaptureWalletSilent, FCAFStopInteraction, FCAFStepBroken},
		},
		{
			"issued, never notifies, check",
			facts(walletroles.OutcomeSuccess, issued, check, opened, false, false),
			FCAFStepJudgement{validators.CaptureWalletUnknown, FCAFStopCheck, FCAFStepUnjudged},
		},
		{
			"rejection, issued, notifies, tap",
			facts(walletroles.OutcomeRejection, issued, tap, opened, true, false),
			FCAFStepJudgement{validators.CaptureWalletSilent, FCAFStopInteraction, FCAFStepBroken},
		},
		{
			"unhandled link",
			facts(walletroles.OutcomeSuccess, validators.CaptureFacts{Wallet: validators.CaptureWalletNotReceived},
				"Open ${deeplink}", map[string]maestroflow.OpenedLink{}, false, true),
			FCAFStepJudgement{validators.CaptureWalletNotReceived, FCAFStopUnhandledLink, FCAFStepWalletFinding},
		},
		{
			"not opened, not received",
			facts(walletroles.OutcomeSuccess, validators.CaptureFacts{Wallet: validators.CaptureWalletNotReceived},
				check, map[string]maestroflow.OpenedLink{}, false, false),
			FCAFStepJudgement{validators.CaptureWalletNotReceived, FCAFStopBeforeDelivery, FCAFStepBroken},
		},
	} {
		assert.Equal(t, tc.want, JudgeFCAFStep(tc.facts), tc.name)
	}
}

// TestJudgeFCAFEvidence pins the verdict of a passed replay's FCAF
// evidence: each test counts by its own status, as in the pipeline; a
// missing screenshot is the action's defect except a tolerant role's
// while-screen one, a failed test is the wallet's finding and a blocked test
// is none, even beside a failed assertion.
func TestJudgeFCAFEvidence(t *testing.T) {
	strict := walletroles.Role{
		Name:    "fcaf-present",
		Outcome: walletroles.OutcomeSuccess,
		Screenshots: []walletroles.Screenshot{
			{Name: "shared", When: walletroles.ScreenshotWhileScreen, Screen: "Shared"},
		},
	}
	tolerant := walletroles.Role{
		Name:    "fcaf-expect-no-matching-document",
		Outcome: walletroles.OutcomeTolerant,
		Screenshots: []walletroles.Screenshot{
			{
				Name:   "no-match-notice",
				When:   walletroles.ScreenshotWhileScreen,
				Screen: "No matching document",
			},
			{Name: "start", When: walletroles.ScreenshotUnconditional},
		},
	}
	named := validators.EvidenceScreenshotNamedValidator{}.ID()
	shot := func(status validators.Status, screenshot string) FCAFEvidenceProblem {
		return FCAFEvidenceProblem{
			Validator: named, Status: status, Message: "none", Screenshot: screenshot,
		}
	}
	other := func(status validators.Status) FCAFEvidenceProblem {
		return FCAFEvidenceProblem{Validator: "dcql.query", Status: status, Message: "no claim"}
	}
	test := func(status validators.Status, problems ...FCAFEvidenceProblem) []FCAFEvidenceTest {
		return []FCAFEvidenceTest{
			{ID: "T1", Status: status, Message: "unresolved", Problems: problems},
		}
	}
	judgement := func(verdict string) FCAFEvidenceJudgement {
		return FCAFEvidenceJudgement{
			Verdict: verdict, Findings: []string{}, Defects: []string{},
			ScreenCheck: []FCAFScreenCheck{}, Unseen: []string{}, Blocked: []string{},
		}
	}
	finding := func(findings ...string) FCAFEvidenceJudgement {
		j := judgement(FCAFStepWalletFinding)
		j.Findings = findings
		return j
	}
	broken := judgement(FCAFStepBroken)
	broken.Defects = []string{"T1: none"}
	blocked := judgement(FCAFStepWorks)
	blocked.Blocked = []string{"T1"}
	for _, tc := range []struct {
		name  string
		role  walletroles.Role
		tests []FCAFEvidenceTest
		want  FCAFEvidenceJudgement
	}{
		{"strict missing screenshot", strict, test(validators.StatusFail, shot(validators.StatusFail, "shared")), broken},
		{
			"tolerant while-screen screenshot", tolerant,
			test(
				validators.StatusFail,
				shot(validators.StatusFail, "no-match-notice"),
				shot(validators.StatusFail, "no-match-notice"),
			),
			FCAFEvidenceJudgement{
				Verdict:     FCAFStepWalletFinding,
				Findings:    []string{"T1 fail: none", "T1 fail: none"},
				Defects:     []string{},
				ScreenCheck: []FCAFScreenCheck{{Screenshot: "no-match-notice", Screen: "No matching document"}},
				Unseen:      []string{"T1: none", "T1: none"},
				Blocked:     []string{},
			},
		},
		{"tolerant unnamed screenshot", tolerant, test(validators.StatusFail, shot(validators.StatusFail, "")), broken},
		{
			"tolerant unconditional screenshot", tolerant,
			test(validators.StatusFail, shot(validators.StatusFail, "start")), broken,
		},
		{"failed assertion", strict, test(validators.StatusFail, other(validators.StatusFail)), finding("T1 fail: no claim")},
		{"errored assertion", strict, test(validators.StatusError, other(validators.StatusError)), finding("T1 error: no claim")},
		{"failed test without assertions", strict, test(validators.StatusFail), finding("T1 fail: unresolved")},
		{
			"blocked test beside a failed assertion", strict,
			test(validators.StatusBlocked, other(validators.StatusFail), other(validators.StatusBlocked)),
			blocked,
		},
		{"blocked test without assertions", strict, test(validators.StatusBlocked), blocked},
		{"inconclusive test", strict, test(validators.StatusInconclusive, other(validators.StatusInconclusive)), blocked},
		{"skipped test", strict, test(validators.StatusSkipped), judgement(FCAFStepWorks)},
		{"not applicable test", strict, test(validators.StatusNotApplicable), judgement(FCAFStepWorks)},
		{"no tests", strict, nil, judgement(FCAFStepWorks)},
	} {
		assert.Equal(t, tc.want, JudgeFCAFEvidence(tc.role, tc.tests), tc.name)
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
// link (the flow report's opened links), where the action stopped, and the verdict of its
// role's outcome; the wallet step and its session fetch are unreached when
// the verdict is unjudged or the action failed before its link was
// delivered.
func TestFCAFRoleOutcomesOfVerdicts(t *testing.T) {
	const (
		present  = "fcaf-engagement-haip-vp"
		offer    = "getcredential-generic-credential-without-authentication"
		rejected = "fcaf-expect-request-rejected"
		observe  = "fcaf-observe-request"
		review   = `Assert that "Review the request" is visible`
		tapShare = `Tap on "Share"`
	)
	opened := map[string]maestroflow.OpenedLink{"deeplink": {}}
	browser := map[string]maestroflow.OpenedLink{"deeplink": {Browser: true}}
	none := map[string]maestroflow.OpenedLink{}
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
		record any    // the fetched record; nil: the fetch failed
		failed string // the flow's failed command
		// links the step opened; nil: unknown.
		links   map[string]maestroflow.OpenedLink
		passed  bool
		wallet  validators.CaptureWallet
		stop    string
		verdict string
	}{
		{
			name: "by value, received in the link", role: present, record: byValue,
			failed: review, links: opened,
			wallet: validators.CaptureWalletSilent, stop: FCAFStopCheck,
			verdict: FCAFStepWalletFinding,
		},
		{
			name: "by value, link not opened", role: present, record: byValue,
			failed: review, links: none,
			wallet: validators.CaptureWalletNotReceived, stop: FCAFStopBeforeDelivery,
			verdict: FCAFStepBroken,
		},
		{
			name: "by value, a link opened with another value is not the link", role: present,
			record: byValue, failed: review,
			links:  map[string]maestroflow.OpenedLink{"other": {}},
			wallet: validators.CaptureWalletNotReceived, stop: FCAFStopBeforeDelivery,
			verdict: FCAFStepBroken,
		},
		{
			name: "by value, unknown open fact", role: present, record: byValue,
			failed: review,
			wallet: validators.CaptureWalletNotReceived, stop: FCAFStopCheck,
			verdict: FCAFStepUnjudged,
		},
		{
			name: "by value, opened in the browser", role: present, record: byValue,
			failed: review, links: browser,
			wallet: validators.CaptureWalletNotReceived, stop: FCAFStopBeforeDelivery,
			verdict: FCAFStepBroken,
		},
		{
			name: "DC API, opened in the browser", role: present, record: dcAPI,
			failed: tapShare, links: browser,
			wallet: validators.CaptureWalletNotReceived, stop: FCAFStopInteraction,
			verdict: FCAFStepUnjudged,
		},
		{
			name: "issued, link not opened", role: offer,
			record: issuerRecord("credential_issued"), failed: review, links: none,
			wallet: validators.CaptureWalletUnknown, stop: FCAFStopCheck,
			verdict: FCAFStepUnjudged,
		},
		{
			name: "retrieved, link not opened", role: present,
			record: verifierRecord("request_retrieved"), failed: review, links: none,
			wallet: validators.CaptureWalletSilent, stop: FCAFStopCheck,
			verdict: FCAFStepWalletFinding,
		},
		{
			name: "by reference, never retrieved", role: present, record: verifierRecord("created"),
			failed: review, links: opened,
			wallet: validators.CaptureWalletNotReceived, stop: FCAFStopCheck,
			verdict: FCAFStepUnjudged,
		},
		{
			name: "retrieved, stopped at a check", role: present,
			record: verifierRecord("request_retrieved"), failed: review, links: opened,
			wallet: validators.CaptureWalletSilent, stop: FCAFStopCheck,
			verdict: FCAFStepWalletFinding,
		},
		{
			name: "retrieved, stopped at a tap", role: present,
			record: verifierRecord("request_retrieved"), failed: tapShare, links: opened,
			wallet: validators.CaptureWalletSilent, stop: FCAFStopInteraction,
			verdict: FCAFStepBroken,
		},
		{
			name: "validated, stopped at a tap", role: present,
			record: verifierRecord("presentation_validated"), failed: tapShare, links: opened,
			wallet: validators.CaptureWalletCompleted, stop: FCAFStopInteraction,
			verdict: FCAFStepBroken,
		},
		{
			name: "no record", role: present, failed: review, links: opened,
			stop: FCAFStopCheck, verdict: FCAFStepUnjudged,
		},
		{
			name: "issued, the run notifies elsewhere", role: offer, more: notified,
			record: issuerRecord("credential_issued"), failed: review, links: opened,
			wallet: validators.CaptureWalletSilent, stop: FCAFStopCheck,
			verdict: FCAFStepWalletFinding,
		},
		{
			name:    "issued, the run notifies elsewhere, stopped at a tap",
			role:    offer,
			more:    notified,
			record:  issuerRecord("credential_issued"),
			failed:  tapShare,
			links:   opened,
			wallet:  validators.CaptureWalletSilent,
			stop:    FCAFStopInteraction,
			verdict: FCAFStepBroken,
		},
		{
			name: "issued, the run never notifies", role: offer,
			record: issuerRecord("credential_issued"), failed: review, links: opened,
			wallet: validators.CaptureWalletUnknown, stop: FCAFStopCheck,
			verdict: FCAFStepUnjudged,
		},
		{
			name: "issuer refused", role: offer,
			record: issuerRecord("created", tokenRejected), failed: review, links: opened,
			wallet: validators.CaptureWalletDeclined, stop: FCAFStopCheck,
			verdict: FCAFStepWalletFinding,
		},
		{
			name: "rejection: validated", role: rejected,
			record: verifierRecord("presentation_validated"), failed: review, links: opened,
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
			record: verifierRecord("request_retrieved"), failed: review, links: opened,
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
					Flow:   &maestroflow.Report{FailedCommand: tc.failed, OpenedLinks: tc.links},
				},
				"fetch":    {Failed: true},
				"create-2": {Completed: true},
				"wallet-2": {Completed: true},
				"fetch-2":  fetched(acceptedIssuance()),
			}
			if tc.passed {
				results["wallet"] = FCAFStepResult{
					Completed: true,
					Flow:      &maestroflow.Report{OpenedLinks: tc.links},
				}
			}
			if tc.record != nil {
				results["fetch"] = fetched(tc.record)
			}
			outcomes := FCAFRoleOutcomesOf(definition, results, nil, nil, contract, nil)
			step := outcomes.Steps[0]
			assert.Equal(t, string(tc.wallet), step.Wallet)
			assert.Equal(t, tc.stop, step.Stop)
			assert.Equal(t, tc.verdict, step.Verdict)

			// Without a contract the step gets no facts and no verdict.
			unjudged := FCAFRoleOutcomesOf(definition, results, nil, nil, nil, nil).Steps[0]
			assert.Empty(t, unjudged.Wallet)
			assert.Empty(t, unjudged.Stop)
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

// TestFCAFLinkOpened pins the open fact of a link: a direct open always
// opens it in the wallet, a browser open only for a DC API request, and
// unknown opened links are not known and count as opened only for an action
// that passed.
func TestFCAFLinkOpened(t *testing.T) {
	dcAPI := validators.CaptureFacts{Delivery: validators.CaptureDeliveryDCAPI}
	links := map[string]maestroflow.OpenedLink{"direct": {}, "browser": {Browser: true}}
	for _, tc := range []struct {
		name          string
		links         map[string]maestroflow.OpenedLink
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
		opened, known := fcafLinkOpened(tc.links, tc.key, tc.passed, tc.facts)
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
	review := `Assert that "Review the request" is visible`
	for _, tc := range []struct {
		name          string
		links         map[string]maestroflow.OpenedLink
		stop, verdict string
	}{
		{"opened", map[string]maestroflow.OpenedLink{"deeplink": {}}, FCAFStopCheck, FCAFStepUnjudged},
		{"not opened", map[string]maestroflow.OpenedLink{}, FCAFStopBeforeDelivery, FCAFStepBroken},
		{"unknown", nil, FCAFStopCheck, FCAFStepUnjudged},
	} {
		t.Run(tc.name, func(t *testing.T) {
			results := map[string]FCAFStepResult{
				"offer": {Completed: true},
				"wallet": {
					Failed: true,
					Code:   errorcodes.MobileAutomationStepError,
					Flow:   &maestroflow.Report{FailedCommand: review, OpenedLinks: tc.links},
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
			Flow:   failedFlow(`Assert that "Share" is not visible`),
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
	flow := func(links map[string]maestroflow.OpenedLink) *maestroflow.Report {
		report := failedFlow(`Tap on "Scan"`,
			label("fcaf-reset-and-onboard", maestroflow.StatusCompleted),
			label("fcaf-issue-pid", maestroflow.StatusCompleted),
			label("fcaf-engagement-haip-vp", maestroflow.StatusFailed),
		)
		report.OpenedLinks = links
		return report
	}
	outcomes := FCAFRoleOutcomesOf(definition, map[string]FCAFStepResult{
		"present": {
			Failed: true,
			Code:   errorcodes.MobileAutomationStepError,
			Flow:   flow(map[string]maestroflow.OpenedLink{"action_1_deeplink": {}}),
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
				Failed: true,
				Code:   errorcodes.MobileAutomationStepError,
				Flow:   flow(map[string]maestroflow.OpenedLink{key: {}}),
			},
			"fetch":   fetched(verifierRecord("request_retrieved")),
			"fetch-2": fetched(verifierRecord("created")),
		}, nil, nil, fcafTestScope(t).Contract, nil)
		assert.Equal(t, stop, outcomes.Steps[2].Stop, key)
	}
}

// unhandledFlow is the report of a flow whose labels completed ran, then
// whose next action's openLink found no app that handles the link of
// parameters: its label and the open stay RUNNING, and no command failed.
func unhandledFlow(completed []string, next string, parameters ...string) *maestroflow.Report {
	report := &maestroflow.Report{
		OpenedLinks: map[string]maestroflow.OpenedLink{"action_1_deeplink": {}},
		UnhandledLink: &maestroflow.UnhandledLink{
			Command: "Open ${deeplink}", Parameters: parameters, Scheme: "eu-eaap",
		},
	}
	for _, id := range completed {
		report.Commands = append(report.Commands, label(id, maestroflow.StatusCompleted))
	}
	if next != "" {
		report.Commands = append(report.Commands, label(next, maestroflow.StatusRunning))
	}
	report.Commands = append(report.Commands, maestroflow.Command{
		Description: "Open ${deeplink}", Status: maestroflow.StatusRunning, Depth: 1,
	})
	return report
}

// deeplinkOutput is the output of a session-creating step that returned link.
func deeplinkOutput(link string) FCAFStepResult {
	return FCAFStepResult{Completed: true, Output: map[string]any{
		"body": map[string]any{"session_id": "s", "deeplink": link},
	}}
}

// TestFCAFRoleOutcomesOfAnUnhandledLink pins that an action whose direct
// openLink of its own link ended the flow because no app on the device
// handles the link (the flow report's unhandled_link) fails there as a
// wallet finding, in a composed flow after the actions that completed and in
// a single-action step, so its tests are not read as unreached; and that the
// open of another parameter changes nothing.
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
	results := func(flow *maestroflow.Report) map[string]FCAFStepResult {
		return map[string]FCAFStepResult{
			"create":   deeplinkOutput("openid-credential-offer://?credential_offer=x"),
			"create-2": deeplinkOutput("eu-eaap://?client_id=x"),
			"invoke": {
				Failed: true,
				Code:   errorcodes.CommandExecutionFailed,
				Flow:   flow,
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

	outcomes := FCAFRoleOutcomesOf(definition,
		results(unhandledFlow(labels, "fcaf-engagement-eu-eaap", "action_2_deeplink")),
		nil, nil, contract, nil)
	require.Len(t, outcomes.Steps, 3)
	assert.Equal(t, []string{FCAFRunOK, FCAFRunOK, FCAFRunFailing}, statuses(outcomes))
	step := outcomes.Steps[2]
	assert.Equal(t, "Open ${deeplink}", step.FailedCommand)
	assert.Equal(t, FCAFStopUnhandledLink, step.Stop)
	assert.Equal(t, FCAFStepWalletFinding, step.Verdict)
	assert.Empty(t, FCAFUnreachedSteps(definition, outcomes))

	// The open of another parameter is not the action's own link; the
	// actions before it ran.
	outcomes = FCAFRoleOutcomesOf(definition,
		results(unhandledFlow(labels, "fcaf-engagement-eu-eaap", "other")),
		nil, nil, contract, nil)
	assert.Equal(t, []string{FCAFRunOK, FCAFRunOK, FCAFRunNotRun}, statuses(outcomes))
	assert.NotEqual(t, FCAFStopUnhandledLink, outcomes.Steps[2].Stop)

	// A crash in an earlier action of the flow is that action's, whose own
	// link it is not.
	outcomes = FCAFRoleOutcomesOf(definition,
		results(unhandledFlow(labels[:1], "fcaf-issue-pid", "action_2_deeplink")),
		nil, nil, contract, nil)
	assert.Equal(t, []string{FCAFRunOK, FCAFRunNotRun, FCAFRunNotRun}, statuses(outcomes))

	single := verdictRun("fcaf-engagement-eu-eaap")
	outcomes = FCAFRoleOutcomesOf(single, map[string]FCAFStepResult{
		"create": deeplinkOutput("eu-eaap://?client_id=x"),
		"wallet": {
			Failed: true,
			Code:   errorcodes.MobileAutomationStepError,
			Flow:   unhandledFlow(nil, "", "deeplink"),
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
	flow := failedFlow(`Tap on "Accept"`, label("fcaf-issue-pid", maestroflow.StatusFailed))
	outcomes := FCAFRoleOutcomesOf(definition, map[string]FCAFStepResult{
		"present": {Failed: true, Code: errorcodes.MobileAutomationStepError, Flow: flow},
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
				Failed: true,
				Code:   errorcodes.MobileAutomationStepError,
				Flow: &maestroflow.Report{
					FailedCommand: `Assert that "Review the request" is visible`,
					OpenedLinks:   map[string]maestroflow.OpenedLink{"deeplink": {}},
				},
			},
			p + "-fetch": fetched(verifierRecord("request_retrieved")),
		}
		return definition, results
	}
	failedIssuance := FCAFStepResult{
		Failed: true,
		Code:   errorcodes.MobileAutomationStepError,
		Flow: &maestroflow.Report{
			FailedCommand: `Tap on "Accept"`,
			OpenedLinks:   map[string]maestroflow.OpenedLink{"deeplink": {}},
		},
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
