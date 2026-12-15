// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package pipeline

import (
	"errors"
	"time"

	"github.com/forkbombeu/credimi/pkg/internal/pipeline"
	"github.com/forkbombeu/credimi/pkg/workflowengine"
	"github.com/forkbombeu/credimi/pkg/workflowengine/activities"
	"go.temporal.io/sdk/log"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"
)

const medusaWalletStepUse = "medusa-wallet"

func medusaWalletIDOf(runData map[string]any) (string, error) {
	runIdentifier, _ := runData["run_identifier"].(string)
	if runIdentifier == "" {
		return "", errors.New("medusa-wallet: run_identifier missing from run data")
	}
	return activities.MedusaWalletID(runIdentifier), nil
}

// MedusaWalletSetupHook gives every medusa-wallet step the run's wallet ID,
// overwriting any value of the YAML, so a run opens only its own wallet.
func MedusaWalletSetupHook(
	_ workflow.Context,
	wfDef *pipeline.WorkflowDefinition,
	_ map[string]any,
	runData *map[string]any,
	_ *map[string]any,
	_ log.Logger,
) error {
	var walletID string
	return walkMutableStepSpecs(wfDef.Steps, func(step *pipeline.StepSpec) error {
		if step.Use != medusaWalletStepUse {
			return nil
		}
		if walletID == "" {
			id, err := medusaWalletIDOf(*runData)
			if err != nil {
				return err
			}
			walletID = id
		}
		SetConfigValue(&step.With.Config, activities.MedusaWalletIDConfigKey, walletID)
		return nil
	})
}

// MedusaWalletCleanupHook deletes the run's wallet when the run has a
// medusa-wallet step.
func MedusaWalletCleanupHook(
	ctx workflow.Context,
	wfDef *pipeline.WorkflowDefinition,
	_ *workflow.ActivityOptions,
	_ map[string]any,
	runData map[string]any,
	_ *map[string]any,
) error {
	used := false
	_ = walkMutableStepSpecs(wfDef.Steps, func(step *pipeline.StepSpec) error {
		used = used || step.Use == medusaWalletStepUse
		return nil
	})
	if !used {
		return nil
	}
	walletID, err := medusaWalletIDOf(runData)
	if err != nil {
		return err
	}

	cleanupCtx, _ := workflow.NewDisconnectedContext(ctx)
	cleanupCtx = workflow.WithActivityOptions(cleanupCtx, workflow.ActivityOptions{
		StartToCloseTimeout: time.Minute,
		RetryPolicy:         &temporal.RetryPolicy{MaximumAttempts: 3},
	})
	return workflow.ExecuteActivity(
		cleanupCtx,
		activities.DeleteMedusaWalletActivityName,
		workflowengine.ActivityInput{
			Payload: activities.DeleteMedusaWalletInput{WalletID: walletID},
		},
	).Get(cleanupCtx, nil)
}
