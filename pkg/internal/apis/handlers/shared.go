// SPDX-FileCopyrightText: 2025 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package handlers

import (
	"context"
	"encoding/base64"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/forkbombeu/credimi/pkg/internal/actionauthor"
	pipelineresults "github.com/forkbombeu/credimi/pkg/internal/pipeline_results"
	"github.com/forkbombeu/credimi/pkg/utils"
	"github.com/forkbombeu/credimi/pkg/workflowengine"
	"github.com/forkbombeu/credimi/pkg/workflowengine/maestroflow"
	commonpb "go.temporal.io/api/common/v1"
	"go.temporal.io/api/enums/v1"
	"go.temporal.io/sdk/client"
)

type MessageState struct {
	State   string `json:"state"`
	Details string `json:"details"`
}

type WorkflowExecutionInfo struct {
	Execution            *WorkflowIdentifier       `json:"execution"`
	Type                 WorkflowType              `json:"type"`
	Status               string                    `json:"status"`
	StateTransitionCount string                    `json:"stateTransitionCount"`
	StartTime            string                    `json:"startTime"`
	CloseTime            string                    `json:"closeTime"`
	ExecutionTime        string                    `json:"executionTime"`
	HistorySizeBytes     string                    `json:"historySizeBytes"`
	HistoryLength        string                    `json:"historyLength"`
	AssignedBuildID      string                    `json:"assignedBuildId"`
	SearchAttributes     *WorkflowSearchAttributes `json:"searchAttributes,omitempty"`
	Memo                 *Memo                     `json:"memo,omitempty"`
	VersioningInfo       *VersioningInfo           `json:"versioningInfo,omitempty"`
}

type WorkflowExecution struct {
	Execution                    *WorkflowIdentifier              `json:"execution"`
	Type                         WorkflowType                     `json:"type"`
	StartTime                    string                           `json:"startTime"`
	CloseTime                    string                           `json:"closeTime"`
	ExecutionTime                string                           `json:"executionTime"`
	Status                       string                           `json:"status"`
	TaskQueue                    *string                          `json:"taskQueue,omitempty"`
	HistoryEvents                string                           `json:"historyEvents"`
	HistorySizeBytes             string                           `json:"historySizeBytes"`
	MostRecentWorkerVersionStamp *MostRecentWorkflowVersionStamp  `json:"mostRecentWorkerVersionStamp,omitempty"`
	AssignedBuildID              *string                          `json:"assignedBuildId,omitempty"`
	SearchAttributes             *DecodedWorkflowSearchAttributes `json:"searchAttributes,omitempty"`
	Memo                         *Memo                            `json:"memo,omitempty"`
	RootExecution                *WorkflowIdentifier              `json:"rootExecution,omitempty"`
	PendingChildren              []PendingChildren                `json:"pendingChildren,omitempty"`
	PendingNexusOperations       []PendingNexusOperation          `json:"pendingNexusOperations,omitempty"`
	PendingActivities            []PendingActivityInfo            `json:"pendingActivities,omitempty"`
	PendingWorkflowTask          *PendingWorkflowTaskInfo         `json:"pendingWorkflowTask,omitempty"`
	StateTransitionCount         string                           `json:"stateTransitionCount"`
	ParentNamespaceID            *string                          `json:"parentNamespaceId,omitempty"`
	ParentExecution              *WorkflowIdentifier              `json:"parentExecution,omitempty"`
	URL                          string                           `json:"url"`
	IsRunning                    bool                             `json:"isRunning"`
	DefaultWorkflowTaskTimeout   *Duration                        `json:"defaultWorkflowTaskTimeout,omitempty"`
	CanBeTerminated              bool                             `json:"canBeTerminated"`
	Callbacks                    *Callbacks                       `json:"callbacks,omitempty"`
	VersioningInfo               *VersioningInfo                  `json:"versioningInfo,omitempty"`
	Summary                      *Payload                         `json:"summary,omitempty"`
	Details                      *Payload                         `json:"details,omitempty"`
}

