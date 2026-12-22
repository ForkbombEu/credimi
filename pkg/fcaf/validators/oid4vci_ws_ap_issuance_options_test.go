// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package validators

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
)

func deliveredSession(extra map[string]any, events ...any) map[string]any {
	session := map[string]any{"status": "credential_issued", "events": events}
	for key, value := range extra {
		session[key] = value
	}
	return session
}

func sessionEvent(eventType string, detail map[string]any) map[string]any {
	return map[string]any{"at": "2026-12-18T10:00:00.000Z", "type": eventType, "detail": detail}
}

func TestOID4VCICredentialDeliveredValidator(t *testing.T) {
	mutation := map[string]any{"credential_mutation": map[string]any{"defect": "alg_none"}}
	applied := sessionEvent("credential_mutation_applied", map[string]any{
		"defect": "alg_none", "credentials_mutated": float64(1),
	})
	resigned := sessionEvent("credential_resigned", map[string]any{
		"credentials": float64(1), "claim_edits": "sd-jwt-core",
	})

	for _, tt := range []struct {
		name    string
		value   any
		params  map[string]any
		status  Status
		message string
	}{
		{
			name:   "defect applied to a delivered credential",
			value:  deliveredSession(mutation, applied),
			params: map[string]any{"defect": "alg_none"},
			status: StatusPass,
		},
		{
			name:   "issuer session is read from a fixture entry",
			value:  map[string]any{"issuer_session": deliveredSession(mutation, applied)},
			params: map[string]any{"defect": "alg_none"},
			status: StatusPass,
		},
		{
			name:    "credential never delivered",
			value:   map[string]any{"status": "created"},
			params:  map[string]any{"defect": "alg_none"},
			status:  StatusBlocked,
			message: "never delivered",
		},
		{
			name:    "deployment ignored the option",
			value:   deliveredSession(nil, applied),
			params:  map[string]any{"defect": "alg_none"},
			status:  StatusBlocked,
			message: "does not echo credential_mutation",
		},
		{
			name:    "another defect was set",
			value:   deliveredSession(mutation, applied),
			params:  map[string]any{"defect": "drop_signature"},
			status:  StatusBlocked,
			message: `"alg_none", the test sets "drop_signature"`,
		},
		{
			name: "defect mutated no credential",
			value: deliveredSession(mutation, sessionEvent("credential_mutation_applied", map[string]any{
				"defect": "alg_none", "credentials_mutated": float64(0),
			})),
			params:  map[string]any{"defect": "alg_none"},
			status:  StatusBlocked,
			message: "credentials_mutated >= 1",
		},
		{
			name: "signing chain applied",
			value: deliveredSession(
				map[string]any{"signing_chain": map[string]any{"variant": "self_signed"}},
				sessionEvent("credential_resigned", map[string]any{"credentials": float64(1)}),
			),
			params: map[string]any{"signing_chain": "self_signed"},
			status: StatusPass,
		},
		{
			name: "signing chain not applied",
			value: deliveredSession(
				map[string]any{"signing_chain": map[string]any{"variant": "self_signed"}},
			),
			params:  map[string]any{"signing_chain": "self_signed"},
			status:  StatusBlocked,
			message: "credential_resigned",
		},
		{
			name: "claim edits re-signed with sd-jwt-core",
			value: deliveredSession(
				map[string]any{"claim_edits": map[string]any{"omit": []any{"vct"}}}, resigned,
			),
			params: map[string]any{"claim_edits": true, "resigned": true},
			status: StatusPass,
		},
		{
			name: "claim edits Credo signed itself are not a re-signing",
			value: deliveredSession(
				map[string]any{"claim_edits": map[string]any{"set": []any{}}},
			),
			params:  map[string]any{"claim_edits": true, "resigned": true},
			status:  StatusBlocked,
			message: "@sd-jwt/core",
		},
		{
			name: "control stored",
			value: map[string]any{
				"issuer_session": deliveredSession(mutation, applied),
				"control": map[string]any{
					"issuer_session":     deliveredSession(nil),
					"wallet_screenshots": []any{"https://example.test/run/obtain_credential_added_x1.png"},
				},
			},
			params: map[string]any{"defect": "alg_none", "control_screenshot": "credential-added"},
			status: StatusPass,
		},
		{
			name: "control refused",
			value: map[string]any{
				"issuer_session": deliveredSession(mutation, applied),
				"control": map[string]any{
					"issuer_session":     deliveredSession(nil),
					"wallet_screenshots": []any{"https://example.test/run/obtain_offer_x1.png"},
				},
			},
			params:  map[string]any{"defect": "alg_none", "control_screenshot": "credential-added"},
			status:  StatusBlocked,
			message: "refusal of the defective one proves nothing",
		},
		{
			name:    "control missing",
			value:   map[string]any{"issuer_session": deliveredSession(mutation, applied)},
			params:  map[string]any{"defect": "alg_none", "control_screenshot": "credential-added"},
			status:  StatusBlocked,
			message: "no control issuance",
		},
		{
			name:    "claim edits not echoed",
			value:   deliveredSession(nil),
			params:  map[string]any{"claim_edits": true},
			status:  StatusBlocked,
			message: "does not echo claim_edits",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			result := OID4VCICredentialDeliveredValidator{}.Validate(
				context.Background(), Input{Value: tt.value, Params: tt.params},
			)
			assert.Equal(t, tt.status, result.Status, result.Message)
			assert.Contains(t, result.Message, tt.message)
		})
	}
}

