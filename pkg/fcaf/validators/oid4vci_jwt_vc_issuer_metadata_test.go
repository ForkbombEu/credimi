// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package validators

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const jwtIssuerBase = "https://capture.example"

func jwtDoc(url string, status int, body any) map[string]any {
	text, _ := json.Marshal(body)
	if body == "" {
		text = nil
	}
	return map[string]any{
		"url":          url,
		"status":       float64(status),
		"content_type": "application/json",
		"body":         string(text),
	}
}

// jwtIssuerEvidence builds a default issuance; modify edits it into one case.
func jwtIssuerCase(
	iss string,
	modify func(session, metadata map[string]any, documents map[string]any, requests *[]any),
) map[string]any {
	host := strings.TrimSuffix(strings.TrimSuffix(iss, "/"), "/jwt-vc-issuers/123")
	wellKnown := host + "/.well-known/jwt-vc-issuer/jwt-vc-issuers/123"
	documents := map[string]any{
		"metadata": jwtDoc(wellKnown, 200, map[string]any{
			"issuer": iss,
			"jwks":   map[string]any{"keys": []any{map[string]any{"kid": "issuer-key"}}},
		}),
	}
	metadata := map[string]any{
		"iss": iss, "well_known_url": wellKnown, "signing_key": "issuer", "kid": "match",
		"kid_header": "issuer-key", "documents": documents,
	}
	session := map[string]any{
		"status":                 "credential_issued",
		"jwt_vc_issuer_metadata": metadata,
		"events": []any{
			map[string]any{
				"type":   "credential_resigned",
				"detail": map[string]any{"credentials": float64(1)},
			},
		},
	}
	requests := []any{
		jwtLedgerEntry(
			"/.well-known/jwt-vc-issuer/jwt-vc-issuers/123",
			200,
			"2026-12-18T10:00:00Z",
		),
	}
	if modify != nil {
		modify(session, metadata, documents, &requests)
	}
	return map[string]any{
		"issuer_session":     session,
		"session_requests":   map[string]any{"requests": requests},
		"wallet_screenshots": []any{"https://capture.example/step_credential_added_x1.png"},
	}
}

func jwtLedgerEntry(path string, status int, at string) map[string]any {
	return map[string]any{
		"method": "GET", "path": path, "at": at,
		"response": map[string]any{"status": float64(status), "content_type": "application/json"},
	}
}