type WorkflowExecutionSummary struct {
	Execution          *WorkflowIdentifier               `json:"execution"                     validate:"required"`
	Type               WorkflowType                      `json:"type"                          validate:"required"`
	StartTime          string                            `json:"startTime"`
	EndTime            string                            `json:"endTime"`
	Duration           string                            `json:"duration"`
	EnqueuedAt         string                            `json:"enqueuedAt"`
	Status             string                            `json:"status"                        validate:"required"`
	DisplayName        string                            `json:"displayName"                   validate:"required"`
	Queue              *WorkflowQueueSummary             `json:"queue,omitempty"`
	Children           []*WorkflowExecutionSummary       `json:"children,omitempty"`
	Results            []pipelineresults.PipelineResults `json:"results,omitempty"`
	MaestroScreenshots []string                          `json:"maestro_screenshots,omitempty"`
	Report             string                            `json:"report,omitempty"`
	FCAFReport         string                            `json:"fcaf_report,omitempty"`
	FCAFReportPDF      string                            `json:"fcaf_report_pdf,omitempty"`
	FailureReason      *string                           `json:"failure_reason,omitempty"`
	HasLogs            bool                              `json:"has_logs,omitempty"`
	HasQR              bool                              `json:"has_qr,omitempty"`
}

type WorkflowQueueSummary struct {
	TicketID  string   `json:"ticket_id"`
	Position  int      `json:"position"`
	LineLen   int      `json:"line_len"`
	DeviceIDs []string `json:"device_ids,omitempty"`
}

type WorkflowDescriptionInfoSummary struct {
	Execution     *WorkflowIdentifier               `json:"execution"                validate:"required"`
	Type          WorkflowType                      `json:"type"                     validate:"required"`
	StartTime     string                            `json:"startTime"`
	EndTime       string                            `json:"endTime"`
	Status        string                            `json:"status"                   validate:"required"`
	DisplayName   string                            `json:"displayName"              validate:"required"`
	Results       []pipelineresults.PipelineResults `json:"results,omitempty"`
	FailureReason *string                           `json:"failure_reason,omitempty"`
}

type WorkflowExecutionAPIResponse struct {
	WorkflowExecutionInfo  *WorkflowExecutionInfo               `json:"workflowExecutionInfo,omitempty"`
	PendingActivities      []PendingActivityInfo                `json:"pendingActivities,omitempty"`
	PendingChildren        []PendingChildren                    `json:"pendingChildren,omitempty"`
	PendingNexusOperations []PendingNexusOperation              `json:"pendingNexusOperations,omitempty"`
	ExecutionConfig        *WorkflowExecutionConfigWithMetadata `json:"executionConfig,omitempty"`
	Callbacks              *Callbacks                           `json:"callbacks,omitempty"`
	PendingWorkflowTask    *PendingWorkflowTaskInfo             `json:"pendingWorkflowTask,omitempty"`
}

type WorkflowStatus string

const (
	WorkflowStatusRunning        WorkflowStatus = "Running"
	WorkflowStatusTimedOut       WorkflowStatus = "TimedOut"
	WorkflowStatusCompleted      WorkflowStatus = "Completed"
	WorkflowStatusFailed         WorkflowStatus = "Failed"
	WorkflowStatusContinuedAsNew WorkflowStatus = "ContinuedAsNew"
	WorkflowStatusCanceled       WorkflowStatus = "Canceled"
	WorkflowStatusTerminated     WorkflowStatus = "Terminated"
	WorkflowStatusUnspecified    WorkflowStatus = "Unspecified"
	WorkflowStatusQueued         WorkflowStatus = "Queued"
)

// statusStringRunning is the lowercase status label used in query params and responses.
const (
	statusStringRunning = "running"

	// statusStringCompleted is the lowercase status label used in query params and responses.
	statusStringCompleted = "completed"

	// statusStringFailed is the lowercase status label used in query params and responses.
	statusStringFailed = "failed"

	// statusStringTerminated is the lowercase status label used in query params and responses.
	statusStringTerminated = "terminated"

	// statusStringCanceled is the lowercase status label used in query params and responses.
	statusStringCanceled = "canceled"

	// statusStringTimedOut is the lowercase status label used in query params and responses.
	statusStringTimedOut = "timed_out"

	// statusStringContinuedAsNew is the lowercase status label used in query params and responses.
	statusStringContinuedAsNew = "continued_as_new"

	// statusStringUnspecified is the lowercase status label used in query params and responses.
	statusStringUnspecified = "unspecified"

	// statusStringPaused is the lowercase status label used in schedule responses.
	statusStringPaused = "paused"

	statusStringQueued = "queued"
)

