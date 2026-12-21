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

func TestHeadlessWalletSetupHookAppliesRuntimeOptions(t *testing.T) {
	wfDef, err := pipeline.ParseWorkflow(`
name: wallet defaults
runtime:
  credimi_headless_wallet:
    proof_type: attestation
    federation: false
    omit_images: false
steps:
  - id: receive
    use: credimi-headless-wallet
    with: {operation: receive, deeplink: dl}
  - id: receive-jwt
    use: credimi-headless-wallet
    with: {operation: receive, deeplink: dl, proof_type: jwt, omit_images: true}
  - id: present
    use: credimi-headless-wallet
    with: {operation: present, deeplink: dl}
`)
	require.NoError(t, err)
	runData := map[string]any{"run_identifier": "ns/run"}

	require.NoError(t, HeadlessWalletSetupHook(nil, wfDef, nil, &runData, nil, nil))

	payload := func(i int) map[string]any { return wfDef.Steps[i].With.Payload }
	require.Equal(t, "attestation", payload(0)["proof_type"])
	require.Equal(t, false, payload(0)["federation"])
	require.Equal(t, "jwt", payload(1)["proof_type"], "the step's own value wins")
	require.Equal(t, false, payload(0)["omit_images"])
	require.Equal(t, true, payload(1)["omit_images"])
	require.Equal(t, false, payload(2)["omit_images"])
	require.NotContains(t, payload(2), "proof_type", "receive options stay out of present")
	require.NotContains(t, payload(2), "federation")
}

func TestHeadlessWalletSources(t *testing.T) {
	def, err := pipeline.ParseWorkflow(`
name: exchange sources
steps:
  - id: offer
    use: credential-offer
    with: {credential_id: org/issuer/pid}
  - id: request
    use: use-case-verification-deeplink
    with: {use_case_id: org/verifier/login}
  - id: receive
    use: credimi-headless-wallet
    with: {operation: receive, deeplink: '${{ offer.outputs }}'}
  - id: present
    use: credimi-headless-wallet
    with: {operation: present, deeplink: '${{request.outputs}}'}
  - id: decline
    use: credimi-headless-wallet
    with: {operation: decline, deeplink: '${{request.outputs}}'}
  - id: literal
    use: credimi-headless-wallet
    with: {operation: receive, deeplink: 'openid-credential-offer://literal'}
  - id: indirect
    use: credimi-headless-wallet
    with: {operation: receive, deeplink: '${{offer.outputs}}?extra=1'}
`)
	require.NoError(t, err)
	data := map[string]any{"run_identifier": "ns/run"}
	require.NoError(t, HeadlessWalletSetupHook(nil, def, nil, &data, nil, nil))
	key := activities.HeadlessWalletSourceConfigKey
	require.Equal(t, "credential/org/issuer/pid", def.Steps[2].With.Config[key])
	for _, i := range []int{3, 4} {
		require.Equal(t, "verification/org/verifier/login", def.Steps[i].With.Config[key])
	}
	for _, i := range []int{5, 6} {
		require.NotContains(t, def.Steps[i].With.Config, key)
	}
}
