// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package activities

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/forkbombeu/credimi/pkg/internal/errorcodes"
	"github.com/forkbombeu/credimi/pkg/internal/signedtoken"
	"github.com/forkbombeu/credimi/pkg/utils"
	"github.com/forkbombeu/credimi/pkg/workflowengine"
	"github.com/pocketbase/pocketbase/core"
)

const (
	// MedusaWalletActivityName and DeleteMedusaWalletActivityName are the
	// registered activity names.
	MedusaWalletActivityName       = "Run a medusa wallet operation"
	DeleteMedusaWalletActivityName = "Delete a medusa wallet"
	// MedusaWalletIDConfigKey names the step config key holding the run's
	// wallet ID, written by the pipeline setup.
	MedusaWalletIDConfigKey = "medusa_wallet_id"
	// MedusaWalletKeyLabel is the signedtoken label the wallet store keys
	// derive from.
	MedusaWalletKeyLabel = "credimi/medusa-wallet/v1"
	// MedusaWalletDeeplinkPlaceholder is the deeplink the composer writes when
	// no earlier step provides one.
	MedusaWalletDeeplinkPlaceholder = "<deeplink-placeholder>"

	maxMedusaWalletMessageBytes = 4096
)

var (
	medusaWalletStrictAreas = []string{"status", "trust", "issuance", "presentation"}
	medusaWalletErrorCodes  = []string{
		"access_denied",
		"invalid_request",
		"invalid_request_object",
		"invalid_client",
		"vp_formats_not_supported",
		"invalid_request_uri_method",
		"invalid_transaction_data",
		"invalid_scope",
		"unsupported_response_type",
	}
	medusaWalletIDPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)
	// medusaWalletEnvPassthrough lists the only variables of Credimi's
	// environment the CLI gets: the rest carries secrets.
	medusaWalletEnvPassthrough = []string{
		"PATH", "HOME", "TMPDIR",
		"HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "no_proxy",
		"SSL_CERT_FILE", "SSL_CERT_DIR", "NODE_EXTRA_CA_CERTS",
	}
)

// MedusaWalletID returns the wallet ID of a pipeline run: the hex sha256 of
// its run identifier.
func MedusaWalletID(runIdentifier string) string {
	sum := sha256.Sum256([]byte(runIdentifier))
	return hex.EncodeToString(sum[:])
}

func medusaWalletRoot() string {
	return utils.GetEnvironmentVariable(
		"MEDUSA_WALLET_RUNS_DIR",
		filepath.Join(os.TempDir(), "credimi-medusa-wallet"),
	)
}

// MedusaWalletActivityPayload is the input of the medusa-wallet step.
type MedusaWalletActivityPayload struct {
	Operation                string              `json:"operation"                           yaml:"operation"                           validate:"required,oneof=receive present decline"`
	Deeplink                 string              `json:"deeplink"                            yaml:"deeplink"                            validate:"required"`
	TxCode                   string              `json:"tx_code,omitempty"                   yaml:"tx_code,omitempty"`
	ProofType                string              `json:"proof_type,omitempty"                yaml:"proof_type,omitempty"                validate:"omitempty,oneof=jwt attestation"`
	Encrypt                  bool                `json:"encrypt,omitempty"                   yaml:"encrypt,omitempty"`
	AuthorizationDetails     bool                `json:"authorization_details,omitempty"     yaml:"authorization_details,omitempty"`
	CredentialConfigurations []string            `json:"credential_configurations,omitempty" yaml:"credential_configurations,omitempty"`
	Federation               *bool               `json:"federation,omitempty"                yaml:"federation,omitempty"`
	Credentials              map[string]string   `json:"credentials,omitempty"               yaml:"credentials,omitempty"`
	Disclose                 map[string][]string `json:"disclose,omitempty"                  yaml:"disclose,omitempty"`
	NotifyVerifier           bool                `json:"notify_verifier,omitempty"           yaml:"notify_verifier,omitempty"`
	Error                    string              `json:"error,omitempty"                     yaml:"error,omitempty"`
	ErrorDescription         string              `json:"error_description,omitempty"         yaml:"error_description,omitempty"`
}

