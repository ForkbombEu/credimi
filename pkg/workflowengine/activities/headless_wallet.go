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
	pipelineinternal "github.com/forkbombeu/credimi/pkg/internal/pipeline"
	"github.com/forkbombeu/credimi/pkg/internal/signedtoken"
	"github.com/forkbombeu/credimi/pkg/utils"
	"github.com/forkbombeu/credimi/pkg/workflowengine"
	"github.com/pocketbase/pocketbase/core"
	"go.temporal.io/sdk/activity"
)

const (
	// HeadlessWalletActivityName is the registered name of the credimi-headless-wallet step.
	HeadlessWalletActivityName = "Run a Credimi Headless Wallet operation"
	// DeleteHeadlessWalletActivityName is the registered name of the wallet cleanup.
	DeleteHeadlessWalletActivityName = "Delete a Credimi Headless Wallet"
	// HeadlessWalletIDConfigKey names the step config key holding the run's
	// wallet ID, written by the pipeline setup.
	HeadlessWalletIDConfigKey = "headless_wallet_id"
	// HeadlessWalletKeyLabel is the signedtoken label the wallet store keys
	// derive from.
	HeadlessWalletKeyLabel = "credimi/headless-wallet/v1"
	// HeadlessWalletDeeplinkPlaceholder is the deeplink the composer writes when
	// no earlier step provides one.
	HeadlessWalletDeeplinkPlaceholder = "<deeplink-placeholder>"

	maxHeadlessWalletMessageBytes = 4096
	// headlessWalletStaleAfter is how long a wallet no step touched is kept: the
	// cleanup of a terminated run never ran for it.
	headlessWalletStaleAfter = 7 * 24 * time.Hour
)

var (
	headlessWalletStrictAreas = []string{"status", "trust", "issuance", "presentation"}
	headlessWalletErrorCodes  = []string{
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
	headlessWalletIDPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)
	// headlessWalletEnvPassthrough lists the only variables of Credimi's
	// environment the CLI gets: the rest carries secrets.
	headlessWalletEnvPassthrough = []string{
		"PATH", "HOME", "TMPDIR",
		"HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "no_proxy",
		"SSL_CERT_FILE", "SSL_CERT_DIR", "NODE_EXTRA_CA_CERTS",
	}
)

// HeadlessWalletID returns the wallet ID of a pipeline run: the hex sha256 of
// its run identifier.
func HeadlessWalletID(runIdentifier string) string {
	sum := sha256.Sum256([]byte(runIdentifier))
	return hex.EncodeToString(sum[:])
}

// headlessWalletKey returns the store key of a wallet. It binds the worker's
// namespace, which a pipeline cannot choose, so a wallet ID taken from another
// organization's run opens nothing.
func headlessWalletKey(key []byte, namespace, walletID string) string {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(namespace + "\x00" + walletID))
	return hex.EncodeToString(mac.Sum(nil))
}

// headlessWalletRoot returns the directory holding every run's wallet.
func headlessWalletRoot(app core.App) string {
	return filepath.Join(app.DataDir(), "headless-wallets")
}

// HeadlessWalletActivityPayload is the input of the credimi-headless-wallet step.
// HeadlessWalletOptions holds the options a pipeline can also set for all its
// wallet steps (runtime.credimi_headless_wallet); the setup hook fills the ones
// a step leaves unset.
type HeadlessWalletActivityPayload struct {
	Operation                string              `json:"operation"                           yaml:"operation"                           validate:"required,oneof=receive present decline"`
	Deeplink                 string              `json:"deeplink"                            yaml:"deeplink"                            validate:"required"`
	TxCode                   string              `json:"tx_code,omitempty"                   yaml:"tx_code,omitempty"`
	CredentialConfigurations []string            `json:"credential_configurations,omitempty" yaml:"credential_configurations,omitempty"`
	Credentials              map[string]string   `json:"credentials,omitempty"               yaml:"credentials,omitempty"`
	Disclose                 map[string][]string `json:"disclose,omitempty"                  yaml:"disclose,omitempty"`
	Error                    string              `json:"error,omitempty"                     yaml:"error,omitempty"`
	ErrorDescription         string              `json:"error_description,omitempty"         yaml:"error_description,omitempty"`

	pipelineinternal.HeadlessWalletOptions `yaml:",inline"`
}

