// SPDX-FileCopyrightText: 2025 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package pipeline

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/forkbombeu/credimi/pkg/internal/errorcodes"
	internalpipeline "github.com/forkbombeu/credimi/pkg/internal/pipeline"
	"github.com/forkbombeu/credimi/pkg/workflowengine"
	"github.com/forkbombeu/credimi/pkg/workflowengine/maestroflow"
	"github.com/stretchr/testify/require"
)

func TestPipelineFailureBudgetPreservesMobileDiagnostics(t *testing.T) {
	stdout := strings.Repeat("ignored secret-value\n", 50)
	for i := range 40 {
		stdout += fmt.Sprintf("line %d secret-value\n", i)
	}
	step := newPipelineStepFailure(
		"mobile",
		workflowengine.NewAppError(workflowengine.WorkflowError{
			Code:    "CRE315",
			Summary: "Mobile step failed",
			Message: "Could not tap secret-value",
			Details: map[string]any{
				"args":   []string{"-e", "LABEL=secret-value"},
				"stdout": stdout,
				"raw":    strings.Repeat("x", 1<<20),
				maestroflow.ReportKey: maestroflow.Report{
					Commands: []maestroflow.Command{
						{Description: "Tap on secret-value", Status: maestroflow.StatusFailed},
					},
					FailedCommand: "Tap on secret-value",
					UnhandledLink: &maestroflow.UnhandledLink{
						Command:    "Open secret-value",
						Parameters: []string{"LABEL"},
						Scheme:     "openid4vp",
					},
				},
			},
		}),
	)
	err := newPipelineExecutionError([]pipelineStepFailure{step}, nil, nil)
	failure := workflowengine.ParseWorkflowError(err)
	got := workflowengine.StepFailures(failure)
	require.Len(t, got, 1)
	require.Equal(t, "Could not tap ${LABEL}", got[0].Message)
	data, marshalErr := json.Marshal(failure)
	require.NoError(t, marshalErr)
	require.NotContains(t, string(data), "secret-value")
	require.NotContains(t, got[0].Details, "raw")
	report := maestroflow.Decode(got[0].Details[maestroflow.ReportKey])
	require.NotNil(t, report)
	require.Equal(t, "Tap on ${LABEL}", report.FailedCommand)
	require.Equal(t, &maestroflow.UnhandledLink{
		Command:    "Open ${LABEL}",
		Parameters: []string{"LABEL"},
		Scheme:     "openid4vp",
	}, report.UnhandledLink)
	tail := got[0].Details["stdout"].(string)
	require.Len(t, strings.Split(tail, "\n"), 40)
	require.True(t, strings.HasPrefix(tail, "line 0 ${LABEL}\n"))
	require.True(t, strings.HasSuffix(tail, "line 39 ${LABEL}"))
}

func TestPipelineFailureBudget(t *testing.T) {
	exchange := strings.Repeat("x", 500_000)
	steps := make([]pipelineStepFailure, 0, 15)
	for i := range 14 {
		id := fmt.Sprintf("receive-%d", i)
		steps = append(steps, newPipelineStepFailure(id, workflowengine.NewAppError(
			workflowengine.WorkflowError{
				Code:    "CRE317",
				Summary: "Wallet operation failed",
				Message: "Issuer refused the request",
				Details: map[string]any{"exchanges": []any{exchange}},
			},
		)))
	}
	steps = append(steps, newPipelineStepFailure("other", workflowengine.NewAppError(
		workflowengine.WorkflowError{
			Code:    "CRE302",
			Summary: "StepCI failed",
			Details: map[string]any{"status": 400},
		},
	)))
	err := newPipelineExecutionError(steps, map[string]any{}, nil)
	failure := workflowengine.ParseWorkflowError(err)
	data, marshalErr := json.Marshal(failure)
	require.NoError(t, marshalErr)
	require.Less(t, len(data), 1<<20)
	got := workflowengine.StepFailures(failure)
	require.Len(t, got, len(steps))
	for i, step := range got[:14] {
		require.Equal(t, steps[i].StepID, step.Details["step_id"])
		require.Equal(t, "CRE317", step.Code)
		require.Equal(t, "Issuer refused the request", step.Message)
		require.NotContains(t, step.Details, "exchanges")
		require.Contains(t, steps[i].Failure.Details, "exchanges")
	}
	require.EqualValues(t, 400, got[14].Details["status"])
	require.Contains(t, pipelineResultErrors(steps[:1])[0].Details, "exchanges")
}

