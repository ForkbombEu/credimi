// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package typefixtures

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

func TestPathScenariosUseSourceFixtures(t *testing.T) {
	for _, tc := range []struct{ number, slug string }{
		{"011", "root-path"}, {"012", "path-012"}, {"013", "path-013"}, {"014", "path-014"},
		{"015", "path-015"}, {"016", "path-016"}, {"017", "path-017"}, {"018", "path-018"},
		{"019", "path-019"},
		{"072", "metadata-072"}, {"073", "metadata-073"}, {"074", "metadata-074"},
		{"093", "metadata-093"}, {"094", "metadata-094"}, {"095", "metadata-095"},
		{"096", "metadata-096"}, {"097", "metadata-097"}, {"098", "metadata-098"},
		{"100", "metadata-100"}, {"101", "metadata-101"}, {"102", "metadata-102"},
		{"103", "metadata-103"}, {"104", "metadata-104"}, {"105", "metadata-105"},
		{"106", "metadata-106"}, {"107", "metadata-107"},
	} {
		t.Run(tc.number, func(t *testing.T) {
			path := filepath.Join(
				"..",
				"..",
				"..",
				"config_templates",
				"fcaf",
				"wallet_solution",
				"attestation_provider",
				"scenarios",
				"fcaf-wallet-solution-attestation-provider-type-metadata-"+tc.slug+".yaml",
			)
			data, err := os.ReadFile(path)
			require.NoError(t, err)
			var scenario struct {
				Steps []struct {
					ID   string `yaml:"id"`
					With struct {
						Body map[string]any `yaml:"body"`
					} `yaml:"with"`
				} `yaml:"steps"`
			}
			require.NoError(t, yaml.Unmarshal(data, &scenario))
			prefix := "WS_AP_MS_CredentialFormats_"
			if strings.HasPrefix(tc.slug, "metadata-") {
				prefix = "WS_AP_MS_Metadata_"
			}
			want, err := Request(prefix + tc.number)
			require.NoError(t, err)
			controlChecked := false
			for _, step := range scenario.Steps {
				if step.ID == "create-control" && tc.number >= "100" {
					control, err := Control(prefix + tc.number)
					require.NoError(t, err)
					require.Equal(t, control["type_metadata"], step.With.Body["type_metadata"])
					controlChecked = true
				}
				if step.ID != "create-"+tc.slug {
					continue
				}
				if tc.number >= "100" {
					require.True(t, controlChecked, "inheritance control is missing")
				}
				require.Equal(t, want["type_metadata"], step.With.Body["type_metadata"])
				edits := step.With.Body["claim_edits"].(map[string]any)
				wantEdits, _ := want["claim_edits"].(map[string]any)
				require.Equal(t, wantEdits["omit"], edits["omit"])
				entries := edits["set"].([]any)
				if wantEdits == nil {
					require.Len(t, entries, 1)
				} else {
					require.Equal(t, wantEdits["set"], entries[:len(entries)-1])
				}
				require.Equal(t, map[string]any{
					"name":  "document_number",
					"value": "CREDIMI-FCAF-METADATA-" + tc.number,
					"sd":    true,
				}, entries[len(entries)-1])
				return
			}
			t.Fatal("test issuance is missing")
		})
	}
}