// fieldProblem returns the first set field, in struct order, that the
// payload's operation does not use.
func (p MedusaWalletActivityPayload) fieldProblem() string {
	fields := []struct {
		name string
		set  bool
		op   string
	}{
		{"tx_code", p.TxCode != "", "receive"},
		{"proof_type", p.ProofType != "", "receive"},
		{"encrypt", p.Encrypt, "receive"},
		{"authorization_details", p.AuthorizationDetails, "receive"},
		{"credential_configurations", len(p.CredentialConfigurations) > 0, "receive"},
		{"federation", p.Federation != nil, "receive"},
		{"credentials", len(p.Credentials) > 0, "present"},
		{"disclose", len(p.Disclose) > 0, "present"},
		{"notify_verifier", p.NotifyVerifier, "present"},
		{"error", p.Error != "", "decline"},
		{"error_description", p.ErrorDescription != "", "decline"},
	}
	for _, f := range fields {
		if f.set && f.op != p.Operation {
			return fmt.Sprintf("%s is not used by operation %s", f.name, p.Operation)
		}
	}
	return ""
}

func (p MedusaWalletActivityPayload) args() []string {
	var args []string
	switch p.Operation {
	case "receive":
		if p.Federation != nil && !*p.Federation {
			args = append(args, "--no-federation")
		}
		args = append(args, "receive", p.Deeplink)
		if p.TxCode != "" {
			args = append(args, "--tx-code", p.TxCode)
		}
		if p.ProofType != "" {
			args = append(args, "--proof-type", p.ProofType)
		}
		if p.Encrypt {
			args = append(args, "--encrypt")
		}
		if p.AuthorizationDetails {
			args = append(args, "--authorization-details")
		}
		// --config is variadic, so it must come last.
		if len(p.CredentialConfigurations) > 0 {
			args = append(args, "--config")
			args = append(args, p.CredentialConfigurations...)
		}
	case "present":
		args = append(args, "present", p.Deeplink)
		for _, key := range sortedKeys(p.Credentials) {
			args = append(args, "--credential", key+"="+p.Credentials[key])
		}
		for _, key := range sortedKeys(p.Disclose) {
			for _, path := range p.Disclose[key] {
				args = append(args, "--disclose", key+"="+path)
			}
		}
		if p.NotifyVerifier {
			args = append(args, "--notify-verifier")
		}
	case "decline":
		args = append(args, "present", p.Deeplink, "--decline")
		if p.Error != "" {
			args = append(args, "--error", p.Error)
		}
		if p.ErrorDescription != "" {
			args = append(args, "--error-description", p.ErrorDescription)
		}
	}
	return args
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// MedusaWalletActivity runs one operation of the medusa headless wallet CLI
// on the pipeline run's wallet.
type MedusaWalletActivity struct {
	workflowengine.BaseActivity
	walletKey func(walletID string) (string, error)
}

// NewMedusaWalletActivity returns the activity; app is read only when a wallet
// key is derived.
func NewMedusaWalletActivity(app core.App) *MedusaWalletActivity {
	return &MedusaWalletActivity{
		BaseActivity: workflowengine.BaseActivity{Name: MedusaWalletActivityName},
		walletKey: func(walletID string) (string, error) {
			key, err := signedtoken.Key(app, MedusaWalletKeyLabel)
			if err != nil {
				return "", err
			}
			mac := hmac.New(sha256.New, key)
			mac.Write([]byte(walletID))
			return hex.EncodeToString(mac.Sum(nil)), nil
		},
	}
}

// Name returns the activity name.
func (a *MedusaWalletActivity) Name() string {
	return a.BaseActivity.Name
}

func (a *MedusaWalletActivity) invalidPayload(message string) error {
	errCode := errorcodes.Codes[errorcodes.MissingOrInvalidPayload]
	return a.NewNonRetryableActivityError(workflowengine.ActivityError{
		Code:    errCode.Code,
		Summary: errCode.Description,
		Message: message,
	})
}

func (a *MedusaWalletActivity) commandFailed(message string, details map[string]any) error {
	errCode := errorcodes.Codes[errorcodes.CommandExecutionFailed]
	return a.NewActivityError(workflowengine.ActivityError{
		Code:     errCode.Code,
		Summary:  errCode.Description,
		Message:  message,
		Category: "external_command",
		Details:  details,
	})
}

// Execute runs the payload's operation on the run's wallet and returns the
// CLI result and the exchanges it recorded.
func (a *MedusaWalletActivity) Execute(
	ctx context.Context,
	input workflowengine.ActivityInput,
) (workflowengine.ActivityResult, error) {
	var result workflowengine.ActivityResult

	payload, walletID, err := a.checkInput(input)
	if err != nil {
		return result, err
	}
	cli, err := a.prepareCLI(ctx, walletID)
	if err != nil {
		return result, err
	}

	before, err := cli.listExchanges()
	if err != nil {
		return result, err
	}
	args := payload.args()
	stdout, stderr, exitCode, err := cli.run(args...)
	if ctx.Err() != nil {
		return result, ctx.Err()
	}
	if err != nil {
		return result, cli.failed(args, stderr, err)
	}
	exchanges, err := cli.newExchanges(before)
	if err != nil {
		return result, err
	}

	output := map[string]any{
		"operation": payload.Operation,
		"exit_code": exitCode,
		"exchanges": exchanges,
		"stderr":    string(stderr),
	}
	if len(bytes.TrimSpace(stdout)) > 0 {
		var decoded any
		if json.Unmarshal(stdout, &decoded) == nil {
			output["result"] = decoded
		} else {
			output["result"] = string(stdout)
		}
	}

	switch exitCode {
	case 0:
		result.Output = output
		return result, nil
	case 1, 2:
		code := errorcodes.MedusaWalletOperationFailed
		if exitCode == 2 {
			code = errorcodes.MedusaWalletUsageError
		}
		errCode := errorcodes.Codes[code]
		// Not retryable: offers' pre-authorized codes and verifiers' request
		// objects can be used only once.
		return result, a.NewNonRetryableActivityError(workflowengine.ActivityError{
			Code:     errCode.Code,
			Summary:  errCode.Description,
			Message:  medusaWalletErrorMessage(string(stderr)),
			Category: "test_failure",
			Details:  output,
		})
	default:
		return result, a.commandFailed(
			fmt.Sprintf(
				"medusa-wallet exited with code %d: %s",
				exitCode,
				medusaWalletErrorMessage(string(stderr)),
			),
			output,
		)
	}
}

// checkInput decodes the payload and checks it and the run's wallet ID.
func (a *MedusaWalletActivity) checkInput(
	input workflowengine.ActivityInput,
) (MedusaWalletActivityPayload, string, error) {
	payload, err := workflowengine.DecodePayload[MedusaWalletActivityPayload](input.Payload)
	if err != nil {
		return payload, "", a.invalidPayload(err.Error())
	}
	if payload.Deeplink == MedusaWalletDeeplinkPlaceholder {
		return payload, "", a.invalidPayload(
			"the step has no deeplink: add a credential-offer or use-case-verification-deeplink step before it, or set with.deeplink",
		)
	}
	if problem := payload.fieldProblem(); problem != "" {
		return payload, "", a.invalidPayload(problem)
	}
	if payload.Error != "" && !slices.Contains(medusaWalletErrorCodes, payload.Error) {
		return payload, "", a.invalidPayload(
			"error must be one of " + strings.Join(medusaWalletErrorCodes, ", "),
		)
	}

	walletID := input.Config[MedusaWalletIDConfigKey]
	if !medusaWalletIDPattern.MatchString(walletID) {
		errCode := errorcodes.Codes[errorcodes.MissingOrInvalidConfig]
		return payload, "", a.NewNonRetryableActivityError(workflowengine.ActivityError{
			Code:    errCode.Code,
			Summary: errCode.Description,
			Message: "medusa_wallet_id is missing: the pipeline setup did not prepare a wallet for this run",
		})
	}
	return payload, walletID, nil
}

// prepareCLI finds the installed CLI, prepares the wallet directory and its
// strict-mode config, and builds the CLI's environment.
func (a *MedusaWalletActivity) prepareCLI(
	ctx context.Context,
	walletID string,
) (*medusaCLI, error) {
	binDir, err := filepath.Abs(utils.GetEnvironmentVariable("BIN", ".bin"))
	if err != nil {
		return nil, a.commandFailed(err.Error(), nil)
	}
	binPath := filepath.Join(binDir, "medusa-wallet")
	libDir := filepath.Join(binDir, "medusa-wallet-lib")
	libs, _ := filepath.Glob(filepath.Join(libDir, "libaries_askar.*"))
	if info, statErr := os.Stat(binPath); statErr != nil || !info.Mode().IsRegular() ||
		info.Mode().Perm()&0o111 == 0 || len(libs) == 0 {
		errCode := errorcodes.Codes[errorcodes.CommandExecutionFailed]
		return nil, a.NewNonRetryableActivityError(workflowengine.ActivityError{
			Code:    errCode.Code,
			Summary: errCode.Description,
			Message: fmt.Sprintf("medusa-wallet is not installed in %s: run make tools", binDir),
		})
	}

	dir := filepath.Join(medusaWalletRoot(), walletID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		errCode := errorcodes.Codes[errorcodes.MkdirFailed]
		return nil, a.NewActivityError(workflowengine.ActivityError{
			Code:    errCode.Code,
			Summary: errCode.Description,
			Message: err.Error(),
		})
	}
	walletConfig, err := json.Marshal(map[string]any{
		"strict": map[string]any{"enabled": true, "areas": medusaWalletStrictAreas},
	})
	if err != nil {
		return nil, a.commandFailed(err.Error(), nil)
	}
	// Written on every run, so a changed strict setting reaches existing wallets.
	if err := os.WriteFile(filepath.Join(dir, "config.json"), walletConfig, 0o600); err != nil {
		errCode := errorcodes.Codes[errorcodes.WriteFileFailed]
		return nil, a.NewActivityError(workflowengine.ActivityError{
			Code:    errCode.Code,
			Summary: errCode.Description,
			Message: err.Error(),
		})
	}

	key, err := a.walletKey(walletID)
	if err != nil {
		return nil, a.commandFailed("cannot derive the wallet key: "+err.Error(), nil)
	}
	env := []string{"MEDUSA_WALLET_KEY=" + key, "LIB_ASKAR_PATH=" + libDir}
	for _, name := range medusaWalletEnvPassthrough {
		if value, ok := os.LookupEnv(name); ok {
			env = append(env, name+"="+value)
		}
	}
	return &medusaCLI{activity: a, ctx: ctx, binPath: binPath, dir: dir, env: env}, nil
}

// medusaCLI runs CLI commands on one wallet.
type medusaCLI struct {
	activity *MedusaWalletActivity
	ctx      context.Context
	binPath  string
	dir      string
	env      []string
}

// run runs one command; a non-zero exit is reported as exitCode, not err.
func (c *medusaCLI) run(args ...string) (stdout, stderr []byte, exitCode int, err error) {
	cmd := exec.CommandContext(
		c.ctx,
		c.binPath,
		append([]string{"--wallet-dir", c.dir}, args...)...,
	)
	cmd.Env = c.env
	var stdoutBuf, stderrBuf bytes.Buffer
	cmd.Stdout = &stdoutBuf
	cmd.Stderr = &stderrBuf
	err = workflowengine.RunCommandWithCancellation(c.ctx, cmd, 2*time.Second)
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return stdoutBuf.Bytes(), stderrBuf.Bytes(), exitErr.ExitCode(), nil
	}
	return stdoutBuf.Bytes(), stderrBuf.Bytes(), 0, err
}

