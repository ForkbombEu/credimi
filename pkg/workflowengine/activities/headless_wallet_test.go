// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package activities

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/forkbombeu/credimi/pkg/internal/errorcodes"
	pipelineinternal "github.com/forkbombeu/credimi/pkg/internal/pipeline"
	"github.com/forkbombeu/credimi/pkg/internal/signedtoken"
	"github.com/forkbombeu/credimi/pkg/workflowengine"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"
)

// medusaFakeScript stands in for the medusa CLI: it logs its arguments and
// environment, answers the exchanges commands, and answers the operation like
// the real CLI (the config line first on stderr) with $MEDUSA_STDOUT,
// $MEDUSA_STDERR and $MEDUSA_EXIT.
const medusaFakeScript = `#!/bin/sh
echo "$*" >> "$MEDUSA_RUNS_LOG"
echo "MEDUSA_WALLET_KEY=$MEDUSA_WALLET_KEY LIB_ASKAR_PATH=$LIB_ASKAR_PATH PROBE=$CREDIMI_SECRET_PROBE" >> "$MEDUSA_ENV_LOG"
case "$3 $4" in
"exchanges list")
	if [ -f "$MEDUSA_STATE" ] && [ -n "$MEDUSA_LIST_FAIL" ]; then echo "error: store locked" >&2; exit 1; fi
	if [ -f "$MEDUSA_STATE" ]; then echo '[{"id":"e2"},{"id":"e1"}]'; else touch "$MEDUSA_STATE"; echo '[]'; fi
	exit 0 ;;
"exchanges show")
	echo "{\"id\":\"$5\"}"
	exit 0 ;;
esac
echo "config: $2/config.json" >&2
printf '%s' "$MEDUSA_STDOUT"
printf '%s' "$MEDUSA_STDERR" >&2
exit "$MEDUSA_EXIT"
`

type medusaFixture struct {
	bin     string
	runs    string
	runsLog string
	envLog  string
}

func setupMedusaFake(t *testing.T) medusaFixture {
	t.Helper()
	bin := t.TempDir()
	runs := t.TempDir()
	logs := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(bin, "medusa-wallet-lib"), 0o755))
	require.NoError(
		t,
		os.WriteFile(filepath.Join(bin, "medusa-wallet-lib", "libaries_askar.so"), nil, 0o644),
	)
	f := medusaFixture{
		bin:     bin,
		runs:    runs,
		runsLog: filepath.Join(logs, "runs.log"),
		envLog:  filepath.Join(logs, "env.log"),
	}
	t.Setenv("BIN", bin)
	// The activity passes the CLI no other variable: write the log paths into the script.
	script := strings.Replace(
		medusaFakeScript,
		"#!/bin/sh\n",
		"#!/bin/sh\nMEDUSA_RUNS_LOG='"+f.runsLog+
			"'\nMEDUSA_ENV_LOG='"+f.envLog+"'\nMEDUSA_STATE='"+filepath.Join(logs, "state")+"'\n",
		1,
	)
	require.NoError(t, os.WriteFile(filepath.Join(bin, "medusa-wallet"), []byte(script), 0o755))
	t.Setenv("CREDIMI_SECRET_PROBE", "leaked")
	return f
}

func (f medusaFixture) setOperation(t *testing.T, stdout, stderr, exit string) {
	t.Helper()
	f.setVar(t, "MEDUSA_STDOUT", stdout)
	f.setVar(t, "MEDUSA_STDERR", stderr)
	f.setVar(t, "MEDUSA_EXIT", exit)
}

func (f medusaFixture) setVar(t *testing.T, name, value string) {
	t.Helper()
	path := filepath.Join(f.bin, "medusa-wallet")
	script, err := os.ReadFile(path)
	require.NoError(t, err)
	updated := strings.Replace(
		string(script),
		"#!/bin/sh\n",
		"#!/bin/sh\n"+name+"='"+value+"'\n",
		1,
	)
	require.NoError(t, os.WriteFile(path, []byte(updated), 0o755))
}

func (f medusaFixture) runLines(t *testing.T) []string {
	t.Helper()
	data, err := os.ReadFile(f.runsLog)
	require.NoError(t, err)
	return strings.Split(strings.TrimSpace(string(data)), "\n")
}

