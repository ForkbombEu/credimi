// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package engine

import (
	"context"
	"testing"

	"github.com/forkbombeu/credimi/pkg/fcaf/catalog"
	"github.com/forkbombeu/credimi/pkg/fcaf/dsl"
	"github.com/forkbombeu/credimi/pkg/fcaf/evidence"
	"github.com/forkbombeu/credimi/pkg/fcaf/validators"
	"github.com/stretchr/testify/require"
)

const (
	sessionBinding = "pipeline.step.outputs.capture_session"
	visualBinding  = "pipeline.step.outputs.visual_evidence"
)

// walletAnswerTest runs one test reading a Capture session (which must hold
// the field "required") and, with screenshots set, a screenshot list.
func walletAnswerTest(
	t *testing.T,
	session map[string]any,
	screenshots []any,
	options Options,
) TestResult {
	t.Helper()
	bindings := map[string]dsl.EvidenceBinding{"capture_session": {From: sessionBinding}}
	assertions := []dsl.AssertionDefinition{{
		ID:        "session-holds-field",
		Validator: "json.field_required",
		Input:     "evidence.capture_session",
		Params:    map[string]any{"field": "required"},
	}}
	output := map[string]any{"capture_session": session}
	if screenshots != nil {
		bindings["visual_evidence"] = dsl.EvidenceBinding{From: visualBinding}
		assertions = append(assertions, dsl.AssertionDefinition{
			ID:        "screen-is-shown",
			Validator: "evidence.non_empty",
			Input:     "evidence.visual_evidence",
		})
		output["visual_evidence"] = screenshots
	}
	cat := &catalog.Catalog{Tests: map[string]dsl.TestDefinition{
		"test-1": {
			ID:         "test-1",
			Suite:      dsl.Suite{SUT: "wallet_solution", Role: "relying_party"},
			Evidence:   bindings,
			Assertions: assertions,
			Verdict:    dsl.VerdictPolicy{PassWhen: "all_assertions_pass"},
		},
	}}
	fcafEngine, err := New(nil)
	require.NoError(t, err)
	report, err := fcafEngine.ExecuteCatalogWithOptions(
		context.Background(), cat, []string{"test-1"}, "", nil,
		evidence.Bundle{PipelineOutputs: map[string]any{
			"pipeline.step": map[string]any{"output": output},
		}},
		options,
	)
	require.NoError(t, err)
	return report.Tests[0]
}

func neverRetrieved() map[string]any {
	return map[string]any{
		"session_id": "s1", "status": "created", "request_delivery": "by_reference",
	}
}

func presented() map[string]any {
	return map[string]any{
		"session_id": "s1", "status": "presentation_validated", "request_delivery": "by_reference",
		"vp_token": map[string]any{"pid": []any{"ey.e30.sig~"}},
	}
}

// A failure stating the wallet sent nothing is blocked when the wallet step
// stopped before the wallet received the request, and stays a failure when
// the step reached the wallet.
func TestEngineBlocksNoAnswerOfAnUnreachedWallet(t *testing.T) {
	reached := walletAnswerTest(t, neverRetrieved(), nil, Options{})
	require.Equal(t, validators.StatusFail, reached.Status)
	require.Equal(t, validators.WalletAnswerNone,
		reached.Assertions[0].Details[validators.WalletAnswerDetail])

	unreached := walletAnswerTest(t, neverRetrieved(), nil, Options{
		UnreachedEvidence: map[string]string{sessionBinding: "scenario-exercise"},
	})
	require.Equal(t, validators.StatusBlocked, unreached.Status)
	require.Contains(t, unreached.Assertions[0].Message, UnreachedWalletMessage)
	require.Equal(t, "scenario-exercise", unreached.Assertions[0].Details[DetailWalletStep])

	// A failure on what the wallet sent is never blocked that way.
	sent := walletAnswerTest(t, presented(), nil, Options{
		UnreachedEvidence: map[string]string{sessionBinding: "scenario-exercise"},
	})
	require.Equal(t, validators.StatusFail, sent.Status)
}

// A failure on the wallet's actual answer outranks evidence that was not
// captured, such as a lost screenshot; any other block still wins.
func TestEngineFailsOnTheWalletsAnswerDespiteMissingEvidence(t *testing.T) {
	lost := walletAnswerTest(t, presented(), []any{}, Options{})
	require.Equal(t, validators.StatusFail, lost.Status)
	require.Contains(t, lost.Message, "visual_evidence")

	// Nothing sent: the lost screenshot keeps the test blocked.
	nothing := walletAnswerTest(t, neverRetrieved(), []any{}, Options{})
	require.Equal(t, validators.StatusBlocked, nothing.Status)

	sentFail := AssertionResult{
		Status:  validators.StatusFail,
		Details: map[string]any{validators.WalletAnswerDetail: validators.WalletAnswerSent},
	}
	missing := AssertionResult{
		Status:       validators.StatusBlocked,
		Details:      map[string]any{DetailBlocked: BlockedMissingEvidence},
		EvidenceKeys: []string{"visual_evidence"},
	}
	guard := AssertionResult{
		Status:  validators.StatusBlocked,
		Details: map[string]any{"wallet_engagement": "not_established"},
	}
	failed, gaps := failedDespiteMissingEvidence([]AssertionResult{sentFail, missing}, nil)
	require.True(t, failed)
	require.Equal(t, []string{"visual_evidence"}, gaps)
	failed, _ = failedDespiteMissingEvidence([]AssertionResult{sentFail, missing, guard}, nil)
	require.False(t, failed, "a block that is not missing evidence wins")
	failed, gaps = failedDespiteMissingEvidence([]AssertionResult{sentFail}, []string{"request"})
	require.True(t, failed, "an unresolved binding is missing evidence")
	require.Equal(t, []string{"request"}, gaps)
}
