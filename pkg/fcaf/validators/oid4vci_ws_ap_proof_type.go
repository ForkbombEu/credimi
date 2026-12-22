// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package validators

import (
	"context"
	"fmt"
	"slices"
)

// OID4VCIProofTypeUsedValidator checks which proof type the Wallet used in its
// Credential Request against the proof_types_supported the issuer advertised
// for the requested Credential Configuration (WS_AP_IA_ProtocolFlow_010a-010d).
//
//   - type: the proof type the source expects the Wallet to use (jwt or attestation).
//   - metadata: "both" when the configuration advertises jwt and attestation,
//     "only" when it advertises just that type; each advertised type must carry
//     a key_attestations_required object. A configuration that differs is the
//     harness setup, so the result is blocked. "only" needs the exchange's
//     profile_control to tell which type the Wallet uses.
//
// The source applies to a Wallet that uses the stated type, so a Wallet that
// used the other type is not applicable; one that used both fails. Every proof
// of the stated type must carry a Nonce Endpoint c_nonce.
type OID4VCIProofTypeUsedValidator struct{}

func (OID4VCIProofTypeUsedValidator) ID() string { return "oid4vci.proof_type_used" }

func (OID4VCIProofTypeUsedValidator) Validate(ctx context.Context, input Input) Result {
	params, err := DecodeParams[struct {
		Type     string `json:"type"`
		Metadata string `json:"metadata"`
	}](input.Params)
	if err != nil {
		return Result{Status: StatusError, Message: err.Error()}
	}
	if (params.Type != "jwt" && params.Type != "attestation") ||
		(params.Metadata != "both" && params.Metadata != "only") {
		return Result{
			Status:  StatusError,
			Message: "type must be jwt or attestation and metadata both or only",
		}
	}
	exchange, err := decodeOID4VCIExchange(input.Value)
	if err != nil {
		return Result{Status: StatusBlocked, Message: err.Error()}
	}
	advertised, result := advertisedProofTypes(exchange)
	if result != nil {
		return *result
	}
	want := []string{"attestation", "jwt"}
	if params.Metadata == "only" {
		want = []string{params.Type}
	}
	if !slices.Equal(advertised, want) {
		return Result{
			Status: StatusBlocked,
			Message: fmt.Sprintf(
				"the Credential Issuer Metadata advertises the proof types %v for the requested configuration, "+
					"but the source applies when it advertises %v",
				advertised,
				want,
			),
		}
	}
	// With profile_control (an issuance of the same Wallet on an issuer that
	// advertises both types) the source's profile is decided before the proofs
	// of this issuance are read: a Wallet of the other profile aborts on an
	// issuer that advertises only the type it does not use, and that is no
	// failure of this test.
	if params.Metadata == "only" {
		if result := walletProfileApplies(exchange, params.Type); result != nil {
			return *result
		}
	}
	raw, _ := exchange.session["raw"].(map[string]any)
	proofs, _ := raw["credential_request_proofs"].(map[string]any)
	if proofs == nil {
		return exchange.missingEvidence("the issuance session records no Credential Request proofs")
	}
	used := map[string][]any{}
	for _, name := range []string{"jwt", "attestation"} {
		if entries, _ := proofs[name].([]any); len(entries) > 0 {
			used[name] = entries
		}
	}
	switch {
	case len(used) == 0:
		return exchange.missingEvidence(
			"the Credential Request carries no jwt or attestation proof",
		)
	case len(used) == 2:
		return Result{
			Status:  StatusFail,
			Message: "the Credential Request carries both a jwt and an attestation proof",
		}
	}
	if _, ok := used[params.Type]; !ok {
		return Result{
			Status: StatusNotApplicable,
			Message: fmt.Sprintf(
				"the Wallet used a proof type other than %s; the source applies to a Wallet that uses %s",
				params.Type,
				params.Type,
			),
		}
	}
	if params.Type == "jwt" {
		for _, entry := range used["jwt"] {
			if proof, ok := entry.(map[string]any); !ok || !proofCarriesKeyAttestation(proof) {
				return Result{Status: StatusFail, Message: "a jwt proof carries no key attestation"}
			}
		}
	}
	// The nonce validator treats a proof without a nonce as no proof of the
	// type, so that case is failed here.
	for _, entry := range used[params.Type] {
		proof, _ := entry.(map[string]any)
		payload, _ := proof["payload"].(map[string]any)
		if nonce, _ := payload["nonce"].(string); nonce == "" {
			return Result{
				Status:  StatusFail,
				Message: "a " + params.Type + " proof carries no nonce",
			}
		}
	}
	nonce := OID4VCINonceFromNonceEndpointValidator{}.Validate(
		ctx,
		Input{Value: input.Value, Params: map[string]any{"proof_type": params.Type}},
	)
	if nonce.Status != StatusPass {
		return nonce
	}
	return Result{
		Status:  StatusPass,
		Message: fmt.Sprintf("the Wallet used the %s proof type the source expects", params.Type),
	}
}

// issuerProofTypes returns the proof_types_supported the issuer advertises for
// the Credential Configuration the session requested, and that configuration's id.
func issuerProofTypes(exchange oid4vciExchange) (string, map[string]any) {
	configurations, _ := exchange.metadata["issuer_metadata"]["credential_configurations_supported"].(map[string]any)
	configurationID, _ := exchange.session["credential_configuration_id"].(string)
	configuration, _ := configurations[configurationID].(map[string]any)
	proofTypes, _ := configuration["proof_types_supported"].(map[string]any)
	return configurationID, proofTypes
}

// advertisedProofTypes returns the sorted proof types the metadata advertises
// for the requested configuration, or a blocked result when the metadata does
// not state them or a type lacks its key_attestations_required object.
func advertisedProofTypes(exchange oid4vciExchange) ([]string, *Result) {
	if _, known := exchange.metadata["issuer_metadata"]; !known {
		return nil, &Result{
			Status:  StatusBlocked,
			Message: "the exchange has no issuer_metadata, so the advertised proof types are not evidenced",
		}
	}
	configurationID, proofTypes := issuerProofTypes(exchange)
	if len(proofTypes) == 0 {
		return nil, &Result{
			Status: StatusBlocked,
			Message: fmt.Sprintf(
				"the Credential Issuer Metadata states no proof_types_supported for credential configuration %q",
				configurationID,
			),
		}
	}
	names := make([]string, 0, len(proofTypes))
	for name, value := range proofTypes {
		if details, _ := value.(map[string]any); details["key_attestations_required"] == nil {
			return nil, &Result{
				Status: StatusBlocked,
				Message: fmt.Sprintf(
					"the %s proof type of configuration %q has no key_attestations_required object",
					name, configurationID,
				),
			}
		}
		names = append(names, name)
	}
	slices.Sort(names)
	return names, nil
}
