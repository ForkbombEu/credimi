// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package validators

import (
	"context"
	"fmt"
	"slices"
	"strings"
)

// SDJWTIssuerHeaderValueValidator verifies a member of the JOSE header of the
// Issuer-signed JWT of every presented SD-JWT VC is one of the listed values
// (WS_RP_MS_Metadata_001: typ is dc+sd-jwt or application/dc+sd-jwt).
type SDJWTIssuerHeaderValueValidator struct{}

func (SDJWTIssuerHeaderValueValidator) ID() string { return "sdjwt.issuer_header_value" }

func (SDJWTIssuerHeaderValueValidator) Validate(_ context.Context, input Input) Result {
	params, err := DecodeParams[struct {
		Member string   `json:"member"`
		OneOf  []string `json:"one_of"`
	}](input.Params)
	if err != nil {
		return Result{Status: StatusError, Message: err.Error()}
	}
	if params.Member == "" || len(params.OneOf) == 0 {
		return Result{Status: StatusError, Message: "member and one_of are required"}
	}
	presentations, err := sdjwtPresentations(input.Value)
	if err != nil {
		return sdjwtEvidenceFailure(err, "the evidence carries no SD-JWT presentation")
	}
	for index, presentation := range presentations {
		actual, _ := presentation.ProtectedHeaders[params.Member].(string)
		if !slices.Contains(params.OneOf, actual) {
			return Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					"presentation %d: the Issuer-signed JWT header %s is %q, expected one of %v",
					index, params.Member, actual, params.OneOf,
				),
			}
		}
	}
	return Result{
		Status: StatusPass,
		Message: fmt.Sprintf(
			"%d presentation(s) carry an accepted Issuer-signed JWT %s",
			len(presentations),
			params.Member,
		),
	}
}

// SDJWTIssuerSignatureX5CValidator verifies the signature of the Issuer-signed
// JWT of every presented SD-JWT VC with the public key of the end-entity
// certificate in its x5c header (WS_RP_SM_IssuerIntegrity_001).
type SDJWTIssuerSignatureX5CValidator struct{}

func (SDJWTIssuerSignatureX5CValidator) ID() string { return "sdjwt.issuer_signature_x5c" }

func (SDJWTIssuerSignatureX5CValidator) Validate(_ context.Context, input Input) Result {
	presentations, err := sdjwtPresentations(input.Value)
	if err != nil {
		return sdjwtEvidenceFailure(err, "the evidence carries no SD-JWT presentation")
	}
	for index, presentation := range presentations {
		serialization := presentation.SDJWT
		if serialization == "" {
			serialization = presentation.Raw
		}
		issuerJWT, _, _ := strings.Cut(serialization, "~")
		token, err := decodeCompactJWT(issuerJWT)
		if err != nil {
			return Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					"presentation %d: the Issuer-signed JWT is not a compact JWS: %v",
					index,
					err,
				),
			}
		}
		label := fmt.Sprintf("the Issuer-signed JWT of presentation %d", index)
		key, source, problem := signatureVerificationKey(
			token, selectedValue{label: label}, signatureKey{Source: "x5c"},
		)
		if problem != nil {
			return *problem
		}
		if failure := verifyJWTSignature(token, key, source, label); failure != nil {
			return *failure
		}
	}
	return Result{
		Status: StatusPass,
		Message: fmt.Sprintf(
			"%d Issuer-signed JWT signature(s) verify with the x5c end-entity key",
			len(presentations),
		),
	}
}
