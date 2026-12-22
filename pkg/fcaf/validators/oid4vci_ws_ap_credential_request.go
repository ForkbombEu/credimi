// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package validators

import (
	"context"
	"encoding/json"
	"fmt"
	"mime"
	"slices"
	"strings"
)

// OID4VCICredentialRequestEncryptionValidator checks the Credential Request a
// Wallet sent against what the Credential Issuer Metadata says about request
// encryption (WS_AP_IA_MainInteraction_030c and 030d).
//
//   - mode "required": the metadata's credential_request_encryption sets
//     encryption_required to true, so the request must be application/jwt and
//     pass every Shared_JWT_JWE case.
//   - mode "optional": the metadata supports encryption without requiring it, so
//     the request is either application/jwt (every Shared_JWT_JWE case) or
//     application/json (every Shared_JSON case) without a
//     credential_response_encryption member.
//
// A metadata that does not match the mode is the harness setup, not the
// Wallet's behaviour: the result is blocked.
type OID4VCICredentialRequestEncryptionValidator struct{}

func (OID4VCICredentialRequestEncryptionValidator) ID() string {
	return "oid4vci.credential_request_encryption"
}

func (OID4VCICredentialRequestEncryptionValidator) Validate(
	_ context.Context,
	input Input,
) Result {
	params, err := DecodeParams[struct {
		Mode string `json:"mode"`
	}](input.Params)
	if err != nil {
		return Result{Status: StatusError, Message: err.Error()}
	}
	if params.Mode != "required" && params.Mode != "optional" {
		return Result{Status: StatusError, Message: "mode must be required or optional"}
	}
	exchange, err := decodeOID4VCIExchange(input.Value)
	if err != nil {
		return Result{Status: StatusBlocked, Message: err.Error()}
	}
	if result := requestEncryptionPrecondition(exchange, params.Mode); result != nil {
		return *result
	}
	requests := exchange.sessionRequestsEndingIn("/credential")
	if len(requests) == 0 {
		return exchange.missingEvidence("the issuance session records no Credential Request")
	}
	for _, request := range requests {
		if result := judgeCredentialRequest(request, params.Mode); result != nil {
			return *result
		}
	}
	return Result{
		Status: StatusPass,
		Message: fmt.Sprintf(
			"%d Credential Request(s) follow the issuer's request encryption policy",
			len(requests),
		),
	}
}

// requestEncryptionPrecondition blocks unless the issuer metadata states the
// encryption policy the mode's test case assumes.
func requestEncryptionPrecondition(exchange oid4vciExchange, mode string) *Result {
	metadata, known := exchange.metadata["issuer_metadata"]
	if !known {
		return &Result{
			Status:  StatusBlocked,
			Message: "the exchange has no issuer_metadata, so the issuer's request encryption policy is not evidenced",
		}
	}
	policy, _ := metadata["credential_request_encryption"].(map[string]any)
	required, stated := policy["encryption_required"].(bool)
	if policy == nil || !stated {
		return &Result{
			Status: StatusBlocked,
			Message: "the Credential Issuer Metadata states no credential_request_encryption " +
				"encryption_required, so the source's precondition does not hold",
		}
	}
	if required != (mode == "required") {
		return &Result{
			Status: StatusBlocked,
			Message: fmt.Sprintf(
				"the Credential Issuer Metadata sets encryption_required to %t, but the source applies "+
					"when it is %t",
				required,
				mode == "required",
			),
		}
	}
	return nil
}

func judgeCredentialRequest(request capturedRequest, mode string) *Result {
	body, _ := request.raw["raw_body"].(map[string]any)
	if body == nil {
		return &Result{
			Status: StatusInconclusive,
			Message: "the Credential Request records no raw_body; only a session created with " +
				"evidence_mode \"full\" records the received bytes",
		}
	}
	declared, _ := body["content_type"].(string)
	mediaType, _, err := mime.ParseMediaType(declared)
	if err != nil {
		return &Result{
			Status:  StatusFail,
			Message: fmt.Sprintf("the Credential Request Content-Type %q does not parse", declared),
		}
	}
	data, result := sharedValueBytes(
		selectedValue{value: body, label: "the Credential Request body"},
	)
	if result != nil {
		return result
	}
	switch strings.ToLower(mediaType) {
	case "application/jwt":
		if err := runSharedCases("JWT_JWE", sharedJWECases(), nil, data); err != nil {
			return &Result{
				Status:  StatusFail,
				Message: "the encrypted Credential Request fails " + err.Error(),
			}
		}
	case "application/json":
		if mode == "required" {
			return &Result{
				Status: StatusFail,
				Message: "the Credential Request is application/json, but the issuer requires " +
					"encryption, so application/jwt is expected",
			}
		}
		if err := runSharedCases("JSON", sharedJSONCases, nil, data); err != nil {
			return &Result{
				Status:  StatusFail,
				Message: "the Credential Request body fails " + err.Error(),
			}
		}
		var object map[string]any
		if err := json.Unmarshal(data, &object); err != nil {
			return &Result{
				Status:  StatusFail,
				Message: "the Credential Request body is not a JSON object: " + err.Error(),
			}
		}
		if _, present := object["credential_response_encryption"]; present {
			return &Result{
				Status: StatusFail,
				Message: "the unencrypted Credential Request contains credential_response_encryption, " +
					"which the source forbids",
			}
		}
	default:
		expected := "application/json or application/jwt"
		if mode == "required" {
			expected = "application/jwt"
		}
		return &Result{
			Status: StatusFail,
			Message: fmt.Sprintf(
				"the Credential Request is %s, expected %s",
				mediaType,
				expected,
			),
		}
	}
	return nil
}

