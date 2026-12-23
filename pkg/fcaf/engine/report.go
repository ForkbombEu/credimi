// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package engine

import (
	"sort"
	"strings"

	"github.com/forkbombeu/credimi/pkg/fcaf/dsl"
	"github.com/forkbombeu/credimi/pkg/fcaf/evidence"
	"github.com/forkbombeu/credimi/pkg/fcaf/validators"
)

// SourceRevision pins the submitted FCAF test sources used by new reports.
const SourceRevision = "f06b8dd990c077153726ecbef4f89349db39e914"

type Report struct {
	Suite           string         `json:"suite,omitempty"`
	SourceRevision  string         `json:"source_revision,omitempty"`
	SelectedTestIDs []string       `json:"selected_test_ids,omitempty"`
	Status          string         `json:"status,omitempty"`
	Tests           []TestResult   `json:"tests,omitempty"`
	ExecutedTests   []ExecutedTest `json:"executed_tests,omitempty"`
	Evidence        EvidenceMap    `json:"evidence,omitempty"`
	Summary         Summary        `json:"summary"`
	Failures        []TestFailure  `json:"failures,omitempty"`
	Presentation    *Presentation  `json:"presentation,omitempty"`
	// CredentialIssuer is "jwt-proof" when the run issued credentials with
	// their jwt-proof twins, for a wallet without key attestation.
	CredentialIssuer string `json:"credential_issuer,omitempty"`
	// KeyAttestationScenarios are the scenarios of such a run that still
	// issued with key attestation, because they test it.
	KeyAttestationScenarios []string `json:"key_attestation_scenarios,omitempty"`
}

type TestResult struct {
	ID                  string                   `json:"id"`
	Title               string                   `json:"title,omitempty"`
	Status              validators.Status        `json:"status"`
	Suite               dsl.Suite                `json:"suite"`
	Assertions          []AssertionResult        `json:"assertions"`
	NormativeReferences []dsl.NormativeReference `json:"normative_references"`
	Evidence            []EvidenceResult         `json:"evidence,omitempty"`
	Message             string                   `json:"message,omitempty"`
}

type EvidenceResult struct {
	Name       string `json:"name,omitempty"`
	SourceNode string `json:"source_node,omitempty"`
	Path       string `json:"path,omitempty"`
	From       string `json:"from,omitempty"`
	Value      any    `json:"-"`
	Type       string `json:"type,omitempty"`
}

type AssertionResult struct {
	ID           string            `json:"id"`
	Validator    string            `json:"validator"`
	Input        string            `json:"input"`
	Status       validators.Status `json:"status"`
	Message      string            `json:"message,omitempty"`
	Details      map[string]any    `json:"details,omitempty"`
	EvidenceKeys []string          `json:"evidence_keys,omitempty"`
}

type Summary struct {
	Pass          int `json:"pass"`
	Fail          int `json:"fail"`
	Blocked       int `json:"blocked"`
	Skipped       int `json:"skipped"`
	Inconclusive  int `json:"inconclusive"`
	NotApplicable int `json:"not_applicable"`
	Error         int `json:"error"`
}

type TestFailure struct {
	TestID  string            `json:"test_id"`
	Title   string            `json:"title,omitempty"`
	Status  validators.Status `json:"status"`
	Reasons []FailureReason   `json:"reasons"`
	Message string            `json:"message,omitempty"`
}

type FailureReason struct {
	Scope   string            `json:"scope"`
	ID      string            `json:"id"`
	Status  validators.Status `json:"status"`
	Message string            `json:"message,omitempty"`
}

type ExecutedTest struct {
	TestID     string             `json:"test_id"`
	Title      string             `json:"title,omitempty"`
	SourceURL  string             `json:"source_url,omitempty"`
	Status     string             `json:"status"`
	Assertions []ExecutedCheck    `json:"assertions,omitempty"`
	Evidence   []ExecutedEvidence `json:"evidence,omitempty"`
	Outcome    TestOutcome        `json:"outcome"`
}

// ExecutedEvidence records which evidence a test consumed. Key is the test's
// entry in the report evidence map, so per-test consumers such as the PDF and
// the webapp sheet attach the right scenario's record and artifacts to each
// test.
type ExecutedEvidence struct {
	Name       string   `json:"name"`
	Key        string   `json:"key,omitempty"`
	SourceNode string   `json:"source_node,omitempty"`
	Visual     []string `json:"visual,omitempty"`
}

