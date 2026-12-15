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
	"go.temporal.io/sdk/activity"
)

const (
	// MedusaWalletActivityName is the registered name of the medusa-wallet step.
	MedusaWalletActivityName = "Run a medusa wallet operation"
	// DeleteMedusaWalletActivityName is the registered name of the wallet cleanup.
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
	// medusaWalletStaleAfter is how long a wallet no step touched is kept: the
	// cleanup of a terminated run never ran for it.
	medusaWalletStaleAfter = 7 * 24 * time.Hour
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

// medusaWalletKey returns the store key of a wallet. It binds the worker's
// namespace, which a pipeline cannot choose, so a wallet ID taken from another
// organization's run opens nothing.
func medusaWalletKey(key []byte, namespace, walletID string) string {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(namespace + "\x00" + walletID))
	return hex.EncodeToString(mac.Sum(nil))
}

// medusaWalletRoot returns the directory holding every run's wallet.
func medusaWalletRoot(app core.App) string {
	return filepath.Join(app.DataDir(), "medusa-wallets")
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

// optionProblem returns the first value the CLI would read as an option: a
// value starting with "-" could turn strict mode off or move the wallet.
func (p MedusaWalletActivityPayload) optionProblem() string {
	fields := []struct {
		name   string
		values []string
	}{
		{"deeplink", []string{p.Deeplink}},
		{"tx_code", []string{p.TxCode}},
		{"credential_configurations", p.CredentialConfigurations},
		{"credentials", sortedKeys(p.Credentials)},
		{"disclose", sortedKeys(p.Disclose)},
		{"error_description", []string{p.ErrorDescription}},
	}
	for _, f := range fields {
		for _, value := range f.values {
			if strings.HasPrefix(value, "-") {
				return fmt.Sprintf("%s must not start with \"-\": %q", f.name, value)
			}
		}
	}
	return ""
}

// args returns the CLI arguments of the operation. The deeplink comes last,
// after "--", so it is never read as an option.
func (p MedusaWalletActivityPayload) args() []string {
	var args []string
	switch p.Operation {
	case "receive":
		if p.Federation != nil && !*p.Federation {
			args = append(args, "--no-federation")
		}
		args = append(args, "receive")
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
		if len(p.CredentialConfigurations) > 0 {
			args = append(args, "--config")
			args = append(args, p.CredentialConfigurations...)
		}
	case "present":
		args = append(args, "present")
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
		args = append(args, "present", "--decline")
		if p.Error != "" {
			args = append(args, "--error", p.Error)
		}
		if p.ErrorDescription != "" {
			args = append(args, "--error-description", p.ErrorDescription)
		}
	}
	return append(args, "--", p.Deeplink)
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
	root      func() string
	walletKey func(ctx context.Context, walletID string) (string, error)
}

// NewMedusaWalletActivity returns the activity; app is read only when it runs.
func NewMedusaWalletActivity(app core.App) *MedusaWalletActivity {
	return &MedusaWalletActivity{
		BaseActivity: workflowengine.BaseActivity{Name: MedusaWalletActivityName},
		root:         func() string { return medusaWalletRoot(app) },
		walletKey: func(ctx context.Context, walletID string) (string, error) {
			key, err := signedtoken.Key(app, MedusaWalletKeyLabel)
			if err != nil {
				return "", err
			}
			return medusaWalletKey(key, activity.GetInfo(ctx).Namespace, walletID), nil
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

func commandFailure(message string, details map[string]any) workflowengine.ActivityError {
	errCode := errorcodes.Codes[errorcodes.CommandExecutionFailed]
	return workflowengine.ActivityError{
		Code:     errCode.Code,
		Summary:  errCode.Description,
		Message:  message,
		Category: "external_command",
		Details:  details,
	}
}

// Execute runs the payload's operation on the run's wallet and returns the
// CLI result and the exchanges it recorded. Once the operation has run, no
// failure is retryable: a retry would spend the offer or the request again.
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

	before, err := cli.listExchanges(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return result, ctx.Err()
		}
		return result, a.NewActivityError(commandFailure(err.Error(), nil))
	}
	args := payload.args()
	stdout, stderr, exitCode, err := cli.run(ctx, args...)
	if ctx.Err() != nil {
		return result, ctx.Err()
	}
	if err != nil {
		return result, a.NewNonRetryableActivityError(commandFailure(
			fmt.Sprintf("medusa-wallet %s: %v", strings.Join(args, " "), err),
			map[string]any{"command": cli.binPath, "args": args, "stderr": string(stderr)},
		))
	}

	output := map[string]any{
		"operation": payload.Operation,
		"exit_code": exitCode,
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
	exchanges, err := cli.newExchanges(ctx, before)
	if ctx.Err() != nil {
		return result, ctx.Err()
	}
	output["exchanges"] = exchanges
	if err != nil {
		output["exchanges_error"] = err.Error()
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
		return result, a.NewNonRetryableActivityError(workflowengine.ActivityError{
			Code:     errCode.Code,
			Summary:  errCode.Description,
			Message:  medusaWalletErrorMessage(string(stderr)),
			Category: "test_failure",
			Details:  output,
		})
	default:
		return result, a.NewNonRetryableActivityError(commandFailure(
			fmt.Sprintf(
				"medusa-wallet exited with code %d: %s",
				exitCode,
				medusaWalletErrorMessage(string(stderr)),
			),
			output,
		))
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
	if problem := payload.optionProblem(); problem != "" {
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
		return nil, a.NewActivityError(commandFailure(err.Error(), nil))
	}
	binPath := filepath.Join(binDir, "medusa-wallet")
	libDir := filepath.Join(binDir, "medusa-wallet-lib")
	libs, _ := filepath.Glob(filepath.Join(libDir, "libaries_askar.*"))
	if info, statErr := os.Stat(binPath); statErr != nil || !info.Mode().IsRegular() ||
		info.Mode().Perm()&0o111 == 0 || len(libs) == 0 {
		return nil, a.NewNonRetryableActivityError(commandFailure(
			fmt.Sprintf("medusa-wallet is not installed in %s: run make tools", binDir),
			nil,
		))
	}

	dir := filepath.Join(a.root(), walletID)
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
		return nil, a.NewActivityError(commandFailure(err.Error(), nil))
	}
	// Written on every run, so a changed strict setting reaches existing
	// wallets; touching the directory keeps the wallet from looking stale.
	now := time.Now()
	if err := errors.Join(
		os.WriteFile(filepath.Join(dir, "config.json"), walletConfig, 0o600),
		os.Chtimes(dir, now, now),
	); err != nil {
		errCode := errorcodes.Codes[errorcodes.WriteFileFailed]
		return nil, a.NewActivityError(workflowengine.ActivityError{
			Code:    errCode.Code,
			Summary: errCode.Description,
			Message: err.Error(),
		})
	}

	key, err := a.walletKey(ctx, walletID)
	if err != nil {
		return nil, a.NewActivityError(
			commandFailure("cannot derive the wallet key: "+err.Error(), nil),
		)
	}
	env := []string{"MEDUSA_WALLET_KEY=" + key, "LIB_ASKAR_PATH=" + libDir}
	for _, name := range medusaWalletEnvPassthrough {
		if value, ok := os.LookupEnv(name); ok {
			env = append(env, name+"="+value)
		}
	}
	return &medusaCLI{binPath: binPath, dir: dir, env: env}, nil
}

// medusaCLI runs CLI commands on one wallet.
type medusaCLI struct {
	binPath string
	dir     string
	env     []string
}

// run runs one command; a non-zero exit is reported as exitCode, not err.
// The line the CLI prints when it reads the wallet's config.json is dropped:
// it names a path on the Credimi host, and stderr reaches the run output.
func (c *medusaCLI) run(
	ctx context.Context,
	args ...string,
) (stdout, stderr []byte, exitCode int, err error) {
	cmd := exec.CommandContext(ctx, c.binPath, append([]string{"--wallet-dir", c.dir}, args...)...)
	cmd.Env = c.env
	var stdoutBuf, stderrBuf bytes.Buffer
	cmd.Stdout = &stdoutBuf
	cmd.Stderr = &stderrBuf
	err = workflowengine.RunCommandWithCancellation(ctx, cmd, 2*time.Second)
	stderr = bytes.TrimPrefix(
		stderrBuf.Bytes(),
		[]byte("config: "+filepath.Join(c.dir, "config.json")+"\n"),
	)
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return stdoutBuf.Bytes(), stderr, exitErr.ExitCode(), nil
	}
	return stdoutBuf.Bytes(), stderr, 0, err
}

// listExchanges returns the wallet's exchange IDs, newest first.
func (c *medusaCLI) listExchanges(ctx context.Context) ([]string, error) {
	stdout, stderr, exitCode, err := c.run(ctx, "exchanges", "list")
	if err == nil && exitCode != 0 {
		err = fmt.Errorf("exit code %d: %s", exitCode, strings.TrimSpace(string(stderr)))
	}
	var items []struct {
		ID string `json:"id"`
	}
	if err == nil {
		err = json.Unmarshal(stdout, &items)
	}
	if err != nil {
		return nil, fmt.Errorf("medusa-wallet exchanges list: %w", err)
	}
	ids := make([]string, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ID)
	}
	return ids, nil
}

// newExchanges returns the exchanges not in before, oldest first. An exchange
// that cannot be shown is reported with its error.
func (c *medusaCLI) newExchanges(ctx context.Context, before []string) ([]any, error) {
	exchanges := []any{}
	after, err := c.listExchanges(ctx)
	if err != nil {
		return exchanges, err
	}
	for _, id := range slices.Backward(after) {
		if slices.Contains(before, id) {
			continue
		}
		stdout, stderr, exitCode, err := c.run(ctx, "exchanges", "show", id)
		if ctx.Err() != nil {
			return exchanges, ctx.Err()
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

// DeleteMedusaWalletActivity deletes a pipeline run's wallet directory, and
// the wallets no step touched for medusaWalletStaleAfter.
type DeleteMedusaWalletActivity struct {
	workflowengine.BaseActivity
	root func() string
}

// NewDeleteMedusaWalletActivity returns the activity; app is read only when
// it runs.
func NewDeleteMedusaWalletActivity(app core.App) *DeleteMedusaWalletActivity {
	return &DeleteMedusaWalletActivity{
		BaseActivity: workflowengine.BaseActivity{Name: DeleteMedusaWalletActivityName},
		root:         func() string { return medusaWalletRoot(app) },
	}
}

// Name returns the activity name.
func (a *DeleteMedusaWalletActivity) Name() string {
	return a.BaseActivity.Name
}

// Execute deletes the wallet directory (a missing one is success), then the
// stale wallets of runs whose cleanup never ran. Stale wallets that cannot be
// deleted are listed in the output and do not fail the run's cleanup.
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
	root := a.root()
	if err := os.RemoveAll(filepath.Join(root, payload.WalletID)); err != nil {
		return result, a.NewActivityError(commandFailure(err.Error(), nil))
	}
	swept, sweepErrors := sweepStaleMedusaWallets(root, time.Now().Add(-medusaWalletStaleAfter))
	output := map[string]any{"deleted": true, "stale_deleted": swept}
	if len(sweepErrors) > 0 {
		output["stale_errors"] = sweepErrors
	}
	result.Output = output
	return result, nil
}

// sweepStaleMedusaWallets deletes the wallets in root last touched before
// cutoff and returns how many it deleted and what failed.
func sweepStaleMedusaWallets(root string, cutoff time.Time) (int, []string) {
	entries, err := os.ReadDir(root)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, []string{err.Error()}
	}
	swept := 0
	var failures []string
	for _, entry := range entries {
		if !entry.IsDir() || !medusaWalletIDPattern.MatchString(entry.Name()) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			failures = append(failures, err.Error())
			continue
		}
		if !info.ModTime().Before(cutoff) {
			continue
		}
		if err := os.RemoveAll(filepath.Join(root, entry.Name())); err != nil {
			failures = append(failures, err.Error())
			continue
		}
		swept++
	}
	return swept, failures
}
