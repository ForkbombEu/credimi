// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package validators

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestHTTPResponseMediaTypeValidator(t *testing.T) {
	validator := HTTPResponseMediaTypeValidator{}
	for _, tt := range []struct {
		name   string
		value  any
		params map[string]any
		status Status
	}{
		{"case insensitive string header", map[string]any{"headers": map[string]any{"content-type": "application/oauth-authz-req+jwt; charset=utf-8"}}, map[string]any{"media_type": "application/oauth-authz-req+jwt"}, StatusPass},
		{"string array header", map[string]any{"headers": map[string]any{"Content-Type": []any{"application/oauth-authz-req+jwt"}}}, map[string]any{"media_type": "application/oauth-authz-req+jwt"}, StatusPass},
		{"wrong media type", map[string]any{"headers": map[string]any{"Content-Type": "application/json"}}, map[string]any{"media_type": "application/oauth-authz-req+jwt"}, StatusFail},
		{"missing header", map[string]any{"headers": map[string]any{}}, map[string]any{"media_type": "application/oauth-authz-req+jwt"}, StatusFail},
		{"missing parameter", map[string]any{"headers": map[string]any{}}, nil, StatusError},
	} {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(
				t,
				tt.status,
				validator.Validate(
					context.Background(),
					Input{Value: tt.value, Params: tt.params},
				).Status,
			)
		})
	}
}

func TestOID4VPPresentationResponseHTTPValidator(t *testing.T) {
	validator := OID4VPPresentationResponseHTTPValidator{}
	valid := testPresentationSession(
		"application/x-www-form-urlencoded; charset=utf-8",
		"response=compact",
	)
	invalidUTF8 := testPresentationSession("application/x-www-form-urlencoded", "response=%FF")
	for _, tt := range []struct {
		name   string
		value  any
		params map[string]any
		status Status
	}{
		{"method", valid, map[string]any{"method": "POST"}, StatusPass},
		{"media type and response", valid, map[string]any{"media_type": "application/x-www-form-urlencoded", "require_response_parameter": true}, StatusPass},
		{"response only", valid, map[string]any{"response_only": true, "require_response_parameter": true}, StatusPass},
		{"extra form key", testPresentationSession("application/x-www-form-urlencoded", "response=compact&state=x"), map[string]any{"response_only": true}, StatusFail},
		{"duplicate response", testPresentationSession("application/x-www-form-urlencoded", "response=a&response=b"), map[string]any{"require_response_parameter": true}, StatusFail},
		{"wrong method", valid, map[string]any{"method": "GET"}, StatusFail},
		{"invalid UTF8", invalidUTF8, map[string]any{"form_utf8": true}, StatusFail},
		{"missing raw capture", map[string]any{"raw": map[string]any{}}, map[string]any{"method": "POST"}, StatusFail},
		{"no check", valid, nil, StatusError},
	} {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(
				t,
				tt.status,
				validator.Validate(
					context.Background(),
					Input{Value: tt.value, Params: tt.params},
				).Status,
			)
		})
	}
}

