// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package validators

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOID4VCIProofTypeUsedValidator(t *testing.T) {
	jwtProof := func(payload map[string]any) []any {
		return []any{map[string]any{
			"header":          map[string]any{"alg": "ES256", "key_attestation": "a.b.c"},
			"key_attestation": map[string]any{"header": map[string]any{}},
			"payload":         payload,
		}}
	}
	attestedJWT := jwtProof(map[string]any{"nonce": "n-1"})
	attestation := []any{map[string]any{"payload": map[string]any{"nonce": "n-1"}}}
	build := func(types map[string]any, proofs map[string]any) map[string]any {
		exchange := testExchange([]any{wsNonceRequest(wsAPAnchor, "n-1")})
		session := exchange["capture_session"].(map[string]any)
		session["credential_configuration_id"] = testSDJWTConfig
		if proofs != nil {
			proofs["at"] = wsAPAnchor
			session["raw"].(map[string]any)["credential_request_proofs"] = proofs
		}
		configuration := exchange["issuer_metadata"].(map[string]any)["credential_configurations_supported"].(map[string]any)[testSDJWTConfig].(map[string]any)
		if types != nil {
			configuration["proof_types_supported"] = types
		}
		return exchange
	}
	withControl := func(exchange map[string]any, types map[string]any) map[string]any {
		exchange["profile_control"] = map[string]any{
			"raw": map[string]any{"credential_request_proofs": types},
		}
		return exchange
	}
	required := map[string]any{"key_attestations_required": map[string]any{}}
	both := map[string]any{"jwt": required, "attestation": required}
	onlyJWT := map[string]any{"jwt": required}
	for _, tt := range []struct {
		name    string
		value   any
		params  map[string]any
		status  Status
		message string
	}{
		{"jwt used when both are advertised", build(both, map[string]any{"jwt": attestedJWT}), map[string]any{"type": "jwt", "metadata": "both"}, StatusPass, ""},
		{"attestation used, source expects jwt", build(both, map[string]any{"attestation": attestation}), map[string]any{"type": "jwt", "metadata": "both"}, StatusNotApplicable, "uses jwt"},
		{"attestation used when both are advertised", build(both, map[string]any{"attestation": attestation}), map[string]any{"type": "attestation", "metadata": "both"}, StatusPass, ""},
		{"proof without a nonce", build(both, map[string]any{"jwt": jwtProof(map[string]any{})}), map[string]any{"type": "jwt", "metadata": "both"}, StatusFail, "carries no nonce"},
		{"proof with a nonce the Nonce Endpoint never returned", build(both, map[string]any{"jwt": jwtProof(map[string]any{"nonce": "stale"})}), map[string]any{"type": "jwt", "metadata": "both"}, StatusFail, "not the c_nonce"},
		{"jwt only, jwt used", withControl(build(onlyJWT, map[string]any{"jwt": attestedJWT}), map[string]any{"jwt": attestedJWT}), map[string]any{"type": "jwt", "metadata": "only"}, StatusPass, ""},
		{"jwt only, attestation Wallet aborts", withControl(build(onlyJWT, nil), map[string]any{"attestation": attestation}), map[string]any{"type": "jwt", "metadata": "only"}, StatusNotApplicable, "uses the jwt proof type"},
		{"jwt only, control records no proof", withControl(build(onlyJWT, nil), nil), map[string]any{"type": "jwt", "metadata": "only"}, StatusBlocked, "profile is unknown"},
		{"jwt only, no control", build(onlyJWT, nil), map[string]any{"type": "jwt", "metadata": "only"}, StatusBlocked, "no profile_control"},
		{"jwt proof without key attestation", build(both, map[string]any{"jwt": []any{map[string]any{"header": map[string]any{"alg": "ES256"}}}}), map[string]any{"type": "jwt", "metadata": "both"}, StatusFail, "no key attestation"},
		{"both proof types sent", build(both, map[string]any{"jwt": attestedJWT, "attestation": attestation}), map[string]any{"type": "jwt", "metadata": "both"}, StatusFail, "both"},
		{"metadata advertises both, source expects only", build(both, map[string]any{"jwt": attestedJWT}), map[string]any{"type": "jwt", "metadata": "only"}, StatusBlocked, "applies when it advertises [jwt]"},
		{"metadata advertises one, source expects both", build(onlyJWT, map[string]any{"jwt": attestedJWT}), map[string]any{"type": "jwt", "metadata": "both"}, StatusBlocked, "proof types [jwt]"},
		{"advertised type without key_attestations_required", build(map[string]any{"jwt": map[string]any{}}, nil), map[string]any{"type": "jwt", "metadata": "only"}, StatusBlocked, "key_attestations_required"},
		{"metadata states no proof types", build(nil, nil), map[string]any{"type": "jwt", "metadata": "both"}, StatusBlocked, "states no proof_types_supported"},
		{"no proofs recorded", build(both, nil), map[string]any{"type": "jwt", "metadata": "both"}, StatusFail, "no Credential Request proofs"},
		{"bad params", build(both, nil), map[string]any{"type": "di_vp", "metadata": "both"}, StatusError, "type must be"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			result := OID4VCIProofTypeUsedValidator{}.Validate(
				context.Background(), Input{Value: tt.value, Params: tt.params},
			)
			require.Equal(t, tt.status, result.Status, result.Message)
			require.Contains(t, result.Message, tt.message)
		})
	}
}
