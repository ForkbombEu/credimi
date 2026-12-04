// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package validators

import (
	"context"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/big"
	"net/mail"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/forkbombeu/credimi/pkg/fcaf/evidence"
	"github.com/golang-jwt/jwt/v5"
)

type SDJWTClaimPresentValidator struct{}

// claimParamRequired reports a definition error: a claim validator with no
// claim to read cannot decide anything.
const claimParamRequired = "claim param is required"

func (SDJWTClaimPresentValidator) ID() string { return "sdjwt.claim_present" }

func (SDJWTClaimPresentValidator) Validate(_ context.Context, input Input) Result {
	claim, err := decodeClaimParam(input.Params)
	if err != nil {
		return Result{Status: StatusError, Message: err.Error()}
	}
	_, failure := sdjwtClaim(input.Value, claim)
	if failure != nil {
		return *failure
	}
	return Result{Status: StatusPass, Message: fmt.Sprintf("claim %q is present", claim)}
}

// SDJWTClaimPresenceValidator asserts either presence or absence of a claim,
// so a test whose requirement is that a claim was never issued can state that
// directly instead of relying on a neighbouring positive assertion.
type SDJWTClaimPresenceValidator struct{}

func (SDJWTClaimPresenceValidator) ID() string { return "sdjwt.claim_presence" }

func (SDJWTClaimPresenceValidator) Validate(_ context.Context, input Input) Result {
	params, err := DecodeParams[struct {
		Claim   string `json:"claim"`
		Present bool   `json:"present"`
	}](input.Params)
	if err != nil {
		return Result{Status: StatusError, Message: err.Error()}
	}
	if params.Claim == "" {
		return Result{Status: StatusError, Message: claimParamRequired}
	}
	if _, ok := input.Params["present"]; !ok {
		return Result{Status: StatusError, Message: "present param is required"}
	}
	claims, isClaimsObject := input.Value.(map[string]any)
	_, found := resolveObjectPath(claims, params.Claim)
	if !found {
		// A rejected presentation fails both ways: its claims are unknown, so
		// an absent check must not pass on it.
		presentation, err := sdjwtPresentation(input.Value)
		switch {
		case err == nil:
			_, found = resolveObjectPath(presentation.Claims, params.Claim)
		case !errors.Is(err, errNoPresentation):
			return rejectedSDJWT(err)
		case !isClaimsObject:
			return Result{
				Status:  StatusFail,
				Message: "evidence does not contain an SD-JWT presentation",
			}
		}
	}
	expectation := "absent"
	if params.Present {
		expectation = "present"
	}
	if found != params.Present {
		return Result{
			Status:  StatusFail,
			Message: fmt.Sprintf("claim %q is not %s", params.Claim, expectation),
		}
	}
	return Result{
		Status:  StatusPass,
		Message: fmt.Sprintf("claim %q is %s", params.Claim, expectation),
	}
}

type SDJWTClaimTypeValidator struct{}

func (SDJWTClaimTypeValidator) ID() string { return "sdjwt.claim_type" }

func (SDJWTClaimTypeValidator) Validate(_ context.Context, input Input) Result {
	params, err := DecodeParams[struct {
		Claim string `json:"claim"`
		Type  string `json:"type"`
	}](input.Params)
	if err != nil {
		return Result{Status: StatusError, Message: err.Error()}
	}
	value, failure := sdjwtClaim(input.Value, params.Claim)
	if failure != nil {
		return *failure
	}
	if valueTypeName(value) != params.Type {
		return Result{
			Status: StatusFail,
			Message: fmt.Sprintf(
				"claim %q is %s, expected %s",
				params.Claim,
				valueTypeName(value),
				params.Type,
			),
		}
	}
	return Result{
		Status:  StatusPass,
		Message: fmt.Sprintf("claim %q matches type %s", params.Claim, params.Type),
	}
}

type SDJWTClaimStringPrefixValidator struct{}

func (SDJWTClaimStringPrefixValidator) ID() string { return "sdjwt.claim_string_prefix" }

func (SDJWTClaimStringPrefixValidator) Validate(_ context.Context, input Input) Result {
	params, err := DecodeParams[struct {
		Claim  string `json:"claim"`
		Prefix string `json:"prefix"`
	}](input.Params)
	if err != nil {
		return Result{Status: StatusError, Message: err.Error()}
	}
	if params.Claim == "" {
		return Result{Status: StatusError, Message: claimParamRequired}
	}
	if params.Prefix == "" {
		return Result{Status: StatusError, Message: "prefix param is required"}
	}
	value, failure := sdjwtClaim(input.Value, params.Claim)
	if failure != nil {
		return *failure
	}
	text, ok := value.(string)
	if !ok {
		return Result{
			Status:  StatusFail,
			Message: fmt.Sprintf("claim %q is %T, expected string", params.Claim, value),
		}
	}
	if !strings.HasPrefix(text, params.Prefix) {
		return Result{
			Status:  StatusFail,
			Message: fmt.Sprintf("claim %q does not start with %q", params.Claim, params.Prefix),
		}
	}
	return Result{
		Status:  StatusPass,
		Message: fmt.Sprintf("claim %q starts with %q", params.Claim, params.Prefix),
	}
}

type SDJWTClaimUTF8StringValidator struct{}

func (SDJWTClaimUTF8StringValidator) ID() string { return "sdjwt.claim_utf8_string" }

