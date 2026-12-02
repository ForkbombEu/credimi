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
		testID   = "WS_RP_TEST__001"
		valueKey = "pipeline.scenario.outputs.visual_evidence"
	)
	named := dsl.AssertionDefinition{
		ID:        "named",
		Validator: "evidence.screenshot_named",
		Input:     "evidence.visual_evidence",
		Params:    map[string]any{"name": "Credential Rejected"},
	}
	nonEmpty := dsl.AssertionDefinition{
		ID:        "non_empty",
		Validator: "evidence.non_empty",
		Input:     "evidence.visual_evidence",
	}
	protocol := dsl.AssertionDefinition{
		ID:        "protocol",
		Validator: "evidence.non_empty",
		Input:     "evidence.protocol_evidence",
	}
	url := func(filename string) string {
		return "https://app.test/api/files/pipeline_results/r/" + filename + "?token=x"
	}
	report := func(value any, visual []string, checks ...string) engine.Report {
		executed := engine.ExecutedTest{
			TestID: testID,
			Evidence: []engine.ExecutedEvidence{
				{Name: "visual_evidence", Key: valueKey, Visual: visual},
				{Name: "protocol_evidence", Key: "pipeline.scenario.outputs.protocol"},
			},
		}
		for _, check := range checks {
			executed.Assertions = append(executed.Assertions, engine.ExecutedCheck{ID: check})
		}
		return engine.Report{
			ExecutedTests: []engine.ExecutedTest{executed},
			Evidence: engine.EvidenceMap{
				valueKey: {Value: value},
				"pipeline.scenario.outputs.protocol": {
					Value: map[string]any{"status": "ok"},
				},
			},
		}
	}
	definitions := map[string]dsl.TestDefinition{
		testID: {ID: testID, Assertions: []dsl.AssertionDefinition{named, nonEmpty, protocol}},
	}

	tests := []struct {
		name        string
		report      engine.Report
		definitions map[string]dsl.TestDefinition
		stored      []string
		want        map[string][]string
	}{
		{
			name: "named check picks the matching stem",
			report: report(nil, []string{
				url("flow_start_abcdefghij.png"),
				url("flow_credential_rejected_abcdefghij.png"),
			}, "named"),
			definitions: definitions,
			stored: []string{
				"flow_start_abcdefghij.png",
				"flow_credential_rejected_abcdefghij.png",
			},
			want: map[string][]string{testID: {"flow_credential_rejected_abcdefghij.png"}},
		},
		{
			name: "named check with two matches picks the later stored one",
			report: report(nil, []string{
				url("b_credential_rejected_bbbbbbbbbb.png"),
				url("a_credential_rejected_aaaaaaaaaa.png"),
			}, "named"),
			definitions: definitions,
			stored: []string{
				"a_credential_rejected_aaaaaaaaaa.png",
				"b_credential_rejected_bbbbbbbbbb.png",
			},
			want: map[string][]string{testID: {"b_credential_rejected_bbbbbbbbbb.png"}},
		},
		{
			name: "non_empty cites the last URL of the evidence value",
			report: report(
				map[string]any{"shots": []any{url("z_first.png"), url("a_last.png")}},
				nil,
				"non_empty",
			),
			definitions: definitions,
			stored:      []string{"a_last.png", "z_first.png", "other.png"},
			want:        map[string][]string{testID: {"a_last.png"}},
		},
		{
			name: "non_empty without a stored value image cites the stored-last candidate",
			report: report(
				[]any{url("never_stored.png")},
				[]string{url("late.png"), url("early.png")},
				"non_empty",
			),
			definitions: definitions,
			stored:      []string{"early.png", "late.png"},
			want:        map[string][]string{testID: {"late.png"}},
		},
		{
			name: "named and non_empty citations follow stored order",
			report: report(
				[]any{url("first.png")},
				[]string{url("flow_credential_rejected_abcdefghij.png")},
				"named",
				"non_empty",
			),
			definitions: definitions,
			stored:      []string{"first.png", "flow_credential_rejected_abcdefghij.png"},
			want: map[string][]string{
				testID: {"first.png", "flow_credential_rejected_abcdefghij.png"},
			},
		},
		{
			name: "only non-image assertions cite nothing",
			report: report(
				[]any{url("shot.png")},
				[]string{url("shot.png")},
				"protocol",
			),
			definitions: definitions,
			stored:      []string{"shot.png"},
			want:        map[string][]string{},
		},
		{
			name: "test missing from definitions cites nothing",
			report: report(
				[]any{url("shot.png")},
				[]string{url("shot.png")},
				"named",
				"non_empty",
			),
			definitions: map[string]dsl.TestDefinition{},
			stored:      []string{"shot.png"},
			want:        map[string][]string{},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, CitedScreenshots(tt.report, tt.definitions, tt.stored))
		})
	}
}