func (c *medusaCLI) failed(args []string, stderr []byte, err error) error {
	return c.activity.commandFailed(
		fmt.Sprintf("medusa-wallet %s: %v", strings.Join(args, " "), err),
		map[string]any{"command": c.binPath, "args": args, "stderr": string(stderr)},
	)
}

// listExchanges returns the wallet's exchange IDs, newest first.
func (c *medusaCLI) listExchanges() ([]string, error) {
	args := []string{"exchanges", "list"}
	stdout, stderr, exitCode, err := c.run(args...)
	if err == nil && exitCode != 0 {
		err = fmt.Errorf("exit code %d", exitCode)
	}
	var items []struct {
		ID string `json:"id"`
	}
	if err == nil {
		err = json.Unmarshal(stdout, &items)
	}
	if err != nil {
		if c.ctx.Err() != nil {
			return nil, c.ctx.Err()
		}
		return nil, c.failed(args, stderr, err)
	}
	ids := make([]string, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ID)
	}
	return ids, nil
}

// newExchanges returns the exchanges not in before, oldest first. An exchange
// that cannot be shown is reported with its error, without failing the step.
func (c *medusaCLI) newExchanges(before []string) ([]any, error) {
	after, err := c.listExchanges()
	if err != nil {
		return nil, err
	}
	known := make(map[string]bool, len(before))
	for _, id := range before {
		known[id] = true
	}
	exchanges := []any{}
	for _, id := range slices.Backward(after) {
		if known[id] {
			continue
		}
		stdout, stderr, exitCode, err := c.run("exchanges", "show", id)
		if c.ctx.Err() != nil {
			return nil, c.ctx.Err()
		}
		var exchange any
		if err != nil || exitCode != 0 || json.Unmarshal(stdout, &exchange) != nil {
			message := string(stderr)
			if err != nil {
				message = err.Error()
			}
			exchange = map[string]any{"id": id, "error": message}
		}
		exchanges = append(exchanges, exchange)
	}
	return exchanges, nil
}