// headlessWalletFieldOperations names the operation that uses each
// operation-specific field; the others (strict_areas) apply to every operation.
var headlessWalletFieldOperations = map[string]string{
	"tx_code":                   "receive",
	"proof_type":                "receive",
	"encrypt":                   "receive",
	"authorization_details":     "receive",
	"credential_configurations": "receive",
	"federation":                "receive",
	"credentials":               "present",
	"disclose":                  "present",
	"notify_verifier":           "present",
	"error":                     "decline",
	"error_description":         "decline",
}

// fieldProblem returns the first set field, in struct order, that the
// payload's operation does not use.
func (p HeadlessWalletActivityPayload) fieldProblem() string {
	fields := []struct {
		name string
		set  bool
	}{
		{"tx_code", p.TxCode != ""},
		{"credential_configurations", len(p.CredentialConfigurations) > 0},
		{"credentials", len(p.Credentials) > 0},
		{"disclose", len(p.Disclose) > 0},
		{"error", p.Error != ""},
		{"error_description", p.ErrorDescription != ""},
		{"federation", p.Federation != nil},
		{"proof_type", p.ProofType != ""},
		{"encrypt", p.Encrypt != nil},
		{"authorization_details", p.AuthorizationDetails != nil},
		{"notify_verifier", p.NotifyVerifier != nil},
	}
	for _, f := range fields {
		if f.set && headlessWalletFieldOperations[f.name] != p.Operation {
			return fmt.Sprintf("%s is not used by operation %s", f.name, p.Operation)
		}
	}
	return ""
}

// ApplyHeadlessWalletDefaults sets in a step's payload each pipeline-wide option
// the step leaves unset and its operation uses, so the step's own values win
// and its activity input shows the options it runs with.
func ApplyHeadlessWalletDefaults(
	payload map[string]any,
	defaults pipelineinternal.HeadlessWalletOptions,
) error {
	raw, err := json.Marshal(defaults)
	if err != nil {
		return err
	}
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		return err
	}
	operation, _ := payload["operation"].(string)
	for name, value := range fields {
		if op, ok := headlessWalletFieldOperations[name]; ok && op != operation {
			continue
		}
		if _, set := payload[name]; !set {
			payload[name] = value
		}
	}
	return nil
}

// strictConfig returns the wallet's config.json: strict mode on the payload's
// areas, all of them when it names none.
func (p HeadlessWalletActivityPayload) strictConfig() ([]byte, error) {
	areas := headlessWalletStrictAreas
	if p.StrictAreas != nil {
		areas = *p.StrictAreas
	}
	return json.Marshal(map[string]any{
		"strict": map[string]any{"enabled": len(areas) > 0, "areas": areas},
	})
}

// optionProblem refuses a credential configuration the CLI would read as an
// option, such as --no-strict: --config takes a list, which ends at the first
// value starting with "-". Every other value follows an option that takes
// exactly one value, or comes after "--".
func (p HeadlessWalletActivityPayload) optionProblem() string {
	for _, id := range p.CredentialConfigurations {
		if strings.HasPrefix(id, "-") {
			return fmt.Sprintf("credential_configurations must not start with \"-\": %q", id)
		}
	}
	return ""
}

