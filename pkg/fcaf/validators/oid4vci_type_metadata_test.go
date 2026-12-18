// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package validators

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/forkbombeu/credimi/pkg/fcaf/typefixtures"
	"github.com/stretchr/testify/require"
)

func metadataEvidence(body string) map[string]any {
	sum := sha256.Sum256([]byte(body))
	integrity := "sha256-" + base64.StdEncoding.EncodeToString(sum[:])
	return map[string]any{
		"issuer_session": map[string]any{
			"status":     "credential_issued",
			"fixture_id": "fcaf_metadata_e",
			"claim_edits": map[string]any{
				"set": []any{
					map[string]any{"name": "document_number", "value": "CREDIMI-FCAF", "sd": true},
				},
			},
			"events": []any{
				map[string]any{
					"type":   "credential_resigned",
					"detail": map[string]any{"credentials": float64(1)},
				},
			},
			"type_metadata": map[string]any{
				"vct": "https://capture.example/type-metadata/123/base", "vct_integrity": integrity,
				"documents": map[string]any{"base": map[string]any{
					"url": "https://capture.example/type-metadata/123/base", "integrity": integrity,
					"status": float64(200), "content_type": "application/json", "body": body,
				}},
			},
		},
		"wallet_screenshots": []any{"https://capture.example/step_credential_added_x1.png"},
		"session_requests": map[string]any{"requests": []any{map[string]any{
			"method": "GET", "path": "/type-metadata/123/base",
			"response": map[string]any{"status": float64(200), "content_type": "application/json"},
		}}},
	}
}

func TestOID4VCITypeMetadataVCTMismatch(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		want       Status
	}{
		{"mismatched vct", `{"vct":"https://example.test/other","claims":[]}`, StatusPass},
		{"matching vct", `{"vct":"https://capture.example/type-metadata/123/base","claims":[]}`, StatusBlocked},
		{"extra defect", `{"vct":"https://example.test/other","claims":[{}]}`, StatusBlocked},
		{"extends present", `{"vct":"https://example.test/other","claims":[],"extends":"https://example.test/base"}`, StatusBlocked},
	} {
		t.Run(tc.name, func(t *testing.T) {
			value := metadataEvidence(tc.body)
			value["control"] = metadataEvidence(
				`{"vct":"https://capture.example/type-metadata/123/base","claims":[]}`,
			)
			result := OID4VCITypeMetadataValidator{}.Validate(context.Background(), Input{
				Value: value, Params: map[string]any{"defect": "vct_mismatch"},
			})
			require.Equal(t, tc.want, result.Status, result.Message)
		})
	}
}

func TestOID4VCITypeMetadataMissingPath(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		want       Status
	}{
		{"missing path", `{"vct":"https://capture.example/type-metadata/123/base","claims":[{"display":[]}]}`, StatusPass},
		{"path still present", `{"vct":"https://capture.example/type-metadata/123/base","claims":[{"path":["attribute_A"],"display":[]}]}`, StatusBlocked},
		{"another difference", `{"vct":"https://capture.example/type-metadata/123/base","claims":[{}]}`, StatusBlocked},
	} {
		t.Run(tc.name, func(t *testing.T) {
			value := metadataEvidence(tc.body)
			value["control"] = metadataEvidence(
				`{"vct":"https://capture.example/type-metadata/123/base","claims":[{"path":["attribute_A"],"display":[]}]}`,
			)
			result := OID4VCITypeMetadataValidator{}.Validate(context.Background(), Input{
				Value: value, Params: map[string]any{"defect": "missing_path"},
			})
			require.Equal(t, tc.want, result.Status, result.Message)
		})
	}
}