type FilterParameters struct {
	WorkflowID      *string         `json:"workflowId,omitempty"`
	WorkflowType    *string         `json:"workflowType,omitempty"`
	ExecutionStatus *WorkflowStatus `json:"executionStatus,omitempty"`
	TimeRange       interface{}     `json:"timeRange,omitempty"` // string or Duration
	Query           *string         `json:"query,omitempty"`
}

type ArchiveFilterParameters struct {
	WorkflowID      *string         `json:"workflowId,omitempty"`
	WorkflowType    *string         `json:"workflowType,omitempty"`
	ExecutionStatus *WorkflowStatus `json:"executionStatus,omitempty"`
	CloseTime       interface{}     `json:"closeTime,omitempty"` // string or Duration
	Query           *string         `json:"query,omitempty"`
}

type SearchAttributeType string

const (
	Bool        SearchAttributeType = "Bool"
	Datetime    SearchAttributeType = "Datetime"
	Double      SearchAttributeType = "Double"
	Int         SearchAttributeType = "Int"
	Keyword     SearchAttributeType = "Keyword"
	Text        SearchAttributeType = "Text"
	KeywordList SearchAttributeType = "KeywordList"
	Unspecified SearchAttributeType = "Unspecified"
)

type SearchAttributes map[string]SearchAttributeType

type SearchAttributesResponse struct {
	CustomAttributes map[string]SearchAttributeType `json:"customAttributes"`
	SystemAttributes map[string]SearchAttributeType `json:"systemAttributes"`
	StorageSchema    interface{}                    `json:"storageSchema"` // adjust if known
}

type MostRecentWorkflowVersionStamp struct {
	WorkflowVersionTimestamp string `json:"workflowVersionTimestamp"`
	UseVersioning            *bool  `json:"useVersioning,omitempty"`
}

type Payload struct {
	Metadata map[string]string `json:"metadata,omitempty"`
	Data     *string           `json:"data,omitempty"`
}

type Payloads []Payload

// Response types for checks handlers

// ListMyWorkflowsResponse represents the response containing workflow executions.
type ListMyWorkflowsResponse struct {
	Executions []*WorkflowExecutionSummary `json:"executions" validate:"required"`
}

// GetMyWorkflowRunResponse represents the response for getting a specific workflow run.
type GetMyWorkflowRunResponse struct {
	WorkflowExecutionInfo  *WorkflowExecutionInfo               `json:"workflowExecutionInfo,omitempty"`
	PendingActivities      []PendingActivityInfo                `json:"pendingActivities,omitempty"`
	PendingChildren        []PendingChildren                    `json:"pendingChildren,omitempty"`
	PendingNexusOperations []PendingNexusOperation              `json:"pendingNexusOperations,omitempty"`
	ExecutionConfig        *WorkflowExecutionConfigWithMetadata `json:"executionConfig,omitempty"`
	Callbacks              *Callbacks                           `json:"callbacks,omitempty"`
	PendingWorkflowTask    *PendingWorkflowTaskInfo             `json:"pendingWorkflowTask,omitempty"`
	FailureReason          *string                              `json:"failure_reason,omitempty"`
	// FailedSteps lists the failed steps of a failed pipeline run, at most
	// maxRunStepFailures; FailedStepsTotal counts all of them.
	FailedSteps      []RunStepFailure `json:"failed_steps,omitempty"`
	FailedStepsTotal int              `json:"failed_steps_total,omitempty"`
	// Devices lists the mobile devices of a pipeline execution; live_view
	// marks the ones Credimi can open a live view for.
	Devices []PipelineExecutionDevice `json:"devices,omitempty"`
}

// CancelMyWorkflowRunResponse represents the response when canceling a workflow execution.
type CancelMyWorkflowRunResponse struct {
	Message    string `json:"message"    validate:"required"`
	WorkflowID string `json:"workflowId" validate:"required"`
	RunID      string `json:"runId"      validate:"required"`
	Status     string `json:"status"     validate:"required"`
	Time       string `json:"time"       validate:"required"`
	Namespace  string `json:"namespace"  validate:"required"`
}

// Supporting types for workflow execution details