func TestPipelineFailureBudgetLargeMessages(t *testing.T) {
	message := strings.Repeat("<", 5000)
	steps := make([]pipelineStepFailure, 100)
	for i := range steps {
		steps[i] = pipelineStepFailure{
			StepID: fmt.Sprintf("step-%d", i),
			Failure: workflowengine.WorkflowError{
				Code:    "CRE317",
				Summary: message,
				Message: message,
			},
		}
	}
	result := pipelineResultErrors(steps)
	data, err := json.Marshal(result)
	require.NoError(t, err)
	require.LessOrEqual(t, len(data), pipelineErrorBudget)
	require.Len(t, result, len(steps))
	require.Equal(t, "step-99", result[99].Details["step_id"])
	require.Less(t, len(buildPipelineFailureSummary(steps)), 5000)
}

func TestBuildPipelineFailureSummary(t *testing.T) {
	summary := buildPipelineFailureSummary([]pipelineStepFailure{
		{
			StepID: "get-credential",
			Failure: workflowengine.WorkflowError{
				Code:    "CRE302",
				Summary: "StepCI checks failed",
			},
		},
		{
			StepID: "mobile",
			Failure: workflowengine.WorkflowError{
				Code:    "CRE228",
				Summary: "Failed to resolve pipeline inputs",
			},
		},
	})

	require.Equal(
		t,
		"Pipeline failed: 2 steps failed; get-credential failed with CRE302 StepCI checks failed; mobile failed with CRE228 Failed to resolve pipeline inputs",
		summary,
	)
}

func TestBuildPipelineFailureSummaryIncludesPipelineInputContext(t *testing.T) {
	summary := buildPipelineFailureSummary([]pipelineStepFailure{
		{
			StepID: "run-fcaf-validators",
			Failure: workflowengine.WorkflowError{
				Code:    errorcodes.PipelineInputError,
				Summary: "Failed to resolve pipeline inputs",
				Message: `error resolving payload key "pipeline_outputs": ref not found: present-with-reference-implementation.outputs.flow_output.maestro_screenshot_urls`,
			},
		},
	})

	require.Equal(
		t,
		`Pipeline failed: 1 step failed; run-fcaf-validators failed with CRE228 Failed to resolve pipeline inputs: error resolving payload key "pipeline_outputs": ref not found: present-with-reference-implementation.outputs.flow_output.maestro_screenshot_urls`,
		summary,
	)
}

func TestBuildPipelineFailureSummaryIncludesChildWorkflowContext(t *testing.T) {
	summary := buildPipelineFailureSummary([]pipelineStepFailure{
		{
			StepID: "openid4vp-wallet-check",
			Failure: workflowengine.WorkflowError{
				Code:    errorcodes.ChildWorkflowExecutionError,
				Summary: "Failed to execute child workflow",
				Message: "conformance suite reported failed test modules",
			},
		},
	})

	require.Equal(
		t,
		"Pipeline failed: 1 step failed; openid4vp-wallet-check failed with CRE230 Failed to execute child workflow: conformance suite reported failed test modules",
		summary,
	)
}

func TestBuildPipelineFailureSummaryIncludesMobileStepContext(t *testing.T) {
	summary := buildPipelineFailureSummary([]pipelineStepFailure{
		{
			StepID: "obtain-pid-sdjwt",
			Failure: workflowengine.WorkflowError{
				Code:    errorcodes.MobileAutomationStepError,
				Summary: "Mobile automation step failed",
				Message: "Maestro flow failed while opening the credential offer",
			},
		},
	})

	require.Equal(
		t,
		"Pipeline failed: 1 step failed; obtain-pid-sdjwt failed with CRE315 Mobile automation step failed: Maestro flow failed while opening the credential offer",
		summary,
	)
}