func TestOID4VCITypeMetadataClaimPath(t *testing.T) {
	for _, id := range []string{
		"WS_AP_MS_CredentialFormats_011", "WS_AP_MS_CredentialFormats_012",
		"WS_AP_MS_CredentialFormats_014", "WS_AP_MS_CredentialFormats_015",
		"WS_AP_MS_CredentialFormats_016", "WS_AP_MS_CredentialFormats_017",
		"WS_AP_MS_CredentialFormats_018",
	} {
		t.Run(id, func(t *testing.T) {
			fixture, err := typefixtures.Request(id)
			require.NoError(t, err)
			expected := fixture["type_metadata"].(map[string]any)["documents"].(map[string]any)["base"].(map[string]any)["body"].(map[string]any)
			expected["vct"] = "https://capture.example/type-metadata/123/base"
			testBody, err := json.Marshal(expected)
			require.NoError(t, err)
			claims := expected["claims"].([]any)
			expected["claims"] = claims[:len(claims)-1]
			controlBody, err := json.Marshal(expected)
			require.NoError(t, err)
			edits := fixture["claim_edits"].(map[string]any)
			marker := map[string]any{"name": "document_number", "value": "CREDIMI-FCAF", "sd": true}
			edits["set"] = append(edits["set"].([]any), marker)
			value := metadataEvidence(string(testBody))
			control := metadataEvidence(string(controlBody))
			value["issuer_session"].(map[string]any)["claim_edits"] = edits
			control["issuer_session"].(map[string]any)["claim_edits"] = edits
			value["control"] = control
			input := Input{
				Value:  value,
				Params: map[string]any{"defect": "claim_path", "test_id": id},
			}
			result := OID4VCITypeMetadataValidator{}.Validate(context.Background(), input)
			require.Equal(t, StatusPass, result.Status, result.Message)
			edits["set"] = []any{marker}
			result = OID4VCITypeMetadataValidator{}.Validate(context.Background(), input)
			require.Equal(t, StatusBlocked, result.Status, result.Message)
		})
	}
}

func TestOID4VCITypeMetadataAcceptPath(t *testing.T) {
	for _, id := range []string{"WS_AP_MS_CredentialFormats_013", "WS_AP_MS_CredentialFormats_019"} {
		t.Run(id, func(t *testing.T) {
			fixture, err := typefixtures.Request(id)
			require.NoError(t, err)
			body := fixture["type_metadata"].(map[string]any)["documents"].(map[string]any)["base"].(map[string]any)["body"].(map[string]any)
			body["vct"] = "https://capture.example/type-metadata/123/base"
			testBody, err := json.Marshal(body)
			require.NoError(t, err)
			claims := body["claims"].([]any)
			body["claims"] = claims[:len(claims)-1]
			controlBody, err := json.Marshal(body)
			require.NoError(t, err)
			edits := fixture["claim_edits"].(map[string]any)
			edits["set"] = append(
				edits["set"].([]any),
				map[string]any{"name": "document_number", "value": "CREDIMI-FCAF", "sd": true},
			)
			value := metadataEvidence(string(testBody))
			control := metadataEvidence(string(controlBody))
			value["issuer_session"].(map[string]any)["claim_edits"] = edits
			control["issuer_session"].(map[string]any)["claim_edits"] = edits
			value["control"] = control
			input := Input{
				Value:  value,
				Params: map[string]any{"defect": "accept_path", "test_id": id},
			}
			result := OID4VCITypeMetadataValidator{}.Validate(context.Background(), input)
			require.Equal(t, StatusPass, result.Status, result.Message)
			value["wallet_screenshots"] = []any{}
			result = OID4VCITypeMetadataValidator{}.Validate(context.Background(), input)
			require.Equal(t, StatusBlocked, result.Status, result.Message)
		})
	}
}

func TestOID4VCITypeMetadataPolicies(t *testing.T) {
	for _, tc := range []struct {
		id, defect string
	}{
		{"WS_AP_MS_Metadata_072", "accept_path"}, {"WS_AP_MS_Metadata_073", "reject_policy"},
		{"WS_AP_MS_Metadata_074", "reject_policy"}, {"WS_AP_MS_Metadata_093", "reject_policy"},
		{"WS_AP_MS_Metadata_094", "accept_path"}, {"WS_AP_MS_Metadata_095", "accept_path"},
		{"WS_AP_MS_Metadata_096", "accept_path"}, {"WS_AP_MS_Metadata_097", "accept_path"},
		{"WS_AP_MS_Metadata_098", "reject_policy"},
	} {
		t.Run(tc.id, func(t *testing.T) {
			fixture, err := typefixtures.Request(tc.id)
			require.NoError(t, err)
			body := fixture["type_metadata"].(map[string]any)["documents"].(map[string]any)["base"].(map[string]any)["body"].(map[string]any)
			body["vct"] = "https://capture.example/type-metadata/123/base"
			testBody, err := json.Marshal(body)
			require.NoError(t, err)
			claims := body["claims"].([]any)
			first := claims[0].(map[string]any)
			switch tc.id {
			case "WS_AP_MS_Metadata_073":
				body["claims"] = claims[:len(claims)-1]
			case "WS_AP_MS_Metadata_072", "WS_AP_MS_Metadata_074":
				delete(first, "mandatory")
			default:
				delete(first, "sd")
			}
			controlBody, err := json.Marshal(body)
			require.NoError(t, err)
			edits, _ := fixture["claim_edits"].(map[string]any)
			if edits == nil {
				edits = map[string]any{}
			}
			sets, _ := edits["set"].([]any)
			edits["set"] = append(
				sets,
				map[string]any{"name": "document_number", "value": "CREDIMI-FCAF", "sd": true},
			)
			value := metadataEvidence(string(testBody))
			control := metadataEvidence(string(controlBody))
			value["issuer_session"].(map[string]any)["claim_edits"] = edits
			control["issuer_session"].(map[string]any)["claim_edits"] = edits
			value["control"] = control
			result := OID4VCITypeMetadataValidator{}.Validate(context.Background(), Input{
				Value: value, Params: map[string]any{"defect": tc.defect, "test_id": tc.id},
			})
			require.Equal(t, StatusPass, result.Status, result.Message)
		})
	}
}

