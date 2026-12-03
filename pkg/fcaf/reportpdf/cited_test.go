// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package reportpdf

import (
	"testing"

	"github.com/forkbombeu/credimi/pkg/fcaf/dsl"
	"github.com/forkbombeu/credimi/pkg/fcaf/engine"
	"github.com/stretchr/testify/require"
)

func TestCitedScreenshots(t *testing.T) {
	const (
		testID      = "WS_RP_TEST__001"
		otherTestID = "WS_RP_OTHER__001"
	)
	url := func(filename string) string {
		return "https://app.test/api/files/pipeline_results/r/" + filename + "?token=x"
	}
	urls := func(filenames ...string) []any {
		out := make([]any, 0, len(filenames))
		for _, filename := range filenames {
			out = append(out, url(filename))
		}
		return out
	}
	named := func(id, input, name string) dsl.AssertionDefinition {
		return dsl.AssertionDefinition{
			ID:        id,
			Validator: "evidence.screenshot_named",
			Input:     "evidence." + input,
			Params:    map[string]any{"name": name},
		}
	}
	nonEmpty := func(id, input string) dsl.AssertionDefinition {
		return dsl.AssertionDefinition{
			ID:        id,
			Validator: "evidence.non_empty",
			Input:     "evidence." + input,
		}
	}
	minimumItems := func(id, input string, params map[string]any) dsl.AssertionDefinition {
		return dsl.AssertionDefinition{
			ID:        id,
			Validator: "evidence.minimum_items",
			Input:     "evidence." + input,
			Params:    params,
		}
	}
	// evidence is one test's evidence: name -> value; each name gets its own
	// report key under the test's scenario.
	type evidence map[string]any
	execution := func(
		id, scenario string,
		items evidence,
		assertions ...dsl.AssertionDefinition,
	) (engine.ExecutedTest, engine.EvidenceMap, dsl.TestDefinition) {
		executed := engine.ExecutedTest{TestID: id}
		values := engine.EvidenceMap{}
		for name, value := range items {
			key := "pipeline." + scenario + ".outputs." + name
			executed.Evidence = append(
				executed.Evidence,
				// The engine attaches every URL of the evidence as Visual; a
				// check must still cite only from its own input.
				engine.ExecutedEvidence{
					Name:   name,
					Key:    key,
					Visual: orderedStrings(value, nil),
				},
			)
			values[key] = engine.EvidenceRecord{Value: value}
		}
		for _, assertion := range assertions {
			executed.Assertions = append(
				executed.Assertions,
				engine.ExecutedCheck{ID: assertion.ID},
			)
		}
		return executed, values, dsl.TestDefinition{ID: id, Assertions: assertions}
	}
	type testCase struct {
		name        string
		report      engine.Report
		definitions map[string]dsl.TestDefinition
		stored      []string
		want        map[string][]string
	}
	single := func(
		name string,
		items evidence,
		stored []string,
		want []string,
		assertions ...dsl.AssertionDefinition,
	) testCase {
		executed, values, definition := execution(testID, "scenario", items, assertions...)
		wantMap := map[string][]string{}
		if len(want) > 0 {
			wantMap[testID] = want
		}
		return testCase{
			name: name,
			report: engine.Report{
				ExecutedTests: []engine.ExecutedTest{executed},
				Evidence:      values,
			},
			definitions: map[string]dsl.TestDefinition{testID: definition},
			stored:      stored,
			want:        wantMap,
		}
	}

	cryptography, cryptographyValues, cryptographyDefinition := execution(
		testID,
		"cryptography",
		evidence{"visual_evidence": urls("cryptography_abcdefghij.png")},
		nonEmpty("non_empty", "visual_evidence"),
	)
	trust, trustValues, trustDefinition := execution(
		otherTestID,
		"trust_mechanisms",
		evidence{"visual_evidence": urls("trust_abcdefghij.png")},
		nonEmpty("non_empty", "visual_evidence"),
	)
	for key, value := range trustValues {
		cryptographyValues[key] = value
	}

	tests := []testCase{
		single(
			"named check picks the matching file of its input",
			evidence{"visual_evidence": urls(
				"flow_start_abcdefghij.png",
				"flow_credential_rejected_abcdefghij.png",
			)},
			[]string{"flow_start_abcdefghij.png", "flow_credential_rejected_abcdefghij.png"},
			[]string{"flow_credential_rejected_abcdefghij.png"},
			named("named", "visual_evidence", "Credential Rejected"),
		),
		single(
			"named check with two matches cites the first of its input, as the validator does",
			evidence{"visual_evidence": urls(
				"a_credential_rejected_aaaaaaaaaa.png",
				"b_credential_rejected_bbbbbbbbbb.png",
			)},
			[]string{
				"a_credential_rejected_aaaaaaaaaa.png",
				"b_credential_rejected_bbbbbbbbbb.png",
			},
			[]string{"a_credential_rejected_aaaaaaaaaa.png"},
			named("named", "visual_evidence", "Credential Rejected"),
		),
		single(
			"named checks with the same name on different inputs each cite their own file",
			evidence{
				"visual_evidence_number_zero": urls("zero_request_refused_aaaaaaaaaa.png"),
				"visual_evidence_number_one":  urls("one_request_refused_bbbbbbbbbb.png"),
				"visual_evidence_number_two":  urls("two_wallet_home_cccccccccc.png"),
			},
			[]string{
				"zero_request_refused_aaaaaaaaaa.png",
				"one_request_refused_bbbbbbbbbb.png",
				"two_wallet_home_cccccccccc.png",
			},
			[]string{"zero_request_refused_aaaaaaaaaa.png", "one_request_refused_bbbbbbbbbb.png"},
			named("zero", "visual_evidence_number_zero", "request-refused"),
			named("one", "visual_evidence_number_one", "request-refused"),
			named("two", "visual_evidence_number_two", "request-refused"),
		),
		single(
			"named check without a match in its input cites nothing although another input has one",
			evidence{
				"visual_evidence_number_one": urls("one_request_refused_bbbbbbbbbb.png"),
				"visual_evidence_number_two": urls("two_wallet_home_cccccccccc.png"),
			},
			[]string{"one_request_refused_bbbbbbbbbb.png", "two_wallet_home_cccccccccc.png"},
			nil,
			named("two", "visual_evidence_number_two", "request-refused"),
		),
		single(
			"non_empty cites the last URL of its evidence value",
			evidence{"visual_evidence": map[string]any{
				"shots": urls("z_first.png", "a_last.png"),
			}},
			[]string{"a_last.png", "z_first.png", "other.png"},
			[]string{"a_last.png"},
			nonEmpty("non_empty", "visual_evidence"),
		),
		single(
			"non_empty without a stored image in its value cites nothing although another input has one",
			evidence{
				"visual_evidence":       urls("never_stored.png"),
				"other_visual_evidence": urls("stored.png"),
			},
			[]string{"stored.png"},
			nil,
			nonEmpty("non_empty", "visual_evidence"),
		),
		single(
			"minimum_items cites the last min_items screenshots of its input",
			evidence{"visual_evidence": urls("start.png", "consent.png", "success.png")},
			[]string{"start.png", "consent.png", "success.png"},
			[]string{"consent.png", "success.png"},
			minimumItems("minimum", "visual_evidence", map[string]any{"min_items": 2}),
		),
		single(
			"minimum_items without min_items cites the last screenshot of its input",
			evidence{"visual_evidence": urls("consent.png", "success.png")},
			[]string{"consent.png", "success.png"},
			[]string{"success.png"},
			minimumItems("minimum", "visual_evidence", nil),
		),
		single(
			"minimum_items on non-screenshot evidence cites nothing",
			evidence{"protocol_evidence": urls("shot.png")},
			[]string{"shot.png"},
			nil,
			minimumItems("minimum", "protocol_evidence", map[string]any{"min_items": 1}),
		),
		single(
			"citations of several checks follow stored order",
			evidence{
				"visual_evidence":       urls("first.png"),
				"named_visual_evidence": urls("flow_credential_rejected_abcdefghij.png"),
			},
			[]string{"first.png", "flow_credential_rejected_abcdefghij.png"},
			[]string{"first.png", "flow_credential_rejected_abcdefghij.png"},
			named("named", "named_visual_evidence", "Credential Rejected"),
			nonEmpty("non_empty", "visual_evidence"),
		),
		single(
			"only non-image assertions cite nothing",
			evidence{"protocol_evidence": urls("shot.png")},
			[]string{"shot.png"},
			nil,
			nonEmpty("protocol", "protocol_evidence"),
		),
		{
			name: "test missing from definitions cites nothing",
			report: engine.Report{
				ExecutedTests: []engine.ExecutedTest{cryptography},
				Evidence:      cryptographyValues,
			},
			definitions: map[string]dsl.TestDefinition{},
			stored:      []string{"cryptography_abcdefghij.png"},
			want:        map[string][]string{},
		},
		{
			name: "tests sharing an evidence name in different scenarios cite their own screenshot",
			report: engine.Report{
				ExecutedTests: []engine.ExecutedTest{cryptography, trust},
				Evidence:      cryptographyValues,
			},
			definitions: map[string]dsl.TestDefinition{
				testID:      cryptographyDefinition,
				otherTestID: trustDefinition,
			},
			stored: []string{"cryptography_abcdefghij.png", "trust_abcdefghij.png"},
			want: map[string][]string{
				testID:      {"cryptography_abcdefghij.png"},
				otherTestID: {"trust_abcdefghij.png"},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, CitedScreenshots(tt.report, tt.definitions, tt.stored))
		})
	}
}
