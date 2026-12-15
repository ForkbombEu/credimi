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

func TestOID4VPRequestObjectMemberValidator(t *testing.T) {
	token := func(payload map[string]any) string {
		raw, err := json.Marshal(payload)
		require.NoError(t, err)
		return wsBase64(`{"alg":"ES256"}`) + "." + wsBase64(string(raw)) + ".c2ln"
	}
	request := token(map[string]any{
		"client_metadata": map[string]any{"vp_formats_supported": "dc+sd-jwt"},
		"dcql_query": map[string]any{"credentials": []any{
			map[string]any{"id": "pid", "require_cryptographic_holder_binding": false},
		}},
		"a/b": map[string]any{"c~d": 1},
	})
	for _, tt := range []struct {
		name    string
		value   any
		params  map[string]any
		status  Status
		message string
	}{
		{"member present", request, map[string]any{"pointer": "/client_metadata", "present": true}, StatusPass, ""},
		{"member absent as expected", request, map[string]any{"pointer": "/client_metadata/jwks", "present": false}, StatusPass, ""},
		{"member present but forbidden", request, map[string]any{"pointer": "/client_metadata/vp_formats_supported", "present": false}, StatusFail, "is present, expected absent"},
		{"type matches", request, map[string]any{"pointer": "/client_metadata/vp_formats_supported", "type": "string"}, StatusPass, ""},
		{"type differs", request, map[string]any{"pointer": "/client_metadata", "type": "string"}, StatusFail, "JSON object, expected string"},
		{"array index and boolean value", request, map[string]any{"pointer": "/dcql_query/credentials/0/require_cryptographic_holder_binding", "equals": false}, StatusPass, ""},
		{"value differs", request, map[string]any{"pointer": "/dcql_query/credentials/0/id", "equals": "other"}, StatusFail, "expected other"},
		{"escaped tokens", request, map[string]any{"pointer": "/a~1b/c~0d", "equals": 1}, StatusPass, ""},
		{"array index out of range", request, map[string]any{"pointer": "/dcql_query/credentials/3", "present": false}, StatusPass, ""},
		{"absent member has no type", request, map[string]any{"pointer": "/nope", "type": "object"}, StatusFail, "is absent"},
		{"not a JWT", "plain", map[string]any{"pointer": "/x", "present": true}, StatusFail, "not a compact JWT"},
		{"two expectations", request, map[string]any{"pointer": "/x", "present": true, "type": "string"}, StatusError, "exactly one"},
		{"pointer without slash", request, map[string]any{"pointer": "x", "present": true}, StatusError, "pointer"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			result := OID4VPRequestObjectMemberValidator{}.Validate(
				context.Background(), Input{Value: tt.value, Params: tt.params},
			)
			require.Equal(t, tt.status, result.Status, result.Message)
			require.Contains(t, result.Message, tt.message)
		})
	}
}