func metadataInheritanceEvidence(t *testing.T, fixture map[string]any) map[string]any {
	t.Helper()
	docs := fixture["type_metadata"].(map[string]any)["documents"].(map[string]any)
	base := docs["base"].(map[string]any)["body"].(map[string]any)
	base["vct"] = "https://capture.example/type-metadata/123/base"
	baseBody, err := json.Marshal(base)
	require.NoError(t, err)
	evidence := metadataEvidence(string(baseBody))
	session := evidence["issuer_session"].(map[string]any)
	metadata := session["type_metadata"].(map[string]any)
	actualDocs := metadata["documents"].(map[string]any)
	baseDoc := actualDocs["base"].(map[string]any)
	child := docs["child"].(map[string]any)["body"].(map[string]any)
	child["vct"] = "https://capture.example/type-metadata/123/child"
	child["extends"] = baseDoc["url"]
	child["extends#integrity"] = baseDoc["integrity"]
	childBody, err := json.Marshal(child)
	require.NoError(t, err)
	sum := sha256.Sum256(childBody)
	integrity := "sha256-" + base64.StdEncoding.EncodeToString(sum[:])
	actualDocs["child"] = map[string]any{
		"url": child["vct"], "integrity": integrity, "status": float64(200),
		"content_type": "application/json", "body": string(childBody),
	}
	metadata["vct"] = child["vct"]
	metadata["vct_integrity"] = integrity
	listing := evidence["session_requests"].(map[string]any)
	listing["requests"] = append(listing["requests"].([]any), map[string]any{
		"method": "GET", "path": "/type-metadata/123/child",
		"response": map[string]any{"status": float64(200), "content_type": "application/json"},
	})
	edits, _ := fixture["claim_edits"].(map[string]any)
	if edits == nil {
		edits = map[string]any{}
	}
	sets, _ := edits["set"].([]any)
	edits["set"] = append(
		sets,
		map[string]any{"name": "document_number", "value": "CREDIMI-FCAF", "sd": true},
	)
	session["claim_edits"] = edits
	return evidence
}

func TestOID4VCITypeMetadataInheritance(t *testing.T) {
	for _, tc := range []struct {
		id, defect string
	}{
		{"WS_AP_MS_Metadata_100", "accept_inheritance"}, {"WS_AP_MS_Metadata_101", "reject_inheritance"},
		{"WS_AP_MS_Metadata_102", "reject_inheritance"}, {"WS_AP_MS_Metadata_103", "reject_inheritance"},
		{"WS_AP_MS_Metadata_104", "accept_inheritance"}, {"WS_AP_MS_Metadata_105", "accept_inheritance"},
		{"WS_AP_MS_Metadata_106", "reject_inheritance"}, {"WS_AP_MS_Metadata_107", "reject_inheritance"},
	} {
		t.Run(tc.id, func(t *testing.T) {
			fixture, err := typefixtures.Request(tc.id)
			require.NoError(t, err)
			controlFixture, err := typefixtures.Control(tc.id)
			require.NoError(t, err)
			value := metadataInheritanceEvidence(t, fixture)
			value["control"] = metadataInheritanceEvidence(t, controlFixture)
			input := Input{
				Value:  value,
				Params: map[string]any{"defect": tc.defect, "test_id": tc.id},
			}
			result := OID4VCITypeMetadataValidator{}.Validate(context.Background(), input)
			require.Equal(t, StatusPass, result.Status, result.Message)
			value["session_requests"] = map[string]any{"requests": []any{}}
			result = OID4VCITypeMetadataValidator{}.Validate(context.Background(), input)
			require.Equal(t, StatusFail, result.Status, result.Message)
		})
	}
}