// medusaWalletErrorMessage returns the CLI's first "error:" line, else its
// trimmed stderr cut to maxMedusaWalletMessageBytes.
func medusaWalletErrorMessage(stderr string) string {
	for line := range strings.SplitSeq(stderr, "\n") {
		if strings.HasPrefix(line, "error:") {
			return strings.TrimRight(line, "\r")
		}
	}
	message := strings.TrimSpace(stderr)
	if len(message) <= maxMedusaWalletMessageBytes {
		return message
	}
	cut := maxMedusaWalletMessageBytes
	for cut > 0 && !utf8.RuneStart(message[cut]) {
		cut--
	}
	return message[:cut]
}

// DeleteMedusaWalletInput names the wallet to delete.
type DeleteMedusaWalletInput struct {
	WalletID string `json:"wallet_id" validate:"required"`
}

// DeleteMedusaWalletActivity deletes a pipeline run's wallet directory.
type DeleteMedusaWalletActivity struct {
	workflowengine.BaseActivity
}

// NewDeleteMedusaWalletActivity returns the activity.
func NewDeleteMedusaWalletActivity() *DeleteMedusaWalletActivity {
	return &DeleteMedusaWalletActivity{
		BaseActivity: workflowengine.BaseActivity{Name: DeleteMedusaWalletActivityName},
	}
}