func (f medusaFixture) activity() *HeadlessWalletActivity {
	a := NewHeadlessWalletActivity(nil)
	a.root = func() string { return f.runs }
	a.walletKey = func(context.Context, string) (string, error) { return "k", nil }
	return a
}

var testHeadlessWalletID = HeadlessWalletID("ns/run")

func walletInput(payload HeadlessWalletActivityPayload) workflowengine.ActivityInput {
	return workflowengine.ActivityInput{
		Payload: payload,
		Config:  map[string]string{HeadlessWalletIDConfigKey: testHeadlessWalletID},
	}
}

func walletFailure(
	t *testing.T,
	err error,
) (*temporal.ApplicationError, workflowengine.ActivityError) {
	t.Helper()
	var appErr *temporal.ApplicationError
	require.ErrorAs(t, err, &appErr)
	var failure workflowengine.ActivityError
	require.NoError(t, appErr.Details(&failure))
	return appErr, failure
}

func TestHeadlessWalletReceive(t *testing.T) {
	f := setupMedusaFake(t)
	f.setOperation(
		t,
		`[{"format":"dc+sd-jwt"}]`,
		"trust: trusted via https://federation.credimi.io",
		"0",
	)

	result, err := f.activity().Execute(context.Background(), walletInput(
		HeadlessWalletActivityPayload{
			Operation:                "receive",
			Deeplink:                 "openid-credential-offer://dl",
			TxCode:                   "1",
			HeadlessWalletOptions:    pipelineinternal.HeadlessWalletOptions{ProofType: "jwt"},
			CredentialConfigurations: []string{"a", "b"},
		},
	))
	require.NoError(t, err)

	dir := filepath.Join(f.runs, testHeadlessWalletID)
	lines := f.runLines(t)
	require.Equal(t, []string{
		"--wallet-dir " + dir + " exchanges list",
		"--wallet-dir " + dir + " receive --tx-code 1 --proof-type jwt --config a b -- openid-credential-offer://dl",
		"--wallet-dir " + dir + " exchanges list",
		"--wallet-dir " + dir + " exchanges show e1",
		"--wallet-dir " + dir + " exchanges show e2",
	}, lines)

	config, err := os.ReadFile(filepath.Join(dir, "config.json"))
	require.NoError(t, err)
	assert.JSONEq(
		t,
		`{"strict":{"enabled":true,"areas":["status","trust","issuance","presentation"]}}`,
		string(config),
	)

	env, err := os.ReadFile(f.envLog)
	require.NoError(t, err)
	assert.Contains(
		t,
		string(env),
		"MEDUSA_WALLET_KEY=k LIB_ASKAR_PATH="+filepath.Join(f.bin, "medusa-wallet-lib")+" PROBE=\n",
	)
	assert.NotContains(t, string(env), "leaked")

	output, ok := result.Output.(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "receive", output["operation"])
	assert.Equal(t, 0, output["exit_code"])
	assert.Equal(t, []any{map[string]any{"format": "dc+sd-jwt"}}, output["result"])
	assert.Equal(
		t,
		[]any{map[string]any{"id": "e1"}, map[string]any{"id": "e2"}},
		output["exchanges"],
	)
	assert.Equal(t, "trust: trusted via https://federation.credimi.io", output["stderr"])
}