func (SDJWTClaimUTF8StringValidator) Validate(_ context.Context, input Input) Result {
	claim, err := decodeClaimParam(input.Params)
	if err != nil {
		return Result{Status: StatusError, Message: err.Error()}
	}
	value, failure := sdjwtClaim(input.Value, claim)
	if failure != nil {
		return *failure
	}
	text, ok := value.(string)
	if !ok {
		return Result{
			Status:  StatusFail,
			Message: fmt.Sprintf("claim %q is %T, expected string", claim, value),
		}
	}
	if !utf8.ValidString(text) {
		return Result{
			Status:  StatusFail,
			Message: fmt.Sprintf("claim %q is not valid UTF-8", claim),
		}
	}
	if result := validateUTF8Vectors(input.Params); result != nil {
		return *result
	}
	return Result{
		Status:  StatusPass,
		Message: fmt.Sprintf("claim %q is a valid UTF-8 string", claim),
	}
}

type SDJWTClaimRFC5322EmailValidator struct{}

func (SDJWTClaimRFC5322EmailValidator) ID() string { return "sdjwt.claim_rfc5322_email" }

func (SDJWTClaimRFC5322EmailValidator) Validate(_ context.Context, input Input) Result {
	claim, err := decodeClaimParam(input.Params)
	if err != nil {
		return Result{Status: StatusError, Message: err.Error()}
	}
	value, failure := sdjwtClaim(input.Value, claim)
	if failure != nil {
		return *failure
	}
	text, ok := value.(string)
	if !ok {
		return Result{
			Status:  StatusFail,
			Message: fmt.Sprintf("claim %q is %T, expected string", claim, value),
		}
	}
	addr, err := mail.ParseAddress(text)
	if err != nil {
		return Result{
			Status:  StatusFail,
			Message: fmt.Sprintf("claim %q is not a valid RFC 5322 address: %v", claim, err),
		}
	}
	if addr.Address != text || addr.Name != "" {
		return Result{
			Status:  StatusFail,
			Message: fmt.Sprintf("claim %q must be a bare RFC 5322 addr-spec", claim),
		}
	}
	return Result{
		Status:  StatusPass,
		Message: fmt.Sprintf("claim %q is a valid RFC 5322 address", claim),
	}
}

type PIDSDJWTVCTValidator struct{}

type SDJWTIssuerX509HeaderValidator struct{}

func (SDJWTIssuerX509HeaderValidator) ID() string { return "sdjwt.issuer_x509_header" }

func (SDJWTIssuerX509HeaderValidator) Validate(_ context.Context, input Input) Result {
	headers, err := sdjwtProtectedHeaders(input.Value)
	if err != nil {
		return sdjwtEvidenceFailure(err, "SD-JWT issuer protected headers are missing")
	}
	rawChain, ok := headers["x5c"].([]any)
	if !ok || len(rawChain) == 0 {
		return Result{Status: StatusFail, Message: "SD-JWT issuer x5c chain is missing"}
	}
	for index, rawCertificate := range rawChain {
		encoded, ok := rawCertificate.(string)
		if !ok || encoded == "" {
			return Result{
				Status:  StatusFail,
				Message: fmt.Sprintf("SD-JWT issuer x5c certificate %d is not a string", index),
			}
		}
		der, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil {
			return Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					"SD-JWT issuer x5c certificate %d is not base64 encoded",
					index,
				),
			}
		}
		if _, err := x509.ParseCertificate(der); err != nil {
			return Result{
				Status:  StatusFail,
				Message: fmt.Sprintf("SD-JWT issuer x5c certificate %d is not valid DER", index),
			}
		}
	}
	return Result{
		Status:  StatusPass,
		Message: fmt.Sprintf("SD-JWT issuer x5c chain contains %d certificate(s)", len(rawChain)),
	}
}

type SDJWTCNFConformsValidator struct{}

func (SDJWTCNFConformsValidator) ID() string { return "sdjwt.cnf_conforms" }

func (SDJWTCNFConformsValidator) Validate(_ context.Context, input Input) Result {
	presentations, err := sdjwtPresentations(input.Value)
	if err != nil {
		return sdjwtEvidenceFailure(err, "SD-JWT issuer payload is missing")
	}
	for index, presentation := range presentations {
		result := validateSDJWTCNF(presentation)
		if result.Status != StatusPass {
			result.Message = fmt.Sprintf("presentation[%d]: %s", index, result.Message)
			return result
		}
	}
	return Result{
		Status: StatusPass,
		Message: fmt.Sprintf(
			"all %d SD-JWT cnf claims identify one proof-of-possession key",
			len(presentations),
		),
		Details: map[string]any{"presentation_count": len(presentations)},
	}
}

