// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package pipeline

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/forkbombeu/credimi/pkg/internal/pipeline"
	"github.com/forkbombeu/credimi/pkg/internal/pipelineexpr"
	"github.com/forkbombeu/credimi/pkg/workflowengine"
	"github.com/forkbombeu/credimi/pkg/workflowengine/activities"
	"go.temporal.io/sdk/log"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"
)

const headlessWalletStepUse = "credimi-headless-wallet"

func headlessWalletIDOf(runData map[string]any) (string, error) {
	runIdentifier, _ := runData["run_identifier"].(string)
	if runIdentifier == "" {
		return "", errors.New("credimi-headless-wallet: run_identifier missing from run data")
	}
	return activities.HeadlessWalletID(runIdentifier), nil
}

// HeadlessWalletSetupHook gives every credimi-headless-wallet step the run's wallet ID,
// overwriting any value of the YAML, so a run opens only its own wallet, and
// the pipeline's runtime.credimi_headless_wallet options the step leaves unset.
func HeadlessWalletSetupHook(
	_ workflow.Context,
	wfDef *pipeline.WorkflowDefinition,
	_ map[string]any,
	runData *map[string]any,
	_ *map[string]any,
	_ log.Logger,
) error {
	var sources map[string]string
	var walletID string
	return walkMutableStepSpecs(wfDef.Steps, func(step *pipeline.StepSpec) error {
		if step.Use != headlessWalletStepUse {
			return nil
		}
		if walletID == "" {
			id, err := headlessWalletIDOf(*runData)
			if err != nil {
				return err
			}
			walletID = id
		}
		if sources == nil {
			sources = walletDeeplinkSources(wfDef)
		}
		delete(step.With.Config, activities.HeadlessWalletSourceConfigKey)
		link, _ := step.With.Payload["deeplink"].(string)
		if match := pipelineexpr.Pattern.FindStringSubmatch(
			link,
		); match != nil &&
			match[0] == link {
			if source := sources[match[1]]; source != "" {
				SetConfigValue(&step.With.Config, activities.HeadlessWalletSourceConfigKey, source)
			}
		}
		SetConfigValue(&step.With.Config, activities.HeadlessWalletIDConfigKey, walletID)
		if step.With.Payload == nil {
			step.With.Payload = map[string]any{}
		}
		if err := activities.ApplyHeadlessWalletDefaults(
			step.With.Payload,
			wfDef.Runtime.CredimiHeadlessWallet,
		); err != nil {
			return fmt.Errorf("step %s: %w", step.ID, err)
		}
		return nil
	})
}

// Only a direct output reference identifies the record. A literal or a link
// assembled from several outputs has no unambiguous regeneration endpoint.
func walletDeeplinkSources(def *pipeline.WorkflowDefinition) map[string]string {
	sources := make(map[string]string)
	for i := range def.Steps {
		step := &def.Steps[i]
		var kind, key string
		switch step.Use {
		case "credential-offer":
			kind, key = "credential", "credential_id"
		case "use-case-verification-deeplink":
			kind, key = "verification", "use_case_id"
		default:
			continue
		}
		if id, _ := step.With.Payload[key].(string); strings.TrimSpace(id) != "" {
			sources[step.ID+".outputs"] = kind + "/" + id
		}
	}
	return sources
}

// HeadlessWalletCleanupHook stores the run's wallet log on its pipeline result
// and deletes the wallet, when the run has a credimi-headless-wallet step.
func HeadlessWalletCleanupHook(
	ctx workflow.Context,
	wfDef *pipeline.WorkflowDefinition,
	_ *workflow.ActivityOptions,
	_ map[string]any,
	runData map[string]any,
	_ *map[string]any,
) error {
	used := false
	_ = walkMutableStepSpecs(wfDef.Steps, func(step *pipeline.StepSpec) error {
		used = used || step.Use == headlessWalletStepUse
		return nil
	})
	if !used {
		return nil
	}
	walletID, err := headlessWalletIDOf(runData)
	if err != nil {
		return err
	}

	cleanupCtx, _ := workflow.NewDisconnectedContext(ctx)
	retry := &temporal.RetryPolicy{MaximumAttempts: 3}
	// The log is read from the wallet, so it is stored before the wallet goes;
	// the wallet is deleted even when storing fails.
	run := workflow.GetInfo(ctx).WorkflowExecution
	storeErr := workflow.ExecuteActivity(
		workflow.WithActivityOptions(cleanupCtx, workflow.ActivityOptions{
			StartToCloseTimeout: 5 * time.Minute,
			RetryPolicy:         retry,
		}),
		activities.StoreHeadlessWalletLogActivityName,
		workflowengine.ActivityInput{
			Payload: activities.StoreHeadlessWalletLogInput{
				WalletID:   walletID,
				WorkflowID: run.ID,
				RunID:      run.RunID,
			},
		},
	).Get(cleanupCtx, nil)
	deleteErr := workflow.ExecuteActivity(
		workflow.WithActivityOptions(cleanupCtx, workflow.ActivityOptions{
			StartToCloseTimeout: time.Minute,
			RetryPolicy:         retry,
		}),
		activities.DeleteHeadlessWalletActivityName,
		workflowengine.ActivityInput{
			Payload: activities.DeleteHeadlessWalletInput{WalletID: walletID},
		},
	).Get(cleanupCtx, nil)
	return errors.Join(storeErr, deleteErr)
}