// HistoryEvent represents a single event in workflow history
type HistoryEvent struct {
	EventID            string                 `json:"eventId"                      validate:"required"`
	EventTime          string                 `json:"eventTime"                    validate:"required"`
	EventType          string                 `json:"eventType"                    validate:"required"`
	Version            string                 `json:"version,omitempty"`
	TaskID             string                 `json:"taskId,omitempty"`
	WorkerVersionStamp *WorkerVersionStamp    `json:"workerVersionStamp,omitempty"`
	Attributes         map[string]interface{} `json:"attributes,omitempty"`
}

// WorkerVersionStamp represents version information for worker
type WorkerVersionStamp struct {
	BuildID       string `json:"buildId,omitempty"`
	BundleID      string `json:"bundleId,omitempty"`
	UseVersioning *bool  `json:"useVersioning,omitempty"`
}

// PendingActivityInfo represents pending activity information
type PendingActivityInfo struct {
	ActivityID         string               `json:"activityId"                   validate:"required"`
	ActivityType       ActivityType         `json:"activityType"                 validate:"required"`
	State              PendingActivityState `json:"state"                        validate:"required"`
	HeartbeatDetails   *Payloads            `json:"heartbeatDetails,omitempty"`
	LastHeartbeatTime  string               `json:"lastHeartbeatTime,omitempty"`
	LastStartedTime    string               `json:"lastStartedTime,omitempty"`
	Attempt            int32                `json:"attempt,omitempty"`
	MaximumAttempts    int32                `json:"maximumAttempts,omitempty"`
	ScheduledTime      string               `json:"scheduledTime,omitempty"`
	ExpirationTime     string               `json:"expirationTime,omitempty"`
	LastFailure        *Failure             `json:"lastFailure,omitempty"`
	LastWorkerIdentity string               `json:"lastWorkerIdentity,omitempty"`
	AssignedBuildID    string               `json:"assignedBuildId,omitempty"`
}

// ActivityType represents activity type information
type ActivityType struct {
	Name string `json:"name" validate:"required"`
}

// PendingActivityState represents the state of a pending activity
type PendingActivityState string

const (
	PendingActivityStateScheduled       PendingActivityState = "Scheduled"
	PendingActivityStateStarted         PendingActivityState = "Started"
	PendingActivityStateCancelRequested PendingActivityState = "CancelRequested"
)

// PendingChildren represents pending child workflow information
type PendingChildren struct {
	WorkflowID        string `json:"workflowId"                  validate:"required"`
	RunID             string `json:"runId,omitempty"`
	WorkflowTypeName  string `json:"workflowTypeName"            validate:"required"`
	InitiatedID       string `json:"initiatedId"                 validate:"required"`
	ParentClosePolicy string `json:"parentClosePolicy,omitempty"`
}

// PendingNexusOperation represents pending Nexus operation information
type PendingNexusOperation struct {
	Endpoint                string                     `json:"endpoint"                          validate:"required"`
	Service                 string                     `json:"service"                           validate:"required"`
	Operation               string                     `json:"operation"                         validate:"required"`
	OperationID             string                     `json:"operationId"                       validate:"required"`
	ScheduledEventID        string                     `json:"scheduledEventId"                  validate:"required"`
	State                   PendingNexusOperationState `json:"state"                             validate:"required"`
	Attempt                 int32                      `json:"attempt,omitempty"`
	NextAttemptScheduleTime string                     `json:"nextAttemptScheduleTime,omitempty"`
	LastAttemptCompleteTime string                     `json:"lastAttemptCompleteTime,omitempty"`
	LastAttemptFailure      *Failure                   `json:"lastAttemptFailure,omitempty"`
}

// PendingNexusOperationState represents the state of a pending Nexus operation
type PendingNexusOperationState string

const (
	PendingNexusOperationStateScheduled  PendingNexusOperationState = "Scheduled"
	PendingNexusOperationStateBackingOff PendingNexusOperationState = "BackingOff"
	PendingNexusOperationStateStarted    PendingNexusOperationState = "Started"
)

// WorkflowExecutionConfigWithMetadata represents workflow execution configuration
type WorkflowExecutionConfigWithMetadata struct {
	TaskQueue                  *TaskQueue    `json:"taskQueue,omitempty"`
	WorkflowExecutionTimeout   *Duration     `json:"workflowExecutionTimeout,omitempty"`
	WorkflowRunTimeout         *Duration     `json:"workflowRunTimeout,omitempty"`
	DefaultWorkflowTaskTimeout *Duration     `json:"defaultWorkflowTaskTimeout,omitempty"`
	UserMetadata               *UserMetadata `json:"userMetadata,omitempty"`
}