func validateSDJWTCNF(presentation *evidence.SDJWTPresentation) Result {
	payload := presentation.IssuerPayload
	rawCNF, ok := payload["cnf"]
	if !ok {
		return Result{Status: StatusFail, Message: `SD-JWT issuer claim "cnf" is missing`}
	}
	cnf, ok := rawCNF.(map[string]any)
	if !ok || len(cnf) == 0 {
		return Result{
			Status:  StatusFail,
			Message: `SD-JWT issuer claim "cnf" must be a non-empty object`,
		}
	}

	keyRepresentations := 0
	if rawJWK, exists := cnf["jwk"]; exists {
		keyRepresentations++
		jwk, ok := rawJWK.(map[string]any)
		if !ok {
			return Result{Status: StatusFail, Message: `cnf member "jwk" must be an object`}
		}
		if err := validatePublicJWK(jwk); err != nil {
			return Result{Status: StatusFail, Message: fmt.Sprintf("cnf JWK is invalid: %v", err)}
		}
	}
	if rawJWE, exists := cnf["jwe"]; exists {
		keyRepresentations++
		jwe, ok := rawJWE.(string)
		if !ok || len(strings.Split(jwe, ".")) != 5 {
			return Result{Status: StatusFail, Message: `cnf member "jwe" must be a compact JWE`}
		}
	}
	if rawJKU, exists := cnf["jku"]; exists {
		keyRepresentations++
		jku, ok := rawJKU.(string)
		if !ok {
			return Result{Status: StatusFail, Message: `cnf member "jku" must be a string`}
		}
		parsed, err := url.Parse(jku)
		if err != nil || parsed.Scheme != "https" || parsed.Host == "" {
			return Result{Status: StatusFail, Message: `cnf member "jku" must be an HTTPS URI`}
		}
	}
	if rawKID, exists := cnf["kid"]; exists {
		if _, hasJKU := cnf["jku"]; !hasJKU {
			keyRepresentations++
		}
		if text, ok := rawKID.(string); !ok || text == "" {
			return Result{
				Status:  StatusFail,
				Message: `cnf member "kid" must be a non-empty string`,
			}
		}
	}

	if keyRepresentations == 0 {
		return Result{Status: StatusFail, Message: "cnf has no supported confirmation method"}
	}
	if keyRepresentations > 1 {
		return Result{
			Status:  StatusFail,
			Message: "cnf identifies more than one proof-of-possession key",
		}
	}
	return Result{
		Status:  StatusPass,
		Message: "SD-JWT cnf claim identifies one proof-of-possession key",
	}
}

type SDJWTKeyBindingMatchesCNFValidator struct{}

func (SDJWTKeyBindingMatchesCNFValidator) ID() string { return "sdjwt.key_binding_matches_cnf" }

type SDJWTKBJWTPresentValidator struct{}

func (SDJWTKBJWTPresentValidator) ID() string { return "sdjwt.kb_jwt_present" }

// SDJWTKBJWTAlgorithmAllowedValidator checks that every KB-JWT of the
// presentation evidence uses a JOSE signature algorithm from the accepted list
// the assertion supplies.
type SDJWTKBJWTAlgorithmAllowedValidator struct{}

func (SDJWTKBJWTAlgorithmAllowedValidator) ID() string {
	return "sdjwt.kb_jwt_algorithm_allowed"
}

func (SDJWTKBJWTAlgorithmAllowedValidator) Validate(_ context.Context, input Input) Result {
	params, err := DecodeParams[struct {
		Allowed []string `json:"allowed"`
	}](input.Params)
	if err != nil {
		return Result{Status: StatusError, Message: err.Error()}
	}
	if len(params.Allowed) == 0 {
		return Result{Status: StatusError, Message: "allowed param is required"}
	}
	presentations, err := sdjwtPresentations(input.Value)
	if err != nil {
		return sdjwtEvidenceFailure(err, "SD-JWT presentation evidence is missing")
	}
	algorithms := make([]string, 0, len(presentations))
	for index, presentation := range presentations {
		result := validateSDJWTKBJWTStructure(presentation)
		if result.Status != StatusPass {
			result.Message = fmt.Sprintf("presentation[%d]: %s", index, result.Message)
			return result
		}
		algorithm, _ := result.Details["alg"].(string)
		if !slices.Contains(params.Allowed, algorithm) {
			return Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					"presentation[%d] KB-JWT alg is %q, which is not an acceptable algorithm",
					index,
					algorithm,
				),
			}
		}
		algorithms = append(algorithms, algorithm)
	}
	return Result{
		Status: StatusPass,
		Message: fmt.Sprintf(
			"all %d KB-JWTs use an acceptable algorithm",
			len(presentations),
		),
		Details: map[string]any{"algorithms": algorithms},
	}
}

func (SDJWTKBJWTPresentValidator) Validate(_ context.Context, input Input) Result {
	presentations, err := sdjwtPresentations(input.Value)
	if err != nil {
		return sdjwtEvidenceFailure(err, "SD-JWT presentation evidence is missing")
	}
	algorithms := make([]string, 0, len(presentations))
	for index, presentation := range presentations {
		result := validateSDJWTKBJWTStructure(presentation)
		if result.Status != StatusPass {
			result.Message = fmt.Sprintf("presentation[%d]: %s", index, result.Message)
			return result
		}
		algorithm, _ := result.Details["alg"].(string)
		algorithms = append(algorithms, algorithm)
	}
	return Result{
		Status: StatusPass,
		Message: fmt.Sprintf(
			"all %d presentations contain a structurally valid KB-JWT",
			len(presentations),
		),
		Details: map[string]any{
			"algorithms":         algorithms,
			"presentation_count": len(presentations),
		},
	}
}