func noCredentialRequestExchange(
	metadataTypes []string,
	requests []any,
	windowTo string,
) map[string]any {
	exchange := wsObservedExchange(requests, windowTo)
	session := exchange["capture_session"].(map[string]any)
	session["issuer_configuration_id"] = "eu-pid-attestation-only"
	session["credential_configuration_id"] = "pid"
	proofTypes := map[string]any{}
	for _, name := range metadataTypes {
		proofTypes[name] = map[string]any{}
	}
	exchange["issuer_metadata"] = map[string]any{
		"credential_configurations_supported": map[string]any{
			"pid": map[string]any{"proof_types_supported": proofTypes},
		},
	}
	return exchange
}

func profileControl(types ...string) map[string]any {
	proofs := map[string]any{}
	for _, name := range types {
		proofs[name] = []any{map[string]any{}}
	}
	return map[string]any{"raw": map[string]any{"credential_request_proofs": proofs}}
}

func TestOID4VCINoCredentialRequestValidator(t *testing.T) {
	par := testCapturedRequest(
		"2026-10-22T07:38:00.000Z",
		"POST",
		"/issuers/eu-pid-attestation-only/par",
		nil,
		map[string]any{},
		nil,
	)
	credential := testCapturedRequest(
		"2026-10-22T07:38:20.000Z",
		"POST",
		"/issuers/eu-pid-attestation-only/credential",
		nil,
		map[string]any{},
		nil,
	)
	withProfile := func(exchange map[string]any, types ...string) map[string]any {
		exchange["profile_control"] = profileControl(types...)
		return exchange
	}
	params := func(extra map[string]any) map[string]any {
		out := map[string]any{"advertised": []any{"attestation"}}
		for key, value := range extra {
			out[key] = value
		}
		return out
	}

	for _, tt := range []struct {
		name    string
		value   any
		params  map[string]any
		status  Status
		message string
	}{
		{
			name:   "wallet engaged and aborted",
			value:  noCredentialRequestExchange([]string{"attestation"}, []any{par}, "2026-10-22T07:38:40Z"),
			params: params(nil),
			status: StatusPass,
		},
		{
			name: "wallet sent the credential request",
			value: noCredentialRequestExchange(
				[]string{"attestation"}, []any{par, credential}, "2026-10-22T07:38:40Z",
			),
			params:  params(nil),
			status:  StatusFail,
			message: "sent a Credential Request",
		},
		{
			name:    "wallet never engaged",
			value:   noCredentialRequestExchange([]string{"attestation"}, nil, "2026-10-22T07:38:40Z"),
			params:  params(nil),
			status:  StatusBlocked,
			message: "never engaged",
		},
		{
			name: "only an unattributed metadata fetch",
			value: func() map[string]any {
				exchange := noCredentialRequestExchange([]string{"attestation"}, nil, "2026-10-22T07:38:40Z")
				exchange["session_requests"].(map[string]any)["unattributed_requests"] = []any{testCapturedRequest(
					"2026-10-22T07:38:00.000Z", "GET",
					"/.well-known/openid-credential-issuer/issuers/"+
						exchange["capture_session"].(map[string]any)["issuer_configuration_id"].(string),
					nil, nil, nil,
				)}
				return exchange
			}(),
			params:  params(nil),
			status:  StatusInconclusive,
			message: "may be another client's",
		},
		{
			name:    "absence was not observed long enough",
			value:   noCredentialRequestExchange([]string{"attestation"}, []any{par}, "2026-10-22T07:38:01Z"),
			params:  params(nil),
			status:  StatusInconclusive,
			message: "absence of a request needs",
		},
		{
			name:    "metadata advertises another proof type",
			value:   noCredentialRequestExchange([]string{"attestation", "jwt"}, []any{par}, "2026-10-22T07:38:40Z"),
			params:  params(nil),
			status:  StatusBlocked,
			message: "advertises the proof types [attestation jwt]",
		},
		{
			name: "jwt wallet is in the profile of a jwt test",
			value: withProfile(
				noCredentialRequestExchange([]string{"attestation"}, []any{par}, "2026-10-22T07:38:40Z"), "jwt",
			),
			params: params(map[string]any{"profile": "jwt"}),
			status: StatusPass,
		},
		{
			name: "jwt wallet is outside the attestation profile",
			value: withProfile(
				noCredentialRequestExchange([]string{"attestation"}, []any{par, credential}, "2026-10-22T07:38:40Z"),
				"jwt",
			),
			params:  params(map[string]any{"profile": "attestation"}),
			status:  StatusNotApplicable,
			message: "uses the attestation proof type",
		},
		{
			name: "a wallet using both proof types is outside either profile",
			value: withProfile(
				noCredentialRequestExchange([]string{"attestation"}, []any{par}, "2026-10-22T07:38:40Z"),
				"jwt", "attestation",
			),
			params: params(map[string]any{"profile": "jwt"}),
			status: StatusNotApplicable,
		},
		{
			name:    "profile without a control",
			value:   noCredentialRequestExchange([]string{"attestation"}, []any{par}, "2026-10-22T07:38:40Z"),
			params:  params(map[string]any{"profile": "jwt"}),
			status:  StatusBlocked,
			message: "no profile_control",
		},
		{
			name: "control without a proof",
			value: withProfile(
				noCredentialRequestExchange([]string{"attestation"}, []any{par}, "2026-10-22T07:38:40Z"),
			),
			params:  params(map[string]any{"profile": "jwt"}),
			status:  StatusBlocked,
			message: "profile is unknown",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			result := OID4VCINoCredentialRequestValidator{}.Validate(
				context.Background(), Input{Value: tt.value, Params: tt.params},
			)
			assert.Equal(t, tt.status, result.Status, result.Message)
			assert.Contains(t, result.Message, tt.message)
		})
	}
}

