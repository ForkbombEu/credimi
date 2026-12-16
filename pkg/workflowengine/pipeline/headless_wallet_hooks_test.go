// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package pipeline

import (
	"testing"

	"github.com/forkbombeu/credimi/pkg/internal/pipeline"
	"github.com/forkbombeu/credimi/pkg/workflowengine/activities"
	"github.com/stretchr/testify/require"
)

func TestHeadlessWalletSetupHook(t *testing.T) {
	wfDef := &pipeline.WorkflowDefinition{
		Steps: []pipeline.StepDefinition{
			{
				StepSpec: pipeline.StepSpec{
					ID:  "receive",
					Use: headlessWalletStepUse,
					With: pipeline.StepInputs{Config: map[string]any{
						activities.HeadlessWalletIDConfigKey: "another-runs-wallet",
					}},
				},
				OnError: []*pipeline.OnErrorStepDefinition{{
					StepSpec: pipeline.StepSpec{ID: "decline", Use: headlessWalletStepUse},
				}},
			},
			{
				StepSpec: pipeline.StepSpec{
					ID:   "call",
					Use:  "http-request",
					With: pipeline.StepInputs{Config: map[string]any{"keep": "me"}},
				},
			},
		},
	}
	runData := map[string]any{"run_identifier": "ns/run"}

	require.NoError(t, HeadlessWalletSetupHook(nil, wfDef, nil, &runData, nil, nil))

	walletID := activities.HeadlessWalletID("ns/run")
	require.Equal(t, walletID, wfDef.Steps[0].With.Config[activities.HeadlessWalletIDConfigKey])
	require.Equal(
		t,
		walletID,
		wfDef.Steps[0].OnError[0].With.Config[activities.HeadlessWalletIDConfigKey],
	)
	require.Equal(t, map[string]any{"keep": "me"}, wfDef.Steps[1].With.Config)
}