func TestOID4VCITypeMetadataValidator(t *testing.T) {
	valid := `{"vct":"https://capture.example/type-metadata/123/base"}`
	tests := []struct {
		name   string
		modify func(map[string]any)
		want   Status
	}{
		{"retrieved array after valid control", func(map[string]any) {}, StatusPass},
		{
			"control not stored",
			func(v map[string]any) { v["control"].(map[string]any)["wallet_screenshots"] = []any{} },
			StatusBlocked,
		},
		{
			"missing probe claim",
			func(v map[string]any) { delete(v["issuer_session"].(map[string]any), "claim_edits") },
			StatusBlocked,
		},
		{"wrong delivered document", func(v map[string]any) {
			v["issuer_session"].(map[string]any)["type_metadata"].(map[string]any)["documents"].(map[string]any)["base"].(map[string]any)["body"] = `{}`
		}, StatusBlocked},
		{
			"no wallet fetch",
			func(v map[string]any) { v["session_requests"] = map[string]any{"requests": []any{}} },
			StatusFail,
		},
		{"other session fetch", func(v map[string]any) {
			v["session_requests"] = map[string]any{
				"requests": []any{
					map[string]any{"method": "GET", "path": "/type-metadata/other/base"},
				},
			}
		}, StatusFail},
		{"missing ledger", func(v map[string]any) { delete(v, "session_requests") }, StatusBlocked},
		{"wrong integrity", func(v map[string]any) {
			v["issuer_session"].(map[string]any)["type_metadata"].(map[string]any)["vct_integrity"] = "wrong"
		}, StatusBlocked},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			value := metadataEvidence("[]")
			value["control"] = metadataEvidence(valid)
			tc.modify(value)
			result := OID4VCITypeMetadataValidator{}.Validate(
				context.Background(),
				Input{Value: value},
			)
			require.Equal(t, tc.want, result.Status, result.Message)
		})
	}
}

// fixtureEvidence renders a fixture the way Capture serves it: every placeholder is
// substituted, the digests are computed over the bytes, and gets lists the documents
// the Wallet requested, in order.
func fixtureEvidence(t *testing.T, fixture map[string]any, gets []string) map[string]any {
	t.Helper()
	metadata := fixture["type_metadata"].(map[string]any)
	specs := metadata["documents"].(map[string]any)
	served := map[string]any{}
	for name := range specs {
		served[name] = map[string]any{
			"url": "https://capture.example/type-metadata/123/" + name,
		}
	}
	for pass := 0; pass < len(specs)+1; pass++ {
		for name, raw := range specs {
			spec := raw.(map[string]any)
			text, err := renderFixtureBody(spec["body"], served)
			require.NoError(t, err)
			if strings.Contains(text, "{{url:") || strings.Contains(text, "{{integrity:") {
				continue
			}
			document := served[name].(map[string]any)
			sum := sha256.Sum256([]byte(text))
			document["integrity"] = "sha256-" + base64.StdEncoding.EncodeToString(sum[:])
			document["body"] = text
			document["status"] = float64(200)
			if status, ok := spec["status"].(int); ok {
				document["status"] = float64(status)
			}
			document["content_type"] = "application/json"
			if contentType, ok := spec["content_type"].(string); ok {
				document["content_type"] = contentType
			}
			if cacheControl, ok := spec["cache_control"].(string); ok {
				document["cache_control"] = cacheControl
			}
		}
	}
	primary := served[metadata["vct"].(string)].(map[string]any)
	vctIntegrity := primary["integrity"]
	if metadata["vct_integrity"] == "malformed" {
		vctIntegrity = "invalid"
	}
	session := map[string]any{
		"status":     "credential_issued",
		"fixture_id": "fcaf_metadata_e",
		"events": []any{
			map[string]any{
				"type":   "credential_resigned",
				"detail": map[string]any{"credentials": float64(1)},
			},
		},
		"type_metadata": map[string]any{
			"vct": primary["url"], "vct_integrity": vctIntegrity, "documents": served,
		},
	}
	if edits, ok := fixture["claim_edits"].(map[string]any); ok {
		session["claim_edits"] = edits
	}
	requests := make([]any, 0, len(gets))
	for i, name := range gets {
		document := served[name].(map[string]any)
		requests = append(requests, map[string]any{
			"method": "GET",
			"path":   "/type-metadata/123/" + name,
			"at":     time.Date(2026, 12, 18, 10, 0, i, 0, time.UTC).Format(time.RFC3339),
			"response": map[string]any{
				"status":       document["status"],
				"content_type": "application/json",
			},
		})
	}
	return map[string]any{
		"issuer_session":     session,
		"session_requests":   map[string]any{"requests": requests},
		"wallet_screenshots": []any{"https://capture.example/step_credential_added_x1.png"},
	}
}

