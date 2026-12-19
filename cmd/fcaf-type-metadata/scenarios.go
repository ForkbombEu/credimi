// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/forkbombeu/credimi/pkg/fcaf/typefixtures"
	"gopkg.in/yaml.v3"
)

const scenarioDirectory = "config_templates/fcaf/wallet_solution/attestation_provider/scenarios"

// writePathScenarios writes isolated source scenarios from the reviewed root-path
// control and each source-specific request. Existing different files are never overwritten.
func writePathScenarios() error {
	template, err := os.ReadFile(
		filepath.Join(
			scenarioDirectory,
			"fcaf-wallet-solution-attestation-provider-type-metadata-root-path.yaml",
		),
	)
	if err != nil {
		return err
	}
	for _, tc := range []struct {
		id, number, slug string
		positive         bool
	}{
		{"WS_AP_MS_CredentialFormats_012", "012", "path-012", false},
		{"WS_AP_MS_CredentialFormats_013", "013", "path-013", true},
		{"WS_AP_MS_CredentialFormats_014", "014", "path-014", false},
		{"WS_AP_MS_CredentialFormats_015", "015", "path-015", false},
		{"WS_AP_MS_CredentialFormats_016", "016", "path-016", false},
		{"WS_AP_MS_CredentialFormats_017", "017", "path-017", false},
		{"WS_AP_MS_CredentialFormats_018", "018", "path-018", false},
		{"WS_AP_MS_CredentialFormats_019", "019", "path-019", true},
		{"WS_AP_MS_Metadata_072", "072", "metadata-072", true},
		{"WS_AP_MS_Metadata_073", "073", "metadata-073", false},
		{"WS_AP_MS_Metadata_074", "074", "metadata-074", false},
		{"WS_AP_MS_Metadata_093", "093", "metadata-093", false},
		{"WS_AP_MS_Metadata_094", "094", "metadata-094", true},
		{"WS_AP_MS_Metadata_095", "095", "metadata-095", true},
		{"WS_AP_MS_Metadata_096", "096", "metadata-096", true},
		{"WS_AP_MS_Metadata_097", "097", "metadata-097", true},
		{"WS_AP_MS_Metadata_098", "098", "metadata-098", false},
		{"WS_AP_MS_Metadata_100", "100", "metadata-100", true},
		{"WS_AP_MS_Metadata_101", "101", "metadata-101", false},
		{"WS_AP_MS_Metadata_102", "102", "metadata-102", false},
		{"WS_AP_MS_Metadata_103", "103", "metadata-103", false},
		{"WS_AP_MS_Metadata_104", "104", "metadata-104", true},
		{"WS_AP_MS_Metadata_105", "105", "metadata-105", true},
		{"WS_AP_MS_Metadata_106", "106", "metadata-106", false},
		{"WS_AP_MS_Metadata_107", "107", "metadata-107", false},
		{"WS_AP_MS_Metadata_026", "026", "metadata-026", true},
		{"WS_AP_MS_CredentialMetadata_TypeMetadata_001", "tm001", "tm-001", true},
		{"WS_AP_MS_CredentialMetadata_TypeMetadata_002", "tm002", "tm-002", true},
		{"WS_AP_MS_CredentialMetadata_TypeMetadata_003", "tm003", "tm-003", true},
		{"WS_AP_MS_CredentialMetadata_TypeMetadata_005", "tm005", "tm-005", false},
		{"WS_AP_MS_CredentialMetadata_TypeMetadata_006", "tm006", "tm-006", true},
		{"WS_AP_MS_CredentialMetadata_TypeMetadata_007", "tm007", "tm-007", true},
		{"WS_AP_MS_Metadata_027", "027", "metadata-027", false},
		{"WS_AP_MS_Metadata_028", "028", "metadata-028", false},
		{"WS_AP_MS_Metadata_029", "029", "metadata-029", false},
		{"WS_AP_MS_Metadata_033", "033", "metadata-033", false},
		{"WS_AP_MS_Metadata_085", "085", "metadata-085", false},
		{"WS_AP_IA_MetadataExchange_007", "ia007", "ia-007", true},
		{"WS_AP_IA_MetadataExchange_008", "ia008", "ia-008", true},
		{"WS_AP_MS_Metadata_081", "081", "metadata-081", true},
		{"WS_AP_MS_Metadata_034", "034", "metadata-034", true},
		{"WS_AP_MS_Metadata_035", "035", "metadata-035", true},
		{"WS_AP_MS_Metadata_036", "036", "metadata-036", true},
		{"WS_AP_MS_Metadata_037", "037", "metadata-037", true},
		{"WS_AP_MS_Metadata_046", "046", "metadata-046", true},
		{"WS_AP_MS_Metadata_048", "048", "metadata-048", true},
		{"WS_AP_MS_Metadata_049", "049", "metadata-049", true},
		{"WS_AP_MS_Metadata_044a", "044a", "metadata-044a", true},
		{"WS_AP_MS_Metadata_044b", "044b", "metadata-044b", true},
		{"WS_AP_MS_Metadata_050", "050", "metadata-050", true},
		{"WS_AP_MS_Metadata_051", "051", "metadata-051", true},
		{"WS_AP_MS_Metadata_052", "052", "metadata-052", true},
		{"WS_AP_MS_Metadata_053", "053", "metadata-053", true},
		{"WS_AP_MS_Metadata_054", "054", "metadata-054", true},
		{"WS_AP_MS_Metadata_058", "058", "metadata-058", true},
		{"WS_AP_MS_Metadata_059", "059", "metadata-059", true},
		{"WS_AP_MS_Metadata_061", "061", "metadata-061", true},
		{"WS_AP_MS_Metadata_063", "063", "metadata-063", true},
		{"WS_AP_MS_Metadata_065", "065", "metadata-065", true},
		{"WS_AP_MS_Metadata_065a", "065a", "metadata-065a", true},
		{"WS_AP_MS_Metadata_066", "066", "metadata-066", true},
		{"WS_AP_MS_Metadata_067", "067", "metadata-067", true},
		{"WS_AP_MS_Metadata_068", "068", "metadata-068", true},
		{"WS_AP_MS_Metadata_069", "069", "metadata-069", true},
		{"WS_AP_MS_Metadata_070", "070", "metadata-070", true},
		{"WS_AP_MS_Metadata_076", "076", "metadata-076", true},
		{"WS_AP_MS_Metadata_080", "080", "metadata-080", true},
		{"WS_AP_MS_Metadata_087", "087", "metadata-087", true},
		{"WS_AP_MS_Metadata_099", "099", "metadata-099", true},
	} {
		var scenario map[string]any
		if err := yaml.Unmarshal(template, &scenario); err != nil {
			return err
		}
		scenario = replaceScenario(scenario, strings.NewReplacer(
			"WS_AP_MS_CredentialFormats_011", tc.id, "root-path", tc.slug, "011", tc.number,
		)).(map[string]any)
		scenario["name"] = "FCAF attestation provider claim path " + tc.number
		fixture, err := typefixtures.Request(tc.id)
		if err != nil {
			return err
		}
		edits, _ := fixture["claim_edits"].(map[string]any)
		if edits == nil {
			edits = map[string]any{}
			fixture["claim_edits"] = edits
		}
		sets, _ := edits["set"].([]any)
		edits["set"] = append(sets, map[string]any{
			"name": "document_number", "value": "CREDIMI-FCAF-METADATA-" + tc.number, "sd": true,
		})
		// Accepting document cases are their own control: the Wallet either takes the
		// served documents or it does not.
		noControl := tc.positive && documentCase(tc.id)
		steps := make([]any, 0, len(scenario["steps"].([]any)))
		for _, raw := range scenario["steps"].([]any) {
			step := raw.(map[string]any)
			with, _ := step["with"].(map[string]any)
			switch step["id"] {
			case "create-control", "obtain-control", "fetch-control", "fetch-control-requests":
				if noControl {
					continue
				}
				if step["id"] != "create-control" {
					break
				}
				control := with["body"].(map[string]any)
				control["claim_edits"] = edits
				if controlFixture, err := typefixtures.Control(tc.id); err == nil {
					control["type_metadata"] = controlFixture["type_metadata"]
				}
			case "create-" + tc.slug:
				with["body"] = fixture
			case "offer-" + tc.slug:
				if tc.positive {
					with["action_id"] = "fcaf-1/eudiw-beta-wallet/getcredential-generic-credential-without-authentication"
				}
			case "create-absence-probe", "probe-absence", "fetch-absence-probe":
				if tc.positive {
					continue
				}
			case "run-fcaf-validators":
				if tc.positive {
					outputs := with["pipeline_outputs"].(map[string]any)
					output := outputs["pipeline.ap.type-metadata-"+tc.slug].(map[string]any)["output"].(map[string]any)
					delete(output, "probe")
					delete(output, "probe_visual_evidence")
					if noControl {
						delete(output["issuance"].(map[string]any), "control")
					}
					if isObserved(tc.id) {
						output["visual_evidence"] = "${{ offer-" + tc.slug + ".outputs.flow_output.maestro_screenshot_urls | optional }}"
					}
					output["issuance"].(map[string]any)["wallet_screenshots"] =
						"${{ offer-" + tc.slug + ".outputs.flow_output.maestro_screenshot_urls | optional }}"
				}
			}
			steps = append(steps, step)
		}
		scenario["steps"] = steps
		encoded, err := yaml.Marshal(scenario)
		if err != nil {
			return err
		}
		content := append(
			[]byte(
				"# SPDX-FileCopyrightText: 2026 Forkbomb BV\n#\n# SPDX-License-Identifier: AGPL-3.0-or-later\n# Generated by go run ./cmd/fcaf-type-metadata --write-path-scenarios.\n\n",
			),
			encoded...)
		path := filepath.Join(
			scenarioDirectory,
			"fcaf-wallet-solution-attestation-provider-type-metadata-"+tc.slug+".yaml",
		)
		if existing, err := os.ReadFile(path); err == nil {
			if !bytes.Equal(existing, content) {
				return fmt.Errorf("refusing to overwrite %s", path)
			}
			continue
		} else if !os.IsNotExist(err) {
			return err
		}
		if err := os.WriteFile(path, content, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// observed cases leave open whether the Wallet stores the credential; what it draws
// is judged on the screenshot of the stored credential.
var observed = map[string]bool{
	"WS_AP_MS_Metadata_035": true, "WS_AP_MS_Metadata_037": true,
	"WS_AP_MS_Metadata_046": true, "WS_AP_MS_Metadata_049": true,
}

// isObserved also covers every rendering case.
func isObserved(id string) bool {
	return observed[id] || slices.Contains(typefixtures.RenderingIDs(), id)
}

// documentCase reports whether the test's whole delta is the served documents.
func documentCase(id string) bool {
	_, err := typefixtures.Control(id)
	return err == nil && !strings.HasPrefix(id, "WS_AP_MS_Metadata_1")
}

func replaceScenario(value any, replacer *strings.Replacer) any {
	switch value := value.(type) {
	case string:
		return replacer.Replace(value)
	case []any:
		for i := range value {
			value[i] = replaceScenario(value[i], replacer)
		}
		return value
	case map[string]any:
		result := make(map[string]any, len(value))
		for key, item := range value {
			result[replacer.Replace(key)] = replaceScenario(item, replacer)
		}
		return result
	default:
		return value
	}
}