// Name returns the activity name.
func (a *DeleteMedusaWalletActivity) Name() string {
	return a.BaseActivity.Name
}

// Execute deletes the wallet directory; a missing one is success.
func (a *DeleteMedusaWalletActivity) Execute(
	_ context.Context,
	input workflowengine.ActivityInput,
) (workflowengine.ActivityResult, error) {
	var result workflowengine.ActivityResult
	payload, err := workflowengine.DecodePayload[DeleteMedusaWalletInput](input.Payload)
	if err == nil && !medusaWalletIDPattern.MatchString(payload.WalletID) {
		err = errors.New("wallet_id must be 64 lowercase hex characters")
	}
	if err != nil {
		errCode := errorcodes.Codes[errorcodes.MissingOrInvalidPayload]
		return result, a.NewNonRetryableActivityError(workflowengine.ActivityError{
			Code:    errCode.Code,
			Summary: errCode.Description,
			Message: err.Error(),
		})
	}
	if err := os.RemoveAll(filepath.Join(medusaWalletRoot(), payload.WalletID)); err != nil {
		errCode := errorcodes.Codes[errorcodes.CommandExecutionFailed]
		return result, a.NewActivityError(workflowengine.ActivityError{
			Code:    errCode.Code,
			Summary: errCode.Description,
			Message: err.Error(),
		})
	}
	result.Output = map[string]any{"deleted": true}
	return result, nil
}
