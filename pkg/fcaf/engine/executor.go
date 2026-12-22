// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package engine

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/forkbombeu/credimi/pkg/fcaf/catalog"
	"github.com/forkbombeu/credimi/pkg/fcaf/dsl"
	"github.com/forkbombeu/credimi/pkg/fcaf/evidence"
	"github.com/forkbombeu/credimi/pkg/fcaf/validators"
	"github.com/forkbombeu/credimi/pkg/fcaf/walletroles"
)

// RuntimeCredentialIssuer is the runtime key naming how a run's credentials
// were issued: walletroles.CredentialIssuerJWTProof for a wallet without key
// attestation. Tests that require key attestation are then blocked with
// KeyAttestationRequiredMessage.
const (
	RuntimeCredentialIssuer       = "credential_issuer"
	KeyAttestationRequiredMessage = "requires key attestation; this run issued credentials with JWT proof"
)

type Engine struct {
	registry *validators.Registry
}

// Options are what the pipeline knows about a run beyond its evidence.
type Options struct {
	// UnreachedEvidence maps an evidence binding (a test's evidence `from`,
	// "<source>.outputs.<name>") whose value comes from a step that cannot
	// judge the wallet, because its wallet step stopped before the wallet
	// received the request, to that wallet step's ID. A failed assertion that
	// states the wallet sent nothing (validators.WalletAnswerNone) in a test
	// binding such evidence is blocked instead.
	UnreachedEvidence map[string]string
	// ReadScreenshot returns the image behind a screenshot URL, for the
	// validators that judge what the Wallet drew.
	ReadScreenshot func(ctx context.Context, url string) ([]byte, error)
}

// UnreachedWalletMessage is the message of an assertion blocked by
// Options.UnreachedEvidence.
const UnreachedWalletMessage = "the wallet step stopped before the wallet received the request; " +
	"the wallet can't be judged"

// Details the engine sets on assertions: DetailBlocked says why an assertion is
// blocked (BlockedMissingEvidence: the evidence it reads was not captured),
// DetailWalletStep names the wallet step of an UnreachedWalletMessage block.
const (
	DetailBlocked          = "blocked"
	BlockedMissingEvidence = "missing_evidence"
	DetailWalletStep       = "wallet_step"
)

func New(registry *validators.Registry) (*Engine, error) {
	if registry == nil {
		var err error
		registry, err = validators.DefaultRegistry()
		if err != nil {
			return nil, err
		}
	}
	return &Engine{registry: registry}, nil
}

// ExecuteCatalog is ExecuteCatalogWithOptions without options.
func (e *Engine) ExecuteCatalog(
	ctx context.Context,
	cat *catalog.Catalog,
	testIDs []string,
	suite string,
	runtime map[string]any,
	bundle evidence.Bundle,
) (Report, error) {
	return e.ExecuteCatalogWithOptions(ctx, cat, testIDs, suite, runtime, bundle, Options{})
}

// ExecuteCatalogWithOptions runs the selected tests of the catalog on the
// bundle's evidence.
func (e *Engine) ExecuteCatalogWithOptions(
	ctx context.Context,
	cat *catalog.Catalog,
	testIDs []string,
	suite string,
	runtime map[string]any,
	bundle evidence.Bundle,
	options Options,
) (Report, error) {
	if cat == nil {
		return Report{}, fmt.Errorf("catalog is required")
	}

	selected, err := cat.ResolveSelectedTests(testIDs, suite, runtime)
	if err != nil {
		return Report{}, err
	}

	report := Report{
		Suite:           suite,
		SourceRevision:  SourceRevision,
		SelectedTestIDs: selected,
		Tests:           make([]TestResult, 0, len(selected)),
	}
	for _, testID := range selected {
		result := e.evaluateTest(ctx, cat.Tests[testID], bundle, runtime, options)
		report.Tests = append(report.Tests, result)
		addSummary(&report.Summary, result.Status)
	}
	return report, nil
}

