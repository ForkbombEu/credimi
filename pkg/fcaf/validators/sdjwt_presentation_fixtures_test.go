// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package validators

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const testPIDVCT = "urn:eudi:pid:1"

// testSDJWT builds a PID SD-JWT presentation that discloses exactly the given
// claims, so a validator reading Claims sees them and nothing else.
func testSDJWT(t *testing.T, claims map[string]any) string {
	t.Helper()
	encode := func(value any) string {
		raw, err := json.Marshal(value)
		require.NoError(t, err)
		return base64.RawURLEncoding.EncodeToString(raw)
	}
	names := make([]string, 0, len(claims))
	for name := range claims {
		names = append(names, name)
	}
	sort.Strings(names)
	disclosures := make([]string, 0, len(names))
	digests := make([]any, 0, len(names))
	for _, name := range names {
		disclosure := encode([]any{"c2FsdA", name, claims[name]})
		digest := sha256.Sum256([]byte(disclosure))
		disclosures = append(disclosures, disclosure)
		digests = append(digests, base64.RawURLEncoding.EncodeToString(digest[:]))
	}
	token := encode(map[string]any{"alg": "ES256", "typ": "dc+sd-jwt"}) + "." +
		encode(map[string]any{"vct": testPIDVCT, "_sd": digests, "_sd_alg": "sha-256"}) + ".c2ln"
	for _, disclosure := range disclosures {
		token += "~" + disclosure
	}
	return token + "~"
}

func testPIDExchange(tokens ...string) map[string]any {
	entries := make([]any, 0, len(tokens))
	for _, token := range tokens {
		entries = append(entries, token)
	}
	return map[string]any{
		"authorization_request": map[string]any{
			"dcql_query": map[string]any{"credentials": []any{map[string]any{
				"id":     "pid",
				"format": "dc+sd-jwt",
				"meta":   map[string]any{"vct_values": []any{testPIDVCT}},
			}}},
		},
		"observed": map[string]any{"wallet_response": map[string]any{
			"value": map[string]any{"vp_token": map[string]any{"pid": entries}},
		}},
	}
}

// TestSDJWTClaimResolvesDecodedVPToken pins the evidence shape the capture
// pipeline binds: a decoded vp_token object rather than a compact token or a
// bare claims map.
func TestSDJWTClaimResolvesDecodedVPToken(t *testing.T) {
	token := testSDJWT(t, map[string]any{"given_name": "Mario"})
	vpToken := map[string]any{"pid": []any{token}}

	result := SDJWTClaimPresentValidator{}.Validate(context.Background(), Input{
		Value:  vpToken,
		Params: map[string]any{"claim": "given_name"},
	})
	require.Equal(t, StatusPass, result.Status, result.Message)

	missing := SDJWTClaimPresentValidator{}.Validate(context.Background(), Input{
		Value:  vpToken,
		Params: map[string]any{"claim": "family_name"},
	})
	require.Equal(t, StatusFail, missing.Status, missing.Message)
}

// TestSDJWTValidatorsReportRejectedPresentation pins that a presentation the
// parser rejects (here a disclosure repeated, as a wallet sent it) is reported
// with the parser's reason by claim, data-model and KB-JWT validators, instead
// of every claim being called missing, while absent evidence keeps the
// validator's own outcome.
func TestSDJWTValidatorsReportRejectedPresentation(t *testing.T) {
	token := testSDJWT(t, map[string]any{"address": map[string]any{"country": "IT"}})
	segments := strings.Split(strings.TrimSuffix(token, "~"), "~")
	require.Len(t, segments, 2)
	repeated := token + strings.Repeat(segments[1]+"~", 6)
	vpToken := map[string]any{"pid": []any{repeated}}
	const reason = `presented SD-JWT rejected: vp_token "pid"[0]: ` +
		`duplicate SD-JWT disclosure: disclosure for "address" repeated 7 times`

	tests := []struct {
		name        string
		validator   Validator
		params      map[string]any
		value       any
		wantMessage string
	}{
		{
			name:        "claim present",
			validator:   SDJWTClaimPresentValidator{},
			params:      map[string]any{"claim": "vct"},
			value:       vpToken,
			wantMessage: reason,
		},
		{
			name:        "pid vct",
			validator:   PIDSDJWTVCTValidator{},
			value:       vpToken,
			wantMessage: reason,
		},
		{
			name:        "claim absent",
			validator:   SDJWTClaimPresenceValidator{},
			params:      map[string]any{"claim": "nationality", "present": false},
			value:       vpToken,
			wantMessage: reason,
		},
		{
			name:        "data model object claim",
			validator:   SDJWTClaimObjectValidator{},
			params:      map[string]any{"claim": "address"},
			value:       vpToken,
			wantMessage: reason,
		},
		{
			name:        "data model string claim",
			validator:   SDJWTClaimNonEmptyUTF8StringValidator{},
			params:      map[string]any{"claim": "given_name"},
			value:       vpToken,
			wantMessage: reason,
		},
		{
			name:        "mandatory claims",
			validator:   PIDSDJWTMandatoryClaimsValidator{},
			params:      map[string]any{"required_elements": []string{"vct"}},
			value:       vpToken,
			wantMessage: reason,
		},
		{
			name:        "kb-jwt present",
			validator:   SDJWTKBJWTPresentValidator{},
			value:       vpToken,
			wantMessage: reason,
		},
		{
			name:        "compact string keeps the compact-token error",
			validator:   SDJWTClaimPresentValidator{},
			params:      map[string]any{"claim": "vct"},
			value:       repeated,
			wantMessage: `presented SD-JWT rejected: duplicate SD-JWT disclosure: disclosure for "address" repeated 7 times`,
		},
		{
			name:        "vp_token json string",
			validator:   SDJWTClaimPresentValidator{},
			params:      map[string]any{"claim": "vct"},
			value:       `{"pid":["` + repeated + `"]}`,
			wantMessage: reason,
		},
		{
			name:        "kb-jwt in a vp_token json string",
			validator:   SDJWTKBJWTPresentValidator{},
			value:       `{"pid":["` + repeated + `"]}`,
			wantMessage: reason,
		},
		{
			name:        "json string without a presentation is still missing",
			validator:   PIDSDJWTVCTValidator{},
			value:       `{"a":1}`,
			wantMessage: `claim "vct" is missing`,
		},
		{
			name:        "kb-jwt json string without a presentation is still missing",
			validator:   SDJWTKBJWTPresentValidator{},
			value:       `{"a":1}`,
			wantMessage: "SD-JWT presentation evidence is missing",
		},
		{
			name:        "absent evidence is still missing",
			validator:   PIDSDJWTVCTValidator{},
			value:       nil,
			wantMessage: `claim "vct" is missing`,
		},
		{
			name:        "absent kb-jwt evidence is still missing",
			validator:   SDJWTKBJWTPresentValidator{},
			value:       nil,
			wantMessage: "SD-JWT presentation evidence is missing",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			result := test.validator.Validate(context.Background(), Input{
				Value:  test.value,
				Params: test.params,
			})
			require.Equal(t, StatusFail, result.Status, result.Message)
			require.Equal(t, test.wantMessage, result.Message)
		})
	}
}