func validateSDJWTKBJWTStructure(presentation *evidence.SDJWTPresentation) Result {
	if presentation.KeyBindingJWT == "" {
		return Result{Status: StatusFail, Message: "SD-JWT presentation does not contain a KB-JWT"}
	}
	parts := strings.Split(presentation.KeyBindingJWT, ".")
	if len(parts) != 3 {
		return Result{Status: StatusFail, Message: "KB-JWT is not a compact JWT"}
	}

	headerBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return Result{Status: StatusFail, Message: "KB-JWT header is not valid base64url"}
	}
	var header map[string]any
	if err := json.Unmarshal(headerBytes, &header); err != nil {
		return Result{Status: StatusFail, Message: "KB-JWT header is not valid JSON"}
	}
	typ, ok := header["typ"].(string)
	if !ok || typ != "kb+jwt" {
		return Result{
			Status:  StatusFail,
			Message: `KB-JWT protected header "typ" must equal "kb+jwt"`,
		}
	}
	alg, ok := header["alg"].(string)
	if !ok || alg == "" {
		return Result{
			Status:  StatusFail,
			Message: `KB-JWT protected header "alg" must be a non-empty string`,
		}
	}
	if alg == "none" {
		return Result{
			Status:  StatusFail,
			Message: `KB-JWT protected header "alg" must not be "none"`,
		}
	}

	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return Result{Status: StatusFail, Message: "KB-JWT payload is not valid base64url"}
	}
	var claims jwt.MapClaims
	decoder := json.NewDecoder(strings.NewReader(string(payloadBytes)))
	decoder.UseNumber()
	if err := decoder.Decode(&claims); err != nil {
		return Result{Status: StatusFail, Message: "KB-JWT payload is not valid JSON"}
	}
	if decoder.More() {
		return Result{
			Status:  StatusFail,
			Message: "KB-JWT payload contains trailing bytes after the JSON value",
		}
	}
	var extra json.RawMessage
	if err := decoder.Decode(&extra); err != io.EOF {
		return Result{
			Status:  StatusFail,
			Message: "KB-JWT payload contains trailing bytes after the JSON value",
		}
	}

	if !validNumericDate(claims["iat"]) {
		return Result{Status: StatusFail, Message: `KB-JWT claim "iat" must be a valid NumericDate`}
	}
	if err := requireNonEmptyMapClaim(claims, "aud"); err != nil {
		return Result{Status: StatusFail, Message: `KB-JWT claim "aud" must be a non-empty string`}
	}
	if err := requireNonEmptyMapClaim(claims, "nonce"); err != nil {
		return Result{
			Status:  StatusFail,
			Message: `KB-JWT claim "nonce" must be a non-empty string`,
		}
	}
	rawSDHash, ok := claims["sd_hash"].(string)
	if !ok || rawSDHash == "" {
		return Result{
			Status:  StatusFail,
			Message: `KB-JWT claim "sd_hash" must be a non-empty string`,
		}
	}
	providedSDHash, err := base64.RawURLEncoding.DecodeString(rawSDHash)
	if err != nil || len(providedSDHash) != sha256.Size {
		return Result{
			Status:  StatusFail,
			Message: `KB-JWT claim "sd_hash" must be an unpadded base64url SHA-256 digest`,
		}
	}
	computedSDHash := sha256.Sum256([]byte(presentation.SDJWT))
	if subtle.ConstantTimeCompare(providedSDHash, computedSDHash[:]) != 1 {
		return Result{
			Status:  StatusFail,
			Message: "KB-JWT sd_hash does not bind the presented SD-JWT",
		}
	}

	sigBytes, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || len(sigBytes) == 0 {
		return Result{
			Status:  StatusFail,
			Message: "KB-JWT signature segment must be a non-empty base64url value",
		}
	}

	return Result{
		Status:  StatusPass,
		Message: "KB-JWT is structurally valid",
		Details: map[string]any{"alg": alg},
	}
}

func (SDJWTKeyBindingMatchesCNFValidator) Validate(_ context.Context, input Input) Result {
	presentations, err := sdjwtPresentations(input.Value)
	if err != nil {
		return sdjwtEvidenceFailure(err, "SD-JWT presentation evidence is missing")
	}
	algorithms := make([]string, 0, len(presentations))
	var blocked *Result
	for index, presentation := range presentations {
		result := validateSDJWTKeyBinding(presentation)
		if result.Status == StatusBlocked {
			result.Message = fmt.Sprintf("presentation[%d]: %s", index, result.Message)
			if blocked == nil {
				blocked = &result
			}
			continue
		}
		if result.Status != StatusPass {
			result.Message = fmt.Sprintf("presentation[%d]: %s", index, result.Message)
			return result
		}
		algorithm, _ := result.Details["alg"].(string)
		algorithms = append(algorithms, algorithm)
	}
	if blocked != nil {
		return *blocked
	}
	return Result{
		Status: StatusPass,
		Message: fmt.Sprintf(
			"all %d KB-JWT signatures and sd_hash values are bound to their cnf.jwk and presented SD-JWT",
			len(presentations),
		),
		Details: map[string]any{
			"algorithms":          algorithms,
			"confirmation_method": "jwk",
			"presentation_count":  len(presentations),
		},
	}
}

