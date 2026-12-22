// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package typefixtures builds Capture requests for FCAF Type Metadata cases.
package typefixtures

import (
	"encoding/json"
	"fmt"
	"strings"
)

// defaultControlIDs are the cases whose control is default_type_metadata_A as it is.
var defaultControlIDs = map[string]bool{
	"WS_AP_MS_Metadata_026":                        true,
	"WS_AP_MS_CredentialMetadata_TypeMetadata_001": true,
	"WS_AP_MS_CredentialMetadata_TypeMetadata_002": true,
	"WS_AP_MS_CredentialMetadata_TypeMetadata_003": true,
	"WS_AP_MS_CredentialMetadata_TypeMetadata_005": true,
	"WS_AP_MS_CredentialMetadata_TypeMetadata_006": true,
	"WS_AP_MS_CredentialMetadata_TypeMetadata_007": true,
	"WS_AP_MS_Metadata_027":                        true,
	"WS_AP_MS_Metadata_028":                        true,
	"WS_AP_MS_Metadata_029":                        true,
	"WS_AP_MS_Metadata_033":                        true,
	"WS_AP_MS_Metadata_085":                        true,
	"WS_AP_IA_MetadataExchange_007":                true,
	"WS_AP_IA_MetadataExchange_008":                true,
	"WS_AP_MS_Metadata_034":                        true,
	"WS_AP_MS_Metadata_035":                        true,
	"WS_AP_MS_Metadata_036":                        true,
	"WS_AP_MS_Metadata_037":                        true,
	"WS_AP_MS_Metadata_046":                        true,
	"WS_AP_MS_Metadata_048":                        true,
	"WS_AP_MS_Metadata_049":                        true,
	"WS_AP_MS_Metadata_081":                        true,
}

// Reused builds the request of a second credential of the same type: it serves
// nothing itself, and every fetch stays on the first session (session is the
// first session's id or an expression that yields it).
func Reused(id, session string) (map[string]any, error) {
	request, err := Request(id)
	if err != nil {
		return nil, err
	}
	request["type_metadata"] = map[string]any{"reuse_session": session}
	return request, nil
}

// Control builds a valid parent/child control for an inheritance test.
func Control(id string) (map[string]any, error) {
	if defaultControlIDs[id] || isRendering(id) {
		return Request("WS_AP_MS_Metadata_026")
	}
	request, err := Request(id)
	if err != nil {
		return nil, err
	}
	metadata := request["type_metadata"].(map[string]any)
	documents := metadata["documents"].(map[string]any)
	base := documents["base"].(map[string]any)["body"].(map[string]any)
	claims := base["claims"].([]any)
	switch id {
	case "WS_AP_MS_Metadata_100", "WS_AP_MS_Metadata_104", "WS_AP_MS_Metadata_105":
		// Without the child's override the parent is inherited unchanged, so a
		// Wallet that refuses only the override still stores this control.
		delete(documents["child"].(map[string]any)["body"].(map[string]any), "claims")
	case "WS_AP_MS_Metadata_101":
		claims[len(claims)-1].(map[string]any)["mandatory"] = false
	case "WS_AP_MS_Metadata_102", "WS_AP_MS_Metadata_103",
		"WS_AP_MS_Metadata_106", "WS_AP_MS_Metadata_107":
		claims[0].(map[string]any)["sd"] = "allowed"
	default:
		return nil, fmt.Errorf("no inheritance control for %q", id)
	}
	return request, nil
}

const attributeA = "attribute_A"

