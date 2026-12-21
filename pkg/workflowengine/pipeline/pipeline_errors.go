// SPDX-FileCopyrightText: 2025 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package pipeline

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/forkbombeu/credimi/pkg/internal/errorcodes"
	"github.com/forkbombeu/credimi/pkg/internal/pipeline"
	"github.com/forkbombeu/credimi/pkg/workflowengine"
	"github.com/forkbombeu/credimi/pkg/workflowengine/maestroflow"
)

// failedDependencyError reports a step whose inputs need the output of a step that already
// failed. Such a step fails before running, naming the failed steps, instead of resolving
// its inputs against an empty result. References through `optional` do not count.
func failedDependencyError(step pipeline.StepDefinition, failedSteps map[string]struct{}) error {
	var failed []string
	for _, id := range pipeline.RequiredStepIDs(step.With) {
		if _, ok := failedSteps[id]; ok {
			failed = append(failed, id)
		}
	}
	if len(failed) == 0 {
		return nil
	}
	label := "step"
	if len(failed) > 1 {
		label = "steps"
	}
	errCode := errorcodes.Codes[errorcodes.PipelineInputError]
	return workflowengine.NewNonRetryableAppError(workflowengine.WorkflowError{
		Code:    errCode.Code,
		Summary: errCode.Description,
		Message: fmt.Sprintf(
			"step %s needs the output of %s %s, which failed",
			step.ID,
			label,
			strings.Join(failed, ", "),
		),
	})
}

type pipelineStepFailure struct {
	StepID  string
	Failure workflowengine.WorkflowError
}

func newPipelineStepFailure(stepID string, err error) pipelineStepFailure {
	failure := workflowengine.ParseWorkflowError(err)
	if isEmptyWorkflowError(failure) {
		failure = workflowengine.WorkflowError{
			Code:    errorcodes.Codes[errorcodes.PipelineExecutionError].Code,
			Summary: "Pipeline step failed",
		}
		if err != nil {
			failure.Message = strings.TrimSpace(err.Error())
		}
	}

	failure.Details = mergeStepFailureDetails(failure.Details, stepID)

	return pipelineStepFailure{
		StepID:  stepID,
		Failure: failure,
	}
}

func isEmptyWorkflowError(failure workflowengine.WorkflowError) bool {
	return failure.Code == "" && failure.Summary == "" && failure.Message == ""
}

func newPipelineExecutionError(
	failures []pipelineStepFailure,
	output map[string]any,
	runMetadata *workflowengine.WorkflowRunMetadata,
) error {
	errCode := errorcodes.Codes[errorcodes.PipelineExecutionError]
	appErr := workflowengine.NewAppError(workflowengine.WorkflowError{
		Code:    errCode.Code,
		Summary: buildPipelineFailureSummary(failures),
		Details: map[string]any{
			"errors": pipelineResultErrors(failures),
			"output": output,
		},
	})

	return workflowengine.NewWorkflowError(appErr, runMetadata)
}

func buildPipelineFailureSummary(failures []pipelineStepFailure) string {
	var base string
	if len(failures) == 1 {
		base = "Pipeline failed: 1 step failed"
	} else {
		base = fmt.Sprintf("Pipeline failed: %d steps failed", len(failures))
	}

	if len(failures) == 0 {
		return base
	}

	displayCount := len(failures)
	if displayCount > 3 {
		displayCount = 3
	}

	causes := make([]string, 0, displayCount)
	for _, failure := range failures[:displayCount] {
		cause := summarizePipelineStepFailure(failure)
		if cause == "" {
			continue
		}
		causes = append(causes, cause)
	}

	if len(causes) == 0 {
		return base
	}

	summary := fmt.Sprintf("%s; %s", base, strings.Join(causes, "; "))
	if len(failures) > displayCount {
		summary = fmt.Sprintf("%s; +%d more", summary, len(failures)-displayCount)
	}

	return boundedFailureText(summary)
}

func buildPipelineFailureErrors(stepFailures []pipelineStepFailure) []workflowengine.WorkflowError {
	failures := make([]workflowengine.WorkflowError, 0, len(stepFailures))
	for _, failure := range stepFailures {
		failures = append(failures, failure.Failure)
	}
	return failures
}

// Leave space for run metadata, cleanup output and Temporal's failure envelope.
// Linked blocks still return the original details: their histories are where
// callers can inspect individual exchanges and command output.
const pipelineErrorBudget = 1 << 20

