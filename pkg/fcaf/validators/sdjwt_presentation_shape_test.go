// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package validators

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

const shapeKBJWT = "eyJ0eXAiOiJrYitqd3QiLCJhbGciOiJFUzI1NiJ9.eyJub25jZSI6Im4ifQ.c2ln"

// shapeToken builds an SD-JWT presentation: signed claims sit in the issuer
// payload, disclosed ones behind Disclosures. A nil disclosed map with
// selective=false writes no `_sd` at all.
func shapeToken(
	t *testing.T,
	signed map[string]any,
	disclosed map[string]any,
	selective, keyBinding bool,
) string {
	t.Helper()
	encode := func(value any) string {
		raw, err := json.Marshal(value)
		require.NoError(t, err)
		return base64.RawURLEncoding.EncodeToString(raw)
	}
	payload := map[string]any{"vct": testPIDVCT}
	for name, value := range signed {
		payload[name] = value
	}
	var disclosures []string
	if selective {
		digests := make([]any, 0, len(disclosed))
		for name, value := range disclosed {
			disclosure := encode([]any{"c2FsdA", name, value})
			digest := sha256.Sum256([]byte(disclosure))
			disclosures = append(disclosures, disclosure)
			digests = append(digests, base64.RawURLEncoding.EncodeToString(digest[:]))
		}
		payload["_sd"] = digests
		payload["_sd_alg"] = "sha-256"
	}
	token := encode(
		map[string]any{"alg": "ES256", "typ": "dc+sd-jwt"},
	) + "." + encode(
		payload,
	) + ".c2ln"
	for _, disclosure := range disclosures {
		token += "~" + disclosure
	}
	token += "~"
	if keyBinding {
		token += shapeKBJWT
	}
	return token
}

func TestSDJWTPresentationShape(t *testing.T) {
	const claim = "https://credimi.io/claims/test"
	tests := []struct {
		name   string
		token  string
		params map[string]any
		want   Status
	}{
		{
			name:  "only the requested claim is disclosed with its issued value",
			token: shapeToken(t, nil, map[string]any{claim: "sample"}, true, true),
			params: map[string]any{
				"disclosed_claims": []any{claim},
				"claim_values":     map[string]any{claim: "sample"},
			},
			want: StatusPass,
		},
		{
			name: "another Disclosure is fatal",
			token: shapeToken(
				t,
				nil,
				map[string]any{claim: "sample", "family_name": "Rossi"},
				true,
				true,
			),
			params: map[string]any{"disclosed_claims": []any{claim}},
			want:   StatusFail,
		},
		{
			name:   "no Disclosure at all fails an exact list",
			token:  shapeToken(t, nil, nil, true, true),
			params: map[string]any{"disclosed_claims": []any{claim}},
			want:   StatusFail,
		},
		{
			name:   "a changed value is fatal",
			token:  shapeToken(t, nil, map[string]any{claim: "tampered"}, true, true),
			params: map[string]any{"claim_values": map[string]any{claim: "sample"}},
			want:   StatusFail,
		},
		{
			name:   "a missing claim is fatal",
			token:  shapeToken(t, nil, map[string]any{"family_name": "Rossi"}, true, true),
			params: map[string]any{"claim_values": map[string]any{claim: "sample"}},
			want:   StatusFail,
		},
		{
			name:  "a credential without selective disclosure presents no digests",
			token: shapeToken(t, map[string]any{"family_name": "Rossi"}, nil, false, true),
			params: map[string]any{
				"selectively_disclosable": false,
				"claim_values":            map[string]any{"family_name": "Rossi"},
			},
			want: StatusPass,
		},
		{
			name: "a claim in the signed payload is clear",
			token: shapeToken(
				t,
				map[string]any{"attribute_A": "mandatory"},
				map[string]any{"other": 1},
				true,
				true,
			),
			params: map[string]any{
				"clear_claims": []any{"attribute_A"},
				"claim_values": map[string]any{"attribute_A": "mandatory"},
			},
			want: StatusPass,
		},
		{
			name: "a claim behind a Disclosure is not clear",
			token: shapeToken(
				t,
				nil,
				map[string]any{"attribute_A": "mandatory"},
				true,
				true,
			),
			params: map[string]any{"clear_claims": []any{"attribute_A"}},
			want:   StatusFail,
		},
		{
			name:   "a Disclosure contradicts a credential without selective disclosure",
			token:  shapeToken(t, nil, map[string]any{"family_name": "Rossi"}, true, true),
			params: map[string]any{"selectively_disclosable": false},
			want:   StatusFail,
		},
		{
			name: "an empty _sd array still contradicts it",
			token: shapeToken(
				t, map[string]any{"family_name": "Rossi"}, map[string]any{}, true, true,
			),
			params: map[string]any{"selectively_disclosable": false},
			want:   StatusFail,
		},
		{
			name: "a nested array digest contradicts it",
			token: shapeToken(
				t,
				map[string]any{"nationalities": []any{map[string]any{"...": "digest"}}},
				nil,
				false,
				true,
			),
			params: map[string]any{"selectively_disclosable": false},
			want:   StatusFail,
		},
		{
			name:   "an unbound presentation has no Key Binding JWT",
			token:  shapeToken(t, map[string]any{"family_name": "Rossi"}, nil, false, false),
			params: map[string]any{"key_binding": "absent"},
			want:   StatusPass,
		},
		{
			name:   "a Key Binding JWT fails an absent requirement",
			token:  shapeToken(t, map[string]any{"family_name": "Rossi"}, nil, false, true),
			params: map[string]any{"key_binding": "absent"},
			want:   StatusFail,
		},
		{
			name:   "no Key Binding JWT fails a present requirement",
			token:  shapeToken(t, map[string]any{"family_name": "Rossi"}, nil, false, false),
			params: map[string]any{"key_binding": "present"},
			want:   StatusFail,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			result := SDJWTPresentationShapeValidator{}.Validate(context.Background(), Input{
				Value:  map[string]any{"pid": []any{test.token}},
				Params: test.params,
			})
			require.Equal(t, test.want, result.Status, result.Message)
		})
	}
}

func TestSDJWTPresentationShapeNeedsAFactAndAPresentation(t *testing.T) {
	token := shapeToken(t, map[string]any{"family_name": "Rossi"}, nil, false, false)
	for name, test := range map[string]struct {
		value  any
		params map[string]any
		want   Status
	}{
		"no param":        {map[string]any{"pid": []any{token}}, map[string]any{}, StatusError},
		"bad key binding": {map[string]any{"pid": []any{token}}, map[string]any{"key_binding": "maybe"}, StatusError},
		"no presentation": {map[string]any{}, map[string]any{"key_binding": "absent"}, StatusFail},
	} {
		t.Run(name, func(t *testing.T) {
			result := SDJWTPresentationShapeValidator{}.Validate(
				context.Background(), Input{Value: test.value, Params: test.params},
			)
			require.Equal(t, test.want, result.Status, result.Message)
		})
	}
}