func TestOID4VPResponseEncryptionValidator(t *testing.T) {
	validator := OID4VPResponseEncryptionValidator{}
	jwks := map[string]any{"keys": []any{map[string]any{"kid": "generated-kid", "kty": "EC"}}}
	request := testSignedRequest(t, map[string]any{"jwks": jwks})
	jwe := testCompactJWE(t, map[string]any{"kid": "generated-kid", "enc": "A128GCM"})
	valid := map[string]any{
		"request_object":             request,
		"presentation_response_http": map[string]any{"body": "response=" + jwe},
	}
	replacementRequest := testSignedRequest(
		t,
		map[string]any{"jwks": jwks, "authorization_encrypted_response_enc": "A256GCM"},
	)
	replacement := map[string]any{
		"request_object": replacementRequest,
		"presentation_response_http": map[string]any{
			"body": "response=" + testCompactJWE(
				t,
				map[string]any{"kid": "generated-kid", "enc": "A256GCM"},
			),
		},
		"generated_jwks": jwks,
	}
	advertisedRequest := testSignedRequest(t, map[string]any{
		"jwks": jwks,
		"encrypted_response_enc_values_supported": []any{"A128GCM", "A256GCM"},
	})
	advertised := map[string]any{
		"request_object": advertisedRequest,
		"presentation_response_http": map[string]any{
			"body": "response=" + testCompactJWE(
				t,
				map[string]any{"kid": "generated-kid", "enc": "A256GCM"},
			),
		},
	}
	restrictedRequest := testSignedRequest(t, map[string]any{
		"jwks": jwks,
		"encrypted_response_enc_values_supported": []any{"A128GCM"},
	})
	restricted := map[string]any{
		"request_object": restrictedRequest,
		"presentation_response_http": map[string]any{
			"body": "response=" + testCompactJWE(
				t,
				map[string]any{"kid": "generated-kid", "enc": "A128GCM"},
			),
		},
	}
	algKeyRequest := testSignedRequest(t, map[string]any{"jwks": map[string]any{"keys": []any{
		map[string]any{"kid": "generated-kid", "kty": "EC", "alg": "ECDH-ES"},
	}}})
	algResponse := func(alg string) map[string]any {
		return map[string]any{
			"request_object": algKeyRequest,
			"presentation_response_http": map[string]any{
				"body": "response=" + testCompactJWE(
					t,
					map[string]any{"kid": "generated-kid", "alg": alg, "enc": "A128GCM"},
				),
			},
		}
	}
	noAlgKeyRequest := testSignedRequest(t, map[string]any{"jwks": map[string]any{"keys": []any{
		map[string]any{"kid": "generated-kid", "kty": "EC"},
	}}})
	noAlgKey := map[string]any{
		"request_object": noAlgKeyRequest,
		"presentation_response_http": map[string]any{
			"body": "response=" + testCompactJWE(
				t,
				map[string]any{"kid": "generated-kid", "alg": "ECDH-ES", "enc": "A128GCM"},
			),
		},
	}
	for _, tt := range []struct {
		name   string
		value  any
		params map[string]any
		status Status
	}{
		{"metadata kid", valid, map[string]any{"match_metadata_kid": true}, StatusPass},
		{"metadata alg matches selected key", algResponse("ECDH-ES"), map[string]any{"match_metadata_alg": true}, StatusPass},
		{"metadata alg differs from header", algResponse("ECDH-ES+A128KW"), map[string]any{"match_metadata_alg": true}, StatusFail},
		{"header alg missing", valid, map[string]any{"match_metadata_alg": true}, StatusFail},
		{"metadata selected key alg missing", noAlgKey, map[string]any{"match_metadata_alg": true}, StatusFail},
		{"default encryption", valid, map[string]any{"expected_enc": "A128GCM", "metadata_enc_absent": true}, StatusPass},
		{"advertised enc values are not absent", restricted, map[string]any{"expected_enc": "A128GCM", "metadata_enc_absent": true}, StatusFail},
		{"compact JWE only", valid, map[string]any{"require_compact_jwe": true}, StatusPass},
		{"compact JWE required but form holds a plain value", map[string]any{"request_object": request, "presentation_response_http": map[string]any{"body": "response=not-a-jwe"}}, map[string]any{"require_compact_jwe": true}, StatusFail},
		{"replacement metadata", replacement, map[string]any{"expected_enc": "A256GCM", "metadata_enc": "A256GCM", "preserve_generated_jwks": true}, StatusPass},
		{"unknown kid", map[string]any{"request_object": request, "presentation_response_http": map[string]any{"body": "response=" + testCompactJWE(t, map[string]any{"kid": "unknown", "enc": "A128GCM"})}}, map[string]any{"match_metadata_kid": true}, StatusFail},
		{"wrong encryption", valid, map[string]any{"expected_enc": "A256GCM"}, StatusFail},
		{"excluded enc is out of profile", valid, map[string]any{"expected_enc": "A256GCM", "not_applicable_enc": "A128GCM"}, StatusNotApplicable},
		{"excluded enc not used", valid, map[string]any{"expected_enc": "A128GCM", "not_applicable_enc": "A256GCM"}, StatusPass},
		{"explicit encryption when absent", valid, map[string]any{"metadata_enc": "A256GCM"}, StatusFail},
		{"mismatched generated JWK", map[string]any{"request_object": replacementRequest, "presentation_response_http": replacement["presentation_response_http"], "generated_jwks": map[string]any{"keys": []any{}}}, map[string]any{"preserve_generated_jwks": true}, StatusFail},
		{"missing raw evidence", map[string]any{"request_object": request}, map[string]any{"expected_enc": "A128GCM"}, StatusFail},
		{"non compact response", map[string]any{"request_object": request, "presentation_response_http": map[string]any{"body": "response=not-a-jwe"}}, map[string]any{"expected_enc": "A128GCM"}, StatusFail},
		{"malformed protected header", map[string]any{"request_object": request, "presentation_response_http": map[string]any{"body": "response=%%%.a.b.c.d"}}, map[string]any{"expected_enc": "A128GCM"}, StatusFail},
		{"contradictory metadata checks", valid, map[string]any{"metadata_enc": "A128GCM", "metadata_enc_absent": true}, StatusError},
		{"no check", valid, nil, StatusError},
		{"advertised enc values", advertised, map[string]any{"metadata_enc_values_supported": []any{"A128GCM", "A256GCM"}, "expected_enc": "A256GCM"}, StatusPass},
		{"unadvertised enc value", advertised, map[string]any{"metadata_enc_values_supported": []any{"A192GCM"}}, StatusFail},
		{"advertised enc values missing", valid, map[string]any{"metadata_enc_values_supported": []any{"A128GCM"}}, StatusFail},
		{"exclusive advertised enc value", restricted, map[string]any{"metadata_enc_values_supported": []any{"A128GCM"}, "metadata_enc_values_exclusive": true, "expected_enc": "A128GCM"}, StatusPass},
		{"exclusive check rejects extra advertised values", advertised, map[string]any{"metadata_enc_values_supported": []any{"A128GCM"}, "metadata_enc_values_exclusive": true}, StatusFail},
		{"exclusive check without values", advertised, map[string]any{"metadata_enc_values_exclusive": true}, StatusError},
	} {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(
				t,
				tt.status,
				validator.Validate(
					context.Background(),
					Input{Value: tt.value, Params: tt.params},
				).Status,
			)
		})
	}
}

func testPresentationSession(contentType, body string) map[string]any {
	return map[string]any{
		"raw": map[string]any{
			"presentation_response_http": map[string]any{
				"method":  "POST",
				"headers": map[string]any{"Content-Type": contentType},
				"body":    body,
			},
		},
	}
}

func testSignedRequest(t *testing.T, metadata map[string]any) string {
	t.Helper()
	payload, err := json.Marshal(map[string]any{"client_metadata": metadata})
	require.NoError(t, err)
	return "header." + base64.RawURLEncoding.EncodeToString(payload) + ".signature"
}