type ExecutedCheck struct {
	ID           string   `json:"id"`
	Kind         string   `json:"kind"`
	Status       string   `json:"status"`
	Message      string   `json:"message,omitempty"`
	EvidenceKeys []string `json:"evidence_keys,omitempty"`
}

type TestOutcome struct {
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
}

// EvidenceMap holds every evidence record of a report, keyed by the binding
// the record was resolved from (its `from` path). Tests that bind the same
// path share one record; tests that reuse an evidence name for different
// sources keep separate records.
type EvidenceMap map[string]EvidenceRecord

type EvidenceRecord struct {
	Type       string `json:"type,omitempty"`
	SourceNode string `json:"source_node,omitempty"`
	Path       string `json:"path,omitempty"`
	From       string `json:"from,omitempty"`
	Value      any    `json:"value,omitempty"`
}

func (r Report) HasNonPassingTests() bool {
	for _, test := range r.Tests {
		if test.Status != validators.StatusPass {
			return true
		}
	}
	return false
}

func (r *Report) PopulateFailures() {
	if r == nil {
		return
	}
	r.Failures = r.Failures[:0]
	for _, test := range r.Tests {
		if test.Status == validators.StatusPass {
			continue
		}
		failure := TestFailure{
			TestID:  test.ID,
			Title:   test.Title,
			Status:  test.Status,
			Message: test.Message,
		}
		for _, assertion := range test.Assertions {
			if assertion.Status == validators.StatusPass {
				continue
			}
			failure.Reasons = append(failure.Reasons, FailureReason{
				Scope:   "assertion",
				ID:      assertion.ID,
				Status:  assertion.Status,
				Message: assertion.Message,
			})
		}
		if len(failure.Reasons) == 0 {
			failure.Reasons = append(failure.Reasons, FailureReason{
				Scope:   "test",
				ID:      test.ID,
				Status:  test.Status,
				Message: test.Message,
			})
		}
		r.Failures = append(r.Failures, failure)
	}
}

func (r *Report) PopulateExecutedTests() {
	if r == nil {
		return
	}
	r.ExecutedTests = r.ExecutedTests[:0]
	for _, test := range r.Tests {
		outcome := buildTestOutcome(test)
		executed := ExecutedTest{
			Status:  outcome.Status,
			TestID:  test.ID,
			Title:   test.Title,
			Outcome: outcome,
		}
		for _, assertion := range test.Assertions {
			executed.Assertions = append(executed.Assertions, ExecutedCheck{
				ID:           assertion.ID,
				Kind:         "assertion",
				Status:       ExecutionStatus(assertion.Status),
				Message:      assertion.Message,
				EvidenceKeys: append([]string(nil), assertion.EvidenceKeys...),
			})
		}
		for _, item := range test.Evidence {
			visual := ImageReferenceURLs(item.Value)
			if len(visual) == 0 && item.Name == "" {
				continue
			}
			executed.Evidence = append(executed.Evidence, ExecutedEvidence{
				Name:       item.Name,
				Key:        evidenceRecordKey(item),
				SourceNode: item.SourceNode,
				Visual:     visual,
			})
		}
		r.ExecutedTests = append(r.ExecutedTests, executed)
	}
}

func (r *Report) PopulateEvidence() {
	if r == nil {
		return
	}
	evidenceMap := EvidenceMap{}
	for _, test := range r.Tests {
		for _, item := range test.Evidence {
			addEvidenceRecord(evidenceMap, item)
		}
	}
	if len(evidenceMap) == 0 {
		r.Evidence = nil
		return
	}
	r.Evidence = evidenceMap
}

func (r *Report) PopulateDerivedViews() {
	if r == nil {
		return
	}
	r.Status = reportStatus(r)
	r.PopulateFailures()
	r.PopulateEvidence()
	r.PopulateExecutedTests()
}

func (r Report) PublicReport() Report {
	r.Tests = nil
	r.Failures = nil
	return r
}

func reportStatus(r *Report) string {
	if r.HasNonPassingTests() {
		return "failed"
	}
	return "passed"
}

// evidenceRecordKey is the key of an evidence result in the report evidence
// map: the path it was resolved from, or its name when it has none.
func evidenceRecordKey(item EvidenceResult) string {
	if from := strings.TrimSpace(item.From); from != "" {
		return from
	}
	return strings.TrimSpace(item.Name)
}