func TestRequest(t *testing.T) {
	for _, tc := range []struct {
		id      string
		primary string
	}{
		{"WS_AP_MS_CredentialFormats_005", "base"},
		{"WS_AP_MS_CredentialFormats_006", "base"},
		{"WS_AP_MS_CredentialFormats_010", "base"},
		{"WS_AP_MS_CredentialFormats_011", "base"},
		{"WS_AP_MS_CredentialFormats_012", "base"},
		{"WS_AP_MS_CredentialFormats_013", "base"},
		{"WS_AP_MS_CredentialFormats_014", "base"},
		{"WS_AP_MS_CredentialFormats_015", "base"},
		{"WS_AP_MS_CredentialFormats_016", "base"},
		{"WS_AP_MS_CredentialFormats_017", "base"},
		{"WS_AP_MS_CredentialFormats_018", "base"},
		{"WS_AP_MS_CredentialFormats_019", "base"},
		{"WS_AP_MS_Metadata_072", "base"},
		{"WS_AP_MS_Metadata_073", "base"},
		{"WS_AP_MS_Metadata_074", "base"},
		{"WS_AP_MS_Metadata_093", "base"},
		{"WS_AP_MS_Metadata_094", "base"},
		{"WS_AP_MS_Metadata_095", "base"},
		{"WS_AP_MS_Metadata_096", "base"},
		{"WS_AP_MS_Metadata_097", "base"},
		{"WS_AP_MS_Metadata_098", "base"},
		{"WS_AP_MS_Metadata_100", "child"},
		{"WS_AP_MS_Metadata_101", "child"},
		{"WS_AP_MS_Metadata_102", "child"},
		{"WS_AP_MS_Metadata_103", "child"},
		{"WS_AP_MS_Metadata_104", "child"},
		{"WS_AP_MS_Metadata_105", "child"},
		{"WS_AP_MS_Metadata_106", "child"},
		{"WS_AP_MS_Metadata_107", "child"},
	} {
		t.Run(tc.id, func(t *testing.T) {
			request, err := Request(tc.id)
			require.NoError(t, err)
			require.Equal(t, "fcaf_metadata_e", request["fixture_id"])
			require.Equal(
				t,
				"urn:credimi:degree:1.sd-jwt.key-attestation-required",
				request["credential_configuration_id"],
			)
			metadata := request["type_metadata"].(map[string]any)
			require.Equal(t, tc.primary, metadata["vct"])
			require.Equal(t, "valid", metadata["vct_integrity"])
			documents := metadata["documents"].(map[string]any)
			require.Contains(t, documents, tc.primary)
			if tc.primary == "child" {
				child := documents["child"].(map[string]any)["body"].(map[string]any)
				require.Equal(t, "{{url:base}}", child["extends"])
				require.Equal(t, "{{integrity:base}}", child["extends#integrity"])
			}
		})
	}
	t.Run("non-object metadata", func(t *testing.T) {
		request, err := Request("WS_AP_MS_CredentialFormats_005")
		require.NoError(t, err)
		docs := request["type_metadata"].(map[string]any)["documents"].(map[string]any)
		require.Equal(t, []any{}, docs["base"].(map[string]any)["body"])
	})
	t.Run("nested path control claim", func(t *testing.T) {
		request, err := Request("WS_AP_MS_CredentialFormats_011")
		require.NoError(t, err)
		edits := request["claim_edits"].(map[string]any)
		require.Equal(t, []any{"address"}, edits["omit"])
		require.Equal(t, "nested", edits["set"].([]any)[0].(map[string]any)["name"])
	})
	t.Run("parent and child disclosure policies", func(t *testing.T) {
		request, err := Request("WS_AP_MS_Metadata_102")
		require.NoError(t, err)
		documents := request["type_metadata"].(map[string]any)["documents"].(map[string]any)
		parent := documents["base"].(map[string]any)["body"].(map[string]any)
		child := documents["child"].(map[string]any)["body"].(map[string]any)
		require.Equal(t, "never", parent["claims"].([]any)[0].(map[string]any)["sd"])
		require.Equal(t, "allowed", child["claims"].([]any)[0].(map[string]any)["sd"])
		edit := request["claim_edits"].(map[string]any)["set"].([]any)[0].(map[string]any)
		require.Equal(t, true, edit["sd"])
	})
	t.Run("optional out-of-range path", func(t *testing.T) {
		request, err := Request("WS_AP_MS_CredentialFormats_019")
		require.NoError(t, err)
		documents := request["type_metadata"].(map[string]any)["documents"].(map[string]any)
		body := documents["base"].(map[string]any)["body"].(map[string]any)
		claims := body["claims"].([]any)
		added := claims[len(claims)-1].(map[string]any)
		require.Equal(t, []any{"hobbies", 4}, added["path"])
		require.NotContains(t, added, "mandatory")
		require.Contains(t, added, "display")
	})
	_, err := Request("unknown")
	require.Error(t, err)
}

// A control equal to its test would make a refusal of the tested property block
// the test instead of failing it.
func TestInheritanceControlsDifferFromTheirTest(t *testing.T) {
	for _, number := range []string{"100", "101", "102", "103", "104", "105", "106", "107"} {
		request, err := Request("WS_AP_MS_Metadata_" + number)
		require.NoError(t, err)
		control, err := Control("WS_AP_MS_Metadata_" + number)
		require.NoError(t, err)
		require.NotEqual(t, request, control, number)
	}
}

func TestRenderingFixturesOnlyReferenceHostedDocuments(t *testing.T) {
	placeholder := regexp.MustCompile(`\{\{(?:url|integrity):([a-z0-9_-]+)\}\}`)
	for _, id := range renderingIDs {
		t.Run(id, func(t *testing.T) {
			request, err := Request(id)
			require.NoError(t, err)
			documents := request["type_metadata"].(map[string]any)["documents"].(map[string]any)
			encoded, err := json.Marshal(documents)
			require.NoError(t, err)
			for _, match := range placeholder.FindAllStringSubmatch(string(encoded), -1) {
				require.Contains(
					t,
					documents,
					match[1],
					"placeholder names a document the fixture does not host",
				)
			}
			// An SVG placeholder must not look like one of Capture's own variables.
			require.NotRegexp(t, `\{\{[a-z_]+\}\}`, string(encoded))
		})
	}
}