func validateSDJWTKeyBinding(presentation *evidence.SDJWTPresentation) Result {
	cnf, ok := presentation.IssuerPayload["cnf"].(map[string]any)
	if !ok || len(cnf) == 0 {
		return Result{
			Status:  StatusFail,
			Message: `SD-JWT issuer claim "cnf" must be a non-empty object`,
		}
	}
	rawJWK, hasJWK := cnf["jwk"]
	if !hasJWK {
		return Result{
			Status:  StatusBlocked,
			Message: "cryptographic key-binding verification requires resolver evidence for cnf methods other than jwk",
		}
	}
	jwk, ok := rawJWK.(map[string]any)
	if !ok {
		return Result{Status: StatusFail, Message: `cnf member "jwk" must be an object`}
	}
	if presentation.KeyBindingJWT == "" || presentation.SDJWT == "" {
		return Result{Status: StatusFail, Message: "SD-JWT presentation does not contain a KB-JWT"}
	}

	claims := jwt.MapClaims{}
	parsed, err := jwt.ParseWithClaims(
		presentation.KeyBindingJWT,
		claims,
		func(token *jwt.Token) (any, error) {
			return jwkVerificationKey(jwk, token.Method.Alg())
		},
		jwt.WithValidMethods(
			[]string{
				"ES256",
				"ES384",
				"ES512",
				"RS256",
				"RS384",
				"RS512",
				"PS256",
				"PS384",
				"PS512",
				"EdDSA",
			},
		),
		jwt.WithJSONNumber(),
		jwt.WithoutClaimsValidation(),
	)
	if err != nil || parsed == nil || !parsed.Valid {
		return Result{
			Status:  StatusFail,
			Message: fmt.Sprintf("KB-JWT signature does not verify with cnf.jwk: %v", err),
		}
	}
	if typ, ok := parsed.Header["typ"].(string); !ok || typ != "kb+jwt" {
		return Result{
			Status:  StatusFail,
			Message: `KB-JWT protected header "typ" must equal "kb+jwt"`,
		}
	}
	if !validNumericDate(claims["iat"]) {
		return Result{Status: StatusFail, Message: `KB-JWT claim "iat" must be a valid NumericDate`}
	}
	if err := requireNonEmptyMapClaim(claims, "aud"); err != nil {
		return Result{Status: StatusFail, Message: `KB-JWT claim "aud" must be a non-empty string`}
	}
	if err := requireNonEmptyMapClaim(claims, "nonce"); err != nil {
		return Result{
			Status:  StatusFail,
			Message: `KB-JWT claim "nonce" must be a non-empty string`,
		}
	}
	rawSDHash, ok := claims["sd_hash"].(string)
	if !ok || rawSDHash == "" {
		return Result{
			Status:  StatusFail,
			Message: `KB-JWT claim "sd_hash" must be a non-empty string`,
		}
	}
	providedSDHash, err := base64.RawURLEncoding.DecodeString(rawSDHash)
	if err != nil || len(providedSDHash) != sha256.Size {
		return Result{
			Status:  StatusFail,
			Message: `KB-JWT claim "sd_hash" must be an unpadded base64url SHA-256 digest`,
		}
	}
	computedSDHash := sha256.Sum256([]byte(presentation.SDJWT))
	if subtle.ConstantTimeCompare(providedSDHash, computedSDHash[:]) != 1 {
		return Result{
			Status:  StatusFail,
			Message: "KB-JWT sd_hash does not bind the presented SD-JWT and disclosures",
		}
	}

	return Result{
		Status:  StatusPass,
		Message: "KB-JWT signature and sd_hash are bound to cnf.jwk and the presented SD-JWT",
		Details: map[string]any{"alg": parsed.Method.Alg(), "confirmation_method": "jwk"},
	}
}

func jwkVerificationKey(jwk map[string]any, algorithm string) (any, error) {
	if err := validatePublicJWK(jwk); err != nil {
		return nil, err
	}
	if declaredAlgorithm, ok := jwk["alg"].(string); ok && declaredAlgorithm != "" &&
		declaredAlgorithm != algorithm {
		return nil, fmt.Errorf(
			"JWK alg %q does not match KB-JWT alg %q",
			declaredAlgorithm,
			algorithm,
		)
	}
	if use, ok := jwk["use"].(string); ok && use != "" && use != "sig" {
		return nil, fmt.Errorf("JWK use %q does not permit signature verification", use)
	}
	if operations, exists := jwk["key_ops"]; exists && !jwkAllowsVerify(operations) {
		return nil, fmt.Errorf("JWK key_ops does not permit verification")
	}

	switch jwk["kty"] {
	case "EC":
		curveName, _ := jwk["crv"].(string)
		curve, expectedAlgorithm := elliptic.P256(), "ES256"
		switch curveName {
		case "P-384":
			curve, expectedAlgorithm = elliptic.P384(), "ES384"
		case "P-521":
			curve, expectedAlgorithm = elliptic.P521(), "ES512"
		}
		if algorithm != expectedAlgorithm {
			return nil, fmt.Errorf(
				"curve %s requires %s, got %s",
				curveName,
				expectedAlgorithm,
				algorithm,
			)
		}
		coordinateLength := (curve.Params().BitSize + 7) / 8
		x, _ := decodeBase64URLMember(jwk, "x", coordinateLength)
		y, _ := decodeBase64URLMember(jwk, "y", coordinateLength)
		point := append([]byte{4}, x...)
		point = append(point, y...)
		publicKey, err := ecdsa.ParseUncompressedPublicKey(curve, point)
		if err != nil {
			return nil, fmt.Errorf(
				"JWK EC coordinates do not form a valid public key on curve %q",
				curveName,
			)
		}
		return publicKey, nil
	case "RSA":
		if !strings.HasPrefix(algorithm, "RS") && !strings.HasPrefix(algorithm, "PS") {
			return nil, fmt.Errorf("RSA key cannot verify algorithm %s", algorithm)
		}
		modulus, _ := decodeBase64URLMember(jwk, "n", 0)
		exponentBytes, _ := decodeBase64URLMember(jwk, "e", 0)
		exponent := new(big.Int).SetBytes(exponentBytes)
		if !exponent.IsInt64() || exponent.Int64() <= 1 || exponent.Int64() > int64(^uint(0)>>1) {
			return nil, fmt.Errorf("JWK RSA exponent is invalid")
		}
		return &rsa.PublicKey{N: new(big.Int).SetBytes(modulus), E: int(exponent.Int64())}, nil
	case "OKP":
		if jwk["crv"] != "Ed25519" || algorithm != "EdDSA" {
			return nil, fmt.Errorf(
				"only Ed25519 with EdDSA is supported for OKP signature verification",
			)
		}
		publicKey, _ := decodeBase64URLMember(jwk, "x", ed25519.PublicKeySize)
		return ed25519.PublicKey(publicKey), nil
	default:
		return nil, fmt.Errorf("unsupported JWK key type")
	}
}