// TaskQueue represents task queue information
type TaskQueue struct {
	Name       string        `json:"name"                 validate:"required"`
	Kind       TaskQueueKind `json:"kind,omitempty"`
	NormalName string        `json:"normalName,omitempty"`
}

// TaskQueueKind represents the kind of task queue
type TaskQueueKind string

const (
	TaskQueueKindNormal TaskQueueKind = "Normal"
	TaskQueueKindSticky TaskQueueKind = "Sticky"
)

// Duration represents a time duration
type Duration struct {
	Seconds int64 `json:"seconds,omitempty"`
	Nanos   int32 `json:"nanos,omitempty"`
}

// UserMetadata represents user metadata
type UserMetadata struct {
	Summary *Payload `json:"summary,omitempty"`
	Details *Payload `json:"details,omitempty"`
}

// Callbacks represents workflow callbacks
type Callbacks struct {
	Callbacks []Callback `json:"callbacks,omitempty"`
}

// Callback represents a single callback
type Callback struct {
	Trigger                 *CallbackInfo `json:"trigger,omitempty"`
	PublicInfo              *CallbackInfo `json:"publicInfo,omitempty"`
	State                   CallbackState `json:"state,omitempty"`
	Attempt                 int32         `json:"attempt,omitempty"`
	LastAttemptCompleteTime string        `json:"lastAttemptCompleteTime,omitempty"`
	LastAttemptFailure      *Failure      `json:"lastAttemptFailure,omitempty"`
	NextAttemptScheduleTime string        `json:"nextAttemptScheduleTime,omitempty"`
}

// CallbackInfo represents callback information
type CallbackInfo struct {
	Callback         *Payload `json:"callback,omitempty"`
	RegistrationTime string   `json:"registrationTime,omitempty"`
}

// CallbackState represents callback state
type CallbackState string

const (
	CallbackStateStandby    CallbackState = "Standby"
	CallbackStateScheduled  CallbackState = "Scheduled"
	CallbackStateBackingOff CallbackState = "BackingOff"
	CallbackStateFailed     CallbackState = "Failed"
	CallbackStateSucceeded  CallbackState = "Succeeded"
)

// PendingWorkflowTaskInfo represents pending workflow task information
type PendingWorkflowTaskInfo struct {
	State                 PendingWorkflowTaskState `json:"state,omitempty"`
	ScheduledTime         string                   `json:"scheduledTime,omitempty"`
	OriginalScheduledTime string                   `json:"originalScheduledTime,omitempty"`
	StartedTime           string                   `json:"startedTime,omitempty"`
	Attempt               int32                    `json:"attempt,omitempty"`
	LastFailure           *Failure                 `json:"lastFailure,omitempty"`
}

// PendingWorkflowTaskState represents the state of a pending workflow task
type PendingWorkflowTaskState string

const (
	PendingWorkflowTaskStateScheduled PendingWorkflowTaskState = "Scheduled"
	PendingWorkflowTaskStateStarted   PendingWorkflowTaskState = "Started"
)

// Failure represents failure information
type Failure struct {
	Message     string            `json:"message,omitempty"`
	Source      string            `json:"source,omitempty"`
	StackTrace  string            `json:"stackTrace,omitempty"`
	Cause       *Failure          `json:"cause,omitempty"`
	FailureInfo map[string]string `json:"failureInfo,omitempty"`
}

// Additional types needed for complete Temporal mapping

// WorkflowSearchAttributes represents search attributes for workflows
type WorkflowSearchAttributes map[string]interface{}

// DecodedWorkflowSearchAttributes represents decoded search attributes
type DecodedWorkflowSearchAttributes map[string]interface{}

// Memo represents workflow memo information
type Memo struct {
	Fields map[string]*Payload `json:"fields,omitempty"`
}

// VersioningInfo represents versioning information
type VersioningInfo struct {
	UseVersioning *bool `json:"useVersioning,omitempty"`
}

type WorkflowType struct {
	Name string `json:"name,omitempty"`
}

