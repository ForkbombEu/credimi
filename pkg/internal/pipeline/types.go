// SPDX-FileCopyrightText: 2025 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later
package pipeline

import (
	"slices"
	"time"

	"github.com/forkbombeu/credimi/pkg/internal/canonify"
	"github.com/forkbombeu/credimi/pkg/temporalid"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/workflow"
)

// Struct-typed fields carry omitzero next to omitempty: encoding/json ignores omitempty on
// structs, so without omitzero every serialized definition repeats empty objects. omitempty
// stays for the YAML encoder and the schema generator, which read it as "optional".
type WorkflowDefinition struct {
	Version string            `yaml:"version,omitempty" json:"version,omitempty"`
	Name    string            `yaml:"name"              json:"name"`
	Runtime RuntimeConfig     `yaml:"runtime,omitempty" json:"runtime,omitempty,omitzero"`
	Config  map[string]any    `yaml:"config,omitempty"  json:"config,omitempty"`
	Steps   []StepDefinition  `yaml:"steps,omitempty"   json:"steps,omitempty"`
	Finally FinallyDefinition `yaml:"finally,omitempty" json:"finally,omitempty,omitzero"`
}

type StepSpec struct {
	ID              string                 `yaml:"id"                         json:"id"`
	Use             string                 `yaml:"use"                        json:"use"`
	With            StepInputs             `yaml:"with"                       json:"with"`
	ActivityOptions *ActivityOptionsConfig `yaml:"activity_options,omitempty" json:"activity_options,omitempty"`
	Metadata        map[string]any         `yaml:"metadata,omitempty"         json:"metadata,omitempty"`
}

type StepDefinition struct {
	StepSpec        `     yaml:",inline"                     json:",inline"`
	ContinueOnError bool `yaml:"continue_on_error,omitempty" json:"continue_on_error,omitempty"`
	// LinkedTo names the immediately previous main step. Consecutive linked steps form a
	// block that runs as one Linked Steps Workflow, retried as a whole by Temporal.
	LinkedTo  string                     `yaml:"linked_to,omitempty"  json:"linked_to,omitempty"`
	OnError   []*OnErrorStepDefinition   `yaml:"on_error,omitempty"   json:"on_error,omitempty"`
	OnSuccess []*OnSuccessStepDefinition `yaml:"on_success,omitempty" json:"on_success,omitempty"`
}

// LinkedStepsWorkflowName is the Temporal workflow type that runs a block of linked steps.
const LinkedStepsWorkflowName = "Run linked steps"

// ActionFlowLabelPrefix starts the label of the `runFlow` block each action of
// a mobile-automation step's `actions` runs in: "action <id>", the stored
// action's canonified path, or "action actions[<n>]" for inline code. Maestro
// prints a block's label instead of "Run flow", so a failed composed flow
// names the action it failed in ("action <id>... FAILED").
const ActionFlowLabelPrefix = "action "

// LinkedStepsBlockID is the workflow ID of the linked steps block that starts with
// firstStepID in the pipeline run pipelineWorkflowID. The engine starts the block with it,
// and readers of the run's history rebuild it to recognize the block.
func LinkedStepsBlockID(pipelineWorkflowID, firstStepID string) string {
	return temporalid.Bounded(pipelineWorkflowID + "-" + canonify.CanonifyPlain(firstStepID))
}

// LinkedStepBlocks returns the inclusive [start, end] index ranges of the blocks of at
// least two steps formed by consecutive linked_to fields.
func LinkedStepBlocks(steps []StepDefinition) [][2]int {
	var blocks [][2]int
	for i := 0; i < len(steps); i++ {
		end := i
		for end+1 < len(steps) && steps[end+1].LinkedTo != "" {
			end++
		}
		if end > i {
			blocks = append(blocks, [2]int{i, end})
		}
		i = end
	}
	return blocks
}

type OnErrorStepDefinition struct {
	StepSpec `yaml:",inline" json:",inline"`
}

type OnSuccessStepDefinition struct {
	StepSpec `yaml:",inline" json:",inline"`
}

type FinallyStepDefinition struct {
	StepSpec `yaml:",inline" json:",inline"`
}

type FinallyDefinition struct {
	Always    []FinallyStepDefinition `yaml:"always,omitempty"     json:"always,omitempty"`
	OnSuccess []FinallyStepDefinition `yaml:"on_success,omitempty" json:"on_success,omitempty"`
	OnFailure []FinallyStepDefinition `yaml:"on_failure,omitempty" json:"on_failure,omitempty"`
}

func (f FinallyDefinition) IsZero() bool {
	return len(f.Always) == 0 && len(f.OnSuccess) == 0 && len(f.OnFailure) == 0
}

func (f FinallyDefinition) AllSteps() []FinallyStepDefinition {
	return slices.Concat(f.Always, f.OnSuccess, f.OnFailure)
}