// OID4VCIProofAlgInMetadataValidator verifies the algorithm that signed a jwt
// proof carrying a key attestation (WS_AP_SM_DeviceBinding_010d): it must be
// one of the proof_signing_alg_values_supported the issuer advertises for the
// jwt proof type of the requested Credential Configuration.
type OID4VCIProofAlgInMetadataValidator struct{}

func (OID4VCIProofAlgInMetadataValidator) ID() string { return "oid4vci.proof_alg_in_metadata" }

func (OID4VCIProofAlgInMetadataValidator) Validate(_ context.Context, input Input) Result {
	exchange, err := decodeOID4VCIExchange(input.Value)
	if err != nil {
		return Result{Status: StatusBlocked, Message: err.Error()}
	}
	raw, _ := exchange.session["raw"].(map[string]any)
	proofs, _ := raw["credential_request_proofs"].(map[string]any)
	// A Wallet using another proof type records its proofs under that type. None at
	// all means the run never got as far as a Credential Request.
	if !hasProof(proofs) {
		return Result{
			Status:  StatusBlocked,
			Message: "the session recorded no Credential Request proof",
		}
	}
	jwts, _ := proofs["jwt"].([]any)
	var attested []map[string]any
	for _, entry := range jwts {
		if proof, ok := entry.(map[string]any); ok && proofCarriesKeyAttestation(proof) {
			attested = append(attested, proof)
		}
	}
	if len(attested) == 0 {
		return Result{
			Status: StatusNotApplicable,
			Message: "the Wallet sent no jwt proof with a key attestation; the source applies to a " +
				"Wallet that uses the jwt proof type to convey one",
		}
	}
	supported, result := advertisedJWTProofAlgs(exchange)
	if result != nil {
		return *result
	}
	for _, proof := range attested {
		header, _ := proof["header"].(map[string]any)
		alg, _ := header["alg"].(string)
		if alg == "" {
			return Result{
				Status:  StatusFail,
				Message: "a jwt proof with a key attestation has no alg header",
			}
		}
		if !slices.Contains(supported, alg) {
			return Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					"the jwt proof is signed with %q, which is not among the advertised "+
						"proof_signing_alg_values_supported %v",
					alg,
					supported,
				),
			}
		}
	}
	return Result{
		Status: StatusPass,
		Message: fmt.Sprintf(
			"%d jwt proof(s) with a key attestation are signed with an advertised algorithm",
			len(attested),
		),
	}
}

func hasProof(proofs map[string]any) bool {
	for _, entries := range proofs {
		if list, ok := entries.([]any); ok && len(list) > 0 {
			return true
		}
	}
	return false
}

func proofCarriesKeyAttestation(proof map[string]any) bool {
	if attestation, ok := proof["key_attestation"].(map[string]any); ok && len(attestation) > 0 {
		return true
	}
	header, _ := proof["header"].(map[string]any)
	attestation, _ := header["key_attestation"].(string)
	return attestation != ""
}

// advertisedJWTProofAlgs returns the jwt proof_signing_alg_values_supported of
// the Credential Configuration the session requested, or a blocked result when
// the metadata does not state it (the source's precondition 8).
func advertisedJWTProofAlgs(exchange oid4vciExchange) ([]string, *Result) {
	metadata, known := exchange.metadata["issuer_metadata"]
	if !known {
		return nil, &Result{
			Status:  StatusBlocked,
			Message: "the exchange has no issuer_metadata, so the advertised proof algorithms are not evidenced",
		}
	}
	configurations, _ := metadata["credential_configurations_supported"].(map[string]any)
	configurationID, _ := exchange.session["credential_configuration_id"].(string)
	configuration, _ := configurations[configurationID].(map[string]any)
	proofTypes, _ := configuration["proof_types_supported"].(map[string]any)
	jwt, _ := proofTypes["jwt"].(map[string]any)
	values, _ := jwt["proof_signing_alg_values_supported"].([]any)
	if len(values) == 0 {
		return nil, &Result{
			Status: StatusBlocked,
			Message: fmt.Sprintf(
				"the Credential Issuer Metadata states no jwt proof_signing_alg_values_supported for "+
					"credential configuration %q",
				configurationID,
			),
		}
	}
	supported := make([]string, 0, len(values))
	for _, value := range values {
		if alg, ok := value.(string); ok {
			supported = append(supported, alg)
		}
	}
	return supported, nil
}
