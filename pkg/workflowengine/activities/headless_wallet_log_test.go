// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package activities

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/forkbombeu/credimi/pkg/workflowengine"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStoreHeadlessWalletLog(t *testing.T) {
	app := newCredimiTestApp(t)
	f := setupMedusaFake(t)
	// The fake lists exchanges e2 and e1 once it has been listed before.
	require.NoError(t, os.WriteFile(filepath.Join(filepath.Dir(f.runsLog), "state"), nil, 0o600))
	act := NewStoreHeadlessWalletLogActivity(app)
	act.root = func() string { return f.runs }
	act.walletKey = func(context.Context, string) (string, error) { return "k", nil }
	input := func(workflowID string) workflowengine.ActivityInput {
		return workflowengine.ActivityInput{Payload: StoreHeadlessWalletLogInput{
			WalletID:   testHeadlessWalletID,
			WorkflowID: workflowID,
			RunID:      "run",
		}}
	}

	t.Run("no wallet step ran", func(t *testing.T) {
		result, err := act.Execute(context.Background(), input("wf-no-wallet"))
		require.NoError(t, err)
		assert.Equal(t, false, result.Output.(map[string]any)["stored"])
		assert.NoFileExists(t, f.runsLog)
	})

	require.NoError(t, os.MkdirAll(filepath.Join(f.runs, testHeadlessWalletID), 0o700))

	t.Run("no pipeline result", func(t *testing.T) {
		result, err := act.Execute(context.Background(), input("wf-unknown"))
		require.NoError(t, err)
		assert.Equal(t, false, result.Output.(map[string]any)["stored"])
	})

	t.Run("stores the exchange log", func(t *testing.T) {
		record := createTestPipelineResult(t, app, "wf-wallet-log", "run")

		result, err := act.Execute(context.Background(), input("wf-wallet-log"))
		require.NoError(t, err)
		assert.Equal(t, map[string]any{"stored": true, "exchanges": 2}, result.Output)

		record, err = app.FindRecordById("pipeline_results", record.Id)
		require.NoError(t, err)
		assert.JSONEq(
			t,
			`{"exchanges":[{"id":"e1"},{"id":"e2"}]}`,
			string(readPipelineResultFile(t, app, record, HeadlessWalletLogField)),
		)
	})
}