type StepInputs struct {
	Config  map[string]any `yaml:"config,omitempty"  json:"config,omitempty"`
	Payload map[string]any `yaml:"payload,omitempty" json:"payload,omitempty"`
}

type RuntimeConfig struct {
	Fixture  map[string]string `yaml:"fixture,omitempty"  json:"fixture,omitempty"`
	Schedule struct {
		Interval *time.Duration `yaml:"interval,omitempty" json:"interval,omitempty"`
	} `yaml:"schedule,omitempty" json:"schedule,omitempty,omitzero"`
	// GlobalDeviceID is retained as an internal Go field while callers are migrated;
	// the serialized pipeline contract is exclusively global_device_id.
	GlobalDeviceID          string `yaml:"global_device_id,omitempty"           json:"global_device_id,omitempty"`
	DisableAndroidPlayStore bool   `yaml:"disable_android_play_store,omitempty" json:"disable_android_play_store,omitempty"`
	// NoVideo skips the device screen recording for runs that would outlast the
	// recording time limit anyway; the device log and a final screenshot are kept.
	NoVideo  bool `yaml:"no_video,omitempty" json:"no_video,omitempty"`
	Debug    bool `yaml:"debug,omitempty"    json:"debug,omitempty"`
	Temporal struct {
		ExecutionTimeout string                `yaml:"execution_timeout,omitempty" json:"execution_timeout,omitempty"`
		ActivityOptions  ActivityOptionsConfig `yaml:"activity_options,omitempty" json:"activity_options,omitempty,omitzero"`
	} `yaml:"temporal,omitempty" json:"temporal,omitempty,omitzero"`
	// CredimiHeadlessWallet configures every credimi-headless-wallet step of the
	// pipeline; a step's own value overrides it.
	CredimiHeadlessWallet HeadlessWalletOptions `yaml:"credimi_headless_wallet,omitempty" json:"credimi_headless_wallet,omitempty,omitzero"`
}

// HeadlessWalletOptions are the Credimi Headless Wallet options a pipeline can
// set for all its wallet steps and a step can set for itself. Unset fields
// keep the wallet's default.
type HeadlessWalletOptions struct {
	// OmitImages removes inline Base64 images from step output and the wallet
	// log by default. Set false to keep the original images.
	OmitImages *bool `yaml:"omit_images,omitempty" json:"omit_images,omitempty"`
	// Federation false skips the issuer trust check (receive).
	Federation *bool `yaml:"federation,omitempty" json:"federation,omitempty"`
	// ProofType is jwt or attestation (receive).
	ProofType string `yaml:"proof_type,omitempty" json:"proof_type,omitempty" validate:"omitempty,oneof=jwt attestation"`
	// Encrypt encrypts the credential request and response (receive).
	Encrypt *bool `yaml:"encrypt,omitempty" json:"encrypt,omitempty"`
	// AuthorizationDetails requests credentials by identifier (receive).
	AuthorizationDetails *bool `yaml:"authorization_details,omitempty" json:"authorization_details,omitempty"`
	// NotifyVerifier tells the verifier when presenting fails (present).
	NotifyVerifier *bool `yaml:"notify_verifier,omitempty" json:"notify_verifier,omitempty"`
	// StrictAreas are the areas whose error findings fail the step: status,
	// trust, issuance, presentation. Unset means all four; an empty list turns
	// strict mode off.
	StrictAreas *[]string `yaml:"strict_areas,omitempty" json:"strict_areas,omitempty" validate:"omitempty,dive,oneof=status trust issuance presentation"`
}

type ActivityOptionsConfig struct {
	ScheduleToCloseTimeout string      `yaml:"schedule_to_close_timeout,omitempty" json:"schedule_to_close_timeout,omitempty"` //nolint
	StartToCloseTimeout    string      `yaml:"start_to_close_timeout,omitempty"    json:"start_to_close_timeout,omitempty"`
	HeartbeatTimeout       string      `yaml:"heartbeat_timeout,omitempty"         json:"heartbeat_timeout,omitempty"`
	RetryPolicy            RetryPolicy `yaml:"retry_policy,omitempty"              json:"retry_policy,omitempty,omitzero"`
}

type RetryPolicy struct {
	MaximumAttempts    int32   `yaml:"maximum_attempts,omitempty"    json:"maximum_attempts,omitempty"`
	InitialInterval    string  `yaml:"initial_interval,omitempty"    json:"initial_interval,omitempty"`
	MaximumInterval    string  `yaml:"maximum_interval,omitempty"    json:"maximum_interval,omitempty"`
	BackoffCoefficient float64 `yaml:"backoff_coefficient,omitempty" json:"backoff_coefficient,omitempty"`
}
type WorkflowOptions struct {
	Options         client.StartWorkflowOptions `json:"options"`
	Timeout         time.Duration               `json:"timeout,omitempty"`
	ActivityOptions workflow.ActivityOptions    `json:"activityOptions"`
}
