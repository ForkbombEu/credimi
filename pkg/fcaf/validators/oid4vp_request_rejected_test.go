// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package validators

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOID4VPRequestRejectedValidator(t *testing.T) {
	answered := func(raw map[string]any) map[string]any {
		session := retrievedSessionWithoutResponse(nil)
		session["events"] = captureEvents(eventRequestRetrieved, eventPresentationReceived)
		for name, value := range raw {
			session["raw"].(map[string]any)[name] = value
		}
		return session
	}
	encrypted := map[string]any{"presentation_response_http": map[string]any{
		"method": "POST", "body": "response=eyJhbGciOiJFQ0RILUVTIn0.a.b.c.d",
	}}
	walletError := func(code string) map[string]any {
		return answered(
			map[string]any{"presentation_response_decrypted": map[string]any{"error": code}},
		)
	}

	cases := []struct {
		name   string
		value  any
		params map[string]any
		want   Status
	}{
		{
			"retrieved and then silent",
			retrievedSessionWithoutResponse(nil),
			map[string]any{"no_response": true},
			StatusPass,
		},
		{
			"never retrieved is a harness gap",
			neverRetrievedSession(nil),
			map[string]any{"no_response": true},
			StatusBlocked,
		},
		{
			"never retrieved passes when the link alone is refusable",
			neverRetrievedSession(nil),
			map[string]any{"discontinue_before_retrieval": true},
			StatusPass,
		},
		{"presentation returned", retrievedSessionWithPresentation(nil, "pid"), nil, StatusFail},
		{
			"any response when none is allowed",
			walletError("invalid_request"),
			map[string]any{"no_response": true},
			StatusFail,
		},
		{
			"allowed error code",
			walletError("invalid_request"),
			map[string]any{"allowed_errors": []string{"invalid_request"}},
			StatusPass,
		},
		{
			"other error code",
			walletError("access_denied"),
			map[string]any{"allowed_errors": []string{"invalid_request"}},
			StatusFail,
		},
		{"any error when no codes are listed", walletError("access_denied"), nil, StatusPass},
		{
			"encrypted response",
			answered(encrypted),
			map[string]any{"no_encrypted_response": true},
			StatusFail,
		},
		{"encrypted response is fine when not forbidden", answered(encrypted), nil, StatusPass},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result := OID4VPRequestRejectedValidator{}.Validate(
				context.Background(),
				Input{Value: tc.value, Params: tc.params},
			)
			require.Equal(t, tc.want, result.Status, result.Message)
		})
	}
}