func TestHeadlessWalletOperationArgs(t *testing.T) {
	noFederation, notify := false, true
	tests := []struct {
		name    string
		payload HeadlessWalletActivityPayload
		want    string
	}{
		{
			name: "receive without federation",
			payload: HeadlessWalletActivityPayload{
				Operation: "receive",
				Deeplink:  "dl",
				HeadlessWalletOptions: pipelineinternal.HeadlessWalletOptions{
					Federation: &noFederation,
				},
			},
			want: "--no-federation receive -- dl",
		},
		{
			name: "present",
			payload: HeadlessWalletActivityPayload{
				Operation:   "present",
				Deeplink:    "dl",
				Credentials: map[string]string{"z": "c2", "a": "c1"},
				Disclose:    map[string][]string{"z": {"p1", "p2"}, "a": {"p0"}},
				HeadlessWalletOptions: pipelineinternal.HeadlessWalletOptions{
					NotifyVerifier: &notify,
				},
			},
			want: "present --credential a=c1 --credential z=c2 --disclose a=p0 --disclose z=p1 --disclose z=p2 --notify-verifier -- dl",
		},
		{
			name: "decline",
			payload: HeadlessWalletActivityPayload{
				Operation:        "decline",
				Deeplink:         "dl",
				Error:            "access_denied",
				ErrorDescription: "x",
			},
			want: "present --decline --error access_denied --error-description x -- dl",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := setupMedusaFake(t)
			f.setOperation(t, `{"ok":true}`, "", "0")
			_, err := f.activity().Execute(context.Background(), walletInput(tt.payload))
			require.NoError(t, err)
			dir := filepath.Join(f.runs, testHeadlessWalletID)
			assert.Equal(t, "--wallet-dir "+dir+" "+tt.want, f.runLines(t)[1])
		})
	}
}

func TestHeadlessWalletExitCodes(t *testing.T) {
	tests := []struct {
		exit string
		code string
	}{
		{"1", errorcodes.Codes[errorcodes.HeadlessWalletOperationFailed].Code},
		{"2", errorcodes.Codes[errorcodes.HeadlessWalletUsageError].Code},
	}
	for _, tt := range tests {
		t.Run("exit "+tt.exit, func(t *testing.T) {
			f := setupMedusaFake(t)
			f.setOperation(t, "", "trust: untrusted\nerror: StrictModeError: refused\n", tt.exit)

			_, err := f.activity().Execute(context.Background(), walletInput(
				HeadlessWalletActivityPayload{Operation: "receive", Deeplink: "dl"},
			))
			appErr, failure := walletFailure(t, err)
			assert.True(t, appErr.NonRetryable())
			assert.Equal(t, tt.code, appErr.Type())
			assert.Equal(t, "error: StrictModeError: refused", failure.Message)
			assert.Contains(t, failure.Details, "exchanges")
			assert.Contains(t, failure.Details["stderr"], "trust: untrusted")
		})
	}
}

func TestHeadlessWalletRejectsBadInput(t *testing.T) {
	tests := []struct {
		name    string
		payload HeadlessWalletActivityPayload
		config  map[string]string
		message string
	}{
		{
			name: "placeholder deeplink",
			payload: HeadlessWalletActivityPayload{
				Operation: "receive",
				Deeplink:  HeadlessWalletDeeplinkPlaceholder,
			},
			message: "the step has no deeplink",
		},
		{
			name: "field of another operation",
			payload: HeadlessWalletActivityPayload{
				Operation: "present",
				Deeplink:  "dl",
				TxCode:    "1",
			},
			message: "tx_code is not used by operation present",
		},
		{
			name: "unknown error code",
			payload: HeadlessWalletActivityPayload{
				Operation: "decline",
				Deeplink:  "dl",
				Error:     "foo",
			},
			message: "error must be one of",
		},
		{
			name:    "missing wallet id",
			payload: HeadlessWalletActivityPayload{Operation: "receive", Deeplink: "dl"},
			config:  map[string]string{},
			message: "headless_wallet_id is missing",
		},
		{
			name:    "path wallet id",
			payload: HeadlessWalletActivityPayload{Operation: "receive", Deeplink: "dl"},
			config:  map[string]string{HeadlessWalletIDConfigKey: "../x"},
			message: "headless_wallet_id is missing",
		},
		{
			name: "configuration read as an option",
			payload: HeadlessWalletActivityPayload{
				Operation:                "receive",
				Deeplink:                 "dl",
				CredentialConfigurations: []string{"a", "--no-strict"},
			},
			message: `credential_configurations must not start with "-"`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := setupMedusaFake(t)
			input := walletInput(tt.payload)
			if tt.config != nil {
				input.Config = tt.config
			}
			_, err := f.activity().Execute(context.Background(), input)
			appErr, failure := walletFailure(t, err)
			assert.True(t, appErr.NonRetryable())
			assert.Contains(t, failure.Message, tt.message)
			assert.NoFileExists(t, f.runsLog)
		})
	}
}