func TestOID4VCIProofTypeUsedHonoursTheProfileControl(t *testing.T) {
	exchange := noCredentialRequestExchange([]string{"attestation"}, nil, "2026-10-22T07:38:40Z")
	exchange["issuer_metadata"].(map[string]any)["credential_configurations_supported"].(map[string]any)["pid"].(map[string]any)["proof_types_supported"] = map[string]any{
		"attestation": map[string]any{"key_attestations_required": map[string]any{}},
	}
	params := map[string]any{"type": "attestation", "metadata": "only"}

	exchange["profile_control"] = profileControl("jwt")
	result := OID4VCIProofTypeUsedValidator{}.Validate(
		context.Background(), Input{Value: exchange, Params: params},
	)
	assert.Equal(t, StatusNotApplicable, result.Status, result.Message)

	delete(exchange, "profile_control")
	result = OID4VCIProofTypeUsedValidator{}.Validate(
		context.Background(), Input{Value: exchange, Params: params},
	)
	assert.NotEqual(t, StatusNotApplicable, result.Status, result.Message)
}

func TestOID4VCIWalletNotificationValidator(t *testing.T) {
	notified := func(event string) map[string]any {
		return deliveredSession(
			nil,
			sessionEvent(captureEventNotificationReceived, map[string]any{"event": event}),
		)
	}
	for _, tt := range []struct {
		name    string
		value   any
		expect  string
		status  Status
		message string
	}{
		{name: "failure report is a refusal", value: notified("credential_failure"), expect: "refused", status: StatusPass},
		{name: "deleted report is a refusal", value: notified("credential_deleted"), expect: "refused", status: StatusPass},
		{name: "accepted report contradicts a refusal", value: notified("credential_accepted"), expect: "refused", status: StatusFail, message: "reported credential_accepted"},
		{name: "accepted report", value: notified("credential_accepted"), expect: "accepted", status: StatusPass},
		{name: "refusal contradicts an acceptance", value: notified("credential_failure"), expect: "accepted", status: StatusFail},
		{name: "no report is not a refusal", value: deliveredSession(nil), expect: "refused", status: StatusInconclusive, message: "missing report is not a refusal"},
		{name: "credential not delivered", value: map[string]any{"status": "created"}, expect: "refused", status: StatusBlocked},
	} {
		t.Run(tt.name, func(t *testing.T) {
			result := OID4VCIWalletNotificationValidator{}.Validate(
				context.Background(),
				Input{Value: tt.value, Params: map[string]any{"expect": tt.expect}},
			)
			assert.Equal(t, tt.status, result.Status, result.Message)
			assert.Contains(t, result.Message, tt.message)
		})
	}
	result := OID4VCIWalletNotificationValidator{}.Validate(
		context.Background(),
		Input{Value: notified("credential_failure"), Params: map[string]any{"expect": "maybe"}},
	)
	assert.Equal(t, StatusError, result.Status)
}