func TestOID4VCITypeMetadataDocuments(t *testing.T) {
	const prefix = "WS_AP_MS_"
	tests := []struct {
		id, fetch string
		reject    bool
		gets      []string
	}{
		{prefix + "Metadata_026", "primary", false, []string{"base"}},
		{prefix + "CredentialMetadata_TypeMetadata_001", "primary", false, []string{"base"}},
		{prefix + "CredentialMetadata_TypeMetadata_002", "primary", false, []string{"base"}},
		{prefix + "CredentialMetadata_TypeMetadata_003", "primary", false, []string{"base"}},
		{prefix + "CredentialMetadata_TypeMetadata_005", "primary", true, []string{"base"}},
		{prefix + "CredentialMetadata_TypeMetadata_006", "primary", false, []string{"base"}},
		{prefix + "CredentialMetadata_TypeMetadata_007", "primary", false, []string{"base"}},
		{prefix + "Metadata_027", "primary", true, []string{"base"}},
		{prefix + "Metadata_028", "primary", true, []string{"base"}},
		{prefix + "Metadata_029", "none", true, nil},
		{prefix + "Metadata_033", "chain", true, []string{"child", "base"}},
		{prefix + "Metadata_085", "primary", true, []string{"child", "base"}},
		{"WS_AP_IA_MetadataExchange_007", "chain", false, []string{"child", "base"}},
		{"WS_AP_IA_MetadataExchange_008", "chain", false, []string{"child", "parent", "base"}},
		{prefix + "Metadata_081", "primary", false, []string{"base"}},
		{prefix + "Metadata_034", "assets", false, []string{"base", "asset"}},
		{prefix + "Metadata_036", "assets", false, []string{"base", "asset"}},
		{prefix + "Metadata_048", "primary", false, []string{"base"}},
		{prefix + "Metadata_035", "assets", false, []string{"base", "asset"}},
		{prefix + "Metadata_037", "assets", false, []string{"base", "asset"}},
		{prefix + "Metadata_046", "assets", false, []string{"base", "asset"}},
		{prefix + "Metadata_049", "assets", false, []string{"base", "asset"}},
	}
	for _, tc := range tests {
		t.Run(tc.id, func(t *testing.T) {
			fixture, err := typefixtures.Request(tc.id)
			require.NoError(t, err)
			value := fixtureEvidence(t, fixture, tc.gets)
			defect := "accept_doc"
			switch tc.id {
			case prefix + "Metadata_035",
				prefix + "Metadata_037",
				prefix + "Metadata_046",
				prefix + "Metadata_049":
				defect = "observe_doc"
			}
			if tc.reject {
				defect = "reject_doc"
				controlFixture, err := typefixtures.Control(tc.id)
				require.NoError(t, err)
				value["control"] = fixtureEvidence(t, controlFixture, []string{"base"})
			}
			input := Input{
				Value:  value,
				Params: map[string]any{"defect": defect, "test_id": tc.id, "fetch": tc.fetch},
			}
			result := OID4VCITypeMetadataValidator{}.Validate(context.Background(), input)
			require.Equal(t, StatusPass, result.Status, result.Message)
			if tc.fetch != "none" {
				value["session_requests"] = map[string]any{"requests": []any{}}
				result = OID4VCITypeMetadataValidator{}.Validate(context.Background(), input)
				require.Equal(t, StatusFail, result.Status, "no GET: "+result.Message)
			}
		})
	}
	t.Run("parent is fetched before the primary document", func(t *testing.T) {
		id := "WS_AP_IA_MetadataExchange_007"
		fixture, _ := typefixtures.Request(id)
		value := fixtureEvidence(t, fixture, []string{"base", "child"})
		result := OID4VCITypeMetadataValidator{}.Validate(context.Background(), Input{
			Value:  value,
			Params: map[string]any{"defect": "accept_doc", "test_id": id, "fetch": "chain"},
		})
		require.Equal(t, StatusFail, result.Status, result.Message)
	})
	t.Run("rejection without a stored control", func(t *testing.T) {
		id := prefix + "Metadata_028"
		fixture, _ := typefixtures.Request(id)
		controlFixture, _ := typefixtures.Control(id)
		value := fixtureEvidence(t, fixture, []string{"base"})
		control := fixtureEvidence(t, controlFixture, []string{"base"})
		control["wallet_screenshots"] = []any{}
		value["control"] = control
		result := OID4VCITypeMetadataValidator{}.Validate(context.Background(), Input{
			Value:  value,
			Params: map[string]any{"defect": "reject_doc", "test_id": id, "fetch": "primary"},
		})
		require.Equal(t, StatusBlocked, result.Status, result.Message)
	})
	t.Run("another document than the fixture", func(t *testing.T) {
		id := prefix + "Metadata_033"
		fixture, _ := typefixtures.Request(id)
		controlFixture, _ := typefixtures.Control(id)
		value := fixtureEvidence(t, fixture, []string{"child", "base"})
		value["control"] = fixtureEvidence(t, controlFixture, []string{"base"})
		documents := value["issuer_session"].(map[string]any)["type_metadata"].(map[string]any)["documents"].(map[string]any)
		child := documents["child"].(map[string]any)
		base := documents["base"].(map[string]any)
		// The extends digest is the right one: the defect is gone, so the evidence is blocked.
		body := strings.Replace(
			child["body"].(string),
			documents["decoy"].(map[string]any)["integrity"].(string),
			base["integrity"].(string),
			1,
		)
		child["body"] = body
		sum := sha256.Sum256([]byte(body))
		child["integrity"] = "sha256-" + base64.StdEncoding.EncodeToString(sum[:])
		value["issuer_session"].(map[string]any)["type_metadata"].(map[string]any)["vct_integrity"] = child["integrity"]
		result := OID4VCITypeMetadataValidator{}.Validate(context.Background(), Input{
			Value:  value,
			Params: map[string]any{"defect": "reject_doc", "test_id": id, "fetch": "chain"},
		})
		require.Equal(t, StatusBlocked, result.Status, result.Message)
	})
	t.Run("malformed vct integrity that is a valid digest", func(t *testing.T) {
		id := prefix + "Metadata_029"
		fixture, _ := typefixtures.Request(id)
		controlFixture, _ := typefixtures.Control(id)
		value := fixtureEvidence(t, fixture, nil)
		value["control"] = fixtureEvidence(t, controlFixture, []string{"base"})
		session := value["issuer_session"].(map[string]any)["type_metadata"].(map[string]any)
		session["vct_integrity"] = session["documents"].(map[string]any)["base"].(map[string]any)["integrity"]
		result := OID4VCITypeMetadataValidator{}.Validate(context.Background(), Input{
			Value:  value,
			Params: map[string]any{"defect": "reject_doc", "test_id": id, "fetch": "none"},
		})
		require.Equal(t, StatusBlocked, result.Status, result.Message)
	})
}