func TestSDJWTRejectionCapsWalletText(t *testing.T) {
	name := strings.Repeat("é", 10000)
	token := testSDJWT(t, map[string]any{name: "x"})
	segments := strings.Split(strings.TrimSuffix(token, "~"), "~")
	require.Len(t, segments, 2)
	repeated := token + segments[1] + "~"

	result := SDJWTClaimPresentValidator{}.Validate(context.Background(), Input{
		Value:  map[string]any{"pid": []any{repeated}},
		Params: map[string]any{"claim": "vct"},
	})
	require.Equal(t, StatusFail, result.Status)
	require.LessOrEqual(t, len(result.Message), 400, result.Message)
	require.Contains(t, result.Message, `…" repeated 2 times`)
}

func TestSDJWTRejectionKeepsRepeatCountForEscapedName(t *testing.T) {
	token := testSDJWT(t, map[string]any{strings.Repeat("\x00", 64): "x"})
	segments := strings.Split(strings.TrimSuffix(token, "~"), "~")
	require.Len(t, segments, 2)
	repeated := token + segments[1] + "~"

	result := SDJWTClaimPresentValidator{}.Validate(context.Background(), Input{
		Value:  map[string]any{"pid": []any{repeated}},
		Params: map[string]any{"claim": "vct"},
	})
	require.Equal(t, StatusFail, result.Status)
	require.True(t, strings.HasSuffix(result.Message, "repeated 2 times"), result.Message)
}

func TestSDJWTClaimPresenceReadsClaimsMapFirst(t *testing.T) {
	result := SDJWTClaimPresenceValidator{}.Validate(context.Background(), Input{
		Value:  map[string]any{"nationalities": []any{"IT"}},
		Params: map[string]any{"claim": "nationalities", "present": true},
	})
	require.Equal(t, StatusPass, result.Status, result.Message)
}

func TestDCQLMultipleFalseMode(t *testing.T) {
	token := testSDJWT(t, map[string]any{"document_number": "AA-1"})
	second := testSDJWT(t, map[string]any{"document_number": "BB-2"})

	exchange := func(multiple any, tokens ...string) map[string]any {
		record := testPIDExchange(tokens...)
		request, _ := record["authorization_request"].(map[string]any)
		query, _ := request["dcql_query"].(map[string]any)
		credentials, _ := query["credentials"].([]any)
		credential, _ := credentials[0].(map[string]any)
		credential["claims"] = []any{map[string]any{"path": []any{"document_number"}}}
		if multiple != nil {
			credential["multiple"] = multiple
		}
		return record
	}

	tests := []struct {
		name       string
		value      any
		wantStatus Status
	}{
		{
			name:       "explicit false with one presentation",
			value:      exchange(false, token),
			wantStatus: StatusPass,
		},
		{
			name:       "explicit false with two presentations",
			value:      exchange(false, token, second),
			wantStatus: StatusFail,
		},
		{
			name:       "multiple omitted",
			value:      exchange(nil, token),
			wantStatus: StatusFail,
		},
		{
			name:       "multiple set to true",
			value:      exchange(true, token),
			wantStatus: StatusFail,
		},
	}

	validator := DCQLResponseConstraintsValidator{}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			result := validator.Validate(context.Background(), Input{
				Value:  test.value,
				Params: map[string]any{"mode": "multiple_false"},
			})
			require.Equal(t, test.wantStatus, result.Status, result.Message)
		})
	}
}