// WorkflowIdentifier represents a workflow identifier
type WorkflowIdentifier struct {
	WorkflowID string `json:"workflowId"      validate:"required"`
	RunID      string `json:"runId,omitempty"`
}

type ScheduleInfoSummary struct {
	ID string `json:"id" validate:"required"`

	ScheduleMode   workflowengine.ScheduleMode `json:"schedule_mode,omitempty"`
	WorkflowType   *WorkflowType               `json:"workflowType,omitempty"`
	DisplayName    string                      `json:"display_name,omitempty"`
	PipelineID     string                      `json:"pipeline_id,omitempty"`
	NextActionTime string                      `json:"next_action_time,omitempty"`
	Paused         bool                        `json:"paused,omitempty"`
}

// ListMySchedulesResponse represents a response for listing schedules
type ListMySchedulesResponse struct {
	Schedules []*ScheduleInfoSummary `json:"schedules,omitempty" validate:"required"`
}

// CancelScheduleResponse represents a response for canceling a schedule
type CancelScheduleResponse struct {
	Message    string `json:"message"    validate:"required"`
	ScheduleID string `json:"scheduleId" validate:"required"`
	Status     string `json:"status"     validate:"required"`
	Time       string `json:"time"       validate:"required"`
	Namespace  string `json:"namespace"  validate:"required"`
}

// PauseScheduleResponse represents a response for pausing a schedule
type PauseScheduleResponse struct {
	Message    string `json:"message"    validate:"required"`
	ScheduleID string `json:"scheduleId" validate:"required"`
	Status     string `json:"status"     validate:"required"`
	Time       string `json:"time"       validate:"required"`
	Namespace  string `json:"namespace"  validate:"required"`
}

// ResumeScheduleResponse represents a response for resuming a schedule
type ResumeScheduleResponse struct {
	Message    string `json:"message"    validate:"required"`
	ScheduleID string `json:"scheduleId" validate:"required"`
	Status     string `json:"status"     validate:"required"`
	Time       string `json:"time"       validate:"required"`
	Namespace  string `json:"namespace"  validate:"required"`
}

const RedirectFlagTrue = "true"

func getStringFromMap(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	if val, ok := m[key]; ok {
		if s, ok := val.(string); ok {
			return s
		}
	}
	return ""
}

// temporalPayload converts a protojson-decoded payload back into the Temporal
// payload it was marshalled from, so it can go through the data converter.
func (p *Payload) temporalPayload() *commonpb.Payload {
	if p == nil {
		return nil
	}
	out := &commonpb.Payload{Metadata: make(map[string][]byte, len(p.Metadata))}
	for k, v := range p.Metadata {
		decoded, err := base64.StdEncoding.DecodeString(v)
		if err != nil {
			decoded = []byte(v)
		}
		out.Metadata[k] = decoded
	}
	if p.Data != nil {
		decoded, err := base64.StdEncoding.DecodeString(*p.Data)
		if err != nil {
			decoded = []byte(*p.Data)
		}
		out.Data = decoded
	}
	return out
}

// fetchWorkflowFailure returns the formatted reason a closed workflow failed
// with, redacted like the failed steps, and the parsed failure, both nil when
// it did not fail.
func fetchWorkflowFailure(
	ctx context.Context,
	c client.Client,
	workflowID string,
	runID string,
) (*string, *workflowengine.WorkflowError) {
	iter := c.GetWorkflowHistory(
		ctx,
		workflowID,
		runID,
		false, // isLongPoll — false, workflow is already closed
		enums.HISTORY_EVENT_FILTER_TYPE_CLOSE_EVENT,
	)

	if !iter.HasNext() {
		return nil, nil
	}

	event, err := iter.Next()
	if err != nil {
		return nil, nil
	}

	attrs := event.GetWorkflowExecutionFailedEventAttributes()
	if attrs == nil {
		return nil, nil
	}

	failure := attrs.GetFailure()
	if failure == nil {
		return nil, nil
	}

	parsed := workflowengine.ParseWorkflowFailure(failure)
	reason := workflowengine.FormatWorkflowFailureReason(parsed)
	if reason == "" {
		reason = workflowengine.WorkflowFailureMessageFromHistory(failure)
	}
	if reason == "" {
		return nil, nil
	}
	reason = redactFailureReason(reason, parsed)
	return &reason, &parsed
}