func TestOID4VCITypeMetadataRefetch(t *testing.T) {
	const id = "WS_AP_IA_MetadataExchange_004"
	at := func(seconds int) string {
		return time.Date(2026, 12, 18, 10, 0, seconds, 0, time.UTC).Format(time.RFC3339)
	}
	get := func(seconds int, status int) map[string]any {
		return map[string]any{
			"method": "GET", "path": "/type-metadata/123/base", "at": at(seconds),
			"response": map[string]any{"status": float64(status)},
		}
	}
	build := func(t *testing.T, before, after []any) map[string]any {
		fixture, err := typefixtures.Request(id)
		require.NoError(t, err)
		first := fixtureEvidence(t, fixture, nil)
		firstMetadata := first["issuer_session"].(map[string]any)["type_metadata"].(map[string]any)
		second := map[string]any{
			"issuer_session": map[string]any{
				"status":     "credential_issued",
				"fixture_id": "fcaf_metadata_e",
				"events": []any{
					map[string]any{
						"type":   "credential_resigned",
						"detail": map[string]any{"credentials": float64(1)},
					},
				},
				"type_metadata": map[string]any{
					"vct": firstMetadata["vct"], "vct_integrity": firstMetadata["vct_integrity"],
					"reused_from": "123", "documents": map[string]any{},
				},
			},
			"wallet_screenshots": first["wallet_screenshots"],
		}
		return map[string]any{
			"first": map[string]any{
				"issuer_session":     first["issuer_session"],
				"wallet_screenshots": first["wallet_screenshots"],
			},
			"second":          second,
			"requests_before": map[string]any{"requests": before},
			"requests_after":  map[string]any{"requests": after},
		}
	}
	run := func(value map[string]any, gap int) Result {
		return OID4VCITypeMetadataRefetchValidator{}.Validate(context.Background(), Input{
			Value: value, Params: map[string]any{"test_id": id, "min_gap_seconds": gap},
		})
	}
	t.Run("fetched again", func(t *testing.T) {
		value := build(t, []any{get(0, 200)}, []any{get(0, 200), get(70, 200)})
		require.Equal(t, StatusPass, run(value, 60).Status)
	})
	t.Run("served from the Wallet's cache", func(t *testing.T) {
		value := build(t, []any{get(0, 200)}, []any{get(0, 200)})
		require.Equal(t, StatusFail, run(value, 0).Status)
	})
	t.Run("first credential never fetched", func(t *testing.T) {
		value := build(t, nil, nil)
		require.Equal(t, StatusFail, run(value, 0).Status)
	})
	t.Run("max-age had not expired", func(t *testing.T) {
		value := build(t, []any{get(0, 200)}, []any{get(0, 200), get(30, 200)})
		require.Equal(t, StatusBlocked, run(value, 60).Status)
	})
	t.Run("second credential serves its own documents", func(t *testing.T) {
		value := build(t, []any{get(0, 200)}, []any{get(0, 200), get(70, 200)})
		value["second"].(map[string]any)["issuer_session"].(map[string]any)["type_metadata"].(map[string]any)["reused_from"] = "other"
		require.Equal(t, StatusBlocked, run(value, 0).Status)
	})
	t.Run("second credential not stored", func(t *testing.T) {
		value := build(t, []any{get(0, 200)}, []any{get(0, 200), get(70, 200)})
		value["second"].(map[string]any)["wallet_screenshots"] = []any{}
		require.Equal(t, StatusBlocked, run(value, 0).Status)
	})
}