func TestOID4VCIJWTVCIssuerMetadata(t *testing.T) {
	jwksURI := jwtIssuerBase + "/jwt-vc-issuers/123/jwks"
	deliveredViaURI := func(keys []any) func(map[string]any, map[string]any, map[string]any, *[]any) {
		return func(_, _ map[string]any, documents map[string]any, requests *[]any) {
			documents["metadata"] = jwtDoc(
				jwtIssuerBase+"/.well-known/jwt-vc-issuer/jwt-vc-issuers/123",
				200,
				map[string]any{
					"issuer":   jwtIssuerBase + "/jwt-vc-issuers/123",
					"jwks_uri": jwksURI,
				},
			)
			documents["jwks"] = jwtDoc(jwksURI, 200, map[string]any{"keys": keys})
			*requests = append(
				*requests,
				jwtLedgerEntry("/jwt-vc-issuers/123/jwks", 200, "2026-12-18T10:00:01Z"),
			)
		}
	}
	setMetadata := func(body map[string]any, status int) func(map[string]any, map[string]any, map[string]any, *[]any) {
		return func(_, _ map[string]any, documents map[string]any, requests *[]any) {
			documents["metadata"] = jwtDoc(
				jwtIssuerBase+"/.well-known/jwt-vc-issuer/jwt-vc-issuers/123",
				status,
				body,
			)
			if status == 204 {
				documents["metadata"].(map[string]any)["body"] = ""
				(*requests)[0].(map[string]any)["response"] = map[string]any{"status": float64(204)}
			}
		}
	}
	plainISS := jwtIssuerBase + "/jwt-vc-issuers/123"
	portISS := "https://capture.example:8443/jwt-vc-issuers/123"
	tests := []struct {
		name, caseID string
		iss          string
		modify       func(session, metadata map[string]any, documents map[string]any, requests *[]any)
		want         Status
	}{
		{"default issuance", "well_known", plainISS, nil, StatusPass},
		{"trailing slash", "trailing_slash", plainISS + "/", nil, StatusPass},
		{"trailing slash absent", "trailing_slash", plainISS, nil, StatusBlocked},
		{
			"jwks_uri order",
			"jwks_uri",
			plainISS,
			deliveredViaURI([]any{map[string]any{"kid": "issuer-key"}}),
			StatusPass,
		},
		{
			"jwks_uri second fetch missing",
			"jwks_uri",
			plainISS,
			func(s, m, d map[string]any, r *[]any) {
				deliveredViaURI([]any{map[string]any{"kid": "issuer-key"}})(s, m, d, r)
				*r = (*r)[:1]
			},
			StatusFail,
		},
		{
			"wallet appended the path",
			"well_known",
			plainISS,
			func(_, _, _ map[string]any, r *[]any) {
				(*r)[0] = jwtLedgerEntry(
					"/jwt-vc-issuers/123/.well-known/jwt-vc-issuer",
					404,
					"2026-12-18T10:00:00Z",
				)
			},
			StatusFail,
		},
		{
			"no request",
			"well_known",
			plainISS,
			func(_, _, _ map[string]any, r *[]any) { *r = nil },
			StatusFail,
		},
		{"no matching key", "no_matching_key", portISS, setMetadata(map[string]any{
			"issuer": portISS,
			"jwks":   map[string]any{"keys": []any{map[string]any{"kid": "other"}}},
		}, 200), StatusPass},
		{"no matching key without a port", "no_matching_key", plainISS, setMetadata(map[string]any{
			"issuer": plainISS,
			"jwks":   map[string]any{"keys": []any{map[string]any{"kid": "other"}}},
		}, 200), StatusBlocked},
		{"signing key is published", "no_matching_key", portISS, nil, StatusBlocked},
		{"issuer mismatch", "issuer_mismatch", plainISS, setMetadata(map[string]any{
			"issuer": "https://other.example.test",
			"jwks":   map[string]any{"keys": []any{map[string]any{"kid": "issuer-key"}}},
		}, 200), StatusPass},
		{
			"issuer mismatch with a missing key",
			"issuer_mismatch",
			plainISS,
			setMetadata(map[string]any{
				"issuer": "https://other.example.test", "jwks": map[string]any{"keys": []any{}},
			}, 200),
			StatusBlocked,
		},
		{
			"bad signature",
			"bad_signature",
			plainISS,
			func(s, m, _ map[string]any, _ *[]any) { m["signing_key"] = "unrelated" },
			StatusPass,
		},
		{"bad signature with the right key", "bad_signature", plainISS, nil, StatusBlocked},
		{
			"no key source",
			"no_key_source",
			plainISS,
			setMetadata(map[string]any{"issuer": plainISS}, 200),
			StatusPass,
		},
		{"key source present", "no_key_source", plainISS, nil, StatusBlocked},
		{
			"unrelated jwks_uri",
			"unrelated_jwks_uri",
			plainISS,
			deliveredViaURI([]any{}),
			StatusPass,
		},
		{
			"jwks_uri with signing key",
			"unrelated_jwks_uri",
			plainISS,
			deliveredViaURI([]any{map[string]any{"kid": "issuer-key"}}),
			StatusBlocked,
		},
		{"204 without content", "no_content", plainISS, setMetadata(nil, 204), StatusPass},
		{"200 instead of 204", "no_content", plainISS, nil, StatusBlocked},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			value := jwtIssuerCase(tc.iss, tc.modify)
			if tc.caseID != "well_known" && tc.caseID != "trailing_slash" &&
				tc.caseID != "jwks_uri" {
				value["control"] = jwtIssuerCase(plainISS, nil)
			}
			result := OID4VCIJWTVCIssuerMetadataValidator{}.Validate(context.Background(), Input{
				Value: value, Params: map[string]any{"case": tc.caseID},
			})
			require.Equal(t, tc.want, result.Status, result.Message)
		})
	}
	t.Run("rejection without a stored control", func(t *testing.T) {
		value := jwtIssuerCase(plainISS, setMetadata(map[string]any{"issuer": plainISS}, 200))
		control := jwtIssuerCase(plainISS, nil)
		control["wallet_screenshots"] = []any{}
		value["control"] = control
		result := OID4VCIJWTVCIssuerMetadataValidator{}.Validate(context.Background(), Input{
			Value: value, Params: map[string]any{"case": "no_key_source"},
		})
		require.Equal(t, StatusBlocked, result.Status, result.Message)
	})
	t.Run("acceptance without the stored screenshot", func(t *testing.T) {
		value := jwtIssuerCase(plainISS, nil)
		value["wallet_screenshots"] = []any{}
		result := OID4VCIJWTVCIssuerMetadataValidator{}.Validate(context.Background(), Input{
			Value: value, Params: map[string]any{"case": "well_known"},
		})
		require.Equal(t, StatusBlocked, result.Status, result.Message)
	})
}