// RunStepFailure is one failed step of a failed pipeline run, for the run page.
type RunStepFailure struct {
	StepID        string `json:"step_id"`
	Code          string `json:"code"`
	Cause         string `json:"cause"`
	FailedCommand string `json:"failed_command,omitempty"`
	OutputTail    string `json:"output_tail,omitempty"`
}

const (
	maxRunStepFailures     = 50
	maxRunStepFailureDepth = 3
	// maxRunStepFailureText caps Cause and FailedCommand like the Maestro
	// output tail.
	maxRunStepFailureText = 4000
	// minRedactedParameterLength keeps short values such as "1" or "yes" from
	// garbling unrelated text, as credimi-extra's timeline does.
	minRedactedParameterLength = 4
)

// runStepFailures lists the failed steps of a pipeline failure, in order: a
// step that ran a child pipeline is replaced by the child's failed steps, up
// to maxRunStepFailureDepth levels; at most maxRunStepFailures entries. It
// also returns how many failed steps there are in all.
func runStepFailures(failure workflowengine.WorkflowError) ([]RunStepFailure, int) {
	return appendRunStepFailures(nil, 0, workflowengine.StepFailures(failure), 1)
}

func appendRunStepFailures(
	out []RunStepFailure,
	total int,
	steps []workflowengine.WorkflowError,
	depth int,
) ([]RunStepFailure, int) {
	for _, step := range steps {
		if depth < maxRunStepFailureDepth {
			if children := workflowengine.StepFailures(step); len(children) > 0 {
				out, total = appendRunStepFailures(out, total, children, depth+1)
				continue
			}
		}
		total++
		if len(out) < maxRunStepFailures {
			out = append(out, runStepFailure(step))
		}
	}
	return out, total
}

func runStepFailure(step workflowengine.WorkflowError) RunStepFailure {
	redact := runStepRedactor(step.Details["args"])
	stepID, _ := step.Details["step_id"].(string)
	cause := step.Summary
	if step.Message != "" && step.Message != step.Summary {
		if cause == "" {
			cause = step.Message
		} else {
			cause += ": " + step.Message
		}
	}
	entry := RunStepFailure{
		StepID: stepID,
		Code:   step.Code,
		Cause:  capRunStepFailureText(redact(cause)),
	}
	if report := maestroflow.Decode(step.Details[maestroflow.ReportKey]); report != nil {
		entry.FailedCommand = capRunStepFailureText(redact(report.FailedCommand))
	}
	if stdout, _ := step.Details["stdout"].(string); stdout != "" {
		entry.OutputTail = actionauthor.MaestroOutputTail(redact(stdout))
	} else if stderr, _ := step.Details["stderr"].(string); stderr != "" {
		entry.OutputTail = actionauthor.MaestroOutputTail(redact(stderr))
	}
	return entry
}

func capRunStepFailureText(text string) string {
	runes := []rune(text)
	if len(runes) <= maxRunStepFailureText {
		return text
	}
	return string(runes[:maxRunStepFailureText-1]) + "…"
}

// sensitiveLinkSchemes are the wallet deep links whose query carries the
// request or credential offer.
var sensitiveLinkSchemes = map[string]bool{
	"openid4vp":               true,
	"openid-credential-offer": true,
	"haip-vp":                 true,
	"haip":                    true,
	"eu-eaap":                 true,
}

var runStepLinkPattern = regexp.MustCompile(`[A-Za-z][A-Za-z0-9+.-]*://[^\s"'<>]*`)

// sensitiveQueryParameters are the query parameters, in lower case, that
// carry a wallet request or credential offer in any link.
var sensitiveQueryParameters = []string{
	"request",
	"request_uri",
	"credential_offer",
	"credential_offer_uri",
}

// runStepRedactor returns a function that strips the query and fragment of
// wallet deep links and of links carrying a request or credential offer
// (also URL-encoded), then replaces the values of the step's Maestro
// `-e NAME=VALUE` arguments with ${NAME} (longest first, values of at least
// minRedactedParameterLength characters). Links are stripped first so that a
// value inside a link's scheme or query cannot hide the link.
func runStepRedactor(args any) func(string) string {
	return runStepRedactorFor(runStepParameters(nil, args))
}

type runStepParameter struct{ name, value string }