func (e *Engine) evaluateTest(
	ctx context.Context,
	test dsl.TestDefinition,
	bundle evidence.Bundle,
	runtime map[string]any,
	options Options,
) TestResult {
	if test.RequiresKeyAttestation &&
		runtime[RuntimeCredentialIssuer] == walletroles.CredentialIssuerJWTProof {
		return TestResult{
			ID:                  test.ID,
			Title:               test.Title,
			Status:              validators.StatusBlocked,
			Suite:               test.Suite,
			Assertions:          []AssertionResult{},
			NormativeReferences: test.NormativeReferences,
			Message:             KeyAttestationRequiredMessage,
		}
	}
	evidenceResults := make([]EvidenceResult, 0, len(test.Evidence))
	resolvedEvidence := make(map[string]any, len(test.Evidence))
	status := validators.StatusPass
	// The evidence that was not captured, and the wallet step that stopped
	// before the wallet received the request, if the test binds its evidence.
	var missing []string
	unreachedStep := ""

	names := make([]string, 0, len(test.Evidence))
	for name := range test.Evidence {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		binding := test.Evidence[name]
		if step := options.UnreachedEvidence[binding.From]; step != "" && unreachedStep == "" {
			unreachedStep = step
		}
		value, sourceNode, found, err := resolvePipelineOutput(binding.From, bundle.PipelineOutputs)
		if err != nil {
			status = validators.StatusError
			continue
		}
		if !found {
			if status != validators.StatusError {
				status = validators.StatusBlocked
			}
			missing = append(missing, name)
			continue
		}
		resolvedEvidence[name] = value
		evidenceResults = append(evidenceResults, EvidenceResult{
			Name:       name,
			SourceNode: sourceNode,
			From:       binding.From,
			Value:      value,
		})
	}

	assertions := make([]AssertionResult, 0, len(test.Assertions))
	for _, assertion := range test.Assertions {
		result := e.executeAssertion(
			ctx,
			test,
			assertion,
			bundle,
			runtime,
			resolvedEvidence,
			options,
		)
		if unreachedStep != "" {
			result = blockUnreachedWallet(result, unreachedStep)
		}
		assertions = append(assertions, result)
		status = mergeStatus(status, result.Status)
	}
	if status == validators.StatusPass {
		status = AggregateVerdict(assertions)
	}
	message := verdictMessage(status)
	if status == validators.StatusBlocked {
		if failed, gaps := failedDespiteMissingEvidence(assertions, missing); failed {
			status = validators.StatusFail
			message = "one or more assertions failed on the wallet's answer; " +
				"missing evidence did not change that: " + strings.Join(gaps, ", ")
		}
	}

	return TestResult{
		ID:                  test.ID,
		Title:               test.Title,
		Status:              status,
		Suite:               test.Suite,
		Assertions:          assertions,
		NormativeReferences: test.NormativeReferences,
		Evidence:            evidenceResults,
		Message:             message,
	}
}

// blockUnreachedWallet blocks a failed assertion that states the wallet sent
// nothing (validators.WalletAnswerNone) when the wallet step step stopped
// before the wallet received the request: the absence of an answer then says
// nothing about the wallet.
func blockUnreachedWallet(result AssertionResult, step string) AssertionResult {
	if result.Status != validators.StatusFail ||
		result.Details[validators.WalletAnswerDetail] != validators.WalletAnswerNone {
		return result
	}
	details := make(map[string]any, len(result.Details)+1)
	for key, value := range result.Details {
		details[key] = value
	}
	details[DetailWalletStep] = step
	result.Details = details
	result.Status = validators.StatusBlocked
	result.Message = fmt.Sprintf("%s (%s)", UnreachedWalletMessage, result.Message)
	return result
}

// failedDespiteMissingEvidence reports whether a blocked test failed on the
// wallet's actual answer: at least one assertion failed on what the wallet
// sent (validators.WalletAnswerSent) and every blocked assertion, like every
// unresolved binding (missing), only lacks evidence that was not captured
// (BlockedMissingEvidence). Missing evidence cannot undo what the wallet
// sent; any other block (the wallet never engaged, an issuer refusal) still
// wins. It also returns the evidence that was missing.
func failedDespiteMissingEvidence(
	assertions []AssertionResult,
	missing []string,
) (bool, []string) {
	failed := false
	gaps := slices.Clone(missing)
	for _, assertion := range assertions {
		switch assertion.Status {
		case validators.StatusFail:
			if assertion.Details[validators.WalletAnswerDetail] == validators.WalletAnswerSent {
				failed = true
			}
		case validators.StatusBlocked:
			if assertion.Details[DetailBlocked] != BlockedMissingEvidence {
				return false, nil
			}
			name := assertion.Input
			if keys := assertion.EvidenceKeys; len(keys) > 0 {
				name = keys[0]
			}
			if !slices.Contains(gaps, name) {
				gaps = append(gaps, name)
			}
		case validators.StatusError:
			return false, nil
		}
	}
	return failed, gaps
}

func resolvePipelineOutput(
	binding string,
	pipelineOutputs map[string]any,
) (any, string, bool, error) {
	sourceNode, outputName := splitPipelineOutputBinding(binding)
	if sourceNode == "" || outputName == "" {
		return nil, sourceNode, false, fmt.Errorf("invalid pipeline output binding %q", binding)
	}

	raw, found := pipelineOutputs[sourceNode]
	if !found {
		return nil, sourceNode, false, nil
	}

	result, err := evidence.DecodePipelineExecutionResult(raw)
	if err != nil {
		return nil, sourceNode, false, err
	}
	output, ok := result.Output.(map[string]any)
	if !ok {
		return nil, sourceNode, false, fmt.Errorf(
			"aggregate pipeline output is %T, expected object",
			result.Output,
		)
	}
	value, found := output[outputName]
	return value, sourceNode, found, nil
}

func splitPipelineOutputBinding(binding string) (string, string) {
	const marker = ".outputs."
	index := strings.Index(binding, marker)
	if index < 0 {
		return "", ""
	}
	return binding[:index], binding[index+len(marker):]
}