// Request builds the issuance options for one source test. Document URLs and
// integrity values are Capture placeholders, resolved only after session creation.
//
//nolint:gocyclo // One case per source test keeps each fixture's delta next to its ID.
func Request(id string) (map[string]any, error) {
	claims := make([]any, 0, 5)
	for _, name := range []string{attributeA, "attribute_B", "attribute_C", "attribute_E", "attribute_F"} {
		claims = append(claims, map[string]any{
			"path":    []any{name},
			"display": []any{map[string]any{"locale": "en-US", "label": name}},
		})
	}
	base := map[string]any{
		"vct":     "{{url:base}}",
		"display": []any{map[string]any{"locale": "en-US", "name": "FCAF test credential"}},
		"claims":  claims,
	}
	documents := map[string]any{"base": map[string]any{"body": base}}
	metadata := map[string]any{"vct": "base", "vct_integrity": "valid", "documents": documents}
	request := map[string]any{
		"issuer_configuration_id":     "eu-pid-device-bound",
		"credential_configuration_id": "urn:credimi:degree:1.sd-jwt.key-attestation-required",
		"fixture_id":                  "fcaf_metadata_e",
		"status_list_enabled":         true,
		"evidence_mode":               "full",
		"flow":                        "authorization_code",
		"type_metadata":               metadata,
	}
	var sets []any
	set := func(name string, value any, sd bool) {
		sets = append(sets, map[string]any{"name": name, "value": value, "sd": sd})
	}
	additional := func(path []any, mandatory any) {
		base["claims"] = append(
			base["claims"].([]any),
			map[string]any{"path": path, "mandatory": mandatory},
		)
	}
	first := claims[0].(map[string]any)
	// asset hosts one SVG and points the credential's display at it. An integrity
	// placeholder naming the decoy is well-formed but is the digest of another document.
	asset := func(rendering func(ref map[string]any) any, integrity string) {
		ref := map[string]any{"uri": "{{url:asset}}"}
		if integrity != "" {
			ref["uri#integrity"] = integrity
		}
		base["display"].([]any)[0].(map[string]any)["rendering"] = rendering(ref)
		documents["asset"] = map[string]any{
			"body":         `<svg xmlns="http://www.w3.org/2000/svg" width="48" height="48"><rect width="48" height="48" fill="#3366cc"/></svg>`,
			"content_type": "image/svg+xml",
		}
		if integrity == "{{integrity:decoy}}" {
			documents["decoy"] = map[string]any{"body": map[string]any{"vct": "{{url:decoy}}"}}
		}
	}
	simple := func(kind, integrity string) {
		asset(func(ref map[string]any) any {
			ref["alt_text"] = "FCAF test asset"
			return map[string]any{"simple": map[string]any{kind: ref}}
		}, integrity)
	}
	templates := func(integrity string) {
		asset(
			func(ref map[string]any) any { return map[string]any{"svg_templates": []any{ref}} },
			integrity,
		)
	}
	child := func() map[string]any {
		b := map[string]any{
			"vct":               "{{url:child}}",
			"extends":           "{{url:base}}",
			"extends#integrity": "{{integrity:base}}",
		}
		documents["child"] = map[string]any{"body": b}
		metadata["vct"] = "child"
		return b
	}
	switch id {
	case "WS_AP_MS_CredentialFormats_005":
		documents["base"] = map[string]any{"body": []any{}}
	case "WS_AP_MS_CredentialFormats_006":
		base["vct"] = "https://example.test/another-type"
	case "WS_AP_MS_CredentialFormats_010":
		delete(first, "path")
	case "WS_AP_MS_CredentialFormats_011":
		set("nested", map[string]any{"address": map[string]any{"city": "Rome"}}, true)
		request["claim_edits"] = map[string]any{"omit": []any{"address"}}
		additional([]any{"address", "city"}, true)
	case "WS_AP_MS_CredentialFormats_012":
		set("a", map[string]any{"b": "value"}, true)
		additional([]any{"b", "a"}, true)
	case "WS_AP_MS_CredentialFormats_013":
		set("address", map[string]any{"city": "Rome"}, true)
		additional([]any{"address", "city"}, true)
	case "WS_AP_MS_CredentialFormats_014":
		set(
			"nationalities",
			[]any{map[string]any{"country": "IT"}, map[string]any{"country": "FR"}},
			true,
		)
		additional([]any{"nationalities", nil, "favourite_poet"}, true)
	case "WS_AP_MS_CredentialFormats_015":
		set(
			"degrees",
			[]any{
				map[string]any{"type": "BA", "university": "A"},
				map[string]any{"university": "B"},
			},
			true,
		)
		additional([]any{"degrees", nil, "type"}, true)
	case "WS_AP_MS_CredentialFormats_016":
		set("name", "test", true)
		additional([]any{"name", nil}, false)
	case "WS_AP_MS_CredentialFormats_017":
		set("hobbies", []any{"one", "two", "three"}, true)
		additional([]any{"hobbies", 5}, true)
	case "WS_AP_MS_CredentialFormats_018":
		set("address", map[string]any{"city": "Rome"}, true)
		additional([]any{"address", 1}, true)
	case "WS_AP_MS_CredentialFormats_019":
		set("hobbies", []any{"one", "two", "three", "four"}, true)
		base["claims"] = append(base["claims"].([]any), map[string]any{
			"path": []any{
				"hobbies",
				4,
			},
			"display": []any{map[string]any{"locale": "en-US", "label": "Hobby"}},
		})
	case "WS_AP_MS_Metadata_072":
		first["mandatory"] = true
	case "WS_AP_MS_Metadata_073":
		additional([]any{"attribute_X"}, true)
	case "WS_AP_MS_Metadata_074":
		first["mandatory"] = "not-a-boolean"
	case "WS_AP_MS_Metadata_093",
		"WS_AP_MS_Metadata_094",
		"WS_AP_MS_Metadata_095",
		"WS_AP_MS_Metadata_096",
		"WS_AP_MS_Metadata_097",
		"WS_AP_MS_Metadata_098":
		settings := map[string]struct {
			policy    string
			disclosed bool
		}{
			"WS_AP_MS_Metadata_093": {"always", false}, "WS_AP_MS_Metadata_094": {"always", true},
			"WS_AP_MS_Metadata_095": {"allowed", false}, "WS_AP_MS_Metadata_096": {"allowed", true},
			"WS_AP_MS_Metadata_097": {"never", false}, "WS_AP_MS_Metadata_098": {"never", true},
		}
		setting := settings[id]
		first["sd"] = setting.policy
		sets = append(sets, map[string]any{"name": "attribute_A", "sd": setting.disclosed})
	case "WS_AP_MS_Metadata_100":
		first["mandatory"] = false
		child()["claims"] = []any{map[string]any{"path": []any{"attribute_A"}, "mandatory": true}}
	case "WS_AP_MS_Metadata_101":
		additional([]any{"attribute_X"}, true)
		child()["claims"] = []any{map[string]any{"path": []any{"attribute_X"}, "mandatory": false}}
	case "WS_AP_MS_Metadata_102",
		"WS_AP_MS_Metadata_103",
		"WS_AP_MS_Metadata_104",
		"WS_AP_MS_Metadata_105",
		"WS_AP_MS_Metadata_106",
		"WS_AP_MS_Metadata_107":
		settings := map[string]struct {
			parent, child string
			disclosed     bool
		}{
			"WS_AP_MS_Metadata_102": {
				"never",
				"allowed",
				true,
			},
			"WS_AP_MS_Metadata_103": {"never", "always", true},
			"WS_AP_MS_Metadata_104": {
				"allowed",
				"never",
				false,
			},
			"WS_AP_MS_Metadata_105": {"allowed", "always", true},
			"WS_AP_MS_Metadata_106": {
				"always",
				"allowed",
				false,
			},
			"WS_AP_MS_Metadata_107": {"always", "never", false},
		}
		setting := settings[id]
		first["sd"] = setting.parent
		child()["claims"] = []any{map[string]any{"path": []any{"attribute_A"}, "sd": setting.child}}
		sets = append(sets, map[string]any{"name": "attribute_A", "sd": setting.disclosed})
	case "WS_AP_MS_Metadata_026", "WS_AP_MS_CredentialMetadata_TypeMetadata_001":
		// default_type_metadata_A, unchanged.
	case "WS_AP_IA_MetadataExchange_004":
		documents["base"] = map[string]any{"body": base, "cache_control": "no-store"}
	case "WS_AP_IA_MetadataExchange_005":
		documents["base"] = map[string]any{"body": base, "cache_control": "max-age=60"}
	case "WS_AP_MS_Metadata_034":
		simple("logo", "{{integrity:asset}}")
	case "WS_AP_MS_Metadata_035":
		simple("logo", "{{integrity:decoy}}")
	case "WS_AP_MS_Metadata_036":
		simple("background_image", "{{integrity:asset}}")
	case "WS_AP_MS_Metadata_037":
		simple("background_image", "{{integrity:decoy}}")
	case "WS_AP_MS_Metadata_046":
		templates("")
	case "WS_AP_MS_Metadata_048":
		templates("{{integrity:asset}}")
	case "WS_AP_MS_Metadata_049":
		templates("{{integrity:decoy}}")
	case "WS_AP_MS_Metadata_081":
		// A claim the credential does not contain, which is not mandatory.
		additional([]any{"attribute_X"}, false)
	case "WS_AP_MS_CredentialMetadata_TypeMetadata_002":
		first["display"] = "not-an-array"
	case "WS_AP_MS_CredentialMetadata_TypeMetadata_003":
		delete(base, "display")
	case "WS_AP_MS_CredentialMetadata_TypeMetadata_005":
		base["claims"] = "not-an-array"
	case "WS_AP_MS_CredentialMetadata_TypeMetadata_006":
		delete(base, "claims")
	case "WS_AP_MS_CredentialMetadata_TypeMetadata_007":
		base["x-fcaf-unknown"] = map[string]any{"nested": []any{1, "two"}}
		first["x-fcaf-unknown"] = "value"
	case "WS_AP_MS_Metadata_027":
		// Valid digest over bytes that are not JSON: the final closing brace is missing.
		encoded, err := json.Marshal(base)
		if err != nil {
			return nil, err
		}
		documents["base"] = map[string]any{
			"body": strings.TrimSuffix(string(encoded), "}"), "content_type": "application/json",
		}
	case "WS_AP_MS_Metadata_028":
		documents["base"] = map[string]any{"body": "", "status": 404}
	case "WS_AP_MS_Metadata_029":
		metadata["vct_integrity"] = "malformed"
	case "WS_AP_IA_MetadataExchange_007":
		child()
	case "WS_AP_IA_MetadataExchange_008":
		// C -> B -> A: child extends parent, parent extends base.
		child()["extends"] = "{{url:parent}}"
		documents["child"].(map[string]any)["body"].(map[string]any)["extends#integrity"] = "{{integrity:parent}}"
		documents["parent"] = map[string]any{"body": map[string]any{
			"vct":               "{{url:parent}}",
			"extends":           "{{url:base}}",
			"extends#integrity": "{{integrity:base}}",
		}}
	case "WS_AP_MS_Metadata_033":
		// A well-formed digest that is not the digest of the extended document.
		child()["extends#integrity"] = "{{integrity:decoy}}"
		documents["decoy"] = map[string]any{"body": map[string]any{"vct": "{{url:decoy}}"}}
	case "WS_AP_MS_Metadata_085":
		// B extends A with a matching digest, A extends B by URL without a reverse digest.
		child()
		base["extends"] = "{{url:child}}"
	default:
		if !renderingCase(
			id,
			renderEnv{base: base, documents: documents, claims: claims, child: child, set: set},
		) {
			return nil, fmt.Errorf("unknown FCAF Type Metadata test %q", id)
		}
	}
	if len(sets) > 0 {
		edits, _ := request["claim_edits"].(map[string]any)
		if edits == nil {
			edits = map[string]any{}
			request["claim_edits"] = edits
		}
		edits["set"] = sets
	}
	return request, nil
}
