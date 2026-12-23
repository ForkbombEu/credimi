// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package validators

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOID4VCICredentialRequestEncryptionValidator(t *testing.T) {
	jwe := wsCompactJWE(`{"alg":"ECDH-ES","enc":"A256GCM"}`, "a2V5")
	build := func(required any, rawBody map[string]any) map[string]any {
		exchange := wsCredentialBodyExchange(rawBody, true)
		policy := map[string]any{}
		if required != nil {
			policy["encryption_required"] = required
		}
		exchange["issuer_metadata"].(map[string]any)["credential_request_encryption"] = policy
		return exchange
	}
	jsonBody := func(data string) map[string]any {
		return map[string]any{"content_type": "application/json", "text": data}
	}
	for _, tt := range []struct {
		name    string
		mode    string
		value   any
		status  Status
		message string
	}{
		{"required, encrypted", "required", build(true, map[string]any{"content_type": "application/jwt", "text": jwe}), StatusPass, ""},
		{"required, plain JSON", "required", build(true, jsonBody(`{"a":1}`)), StatusFail, "requires encryption"},
		{"required, malformed JWE", "required", build(true, map[string]any{"content_type": "application/jwt", "text": "a.b.c"}), StatusFail, "Shared_JWT_JWE_01"},
		{"required but issuer does not require", "required", build(false, jsonBody(`{"a":1}`)), StatusBlocked, "sets encryption_required to false"},
		{"optional, plain JSON", "optional", build(false, jsonBody(`{"a":1}`)), StatusPass, ""},
		{"optional, encrypted", "optional", build(false, map[string]any{"content_type": "application/jwt", "text": jwe}), StatusPass, ""},
		{"optional, response encryption requested in plain JSON", "optional", build(false, jsonBody(`{"credential_response_encryption":{}}`)), StatusFail, "credential_response_encryption"},
		{"optional, duplicate member", "optional", build(false, jsonBody(`{"a":1,"a":2}`)), StatusFail, "Shared_JSON_02"},
		{"optional, wrong media type", "optional", build(false, map[string]any{"content_type": "text/plain", "text": "{}"}), StatusFail, "expected application/json or application/jwt"},
		{"optional but issuer requires", "optional", build(true, jsonBody(`{"a":1}`)), StatusBlocked, "sets encryption_required to true"},
		{"policy not stated", "optional", build(nil, jsonBody(`{"a":1}`)), StatusBlocked, "states no credential_request_encryption"},
		{"no raw body", "optional", build(false, nil), StatusInconclusive, "raw_body"},
		{"no Credential Request", "optional", func() any {
			exchange := testExchange(nil)
			exchange["issuer_metadata"].(map[string]any)["credential_request_encryption"] = map[string]any{"encryption_required": false}
			return exchange
		}(), StatusFail, "no Credential Request"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			result := OID4VCICredentialRequestEncryptionValidator{}.Validate(
				context.Background(),
				Input{Value: tt.value, Params: map[string]any{"mode": tt.mode}},
			)
			require.Equal(t, tt.status, result.Status, result.Message)
			require.Contains(t, result.Message, tt.message)
		})
	}

	t.Run("mode is required", func(t *testing.T) {
		result := OID4VCICredentialRequestEncryptionValidator{}.Validate(
			context.Background(), Input{Value: testExchange(nil)},
		)
		require.Equal(t, StatusError, result.Status)
	})
}

func TestOID4VCIProofAlgInMetadataValidator(t *testing.T) {
	build := func(proofs map[string]any, algs []any) map[string]any {
		exchange := testExchange(nil)
		session := exchange["capture_session"].(map[string]any)
		session["credential_configuration_id"] = testSDJWTConfig
		if proofs != nil {
			session["raw"].(map[string]any)["credential_request_proofs"] = proofs
		}
		configuration := exchange["issuer_metadata"].(map[string]any)["credential_configurations_supported"].(map[string]any)[testSDJWTConfig].(map[string]any)
		if algs != nil {
			configuration["proof_types_supported"] = map[string]any{
				"jwt": map[string]any{"proof_signing_alg_values_supported": algs},
			}
		}
		return exchange
	}
	attested := func(alg string) map[string]any {
		return map[string]any{"jwt": []any{map[string]any{
			"header":          map[string]any{"alg": alg, "key_attestation": "a.b.c"},
			"key_attestation": map[string]any{"header": map[string]any{}},
		}}}
	}
	for _, tt := range []struct {
		name    string
		value   any
		status  Status
		message string
	}{
		{"advertised algorithm", build(attested("ES256"), []any{"ES256"}), StatusPass, ""},
		{"algorithm not advertised", build(attested("ES384"), []any{"ES256"}), StatusFail, `"ES384"`},
		{
			"attestation proof instead",
			build(map[string]any{"attestation": []any{map[string]any{}}}, []any{"ES256"}),
			StatusNotApplicable, "no jwt proof",
		},
		{"empty proofs", build(map[string]any{}, []any{"ES256"}), StatusBlocked, "recorded no Credential Request proof"},
		{"no proofs recorded", build(nil, []any{"ES256"}), StatusBlocked, "recorded no Credential Request proof"},
		{
			"jwt proof without key attestation",
			build(map[string]any{"jwt": []any{map[string]any{"header": map[string]any{"alg": "RS256"}}}}, []any{"ES256"}),
			StatusNotApplicable, "key attestation",
		},
		{"metadata states no algorithms", build(attested("ES256"), nil), StatusBlocked, "states no jwt proof_signing_alg_values_supported"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			result := OID4VCIProofAlgInMetadataValidator{}.Validate(
				context.Background(), Input{Value: tt.value},
			)
			require.Equal(t, tt.status, result.Status, result.Message)
			require.Contains(t, result.Message, tt.message)
		})
	}
}