// EvidenceRecordKey returns the report evidence map key of the evidence the
// test resolved under name; found is false when the test resolved no evidence
// with that name.
func (t ExecutedTest) EvidenceRecordKey(name string) (string, bool) {
	name = strings.TrimSpace(name)
	for _, item := range t.Evidence {
		if strings.TrimSpace(item.Name) == name && item.Key != "" {
			return item.Key, true
		}
	}
	return "", false
}

// EvidenceRecordKeys returns the sorted report evidence map keys of every
// record the test's assertions read.
func (t ExecutedTest) EvidenceRecordKeys() []string {
	seen := map[string]struct{}{}
	keys := make([]string, 0)
	for _, assertion := range t.Assertions {
		for _, name := range assertion.EvidenceKeys {
			key, found := t.EvidenceRecordKey(name)
			if !found {
				continue
			}
			if _, duplicate := seen[key]; duplicate {
				continue
			}
			seen[key] = struct{}{}
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	return keys
}

func addEvidenceRecord(out EvidenceMap, item EvidenceResult) {
	key := evidenceRecordKey(item)
	if key == "" {
		return
	}
	out[key] = EvidenceRecord{
		Type:       firstNonEmpty(item.Type, evidenceType(item.Value)),
		SourceNode: item.SourceNode,
		Path:       item.Path,
		From:       item.From,
		Value:      evidenceValue(item.Value),
	}
}

func evidenceValue(value any) any {
	switch typed := value.(type) {
	case *evidence.SDJWTPresentation:
		return map[string]any{
			"raw":               typed.Raw,
			"sd_jwt":            typed.SDJWT,
			"key_binding_jwt":   typed.KeyBindingJWT,
			"claims":            typed.Claims,
			"protected_headers": typed.ProtectedHeaders,
			"issuer_payload":    typed.IssuerPayload,
			"key_binding":       typed.KeyBinding,
		}
	case evidence.SDJWTPresentation:
		return evidenceValue(&typed)
	case []*evidence.SDJWTPresentation:
		presentations := make([]any, len(typed))
		for index, presentation := range typed {
			presentations[index] = evidenceValue(presentation)
		}
		return presentations
	case *evidence.MDocPresentation:
		return typed
	case evidence.MDocPresentation:
		return typed
	default:
		return value
	}
}

func evidenceType(value any) string {
	switch value.(type) {
	case *evidence.SDJWTPresentation, evidence.SDJWTPresentation:
		return "sdjwt.presentation"
	case []*evidence.SDJWTPresentation:
		return "sdjwt.presentations"
	case *evidence.MDocPresentation, evidence.MDocPresentation:
		return "mdoc.presentation"
	case map[string]any:
		return "json.object"
	case []any:
		return "json.array"
	case string:
		return "string"
	default:
		if value == nil {
			return ""
		}
		return "value"
	}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func buildTestOutcome(test TestResult) TestOutcome {
	reason := test.Message
	if assertionFailure := firstNonPassingAssertion(test.Assertions); assertionFailure != nil &&
		assertionFailure.Message != "" {
		reason = assertionFailure.Message
	}
	switch test.Status {
	case validators.StatusPass:
		return TestOutcome{Status: "passed", Reason: test.Message}
	case validators.StatusNotApplicable:
		return TestOutcome{Status: "not_applicable", Reason: reason}
	case validators.StatusSkipped:
		return TestOutcome{Status: "skipped", Reason: reason}
	default:
		// Blocked and inconclusive keep their own status, so the summary filters,
		// the webapp and the PDF tell them apart from a Wallet failure.
		return TestOutcome{Status: ExecutionStatus(test.Status), Reason: reason}
	}
}

func firstNonPassingAssertion(assertions []AssertionResult) *AssertionResult {
	for i := range assertions {
		if assertions[i].Status != validators.StatusPass {
			return &assertions[i]
		}
	}
	return nil
}

// ExecutionStatus is the executed_tests status of a test or assertion status:
// passed, failed (fail or error), blocked, not_applicable, skipped or
// inconclusive.
func ExecutionStatus(status validators.Status) string {
	switch status {
	case validators.StatusPass:
		return "passed"
	case validators.StatusFail, validators.StatusError:
		return "failed"
	case validators.StatusBlocked:
		return "blocked"
	case validators.StatusNotApplicable:
		return "not_applicable"
	case validators.StatusSkipped:
		return "skipped"
	case validators.StatusInconclusive:
		return "inconclusive"
	default:
		if status == "" {
			return ""
		}
		return string(status)
	}
}