func jwkAllowsVerify(value any) bool {
	operations, ok := value.([]any)
	if !ok || len(operations) == 0 {
		return false
	}
	for _, operation := range operations {
		if operation == "verify" {
			return true
		}
	}
	return false
}

func validNumericDate(value any) bool {
	var numeric float64
	switch typed := value.(type) {
	case json.Number:
		parsed, err := typed.Float64()
		if err != nil {
			return false
		}
		numeric = parsed
	case float64:
		numeric = typed
	default:
		return false
	}
	return numeric > 0 && !math.IsNaN(numeric) && !math.IsInf(numeric, 0)
}

func requireNonEmptyMapClaim(claims jwt.MapClaims, name string) error {
	value, ok := claims[name].(string)
	if !ok || value == "" {
		return fmt.Errorf("claim %q must be a non-empty string", name)
	}
	return nil
}

func validatePublicJWK(jwk map[string]any) error {
	if len(jwk) == 0 {
		return fmt.Errorf("JWK is empty")
	}
	for _, privateMember := range []string{"d", "p", "q", "dp", "dq", "qi", "oth", "k"} {
		if _, exists := jwk[privateMember]; exists {
			return fmt.Errorf("JWK contains private key member %q", privateMember)
		}
	}
	kty, ok := jwk["kty"].(string)
	if !ok || kty == "" {
		return fmt.Errorf("JWK kty must be a non-empty string")
	}
	switch kty {
	case "EC":
		crv, err := requiredString(jwk, "crv")
		if err != nil {
			return fmt.Errorf("JWK crv must be a non-empty string")
		}
		curve, ok := map[string]struct {
			bitSize int
			ecdh    ecdh.Curve
		}{
			"P-256": {bitSize: 256, ecdh: ecdh.P256()},
			"P-384": {bitSize: 384, ecdh: ecdh.P384()},
			"P-521": {bitSize: 521, ecdh: ecdh.P521()},
		}[crv]
		if !ok {
			return fmt.Errorf("unsupported EC curve %q", crv)
		}
		coordinateLength := (curve.bitSize + 7) / 8
		x, err := decodeBase64URLMember(jwk, "x", coordinateLength)
		if err != nil {
			return err
		}
		y, err := decodeBase64URLMember(jwk, "y", coordinateLength)
		if err != nil {
			return err
		}
		encodedPoint := append([]byte{4}, x...)
		encodedPoint = append(encodedPoint, y...)
		if _, err := curve.ecdh.NewPublicKey(encodedPoint); err != nil {
			return fmt.Errorf("JWK EC coordinates are not on curve %q", crv)
		}
	case "RSA":
		if err := validateBase64URLMember(jwk, "n", 0); err != nil {
			return err
		}
		if err := validateBase64URLMember(jwk, "e", 0); err != nil {
			return err
		}
	case "OKP":
		crv, err := requiredString(jwk, "crv")
		if err != nil {
			return fmt.Errorf("JWK crv must be a non-empty string")
		}
		keyLength, ok := map[string]int{
			"Ed25519": 32,
			"Ed448":   57,
			"X25519":  32,
			"X448":    56,
		}[crv]
		if !ok {
			return fmt.Errorf("unsupported OKP curve %q", crv)
		}
		if err := validateBase64URLMember(jwk, "x", keyLength); err != nil {
			return err
		}
	default:
		return fmt.Errorf("unsupported public JWK kty %q", kty)
	}
	return nil
}

func validateBase64URLMember(jwk map[string]any, member string, expectedLength int) error {
	_, err := decodeBase64URLMember(jwk, member, expectedLength)
	return err
}

func decodeBase64URLMember(jwk map[string]any, member string, expectedLength int) ([]byte, error) {
	encoded, err := requiredString(jwk, member)
	if err != nil {
		return nil, fmt.Errorf("JWK %s must be a non-empty string", member)
	}
	decoded, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil || len(decoded) == 0 {
		return nil, fmt.Errorf("JWK %s must be unpadded base64url", member)
	}
	if expectedLength > 0 && len(decoded) != expectedLength {
		return nil, fmt.Errorf("JWK %s must decode to %d bytes", member, expectedLength)
	}
	return decoded, nil
}

func requiredString(object map[string]any, member string) (string, error) {
	text, ok := object[member].(string)
	if !ok || text == "" {
		return "", fmt.Errorf("member %q must be a non-empty string", member)
	}
	return text, nil
}