// args returns the CLI arguments of the operation. The deeplink comes last,
// after "--", so it is never read as an option.
func (p HeadlessWalletActivityPayload) args() []string {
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
		if isTrue(p.Encrypt) {
			args = append(args, "--encrypt")
		}
		if isTrue(p.AuthorizationDetails) {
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
		if isTrue(p.NotifyVerifier) {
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

func isTrue(b *bool) bool {
	return b != nil && *b
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// HeadlessWalletActivity runs one Credimi Headless Wallet operation with the medusa CLI
// on the pipeline run's wallet.
type HeadlessWalletActivity struct {
	workflowengine.BaseActivity
	headlessWallets
}

// headlessWallets locates the runs' wallets and derives their store keys.
type headlessWallets struct {
	root      func() string
	walletKey func(ctx context.Context, walletID string) (string, error)
}

func newHeadlessWallets(app core.App) headlessWallets {
	return headlessWallets{
		root: func() string { return headlessWalletRoot(app) },
		// The key binds the worker's namespace, which a pipeline cannot choose.
		walletKey: func(ctx context.Context, walletID string) (string, error) {
			key, err := signedtoken.Key(app, HeadlessWalletKeyLabel)
			if err != nil {
				return "", err
			}
			return headlessWalletKey(key, activity.GetInfo(ctx).Namespace, walletID), nil
		},
	}
}

// NewHeadlessWalletActivity returns the activity; app is read only when it runs.
func NewHeadlessWalletActivity(app core.App) *HeadlessWalletActivity {
	return &HeadlessWalletActivity{
		BaseActivity:    workflowengine.BaseActivity{Name: HeadlessWalletActivityName},
		headlessWallets: newHeadlessWallets(app),
	}
}

// Name returns the activity name.
func (a *HeadlessWalletActivity) Name() string {
	return a.BaseActivity.Name
}

func (a *HeadlessWalletActivity) invalidPayload(message string) error {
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
func (a *HeadlessWalletActivity) Execute(
	ctx context.Context,
	input workflowengine.ActivityInput,
) (workflowengine.ActivityResult, error) {
	var result workflowengine.ActivityResult

	payload, walletID, err := a.checkInput(input)
	if err != nil {
		return result, err
	}
	cli, err := a.prepareCLI(ctx, payload, walletID)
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
		code := errorcodes.HeadlessWalletOperationFailed
		if exitCode == 2 {
			code = errorcodes.HeadlessWalletUsageError
		}
		errCode := errorcodes.Codes[code]
		return result, a.NewNonRetryableActivityError(workflowengine.ActivityError{
			Code:     errCode.Code,
			Summary:  errCode.Description,
			Message:  headlessWalletErrorMessage(string(stderr)),
			Category: "test_failure",
			Details:  output,
		})
	default:
		return result, a.NewNonRetryableActivityError(commandFailure(
			fmt.Sprintf(
				"medusa-wallet exited with code %d: %s",
				exitCode,
				headlessWalletErrorMessage(string(stderr)),
			),
			output,
		))
	}
}

// checkInput decodes the payload and checks it and the run's wallet ID.
func (a *HeadlessWalletActivity) checkInput(
	input workflowengine.ActivityInput,
) (HeadlessWalletActivityPayload, string, error) {
	payload, err := workflowengine.DecodePayload[HeadlessWalletActivityPayload](input.Payload)
	if err != nil {
		return payload, "", a.invalidPayload(err.Error())
	}
	if payload.Deeplink == HeadlessWalletDeeplinkPlaceholder {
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
	if payload.Error != "" && !slices.Contains(headlessWalletErrorCodes, payload.Error) {
		return payload, "", a.invalidPayload(
			"error must be one of " + strings.Join(headlessWalletErrorCodes, ", "),
		)
	}

	walletID := input.Config[HeadlessWalletIDConfigKey]
	if !headlessWalletIDPattern.MatchString(walletID) {
		errCode := errorcodes.Codes[errorcodes.MissingOrInvalidConfig]
		return payload, "", a.NewNonRetryableActivityError(workflowengine.ActivityError{
			Code:    errCode.Code,
			Summary: errCode.Description,
			Message: "headless_wallet_id is missing: the pipeline setup did not prepare a wallet for this run",
		})
	}
	return payload, walletID, nil
}

// prepareCLI prepares the wallet directory and its strict-mode config, and
// opens the CLI on it.
func (a *HeadlessWalletActivity) prepareCLI(
	ctx context.Context,
	payload HeadlessWalletActivityPayload,
	walletID string,
) (*medusaCLI, error) {
	dir := filepath.Join(a.root(), walletID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		errCode := errorcodes.Codes[errorcodes.MkdirFailed]
		return nil, a.NewActivityError(workflowengine.ActivityError{
			Code:    errCode.Code,
			Summary: errCode.Description,
			Message: err.Error(),
		})
	}
	walletConfig, err := payload.strictConfig()
	if err != nil {
		return nil, a.NewActivityError(commandFailure(err.Error(), nil))
	}
	// Written by every step, since each sets its own strict areas; touching
	// the directory keeps the wallet from looking stale.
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
	return a.openCLI(ctx, &a.BaseActivity, walletID)
}

// openCLI finds the installed CLI and builds its environment for a wallet;
// failures are reported as act's errors.
func (w headlessWallets) openCLI(
	ctx context.Context,
	act *workflowengine.BaseActivity,
	walletID string,
) (*medusaCLI, error) {
	binDir, err := filepath.Abs(utils.GetEnvironmentVariable("BIN", ".bin"))
	if err != nil {
		return nil, act.NewActivityError(commandFailure(err.Error(), nil))
	}
	binPath := filepath.Join(binDir, "medusa-wallet")
	libDir := filepath.Join(binDir, "medusa-wallet-lib")
	libs, _ := filepath.Glob(filepath.Join(libDir, "libaries_askar.*"))
	if info, statErr := os.Stat(binPath); statErr != nil || !info.Mode().IsRegular() ||
		info.Mode().Perm()&0o111 == 0 || len(libs) == 0 {
		return nil, act.NewNonRetryableActivityError(commandFailure(
			fmt.Sprintf("medusa-wallet is not installed in %s: run make tools", binDir),
			nil,
		))
	}
	key, err := w.walletKey(ctx, walletID)
	if err != nil {
		return nil, act.NewActivityError(
			commandFailure("cannot derive the wallet key: "+err.Error(), nil),
		)
	}
	env := []string{"MEDUSA_WALLET_KEY=" + key, "LIB_ASKAR_PATH=" + libDir}
	for _, name := range headlessWalletEnvPassthrough {
		if value, ok := os.LookupEnv(name); ok {
			env = append(env, name+"="+value)
		}
	}
	return &medusaCLI{binPath: binPath, dir: filepath.Join(w.root(), walletID), env: env}, nil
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

// headlessWalletErrorMessage returns the CLI's first "error:" line, else its
// trimmed stderr cut to maxHeadlessWalletMessageBytes.
func headlessWalletErrorMessage(stderr string) string {
	for line := range strings.SplitSeq(stderr, "\n") {
		if strings.HasPrefix(line, "error:") {
			return strings.TrimRight(line, "\r")
		}
	}
	message := strings.TrimSpace(stderr)
	if len(message) <= maxHeadlessWalletMessageBytes {
		return message
	}
	cut := maxHeadlessWalletMessageBytes
	for cut > 0 && !utf8.RuneStart(message[cut]) {
		cut--
	}
	return message[:cut]
}

// DeleteHeadlessWalletInput names the wallet to delete.
type DeleteHeadlessWalletInput struct {
	WalletID string `json:"wallet_id" validate:"required"`
}

// DeleteHeadlessWalletActivity deletes a pipeline run's wallet directory, and
// the wallets no step touched for headlessWalletStaleAfter.
type DeleteHeadlessWalletActivity struct {
	workflowengine.BaseActivity
	root func() string
}

// NewDeleteHeadlessWalletActivity returns the activity; app is read only when
// it runs.
func NewDeleteHeadlessWalletActivity(app core.App) *DeleteHeadlessWalletActivity {
	return &DeleteHeadlessWalletActivity{
		BaseActivity: workflowengine.BaseActivity{Name: DeleteHeadlessWalletActivityName},
		root:         func() string { return headlessWalletRoot(app) },
	}
}

// Name returns the activity name.
func (a *DeleteHeadlessWalletActivity) Name() string {
	return a.BaseActivity.Name
}

// Execute deletes the wallet directory (a missing one is success), then the
// stale wallets of runs whose cleanup never ran. Stale wallets that cannot be
// deleted are listed in the output and do not fail the run's cleanup.
func (a *DeleteHeadlessWalletActivity) Execute(
	_ context.Context,
	input workflowengine.ActivityInput,
) (workflowengine.ActivityResult, error) {
	var result workflowengine.ActivityResult
	payload, err := workflowengine.DecodePayload[DeleteHeadlessWalletInput](input.Payload)
	if err == nil && !headlessWalletIDPattern.MatchString(payload.WalletID) {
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
	swept, sweepErrors := sweepStaleHeadlessWallets(root, time.Now().Add(-headlessWalletStaleAfter))
	output := map[string]any{"deleted": true, "stale_deleted": swept}
	if len(sweepErrors) > 0 {
		output["stale_errors"] = sweepErrors
	}
	result.Output = output
	return result, nil
}

// sweepStaleHeadlessWallets deletes the wallets in root last touched before
// cutoff and returns how many it deleted and what failed.
func sweepStaleHeadlessWallets(root string, cutoff time.Time) (int, []string) {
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
		if !entry.IsDir() || !headlessWalletIDPattern.MatchString(entry.Name()) {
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
