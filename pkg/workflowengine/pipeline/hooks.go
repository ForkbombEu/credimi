// SPDX-FileCopyrightText: 2025 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package pipeline

import (
	"github.com/forkbombeu/credimi/pkg/internal/pipeline"
	"go.temporal.io/sdk/log"
	"go.temporal.io/sdk/workflow"
)

type SetupFunc func(
	ctx workflow.Context,
	wfDef *pipeline.WorkflowDefinition,
	config map[string]any,
	runData *map[string]any,
	finalOutput *map[string]any,
	logger log.Logger,
) error

type CleanupFunc func(
	ctx workflow.Context,
	wfDef *pipeline.WorkflowDefinition,
	ao *workflow.ActivityOptions,
	config map[string]any,
	runData map[string]any,
	output *map[string]any,
) error

var (
	setupHooks = []SetupFunc{
		MobileAutomationSetupHook,
		ConformanceCheckSetupHook,
		PipelineEvidenceSetupHook,
		HeadlessWalletSetupHook,
	}

	cleanupHooks = []CleanupFunc{
		PipelineReportCleanupHook,
		MobileDevicesCleanupHook,
		ConformanceCheckCleanupHook,
		tempCredentialsCleanupHook,
		tempUseCaseVerificationsCleanupHook,
		HeadlessWalletCleanupHook,
		tempWalletVersionCleanupHook,
	}
)

func runSetupHooks(
	ctx workflow.Context,
	wfDef *pipeline.WorkflowDefinition,
	config map[string]any,
	runData *map[string]any,
	finalOutput *map[string]any,
	logger log.Logger,
) error {
	for _, hook := range setupHooks {
		if err := hook(ctx, wfDef, config, runData, finalOutput, logger); err != nil {
			return err
		}
	}
	return nil
}

func runCleanupHooks(
	ctx workflow.Context,
	wfDef *pipeline.WorkflowDefinition,
	ao *workflow.ActivityOptions,
	config map[string]any,
	runData map[string]any,
	finalOutput *map[string]any,
	logger log.Logger,
	cleanupErrors *[]error,
) {
	for _, hook := range cleanupHooks {
		if err := hook(ctx, wfDef, ao, config, runData, finalOutput); err != nil {
			logger.Error("cleanup hook error", "error", err)
			*cleanupErrors = append(*cleanupErrors, err)
		}
	}
}