func pipelineResultErrors(steps []pipelineStepFailure) []workflowengine.WorkflowError {
	failures := buildPipelineFailureErrors(steps)
	sizes := make([]int, len(failures))
	total := 2 // JSON array brackets
	for i, failure := range failures {
		sizes[i] = failureSize(failure)
		total += sizes[i]
	}
	if total <= pipelineErrorBudget {
		return failures
	}

	// Keep small errors intact, including Maestro's command and redaction args.
	// Share the budget so a single early failure cannot crowd out later steps.
	share := (pipelineErrorBudget - 2) / len(failures)
	for i, size := range sizes {
		if size <= share {
			continue
		}
		failures[i] = compactStepFailure(steps[i])
		total += failureSize(failures[i]) - size
	}
	if total <= pipelineErrorBudget {
		return failures
	}

	// With hundreds of failures even the tails can exceed the budget.
	// Reduce only entries over their share, keeping the others intact.
	remaining := pipelineErrorBudget - 2
	for i, f := range failures {
		if failureSize(f) > share {
			delete(f.Details, "stdout")
			delete(f.Details, "stderr")
			if failureSize(f) > share {
				f = workflowengine.WorkflowError{
					Code:    f.Code,
					Summary: "See step history for details",
					Details: map[string]any{"step_id": steps[i].StepID, "details_omitted": true},
				}
			}
		}
		remaining -= failureSize(f)
		if remaining < 0 {
			return failures[:i]
		}
		failures[i] = f
	}
	return failures
}

// compactStepFailure keeps, redacted, what readers of the pipeline failure use: the
// failed command and unhandled link of Maestro's flow report and the tail of the
// console output (maestroflow.OutputTail). The step's own history keeps the rest.
func compactStepFailure(step pipelineStepFailure) workflowengine.WorkflowError {
	f := step.Failure
	redact := workflowengine.RunStepRedactor(f.Details["args"])
	f.Message = boundedFailureText(redact(f.Message))
	f.Summary = boundedFailureText(redact(f.Summary))
	details := map[string]any{"step_id": step.StepID, "details_omitted": true}
	if report := maestroflow.Decode(f.Details[maestroflow.ReportKey]); report != nil {
		compact := maestroflow.Report{
			FailedCommand: boundedFailureText(redact(report.FailedCommand)),
		}
		if link := report.UnhandledLink; link != nil {
			compact.UnhandledLink = &maestroflow.UnhandledLink{
				Command:    boundedFailureText(redact(link.Command)),
				Parameters: link.Parameters,
				Scheme:     link.Scheme,
			}
		}
		details[maestroflow.ReportKey] = compact
	}
	if stdout, _ := f.Details["stdout"].(string); stdout != "" {
		details["stdout"] = maestroflow.OutputTail(redact(stdout))
	} else if stderr, _ := f.Details["stderr"].(string); stderr != "" {
		details["stderr"] = maestroflow.OutputTail(redact(stderr))
	}
	f.Details = details
	return f
}

func failureSize(f workflowengine.WorkflowError) int {
	data, err := json.Marshal(f)
	if err != nil {
		return pipelineErrorBudget + 1
	}
	return len(data) + 1 // include the separating comma
}

func boundedFailureText(text string) string {
	const limit = 4096
	if len(text) <= limit {
		return text
	}
	return strings.ToValidUTF8(text[:limit], "") + "…"
}

func summarizePipelineStepFailure(failure pipelineStepFailure) string {
	cause := stepFailureCause(failure.Failure)
	// Redact before truncating: compact failures no longer carry the args.
	cause = workflowengine.RunStepRedactor(failure.Failure.Details["args"])(cause)
	if cause == "" {
		cause = "Pipeline step failed"
	}

	code := strings.TrimSpace(failure.Failure.Code)
	stepID := strings.TrimSpace(failure.StepID)

	switch {
	case stepID != "" && code != "":
		return fmt.Sprintf("%s failed with %s %s", stepID, code, cause)
	case stepID != "":
		return fmt.Sprintf("%s failed with %s", stepID, cause)
	case code != "":
		return fmt.Sprintf("%s %s", code, cause)
	default:
		return cause
	}
}

func mergeStepFailureDetails(details map[string]any, stepID string) map[string]any {
	merged := make(map[string]any, len(details)+1)
	for key, value := range details {
		merged[key] = value
	}

	merged["step_id"] = stepID
	return merged
}

func stepFailureCause(failure workflowengine.WorkflowError) string {
	if summary := strings.TrimSpace(failure.Summary); summary != "" {
		if failure.Code == errorcodes.PipelineInputError ||
			failure.Code == errorcodes.ChildWorkflowExecutionError ||
			failure.Code == errorcodes.MobileAutomationStepError {
			if message := strings.TrimSpace(failure.Message); message != "" && message != summary {
				return fmt.Sprintf("%s: %s", summary, message)
			}
		}
		return summary
	}
	return strings.TrimSpace(failure.Message)
}