func (e *Engine) executeAssertion(
	ctx context.Context,
	test dsl.TestDefinition,
	assertion dsl.AssertionDefinition,
	bundle evidence.Bundle,
	runtime map[string]any,
	resolvedEvidence map[string]any,
	options Options,
) AssertionResult {
	value, ok := resolveAssertionInput(assertion.Input, bundle, runtime, resolvedEvidence)
	if !ok {
		return AssertionResult{
			ID:           assertion.ID,
			Validator:    assertion.Validator,
			Input:        assertion.Input,
			Status:       validators.StatusBlocked,
			Message:      fmt.Sprintf("input %q is missing", assertion.Input),
			Details:      map[string]any{DetailBlocked: BlockedMissingEvidence},
			EvidenceKeys: evidenceKeysFromAssertionInput(assertion.Input),
		}
	}

	validator, ok := e.registry.Get(assertion.Validator)
	if !ok {
		return AssertionResult{
			ID:           assertion.ID,
			Validator:    assertion.Validator,
			Input:        assertion.Input,
			Status:       validators.StatusError,
			Message:      fmt.Sprintf("validator %q is not registered", assertion.Validator),
			EvidenceKeys: evidenceKeysFromAssertionInput(assertion.Input),
		}
	}
	if missing := missingInputEvidence(assertion, value); missing != nil {
		return AssertionResult{
			ID:           assertion.ID,
			Validator:    assertion.Validator,
			Input:        assertion.Input,
			Status:       missing.Status,
			Message:      missing.Message,
			Details:      missing.Details,
			EvidenceKeys: evidenceKeysFromAssertionInput(assertion.Input),
		}
	}
	result := validator.Validate(ctx, validators.Input{
		Value:   value,
		Bundle:  bundle,
		Params:  assertion.Params,
		Runtime: runtime,
		Suite:   test.Suite,

		ReadScreenshot: options.ReadScreenshot,
	})
	if assertion.Precondition && result.Status == validators.StatusFail {
		result.Status = validators.StatusBlocked
		result.Message = "precondition not met: " + result.Message
	}
	return AssertionResult{
		ID:           assertion.ID,
		Validator:    assertion.Validator,
		Input:        assertion.Input,
		Status:       result.Status,
		Message:      result.Message,
		Details:      withWalletAnswer(result, value),
		EvidenceKeys: evidenceKeysFromAssertionInput(assertion.Input),
	}
}

// withWalletAnswer returns the details of a validator's result, with, for a
// fail whose validator did not say, what the wallet sent according to the
// evidence it judged (validators.WalletAnswerOf), when the evidence tells.
func withWalletAnswer(result validators.Result, value any) map[string]any {
	if result.Status != validators.StatusFail {
		return result.Details
	}
	if _, set := result.Details[validators.WalletAnswerDetail]; set {
		return result.Details
	}
	answer := validators.WalletAnswerOf(value)
	if answer == "" {
		return result.Details
	}
	details := make(map[string]any, len(result.Details)+1)
	for key, detail := range result.Details {
		details[key] = detail
	}
	details[validators.WalletAnswerDetail] = answer
	return details
}

func resolveAssertionInput(
	input string,
	bundle evidence.Bundle,
	runtime map[string]any,
	resolvedEvidence map[string]any,
) (any, bool) {
	if strings.HasPrefix(input, "evidence.") {
		name := strings.TrimPrefix(input, "evidence.")
		if value, ok := resolvedEvidence[name]; ok {
			return value, true
		}
		result := evidence.Lookup(bundle, input)
		return result.Value, result.Found
	}
	if strings.HasPrefix(input, "runtime.") {
		return lookupRuntime(runtime, strings.TrimPrefix(input, "runtime."))
	}
	return nil, false
}

func lookupRuntime(runtime map[string]any, path string) (any, bool) {
	current := any(runtime)
	for _, part := range strings.Split(path, ".") {
		obj, ok := current.(map[string]any)
		if !ok {
			return nil, false
		}
		current, ok = obj[part]
		if !ok {
			return nil, false
		}
	}
	return current, true
}

func evidenceKeysFromAssertionInput(input string) []string {
	const prefix = "evidence."
	if !strings.HasPrefix(input, prefix) {
		return nil
	}
	key := strings.TrimPrefix(input, prefix)
	if key == "" || strings.Contains(key, ".") {
		return nil
	}
	return []string{key}
}

func mergeStatus(current validators.Status, next validators.Status) validators.Status {
	return worseStatus(current, next)
}

func addSummary(summary *Summary, status validators.Status) {
	switch status {
	case validators.StatusPass:
		summary.Pass++
	case validators.StatusFail:
		summary.Fail++
	case validators.StatusBlocked:
		summary.Blocked++
	case validators.StatusSkipped:
		summary.Skipped++
	case validators.StatusInconclusive:
		summary.Inconclusive++
	case validators.StatusNotApplicable:
		summary.NotApplicable++
	default:
		summary.Error++
	}
}
