// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package activities

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/forkbombeu/credimi/pkg/internal/errorcodes"
	pipelineresults "github.com/forkbombeu/credimi/pkg/internal/pipeline_results"
	"github.com/forkbombeu/credimi/pkg/workflowengine"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/filesystem"
)

const (
	// StoreHeadlessWalletLogActivityName is the registered name of the activity
	// that stores a run's wallet log.
	StoreHeadlessWalletLogActivityName = "Store the Credimi Headless Wallet log"
	headlessWalletLogFileName          = "credimi-headless-wallet.json"
)

// StoreHeadlessWalletLogInput names the run's wallet and the pipeline run
// whose result stores its log.
type StoreHeadlessWalletLogInput struct {
	WalletID   string `json:"wallet_id"   validate:"required"`
	WorkflowID string `json:"workflow_id" validate:"required"`
	RunID      string `json:"run_id"      validate:"required"`
}

// StoreHeadlessWalletLogActivity stores the wallet's whole exchange log, every
// request and answer of every step, failed ones included, as one JSON file on
// the run's pipeline result: the wallet's counterpart of a device log.
type StoreHeadlessWalletLogActivity struct {
	workflowengine.BaseActivity
	headlessWallets
	app core.App
}

// NewStoreHeadlessWalletLogActivity returns the activity; app is read only
// when it runs.
func NewStoreHeadlessWalletLogActivity(app core.App) *StoreHeadlessWalletLogActivity {
	return &StoreHeadlessWalletLogActivity{
		BaseActivity:    workflowengine.BaseActivity{Name: StoreHeadlessWalletLogActivityName},
		headlessWallets: newHeadlessWallets(app),
		app:             app,
	}
}

// Name returns the activity name.
func (a *StoreHeadlessWalletLogActivity) Name() string {
	return a.BaseActivity.Name
}

// Execute stores the log. A run whose wallet no step opened, or that has no
// pipeline result (a child pipeline, or POST /api/pipeline/execute), stores
// nothing.
func (a *StoreHeadlessWalletLogActivity) Execute(
	ctx context.Context,
	input workflowengine.ActivityInput,
) (workflowengine.ActivityResult, error) {
	var result workflowengine.ActivityResult
	payload, err := workflowengine.DecodePayload[StoreHeadlessWalletLogInput](input.Payload)
	if err == nil && !headlessWalletIDPattern.MatchString(payload.WalletID) {
		err = errors.New("wallet_id must be 64 lowercase hex characters")
	}
	if err != nil {
		return result, a.NewCodedError(errorcodes.MissingOrInvalidPayload, false, err)
	}

	if _, err := os.Stat(
		filepath.Join(a.root(), payload.WalletID),
	); errors.Is(
		err,
		os.ErrNotExist,
	) {
		result.Output = map[string]any{"stored": false, "reason": "no wallet step ran"}
		return result, nil
	}
	record, err := pipelineresults.FindByWorkflowRun(a.app, payload.WorkflowID, payload.RunID)
	if errors.Is(err, pipelineresults.ErrNotFound) || errors.Is(err, sql.ErrNoRows) {
		result.Output = map[string]any{"stored": false, "reason": "the run has no pipeline result"}
		return result, nil
	}
	if err != nil {
		return result, a.NewCodedError(errorcodes.DatabaseOperationFailed, true, err)
	}

	cli, err := a.openCLI(ctx, &a.BaseActivity, payload.WalletID)
	if err != nil {
		return result, err
	}
	exchanges, err := cli.newExchanges(ctx, nil)
	if ctx.Err() != nil {
		return result, ctx.Err()
	}
	if err != nil {
		return result, a.NewActivityError(commandFailure(err.Error(), nil))
	}

	data, err := json.MarshalIndent(map[string]any{"exchanges": exchanges}, "", "  ")
	if err != nil {
		return result, a.NewCodedError(errorcodes.JSONMarshalFailed, false, err)
	}
	file, err := filesystem.NewFileFromBytes(data, headlessWalletLogFileName)
	if err != nil {
		return result, a.NewCodedError(errorcodes.WriteFileFailed, true, err)
	}
	if err := storeWalletLog(a.app, record.Id, file); err != nil {
		return result, a.NewCodedError(errorcodes.DatabaseOperationFailed, true, err)
	}
	result.Output = map[string]any{"stored": true, "exchanges": len(exchanges)}
	return result, nil
}

func storeWalletLog(app core.App, id string, file *filesystem.File) error {
	unlock := pipelineresults.LockRecord(id)
	defer unlock()
	record, err := app.FindRecordById("pipeline_results", id)
	if err != nil {
		return err
	}
	// A retry after a lost activity result must not append the same log twice.
	for _, name := range record.GetStringSlice("logs") {
		if strings.HasPrefix(name, "credimi_headless_wallet_") && filepath.Ext(name) == ".json" {
			return nil
		}
	}
	record.Set("logs+", file)
	return app.Save(record)
}