func TestHeadlessWalletNotInstalled(t *testing.T) {
	for _, missing := range []string{"medusa-wallet", "medusa-wallet-lib"} {
		t.Run(missing, func(t *testing.T) {
			f := setupMedusaFake(t)
			require.NoError(t, os.RemoveAll(filepath.Join(f.bin, missing)))
			_, err := f.activity().Execute(context.Background(), walletInput(
				HeadlessWalletActivityPayload{Operation: "receive", Deeplink: "dl"},
			))
			appErr, failure := walletFailure(t, err)
			assert.True(t, appErr.NonRetryable())
			assert.Equal(t, errorcodes.Codes[errorcodes.CommandExecutionFailed].Code, appErr.Type())
			assert.Contains(t, failure.Message, "run make tools")
		})
	}
}

func TestHeadlessWalletFailuresAfterTheOperation(t *testing.T) {
	t.Run("exchanges list fails", func(t *testing.T) {
		f := setupMedusaFake(t)
		f.setOperation(t, `{"ok":true}`, "", "0")
		f.setVar(t, "MEDUSA_LIST_FAIL", "1")

		result, err := f.activity().Execute(context.Background(), walletInput(
			HeadlessWalletActivityPayload{Operation: "present", Deeplink: "dl"},
		))
		require.NoError(t, err)
		output, ok := result.Output.(map[string]any)
		require.True(t, ok)
		assert.Equal(t, map[string]any{"ok": true}, output["result"])
		assert.Equal(t, []any{}, output["exchanges"])
		assert.Contains(t, output["exchanges_error"], "error: store locked")
	})

	t.Run("unknown exit code", func(t *testing.T) {
		f := setupMedusaFake(t)
		f.setOperation(t, "", "killed", "3")

		_, err := f.activity().Execute(context.Background(), walletInput(
			HeadlessWalletActivityPayload{Operation: "receive", Deeplink: "dl"},
		))
		appErr, failure := walletFailure(t, err)
		assert.True(t, appErr.NonRetryable())
		assert.Equal(t, errorcodes.Codes[errorcodes.CommandExecutionFailed].Code, appErr.Type())
		assert.Equal(t, "medusa-wallet exited with code 3: killed", failure.Message)
	})
}

func TestDeleteHeadlessWallet(t *testing.T) {
	runs := t.TempDir()
	activity := NewDeleteHeadlessWalletActivity(nil)
	activity.root = func() string { return runs }
	dir := filepath.Join(runs, testHeadlessWalletID)
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "store"), 0o700))
	input := workflowengine.ActivityInput{
		Payload: DeleteHeadlessWalletInput{WalletID: testHeadlessWalletID},
	}

	result, err := activity.Execute(context.Background(), input)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"deleted": true, "stale_deleted": 0}, result.Output)
	assert.NoDirExists(t, dir)

	_, err = activity.Execute(context.Background(), input)
	require.NoError(t, err)

	_, err = activity.Execute(context.Background(), workflowengine.ActivityInput{
		Payload: DeleteHeadlessWalletInput{WalletID: ".."},
	})
	appErr, _ := walletFailure(t, err)
	assert.True(t, appErr.NonRetryable())
	assert.DirExists(t, runs)
}

func TestDeleteHeadlessWalletSweepsStaleWallets(t *testing.T) {
	runs := t.TempDir()
	activity := NewDeleteHeadlessWalletActivity(nil)
	activity.root = func() string { return runs }
	old := time.Now().Add(-headlessWalletStaleAfter - time.Hour)
	stale := filepath.Join(runs, HeadlessWalletID("ns/stale"))
	fresh := filepath.Join(runs, HeadlessWalletID("ns/fresh"))
	other := filepath.Join(runs, "not-a-wallet")
	for _, dir := range []string{stale, fresh, other} {
		require.NoError(t, os.MkdirAll(dir, 0o700))
	}
	require.NoError(t, os.Chtimes(stale, old, old))
	require.NoError(t, os.Chtimes(other, old, old))

	result, err := activity.Execute(context.Background(), workflowengine.ActivityInput{
		Payload: DeleteHeadlessWalletInput{WalletID: testHeadlessWalletID},
	})
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"deleted": true, "stale_deleted": 1}, result.Output)
	assert.NoDirExists(t, stale)
	assert.DirExists(t, fresh)
	assert.DirExists(t, other)
}