// errNoPresentation reports evidence that carries no presentation at all, as
// opposed to a presentation the parser rejected: the first keeps each
// validator's own "missing" outcome, the second reports the parser's reason.
var errNoPresentation = errors.New("evidence carries no presentation")

// rejectedReasonLimit caps the parser reason a rejection message carries: the
// reason may quote wallet-controlled text.
const rejectedReasonLimit = 300

// rejectedSDJWT reports a presented SD-JWT the parser rejected, so a claim
// check names the reason instead of calling every claim missing.
func rejectedSDJWT(err error) Result {
	return Result{
		Status: StatusFail,
		Message: "presented SD-JWT rejected: " + evidence.Abbreviate(
			err.Error(),
			rejectedReasonLimit,
		),
	}
}

// sdjwtEvidenceFailure is the result for a presentation helper error: the
// rejection reason, or missing when the evidence carries no presentation.
func sdjwtEvidenceFailure(err error, missing string) Result {
	if errors.Is(err, errNoPresentation) {
		return Result{Status: StatusFail, Message: missing}
	}
	return rejectedSDJWT(err)
}

// fromDecodedVPToken keeps the parser's reason for a presentation a vp_token
// JSON document or decoded object carried and reports any other shape as no
// presentation: the document may be a claims map rather than a vp_token.
func fromDecodedVPToken[T any](value T, err error) (T, error) {
	var rejected *evidence.VPTokenPresentationError
	if err != nil && !errors.As(err, &rejected) {
		var zero T
		return zero, errNoPresentation
	}
	return value, err
}

// sdjwtPresentation reads one SD-JWT presentation from evidence. A string is a
// compact presentation unless it is JSON, then a vp_token JSON document; the
// error is the one of the form the string has.
func sdjwtPresentation(value any) (*evidence.SDJWTPresentation, error) {
	switch typed := value.(type) {
	case *evidence.SDJWTPresentation:
		if typed == nil {
			return nil, errNoPresentation
		}
		return typed, nil
	case evidence.SDJWTPresentation:
		return &typed, nil
	case string:
		text := strings.TrimSpace(typed)
		if text == "" {
			return nil, errNoPresentation
		}
		if !json.Valid([]byte(text)) {
			return evidence.ParseSDJWTPresentation(typed)
		}
		return fromDecodedVPToken(evidence.ParseSDJWTVPTokenJSON(typed))
	case map[string]any:
		encoded, err := json.Marshal(typed)
		if err != nil {
			return nil, errNoPresentation
		}
		return fromDecodedVPToken(evidence.ParseSDJWTVPTokenJSON(string(encoded)))
	default:
		return nil, errNoPresentation
	}
}

func sdjwtPresentations(value any) ([]*evidence.SDJWTPresentation, error) {
	switch typed := value.(type) {
	case []*evidence.SDJWTPresentation:
		if len(typed) == 0 || slices.Contains(typed, nil) {
			return nil, errNoPresentation
		}
		return typed, nil
	case []evidence.SDJWTPresentation:
		if len(typed) == 0 {
			return nil, errNoPresentation
		}
		presentations := make([]*evidence.SDJWTPresentation, len(typed))
		for index := range typed {
			presentations[index] = &typed[index]
		}
		return presentations, nil
	case []any:
		if len(typed) == 0 {
			return nil, errNoPresentation
		}
		presentations := make([]*evidence.SDJWTPresentation, len(typed))
		for index, raw := range typed {
			encoded, ok := raw.(string)
			if !ok {
				return nil, errNoPresentation
			}
			presentation, err := evidence.ParseSDJWTPresentation(encoded)
			if err != nil {
				return nil, fmt.Errorf("presentation[%d]: %w", index, err)
			}
			presentations[index] = presentation
		}
		return presentations, nil
	case string:
		if json.Valid([]byte(strings.TrimSpace(typed))) {
			return fromDecodedVPToken(evidence.ParseSDJWTVPTokenPresentationsJSON(typed))
		}
	case map[string]any:
		encoded, err := json.Marshal(typed)
		if err != nil {
			return nil, errNoPresentation
		}
		return fromDecodedVPToken(evidence.ParseSDJWTVPTokenPresentationsJSON(string(encoded)))
	}
	presentation, err := sdjwtPresentation(value)
	if err != nil {
		return nil, err
	}
	return []*evidence.SDJWTPresentation{presentation}, nil
}

func sdjwtProtectedHeaders(value any) (map[string]any, error) {
	presentation, err := sdjwtPresentation(value)
	if err != nil {
		return nil, err
	}
	return presentation.ProtectedHeaders, nil
}

const pidSDJWTVCTPrefix = "urn:eudi:pid:"

func (PIDSDJWTVCTValidator) ID() string { return "pid.sdjwt_vct_pid" }

func (PIDSDJWTVCTValidator) Validate(_ context.Context, input Input) Result {
	value, failure := sdjwtClaim(input.Value, "vct")
	if failure != nil {
		return *failure
	}
	text, ok := value.(string)
	if !ok {
		return Result{
			Status:  StatusFail,
			Message: fmt.Sprintf(`claim "vct" is %T, expected string`, value),
		}
	}
	if !strings.HasPrefix(text, pidSDJWTVCTPrefix) {
		return Result{
			Status:  StatusFail,
			Message: fmt.Sprintf(`claim "vct" does not start with %q`, pidSDJWTVCTPrefix),
		}
	}
	return Result{
		Status:  StatusPass,
		Message: fmt.Sprintf(`claim "vct" starts with %q`, pidSDJWTVCTPrefix),
	}
}