func TestOID4VCITypeMetadataRenderingCases(t *testing.T) {
	chain := map[string]bool{
		"WS_AP_MS_Metadata_068": true, "WS_AP_MS_Metadata_069": true, "WS_AP_MS_Metadata_099": true,
	}
	for _, id := range []string{
		"WS_AP_MS_Metadata_044a", "WS_AP_MS_Metadata_044b", "WS_AP_MS_Metadata_050", "WS_AP_MS_Metadata_051",
		"WS_AP_MS_Metadata_052", "WS_AP_MS_Metadata_053", "WS_AP_MS_Metadata_054", "WS_AP_MS_Metadata_058",
		"WS_AP_MS_Metadata_059", "WS_AP_MS_Metadata_061", "WS_AP_MS_Metadata_063", "WS_AP_MS_Metadata_065",
		"WS_AP_MS_Metadata_065a", "WS_AP_MS_Metadata_066", "WS_AP_MS_Metadata_067", "WS_AP_MS_Metadata_068",
		"WS_AP_MS_Metadata_069", "WS_AP_MS_Metadata_070", "WS_AP_MS_Metadata_076", "WS_AP_MS_Metadata_080",
		"WS_AP_MS_Metadata_087", "WS_AP_MS_Metadata_099",
	} {
		t.Run(id, func(t *testing.T) {
			fixture, err := typefixtures.Request(id)
			require.NoError(t, err)
			fetch, gets := "primary", []string{"base"}
			if chain[id] {
				fetch, gets = "chain", []string{"child", "base"}
			}
			value := fixtureEvidence(t, fixture, gets)
			input := Input{
				Value:  value,
				Params: map[string]any{"defect": "observe_doc", "test_id": id, "fetch": fetch},
			}
			result := OID4VCITypeMetadataValidator{}.Validate(context.Background(), input)
			require.Equal(t, StatusPass, result.Status, result.Message)
			value["session_requests"] = map[string]any{"requests": []any{}}
			result = OID4VCITypeMetadataValidator{}.Validate(context.Background(), input)
			require.Equal(t, StatusFail, result.Status, "no GET: "+result.Message)
		})
	}
}
