// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package actionauthor

import (
	"testing"

	"github.com/forkbombeu/credimi/pkg/internal/errorcodes"
	"github.com/forkbombeu/credimi/pkg/internal/pipeline"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// verifierRecord is a by-reference Capture verifier session record.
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

// TestFCAFRoleOutcomesOfCauses pins the cause of a failing action from the
// Capture record its session's fetch read, by the outcome of its role: the
// wallet for a strict-success request it received and did not complete when
// the action stopped at an assertion (a stop at a tap is the action's own and
// proves nothing), the action for an exchange that succeeded, unknown for a
// request no wallet called, nothing without a record; a strict-rejection role
// blames the wallet only for a validated presentation, a tolerant one never.
func TestFCAFRoleOutcomesOfCauses(t *testing.T) {
	const (
		present  = "fcaf-engagement-haip-vp"
		offer    = "getcredential-generic-credential-without-authentication"
		rejected = "fcaf-expect-request-rejected"
		observe  = "fcaf-observe-request"
	)
	tokenRejected := map[string]any{
		"path": "/token", "method": "POST", "at": "2026-12-01T10:00:00Z",
		"response": map[string]any{"status": 400.0},
	}
	const (
		assertStop = "Assert that \"Requested data\" is visible... FAILED\n"
		tapStop    = "Tap on \"Share\"... FAILED\n"
	)
	cases := []struct {
		name   string
		role   string
		record any    // the fetched session record; nil: the fetch failed
		stdout string // the wallet step's Maestro output; empty: assertStop
		cause  string
	}{
		{
			"retrieved, no response",
			present,
			verifierRecord("request_retrieved"),
			"",
			FCAFCauseWallet,
		},
		{"retrieved, stopped at a tap", present, verifierRecord("request_retrieved"), tapStop, ""},
		{
			"invalid presentation",
			present,
			verifierRecord("presentation_invalid"),
			"",
			FCAFCauseWallet,
		},
		{"invalid, stopped at a tap", present, verifierRecord("presentation_invalid"), tapStop, ""},
		{"validated", present, verifierRecord("presentation_validated"), tapStop, FCAFCauseAction},
		{"never retrieved", present, verifierRecord("created"), "", FCAFCauseUnknown},
		{"no record", present, nil, "", ""},
		{"credential issued", offer, issuerRecord("credential_issued"), "", FCAFCauseAction},
		{"issuer refused", offer, issuerRecord("created", tokenRejected), "", FCAFCauseWallet},
		{"no wallet request", offer, issuerRecord("created"), "", FCAFCauseUnknown},
		{
			"rejection: validated",
			rejected,
			verifierRecord("presentation_validated"),
			"",
			FCAFCauseWallet,
		},
		{"rejection: retrieved", rejected, verifierRecord("request_retrieved"), "", ""},
		{"rejection: never retrieved", rejected, verifierRecord("created"), "", ""},
		{"tolerant: never retrieved", observe, verifierRecord("created"), "", FCAFCauseUnknown},
		{"tolerant: retrieved", observe, verifierRecord("request_retrieved"), "", ""},
	}
	contract := fcafTestScope(t).Contract
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			definition := &pipeline.WorkflowDefinition{Steps: []pipeline.StepDefinition{
				{
					StepSpec: pipeline.StepSpec{
						ID:  "create",
						Use: "http-request",
						With: pipeline.StepInputs{
							Payload: map[string]any{
								"method": "POST",
								"url":    "https://capture/sessions",
							},
						},
					},
				},
				fcafRunStep("wallet", "create", map[string]any{
					"action_id": fcafRunPrefix + tc.role,
					"parameters": map[string]any{
						"deeplink": "${{ create.outputs.body.deeplink }}",
					},
				}),
				{
					StepSpec: pipeline.StepSpec{
						ID:  "fetch",
						Use: "http-request",
						With: pipeline.StepInputs{
							Payload: map[string]any{
								"method": "GET",
								"url":    "https://capture/sessions/${{ create.outputs.body.session_id }}",
							},
						},
					},
				},
			}}
			stdout := tc.stdout
			if stdout == "" {
				stdout = assertStop
			}
			results := map[string]FCAFStepResult{
				"create": {Completed: true},
				"wallet": {
					Failed: true,
					Code:   errorcodes.MobileAutomationStepError,
					Stdout: stdout,
				},
				"fetch": {Failed: true},
			}
			if tc.record != nil {
				results["fetch"] = FCAFStepResult{
					Completed: true,
					Output:    map[string]any{"body": tc.record},
				}
			}
			outcomes := FCAFRoleOutcomesOf(definition, results, nil, nil, contract)
			require.Len(t, outcomes.Steps, 1)
			assert.Equal(t, FCAFRunFailing, outcomes.Steps[0].Status)
			assert.Equal(t, tc.cause, outcomes.Steps[0].Cause)

			// Without a contract nothing is classified.
			unclassified := FCAFRoleOutcomesOf(definition, results, nil, nil, nil)
			assert.Empty(t, unclassified.Steps[0].Cause)

			// The wallet step and its session fetch cannot judge the wallet
			// when the action failed with cause action or unknown.
			unreached := FCAFUnreachedSteps(definition, outcomes)
			if tc.cause == FCAFCauseAction || tc.cause == FCAFCauseUnknown {
				assert.Equal(t, map[string]string{"wallet": "wallet", "fetch": "wallet"}, unreached)
			} else {
				assert.Empty(t, unreached)
			}
		})
	}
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
		{StepSpec: pipeline.StepSpec{ID: "fetch", Use: "http-request", With: pipeline.StepInputs{
			Payload: map[string]any{
				"method": "GET",
				"url":    "https://capture/sessions/${{ create.outputs.body.session_id }}",
			},
		}}},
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
	}, nil, nil, nil)
	assert.Equal(t, map[string]string{"present": "present", "fetch": "present"},
		FCAFUnreachedSteps(definition, outcomes))
}