func TestBuildPipelineFailureSummaryLimitsDisplayedCauses(t *testing.T) {
	summary := buildPipelineFailureSummary([]pipelineStepFailure{
		{StepID: "step-1", Failure: workflowengine.WorkflowError{Code: "CRE-1", Summary: "err-1"}},
		{StepID: "step-2", Failure: workflowengine.WorkflowError{Code: "CRE-2", Summary: "err-2"}},
		{StepID: "step-3", Failure: workflowengine.WorkflowError{Code: "CRE-3", Summary: "err-3"}},
		{StepID: "step-4", Failure: workflowengine.WorkflowError{Code: "CRE-4", Summary: "err-4"}},
	})

	require.Equal(
		t,
		"Pipeline failed: 4 steps failed; step-1 failed with CRE-1 err-1; step-2 failed with CRE-2 err-2; step-3 failed with CRE-3 err-3; +1 more",
		summary,
	)
}

func TestNewPipelineStepFailureStructuredFallback(t *testing.T) {
	failure := newPipelineStepFailure("step-1", errors.New("capture failed"))

	require.Equal(t, "step-1", failure.StepID)
	require.Equal(t, errorcodes.Codes[errorcodes.PipelineExecutionError].Code, failure.Failure.Code)
	require.Equal(t, "Pipeline step failed", failure.Failure.Summary)
	require.Equal(t, "capture failed", failure.Failure.Message)
	require.Equal(t, "step-1", failure.Failure.Details["step_id"])
}

func TestNewPipelineStepFailurePlainFallbackKeepsOriginalMessage(t *testing.T) {
	message := "child workflow execution error (type: Dynamic Pipeline Workflow, workflowID: wf, runID: run): StepCI checks failed: One or more StepCI assertions failed. (type: CRE302, retryable: true)"
	failure := newPipelineStepFailure("child-step", errors.New(message))

	require.Equal(t, errorcodes.Codes[errorcodes.PipelineExecutionError].Code, failure.Failure.Code)
	require.Equal(t, "Pipeline step failed", failure.Failure.Summary)
	require.Equal(t, message, failure.Failure.Message)
	require.Equal(t, "child-step", failure.Failure.Details["step_id"])
}

func TestNewPipelineStepFailureCopiesDetailsBeforeAddingStepID(t *testing.T) {
	details := map[string]any{
		"output": map[string]any{"step": "login"},
		"raw":    "raw StepCI result",
	}
	err := workflowengine.NewAppError(workflowengine.WorkflowError{
		Code:    "CRE302",
		Summary: "StepCI checks failed",
		Message: "One or more StepCI assertions failed.",
		Details: details,
	})

	failure := newPipelineStepFailure("child-step", err)

	require.Equal(t, "CRE302", failure.Failure.Code)
	require.Equal(t, "StepCI checks failed", failure.Failure.Summary)
	require.Equal(t, "One or more StepCI assertions failed.", failure.Failure.Message)
	require.Equal(t, map[string]any{"step": "login"}, failure.Failure.Details["output"])
	require.Equal(t, "raw StepCI result", failure.Failure.Details["raw"])
	require.Equal(t, "child-step", failure.Failure.Details["step_id"])
	require.NotContains(t, details, "step_id")
}

func TestDecodePayloadReportsInvalidParameterValueType(t *testing.T) {
	step := &internalpipeline.StepDefinition{
		StepSpec: internalpipeline.StepSpec{
			ID:  "mobile-step",
			Use: "mobile-automation",
			With: internalpipeline.StepInputs{
				Payload: map[string]any{
					"runner_id": "ios-runner",
					"parameters": map[string]any{
						"offer": map[string]any{"url": "https://example.test"},
					},
				},
			},
		},
	}

	_, err := DecodePayload(step)
	require.Error(t, err)
	require.Contains(t, err.Error(), "failed to decode payload for mobile-step")
	require.Contains(t, err.Error(), "invalid payload for mobile-automation")
	require.Contains(t, err.Error(), "with.payload.parameters must contain only string values")
	require.Contains(t, err.Error(), `parameter "offer" resolved to object`)
}