type PIDSDJWTMandatoryClaimsValidator struct{}

func (PIDSDJWTMandatoryClaimsValidator) ID() string {
	return "pid.sdjwt_required_mandatory_claims_present"
}

func (PIDSDJWTMandatoryClaimsValidator) Validate(_ context.Context, input Input) Result {
	params, err := DecodeParams[struct {
		RequiredElements []string `json:"required_elements"`
	}](input.Params)
	if err != nil {
		return Result{Status: StatusError, Message: err.Error()}
	}
	if len(params.RequiredElements) == 0 {
		return Result{
			Status:  StatusError,
			Message: "required_elements param is required",
		}
	}

	missing := []string{}
	for _, claim := range params.RequiredElements {
		_, found, err := claimFromValue(input.Value, claim)
		if err != nil {
			return rejectedSDJWT(err)
		}
		if !found {
			missing = append(missing, claim)
		}
	}
	if len(missing) > 0 {
		return Result{
			Status:  StatusFail,
			Message: fmt.Sprintf("required mandatory PID SD-JWT claims are missing: %v", missing),
		}
	}
	return Result{
		Status:  StatusPass,
		Message: "all required mandatory PID SD-JWT claims are present",
	}
}

func decodeClaimParam(params map[string]any) (string, error) {
	decoded, err := DecodeParams[struct {
		Claim string `json:"claim"`
	}](params)
	if err != nil {
		return "", err
	}
	if decoded.Claim == "" {
		return "", errors.New(claimParamRequired)
	}
	return decoded.Claim, nil
}

// lookupSDJWTClaim resolves a dotted claim path against evidence that is
// either a decoded claims object, a compact SD-JWT presentation, or the
// decoded vp_token object the capture pipeline binds. The error is set only
// when the evidence carries a presentation the parser rejected.
func lookupSDJWTClaim(value any, claim string) (any, bool, error) {
	if claims, ok := value.(map[string]any); ok {
		if resolved, found := resolveObjectPath(claims, claim); found {
			return resolved, true, nil
		}
	}
	presentation, err := sdjwtPresentation(value)
	if errors.Is(err, errNoPresentation) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	resolved, found := resolveObjectPath(presentation.Claims, claim)
	return resolved, found, nil
}

// sdjwtClaim resolves a claim like lookupSDJWTClaim and returns the failing
// result when the claim is missing or the presented SD-JWT was rejected.
func sdjwtClaim(value any, claim string) (any, *Result) {
	resolved, found, err := lookupSDJWTClaim(value, claim)
	if err != nil {
		result := rejectedSDJWT(err)
		return nil, &result
	}
	if !found {
		result := missingClaim(claim)
		return nil, &result
	}
	return resolved, nil
}

func claimFromValue(value any, claim string) (any, bool, error) {
	got, found, err := lookupSDJWTClaim(value, claim)
	if err != nil || found {
		return got, found, err
	}
	root, ok := value.(map[string]any)
	if !ok {
		return nil, false, nil
	}
	if namespaces, ok := root["namespaces"].(map[string]any); ok {
		for _, rawNamespace := range namespaces {
			namespace, ok := rawNamespace.(map[string]any)
			if !ok {
				continue
			}
			if got, ok := namespace[claim]; ok {
				return got, true, nil
			}
		}
	}
	return nil, false, nil
}

func valueTypeName(value any) string {
	switch value.(type) {
	case string:
		return "string"
	case float64, float32, int, int64, int32, uint, uint64, uint32:
		return "number"
	case bool:
		return "boolean"
	case []any:
		return "array"
	case map[string]any:
		return "object"
	default:
		if value == nil {
			return "null"
		}
		return reflect.TypeOf(value).String()
	}
}

func validateUTF8Vectors(params map[string]any) *Result {
	vectors, err := decodeVectors(params)
	if err != nil {
		return &Result{Status: StatusError, Message: err.Error()}
	}
	if len(vectors.Positive) == 0 && len(vectors.Negative) == 0 {
		return nil
	}

	for _, path := range vectors.Positive {
		file, err := loadVectorFile(path)
		if err != nil {
			return &Result{Status: StatusError, Message: err.Error()}
		}
		for _, tc := range file.Cases {
			data, err := vectorCaseBytes(tc)
			if err != nil {
				return &Result{Status: StatusError, Message: err.Error()}
			}
			if !utf8.Valid(data) {
				return &Result{
					Status:  StatusFail,
					Message: fmt.Sprintf("positive UTF-8 vector %q is invalid", tc.ID),
				}
			}
		}
	}

	for _, path := range vectors.Negative {
		file, err := loadVectorFile(path)
		if err != nil {
			return &Result{Status: StatusError, Message: err.Error()}
		}
		for _, tc := range file.Cases {
			data, err := vectorCaseBytes(tc)
			if err != nil {
				return &Result{Status: StatusError, Message: err.Error()}
			}
			if utf8.Valid(data) {
				return &Result{
					Status:  StatusFail,
					Message: fmt.Sprintf("negative UTF-8 vector %q is valid", tc.ID),
				}
			}
		}
	}

	return nil
}