func TestHeadlessWalletKeyBindsTheNamespace(t *testing.T) {
	app := newCredimiTestApp(t)
	act := NewHeadlessWalletActivity(app)
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestActivityEnvironment()
	type derived struct{ Namespace, Key string }
	env.RegisterActivityWithOptions(func(ctx context.Context) (derived, error) {
		key, err := act.walletKey(ctx, testHeadlessWalletID)
		return derived{activity.GetInfo(ctx).Namespace, key}, err
	}, activity.RegisterOptions{Name: "derive"})

	value, err := env.ExecuteActivity("derive")
	require.NoError(t, err)
	var got derived
	require.NoError(t, value.Get(&got))

	appKey, err := signedtoken.Key(app, HeadlessWalletKeyLabel)
	require.NoError(t, err)
	assert.Equal(t, headlessWalletKey(appKey, got.Namespace, testHeadlessWalletID), got.Key)
	assert.NotEqual(t, headlessWalletKey(appKey, "another-org", testHeadlessWalletID), got.Key)
}

func TestHeadlessWalletStrictAreas(t *testing.T) {
	none, trust := []string{}, []string{"trust"}
	tests := []struct {
		name  string
		areas *[]string
		want  string
	}{
		{
			"all areas by default",
			nil,
			`{"strict":{"enabled":true,"areas":["status","trust","issuance","presentation"]}}`,
		},
		{"chosen areas", &trust, `{"strict":{"enabled":true,"areas":["trust"]}}`},
		{"strict mode off", &none, `{"strict":{"enabled":false,"areas":[]}}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := setupMedusaFake(t)
			f.setOperation(t, `{"ok":true}`, "", "0")
			_, err := f.activity().Execute(context.Background(), walletInput(
				HeadlessWalletActivityPayload{
					Operation: "present",
					Deeplink:  "dl",
					HeadlessWalletOptions: pipelineinternal.HeadlessWalletOptions{
						StrictAreas: tt.areas,
					},
				},
			))
			require.NoError(t, err)
			config, err := os.ReadFile(filepath.Join(f.runs, testHeadlessWalletID, "config.json"))
			require.NoError(t, err)
			assert.JSONEq(t, tt.want, string(config))
		})
	}

	t.Run("unknown area", func(t *testing.T) {
		f := setupMedusaFake(t)
		areas := []string{"turst"}
		_, err := f.activity().Execute(context.Background(), walletInput(
			HeadlessWalletActivityPayload{
				Operation: "present",
				Deeplink:  "dl",
				HeadlessWalletOptions: pipelineinternal.HeadlessWalletOptions{
					StrictAreas: &areas,
				},
			},
		))
		appErr, _ := walletFailure(t, err)
		assert.True(t, appErr.NonRetryable())
		assert.NoFileExists(t, f.runsLog)
	})
}

func TestApplyHeadlessWalletDefaults(t *testing.T) {
	jwt, encrypt, notify := "jwt", true, true
	areas := []string{"trust"}
	defaults := pipelineinternal.HeadlessWalletOptions{
		ProofType:      jwt,
		Encrypt:        &encrypt,
		NotifyVerifier: &notify,
		StrictAreas:    &areas,
	}

	receive := map[string]any{"operation": "receive", "deeplink": "dl", "proof_type": "attestation"}
	require.NoError(t, ApplyHeadlessWalletDefaults(receive, defaults))
	assert.Equal(t, map[string]any{
		"operation":    "receive",
		"deeplink":     "dl",
		"proof_type":   "attestation",
		"encrypt":      true,
		"strict_areas": []any{"trust"},
	}, receive)

	present := map[string]any{"operation": "present", "deeplink": "dl", "strict_areas": []any{}}
	require.NoError(t, ApplyHeadlessWalletDefaults(present, defaults))
	assert.Equal(t, map[string]any{
		"operation":       "present",
		"deeplink":        "dl",
		"notify_verifier": true,
		"strict_areas":    []any{},
	}, present)
}
