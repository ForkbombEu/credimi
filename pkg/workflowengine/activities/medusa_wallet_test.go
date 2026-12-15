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

	"github.com/forkbombeu/credimi/pkg/internal/errorcodes"
	"github.com/forkbombeu/credimi/pkg/workflowengine"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/temporal"
)

// medusaFakeScript stands in for the medusa CLI: it logs its arguments and
// environment, answers the exchanges commands, and answers the operation with
// $MEDUSA_STDOUT, $MEDUSA_STDERR and $MEDUSA_EXIT.
const medusaFakeScript = `#!/bin/sh
echo "$*" >> "$MEDUSA_RUNS_LOG"
echo "MEDUSA_WALLET_KEY=$MEDUSA_WALLET_KEY LIB_ASKAR_PATH=$LIB_ASKAR_PATH PROBE=$CREDIMI_SECRET_PROBE" >> "$MEDUSA_ENV_LOG"
case "$3 $4" in
"exchanges list")
	if [ -f "$MEDUSA_STATE" ]; then echo '[{"id":"e2"},{"id":"e1"}]'; else touch "$MEDUSA_STATE"; echo '[]'; fi
	exit 0 ;;
"exchanges show")
	echo "{\"id\":\"$5\"}"
	exit 0 ;;
esac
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
	t.Setenv("MEDUSA_WALLET_RUNS_DIR", runs)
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
	path := filepath.Join(f.bin, "medusa-wallet")
	script, err := os.ReadFile(path)
	require.NoError(t, err)
	vars := "MEDUSA_STDOUT='" + stdout + "'\nMEDUSA_STDERR='" + stderr + "'\nMEDUSA_EXIT=" + exit + "\n"
	updated := strings.Replace(string(script), "#!/bin/sh\n", "#!/bin/sh\n"+vars, 1)
	require.NoError(t, os.WriteFile(path, []byte(updated), 0o755))
}

func (f medusaFixture) runLines(t *testing.T) []string {
	t.Helper()
	data, err := os.ReadFile(f.runsLog)
	require.NoError(t, err)
	return strings.Split(strings.TrimSpace(string(data)), "\n")
}

func newTestMedusaWalletActivity() *MedusaWalletActivity {
	a := NewMedusaWalletActivity(nil)
	a.walletKey = func(string) (string, error) { return "k", nil }
	return a
}

var testMedusaWalletID = MedusaWalletID("ns/run")

func medusaInput(payload MedusaWalletActivityPayload) workflowengine.ActivityInput {
	return workflowengine.ActivityInput{
		Payload: payload,
		Config:  map[string]string{MedusaWalletIDConfigKey: testMedusaWalletID},
	}
}

func medusaFailure(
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

func TestMedusaWalletReceive(t *testing.T) {
	f := setupMedusaFake(t)
	f.setOperation(
		t,
		`[{"format":"dc+sd-jwt"}]`,
		"trust: trusted via https://federation.credimi.io",
		"0",
	)

	result, err := newTestMedusaWalletActivity().Execute(context.Background(), medusaInput(
		MedusaWalletActivityPayload{
			Operation:                "receive",
			Deeplink:                 "openid-credential-offer://dl",
			TxCode:                   "1",
			ProofType:                "jwt",
			CredentialConfigurations: []string{"a", "b"},
		},
	))
	require.NoError(t, err)

	dir := filepath.Join(f.runs, testMedusaWalletID)
	lines := f.runLines(t)
	require.Equal(t, []string{
		"--wallet-dir " + dir + " exchanges list",
		"--wallet-dir " + dir + " receive openid-credential-offer://dl --tx-code 1 --proof-type jwt --config a b",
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

func TestMedusaWalletOperationArgs(t *testing.T) {
	noFederation := false
	tests := []struct {
		name    string
		payload MedusaWalletActivityPayload
		want    string
	}{
		{
			name: "receive without federation",
			payload: MedusaWalletActivityPayload{
				Operation:  "receive",
				Deeplink:   "dl",
				Federation: &noFederation,
			},
			want: "--no-federation receive dl",
		},
		{
			name: "present",
			payload: MedusaWalletActivityPayload{
				Operation:      "present",
				Deeplink:       "dl",
				Credentials:    map[string]string{"z": "c2", "a": "c1"},
				Disclose:       map[string][]string{"z": {"p1", "p2"}, "a": {"p0"}},
				NotifyVerifier: true,
			},
			want: "present dl --credential a=c1 --credential z=c2 --disclose a=p0 --disclose z=p1 --disclose z=p2 --notify-verifier",
		},
		{
			name: "decline",
			payload: MedusaWalletActivityPayload{
				Operation:        "decline",
				Deeplink:         "dl",
				Error:            "access_denied",
				ErrorDescription: "x",
			},
			want: "present dl --decline --error access_denied --error-description x",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := setupMedusaFake(t)
			f.setOperation(t, `{"ok":true}`, "", "0")
			_, err := newTestMedusaWalletActivity().Execute(context.Background(), medusaInput(tt.payload))
			require.NoError(t, err)
			dir := filepath.Join(f.runs, testMedusaWalletID)
			assert.Equal(t, "--wallet-dir "+dir+" "+tt.want, f.runLines(t)[1])
		})
	}
}

func TestMedusaWalletExitCodes(t *testing.T) {
	tests := []struct {
		exit string
		code string
	}{
		{"1", errorcodes.Codes[errorcodes.MedusaWalletOperationFailed].Code},
		{"2", errorcodes.Codes[errorcodes.MedusaWalletUsageError].Code},
	}
	for _, tt := range tests {
		t.Run("exit "+tt.exit, func(t *testing.T) {
			f := setupMedusaFake(t)
			f.setOperation(t, "", "trust: untrusted\nerror: StrictModeError: refused\n", tt.exit)

			_, err := newTestMedusaWalletActivity().Execute(context.Background(), medusaInput(
				MedusaWalletActivityPayload{Operation: "receive", Deeplink: "dl"},
			))
			appErr, failure := medusaFailure(t, err)
			assert.True(t, appErr.NonRetryable())
			assert.Equal(t, tt.code, appErr.Type())
			assert.Equal(t, "error: StrictModeError: refused", failure.Message)
			assert.Contains(t, failure.Details, "exchanges")
			assert.Contains(t, failure.Details["stderr"], "trust: untrusted")
		})
	}
}

func TestMedusaWalletRejectsBadInput(t *testing.T) {
	tests := []struct {
		name    string
		payload MedusaWalletActivityPayload
		config  map[string]string
		message string
	}{
		{
			name: "placeholder deeplink",
			payload: MedusaWalletActivityPayload{
				Operation: "receive",
				Deeplink:  MedusaWalletDeeplinkPlaceholder,
			},
			message: "the step has no deeplink",
		},
		{
			name:    "field of another operation",
			payload: MedusaWalletActivityPayload{Operation: "present", Deeplink: "dl", TxCode: "1"},
			message: "tx_code is not used by operation present",
		},
		{
			name: "unknown error code",
			payload: MedusaWalletActivityPayload{
				Operation: "decline",
				Deeplink:  "dl",
				Error:     "foo",
			},
			message: "error must be one of",
		},
		{
			name:    "missing wallet id",
			payload: MedusaWalletActivityPayload{Operation: "receive", Deeplink: "dl"},
			config:  map[string]string{},
			message: "medusa_wallet_id is missing",
		},
		{
			name:    "path wallet id",
			payload: MedusaWalletActivityPayload{Operation: "receive", Deeplink: "dl"},
			config:  map[string]string{MedusaWalletIDConfigKey: "../x"},
			message: "medusa_wallet_id is missing",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := setupMedusaFake(t)
			input := medusaInput(tt.payload)
			if tt.config != nil {
				input.Config = tt.config
			}
			_, err := newTestMedusaWalletActivity().Execute(context.Background(), input)
			appErr, failure := medusaFailure(t, err)
			assert.True(t, appErr.NonRetryable())
			assert.Contains(t, failure.Message, tt.message)
			assert.NoFileExists(t, f.runsLog)
		})
	}
}

func TestMedusaWalletNotInstalled(t *testing.T) {
	for _, missing := range []string{"medusa-wallet", "medusa-wallet-lib"} {
		t.Run(missing, func(t *testing.T) {
			f := setupMedusaFake(t)
			require.NoError(t, os.RemoveAll(filepath.Join(f.bin, missing)))
			_, err := newTestMedusaWalletActivity().Execute(context.Background(), medusaInput(
				MedusaWalletActivityPayload{Operation: "receive", Deeplink: "dl"},
			))
			appErr, failure := medusaFailure(t, err)
			assert.True(t, appErr.NonRetryable())
			assert.Equal(t, errorcodes.Codes[errorcodes.CommandExecutionFailed].Code, appErr.Type())
			assert.Contains(t, failure.Message, "run make tools")
		})
	}
}

func TestDeleteMedusaWallet(t *testing.T) {
	runs := t.TempDir()
	t.Setenv("MEDUSA_WALLET_RUNS_DIR", runs)
	dir := filepath.Join(runs, testMedusaWalletID)
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "store"), 0o700))
	input := workflowengine.ActivityInput{
		Payload: DeleteMedusaWalletInput{WalletID: testMedusaWalletID},
	}

	result, err := NewDeleteMedusaWalletActivity().Execute(context.Background(), input)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"deleted": true}, result.Output)
	assert.NoDirExists(t, dir)

	_, err = NewDeleteMedusaWalletActivity().Execute(context.Background(), input)
	require.NoError(t, err)

	_, err = NewDeleteMedusaWalletActivity().Execute(context.Background(), workflowengine.ActivityInput{
		Payload: DeleteMedusaWalletInput{WalletID: ".."},
	})
	appErr, _ := medusaFailure(t, err)
	assert.True(t, appErr.NonRetryable())
	assert.DirExists(t, runs)
}
