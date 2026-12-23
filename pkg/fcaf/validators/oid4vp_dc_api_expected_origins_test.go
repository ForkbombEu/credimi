// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package validators

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOID4VPDCAPIExpectedOriginsValidator(t *testing.T) {
	const origin = "https://capture.example"
	session := func(payload map[string]any, mutate func(map[string]any)) map[string]any {
		raw, err := json.Marshal(payload)
		require.NoError(t, err)
		compact := wsBase64(`{"alg":"ES256"}`) + "." + wsBase64(string(raw)) + ".c2ln"
		record := map[string]any{
			"dc_api": map[string]any{
				"expected_origin": origin,
				"request":         map[string]any{"data": map[string]any{"request": compact}},
			},
		}
		if mutate != nil {
			mutate(record)
		}
		return record
	}
	for _, tt := range []struct {
		name    string
		value   any
		min     int
		status  Status
		message string
	}{
		{"several origins, none matching", session(map[string]any{"expected_origins": []any{"https://a.example", "https://b.example"}}, nil), 2, StatusPass, ""},
		{"actual origin among the entries", session(map[string]any{"expected_origins": []any{"https://a.example", origin}}, nil), 2, StatusFail, "contains the actual origin"},
		{"too few entries", session(map[string]any{"expected_origins": []any{"https://a.example"}}, nil), 2, StatusFail, "expected at least 2"},
		{"no expected_origins", session(map[string]any{"client_id": "x"}, nil), 1, StatusFail, "0 entries"},
		{"no dc_api", map[string]any{"session_id": "s"}, 1, StatusFail, "no Digital Credentials API request"},
		{"no recorded origin", session(map[string]any{"expected_origins": []any{"https://a.example"}}, func(record map[string]any) {
			delete(record["dc_api"].(map[string]any), "expected_origin")
		}), 1, StatusFail, "no origin of the presentation page"},
		{"request is not a JWT", session(map[string]any{}, func(record map[string]any) {
			record["dc_api"].(map[string]any)["request"] = map[string]any{"data": map[string]any{"request": "not-a-jwt"}}
		}), 1, StatusFail, "not a JWT"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			result := OID4VPDCAPIExpectedOriginsValidator{}.Validate(
				context.Background(),
				Input{Value: tt.value, Params: map[string]any{"min_entries": tt.min}},
			)
			require.Equal(t, tt.status, result.Status, result.Message)
			require.Contains(t, result.Message, tt.message)
		})
	}
}