// runStepParameters appends the redactable `-e NAME=VALUE` arguments of args
// to parameters.
func runStepParameters(parameters []runStepParameter, args any) []runStepParameter {
	var list []string
	switch typed := args.(type) {
	case []string:
		list = typed
	case []any:
		for _, arg := range typed {
			text, _ := arg.(string)
			list = append(list, text)
		}
	}
	for i := 0; i+1 < len(list); i++ {
		if list[i] != "-e" {
			continue
		}
		i++
		name, value, ok := strings.Cut(list[i], "=")
		if ok && name != "" && len(value) >= minRedactedParameterLength {
			parameters = append(parameters, runStepParameter{name, value})
		}
	}
	return parameters
}

func runStepRedactorFor(parameters []runStepParameter) func(string) string {
	sort.SliceStable(parameters, func(i, j int) bool {
		return len(parameters[i].value) > len(parameters[j].value)
	})
	return func(text string) string {
		text = runStepLinkPattern.ReplaceAllStringFunc(text, stripSensitiveLink)
		for _, p := range parameters {
			text = strings.ReplaceAll(text, p.value, "${"+p.name+"}")
		}
		return text
	}
}

// redactFailureReason redacts a run's failure reason like its failed steps,
// with the `-e` arguments of the failure and of every step failure in it.
func redactFailureReason(reason string, failure workflowengine.WorkflowError) string {
	return runStepRedactorFor(failureParameters(nil, failure))(reason)
}

func failureParameters(
	parameters []runStepParameter,
	failure workflowengine.WorkflowError,
) []runStepParameter {
	parameters = runStepParameters(parameters, failure.Details["args"])
	for _, child := range workflowengine.FailureErrors(failure) {
		parameters = failureParameters(parameters, child)
	}
	return parameters
}

// stripSensitiveLink replaces the query and fragment of a sensitive link with
// "?…", keeping trailing dots such as Maestro's "..." after a command.
func stripSensitiveLink(match string) string {
	link := strings.TrimRight(match, ".")
	scheme, _, _ := strings.Cut(link, "://")
	if !sensitiveLinkSchemes[strings.ToLower(scheme)] &&
		!carriesSensitiveQuery(strings.ToLower(link)) {
		return match
	}
	end := strings.IndexAny(link, "?#")
	for _, encoded := range []string{"%3F", "%3f"} {
		if at := strings.Index(link, encoded); at >= 0 && (end < 0 || at < end) {
			end = at
		}
	}
	if end < 0 {
		return match
	}
	return link[:end] + "?…" + match[len(link):]
}

// carriesSensitiveQuery reports whether a lower-cased link has one of the
// sensitiveQueryParameters, plain or URL-encoded.
func carriesSensitiveQuery(link string) bool {
	for _, name := range sensitiveQueryParameters {
		for _, separator := range []string{"?", "&", "#", "%3f", "%26", "%23"} {
			for _, equals := range []string{"=", "%3d"} {
				if strings.Contains(link, separator+name+equals) {
					return true
				}
			}
		}
	}
	return false
}

// calculateDuration calculates the duration between startTime and endTime
// Returns empty string if either time is empty or invalid
func calculateDuration(startTime, endTime string) string {
	if startTime == "" || endTime == "" {
		return ""
	}

	start, err := utils.ParseTimeString(startTime)
	if err != nil {
		return ""
	}

	end, err := utils.ParseTimeString(endTime)
	if err != nil {
		return ""
	}

	duration := end.Sub(start)
	if duration < 0 {
		return ""
	}

	return formatDuration(duration)
}

func formatDuration(d time.Duration) string {
	if d < 0 {
		return ""
	}
	s := d.String()
	// Split into number and unit segments (e.g. "1h2m3.456s" -> ["1", "h", "2", "m", "3.456", "s"])
	re := regexp.MustCompile(`\d+\.?\d*|[a-zA-Zµ]+`)
	tokens := re.FindAllString(s, -1)
	if len(tokens) == 0 {
		return ""
	}
	var parts []string
	for i := 0; i+1 < len(tokens); i += 2 {
		numStr, unit := tokens[i], tokens[i+1]
		if idx := strings.Index(numStr, "."); idx >= 0 {
			numStr = numStr[:idx]
		}
		parts = append(parts, numStr+unit)
	}
	return strings.Join(parts, " ")
}

const testDataDir = "../../../../test_pb_data"
