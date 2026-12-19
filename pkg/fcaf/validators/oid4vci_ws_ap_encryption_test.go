// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package validators

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOID4VCICredentialRequestEncryptionAbsentValidator(t *testing.T) {
	exchange := func(mutate func(map[string]any)) map[string]any {
		value := testExchange(nil)
		mutate(value)
		return value
	}
	for _, tt := range []struct {
		name    string
		value   any
		status  Status
		message string
	}{
		{
			name:   "metadata without credential_request_encryption",
			value:  testExchange(nil),
			status: StatusPass,
		},
		{
			name: "metadata advertising credential_request_encryption",
			value: exchange(func(value map[string]any) {
				value["issuer_metadata"].(map[string]any)["credential_request_encryption"] = map[string]any{
					"encryption_required": false,
				}
			}),
			status:  StatusBlocked,
			message: "advertises credential_request_encryption",
		},
		{
			name: "metadata advertising credential_request_encryption null",
			value: exchange(func(value map[string]any) {
				value["issuer_metadata"].(map[string]any)["credential_request_encryption"] = nil
			}),
			status:  StatusBlocked,
			message: "advertises credential_request_encryption",
		},
		{
			name: "no issuer metadata",
			value: exchange(func(value map[string]any) {
				delete(value, "issuer_metadata")
			}),
			status:  StatusBlocked,
			message: "no issuer_metadata",
		},
		{
			name:    "not an issuance exchange",
			value:   map[string]any{},
			status:  StatusBlocked,
			message: "no capture_session",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			result := OID4VCICredentialRequestEncryptionAbsentValidator{}.Validate(
				context.Background(),
				Input{Value: tt.value},
			)
			require.Equal(t, tt.status, result.Status, result.Message)
			require.Contains(t, result.Message, tt.message)
		})
	}
}

func TestOID4VCINonceFromNonceEndpointRequiresMetadataEndpoint(t *testing.T) {
	proof := func(nonce string) map[string]any {
		return map[string]any{
			"request_id": "req-1",
			"at":         wsAPAnchor,
			"proofs":     float64(1),
			"jwt": []any{map[string]any{
				"compact": "a.b.c",
				"payload": map[string]any{"nonce": nonce},
			}},
		}
	}
	nonceRequest := func(path, nonce string) map[string]any {
		request := wsNonceRequest(wsAPAnchor, nonce)
		request["path"] = path
		request["response"].(map[string]any)["body"] = map[string]any{"c_nonce": nonce}
		return request
	}
	params := map[string]any{"proof_type": "jwt"}

	matched := wsNonceExchange(
		[]any{nonceRequest("/issuers/eu-pid-device-bound/nonce", "n-1")},
		proof("n-1"),
	)
	result := OID4VCINonceFromNonceEndpointValidator{}.Validate(
		context.Background(), Input{Value: matched, Params: params},
	)
	require.Equal(t, StatusPass, result.Status, result.Message)

	otherPath := wsNonceExchange(
		[]any{nonceRequest("/issuers/eu-pid-device-bound/other-nonce", "n-1")},
		proof("n-1"),
	)
	result = OID4VCINonceFromNonceEndpointValidator{}.Validate(
		context.Background(), Input{Value: otherPath, Params: params},
	)
	require.Equal(t, StatusFail, result.Status, result.Message)
	require.Contains(t, result.Message, "no Nonce Endpoint response preceding")

	missingMetadata := wsNonceExchange(
		[]any{nonceRequest("/issuers/eu-pid-device-bound/nonce", "n-1")},
		proof("n-1"),
	)
	delete(missingMetadata, "issuer_metadata")
	result = OID4VCINonceFromNonceEndpointValidator{}.Validate(
		context.Background(), Input{Value: missingMetadata, Params: params},
	)
	require.Equal(t, StatusBlocked, result.Status, result.Message)
	require.Contains(t, result.Message, "nonce_endpoint")
}
