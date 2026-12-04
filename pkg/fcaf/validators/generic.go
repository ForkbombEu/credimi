// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package validators

import (
	"context"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/golang-jwt/jwt/v5"
)

const fieldParamRequired = "field param is required"

type EvidencePresentValidator struct{}

func (EvidencePresentValidator) ID() string {
	return "evidence.present"
}

type EvidenceNonEmptyValidator struct{}

func (EvidenceNonEmptyValidator) ID() string {
	return "evidence.non_empty"
}

type EvidenceMinimumItemsValidator struct{}

func (EvidenceMinimumItemsValidator) ID() string {
	return "evidence.minimum_items"
}

func (EvidenceMinimumItemsValidator) Validate(_ context.Context, input Input) Result {
	params, err := DecodeParams[struct {
		MinItems int `json:"min_items"`
	}](input.Params)
	if err != nil {
		return Result{Status: StatusError, Message: err.Error()}
	}
	if params.MinItems < 1 {
		return Result{Status: StatusError, Message: "min_items must be greater than zero"}
	}

	var itemCount int
	switch value := input.Value.(type) {
	case []any:
		itemCount = len(value)
	case []string:
		itemCount = len(value)
	default:
		return Result{
			Status:  StatusFail,
			Message: fmt.Sprintf("evidence value is %T, expected array", input.Value),
		}
	}
	if itemCount < params.MinItems {
		return Result{
			Status: StatusFail,
			Message: fmt.Sprintf(
				"evidence contains %d item(s), expected at least %d",
				itemCount,
				params.MinItems,
			),
		}
	}
	return Result{
		Status:  StatusPass,
		Message: fmt.Sprintf("evidence contains at least %d item(s)", params.MinItems),
	}
}

func (EvidenceNonEmptyValidator) Validate(_ context.Context, input Input) Result {
	nonEmpty := false
	switch value := input.Value.(type) {
	case string:
		nonEmpty = value != ""
	case []any:
		nonEmpty = len(value) > 0
	case []string:
		nonEmpty = len(value) > 0
	case map[string]any:
		nonEmpty = len(value) > 0
	}
	if !nonEmpty {
		return Result{Status: StatusFail, Message: "evidence value is empty"}
	}
	return Result{Status: StatusPass, Message: "evidence value is non-empty"}
}

func (EvidencePresentValidator) Validate(_ context.Context, input Input) Result {
	if input.Value == nil {
		return Result{Status: StatusFail, Message: "evidence value is missing"}
	}
	return Result{Status: StatusPass, Message: "evidence value is present"}
}

// FCAFSkippedValidator records that the setup a test requires cannot be built
// with the available verifier, issuer or infrastructure, so the test reports
// skipped with the missing prerequisite instead of asserting on unrelated
// evidence.
type FCAFSkippedValidator struct{}

func (FCAFSkippedValidator) ID() string { return "fcaf.skipped" }

func (FCAFSkippedValidator) Validate(_ context.Context, input Input) Result {
	params, err := DecodeParams[struct {
		Reason string `json:"reason"`
	}](input.Params)
	if err != nil {
		return Result{Status: StatusError, Message: err.Error()}
	}
	if params.Reason == "" {
		return Result{Status: StatusError, Message: "reason param is required"}
	}
	return Result{Status: StatusSkipped, Message: params.Reason}
}

// FCAFNotApplicableValidator records that a source test's Wallet expectation
// cannot apply to the SUT, so the test reports not applicable instead of a pass
// or a failure. The engine folds pass + not_applicable into not_applicable,
// while any fail/error/blocked dominates.
//
// Two grounds are sanctioned (.agents/HITL.md, 2026-10-14 and 2026-10-21):
//
//   - the source's own relevancy is EUDI_forbidden, whatever its expected
//     result; such a test carries this assertion alone and no Wallet
//     interaction (scenario fcaf-wallet-solution-relying-party-eudi-forbidden);
//   - the SUT's own capabilities refute the source's precondition, so the test
//     is not about this Wallet (WS_RP_MS_ProtocolMessages__011/018,
//     WS_RP_MS_Metadata__134).
//
// A precondition the harness cannot build is a different case: that is
// fcaf.skipped, and its reason must name the unbuilt precondition, never the
// Wallet's behaviour.
type FCAFNotApplicableValidator struct{}

func (FCAFNotApplicableValidator) ID() string { return "fcaf.not_applicable" }

func (FCAFNotApplicableValidator) Validate(_ context.Context, input Input) Result {
	params, err := DecodeParams[struct {
		Reason string `json:"reason"`
	}](input.Params)
	if err != nil {
		return Result{Status: StatusError, Message: err.Error()}
	}
	if params.Reason == "" {
		return Result{Status: StatusError, Message: "reason param is required"}
	}
	return Result{Status: StatusNotApplicable, Message: params.Reason}
}

type JSONFieldRequiredValidator struct{}

func (JSONFieldRequiredValidator) ID() string {
	return "json.field_required"
}

type JSONFieldEqualsValidator struct{}

func (JSONFieldEqualsValidator) ID() string {
	return "json.field_equals"
}

type JSONFieldPresenceValidator struct{}

func (JSONFieldPresenceValidator) ID() string {
	return "json.field_presence"
}

type JSONFieldStringPrefixValidator struct{}

func (JSONFieldStringPrefixValidator) ID() string {
	return "json.field_string_prefix"
}

func (JSONFieldStringPrefixValidator) Validate(_ context.Context, input Input) Result {
	params, err := DecodeParams[struct {
		Field  string `json:"field"`
		Prefix string `json:"prefix"`
	}](input.Params)
	if err != nil {
		return Result{Status: StatusError, Message: err.Error()}
	}
	if params.Field == "" {
		return Result{Status: StatusError, Message: fieldParamRequired}
	}
	if params.Prefix == "" {
		return Result{Status: StatusError, Message: "prefix param is required"}
	}
	obj, ok := input.Value.(map[string]any)
	if !ok {
		return Result{
			Status:  StatusFail,
			Message: fmt.Sprintf("input is %T, expected object", input.Value),
		}
	}
	value, ok := obj[params.Field]
	if !ok {
		return Result{
			Status:  StatusFail,
			Message: fmt.Sprintf("required field %q is missing", params.Field),
		}
	}
	actual, ok := value.(string)
	if !ok {
		return Result{
			Status:  StatusFail,
			Message: fmt.Sprintf("field %q is %T, expected string", params.Field, value),
		}
	}
	if !strings.HasPrefix(actual, params.Prefix) {
		return Result{
			Status:  StatusFail,
			Message: fmt.Sprintf("field %q does not start with %q", params.Field, params.Prefix),
		}
	}
	return Result{
		Status:  StatusPass,
		Message: fmt.Sprintf("field %q starts with %q", params.Field, params.Prefix),
	}
}

// Validate checks input[field]; with a select param, each selected value is
// the input (see onSelection).
func (JSONFieldPresenceValidator) Validate(_ context.Context, input Input) Result {
	return onSelection(input, validateJSONFieldPresence)
}

func validateJSONFieldPresence(input Input) Result {
	params, err := DecodeParams[struct {
		Field   string `json:"field"`
		Present bool   `json:"present"`
	}](input.Params)
	if err != nil {
		return Result{Status: StatusError, Message: err.Error()}
	}
	if params.Field == "" {
		return Result{Status: StatusError, Message: fieldParamRequired}
	}
	if _, ok := input.Params["present"]; !ok {
		return Result{Status: StatusError, Message: "present param is required"}
	}
	obj, ok := input.Value.(map[string]any)
	if !ok {
		return Result{
			Status:  StatusFail,
			Message: fmt.Sprintf("input is %T, expected object", input.Value),
		}
	}
	_, exists := obj[params.Field]
	if exists != params.Present {
		expectation := "absent"
		if params.Present {
			expectation = "present"
		}
		return Result{
			Status:  StatusFail,
			Message: fmt.Sprintf("field %q is not %s", params.Field, expectation),
		}
	}
	expectation := "absent"
	if params.Present {
		expectation = "present"
	}
	return Result{
		Status:  StatusPass,
		Message: fmt.Sprintf("field %q is %s", params.Field, expectation),
	}
}

type JWTHeaderFieldEqualsValidator struct{}

func (JWTHeaderFieldEqualsValidator) ID() string {
	return "jwt.header_field_equals"
}

func (JWTHeaderFieldEqualsValidator) Validate(_ context.Context, input Input) Result {
	return validateJWTFieldEquals(input, 0, "header")
}

type JWTPayloadFieldEqualsValidator struct{}

func (JWTPayloadFieldEqualsValidator) ID() string {
	return "jwt.payload_field_equals"
}

func (JWTPayloadFieldEqualsValidator) Validate(_ context.Context, input Input) Result {
	return validateJWTFieldEquals(input, 1, "payload")
}

func validateJWTFieldEquals(input Input, partIndex int, partName string) Result {
	params, err := DecodeParams[struct {
		Field string `json:"field"`
		Value any    `json:"value"`
	}](input.Params)
	if err != nil {
		return Result{Status: StatusError, Message: err.Error()}
	}
	if params.Field == "" {
		return Result{Status: StatusError, Message: fieldParamRequired}
	}
	part, err := compactJWTPart(input.Value, partIndex)
	if err != nil {
		return Result{Status: StatusFail, Message: err.Error()}
	}
	actual, exists := part[params.Field]
	if !exists {
		return Result{
			Status:  StatusFail,
			Message: fmt.Sprintf("JWT %s field %q is missing", partName, params.Field),
		}
	}
	if !reflect.DeepEqual(actual, params.Value) {
		return Result{
			Status: StatusFail,
			Message: fmt.Sprintf(
				"JWT %s field %q is %v, expected %v",
				partName,
				params.Field,
				actual,
				params.Value,
			),
		}
	}
	return Result{
		Status: StatusPass,
		Message: fmt.Sprintf(
			"JWT %s field %q equals %v",
			partName,
			params.Field,
			params.Value,
		),
	}
}

type JWTPayloadObjectKeysAllowedValidator struct{}

func (JWTPayloadObjectKeysAllowedValidator) ID() string {
	return "jwt.payload_object_keys_allowed"
}

type JWTHeaderFieldPresenceValidator struct{}

func (JWTHeaderFieldPresenceValidator) ID() string {
	return "jwt.header_field_presence"
}

func (JWTHeaderFieldPresenceValidator) Validate(_ context.Context, input Input) Result {
	return validateJWTFieldPresence(input, 0, "header")
}

type JWTPayloadFieldPresenceValidator struct{}

func (JWTPayloadFieldPresenceValidator) ID() string {
	return "jwt.payload_field_presence"
}

func (JWTPayloadFieldPresenceValidator) Validate(_ context.Context, input Input) Result {
	return validateJWTFieldPresence(input, 1, "payload")
}

func validateJWTFieldPresence(input Input, partIndex int, partName string) Result {
	params, err := DecodeParams[struct {
		Field   string `json:"field"`
		Present bool   `json:"present"`
	}](input.Params)
	if err != nil {
		return Result{Status: StatusError, Message: err.Error()}
	}
	if params.Field == "" {
		return Result{Status: StatusError, Message: fieldParamRequired}
	}
	if _, ok := input.Params["present"]; !ok {
		return Result{Status: StatusError, Message: "present param is required"}
	}
	part, err := compactJWTPart(input.Value, partIndex)
	if err != nil {
		return Result{Status: StatusFail, Message: err.Error()}
	}
	_, exists := part[params.Field]
	if exists != params.Present {
		expectation := "absent"
		if params.Present {
			expectation = "present"
		}
		return Result{
			Status:  StatusFail,
			Message: fmt.Sprintf("JWT %s field %q is not %s", partName, params.Field, expectation),
		}
	}
	expectation := "absent"
	if params.Present {
		expectation = "present"
	}
	return Result{
		Status:  StatusPass,
		Message: fmt.Sprintf("JWT %s field %q is %s", partName, params.Field, expectation),
	}
}

type JWTPayloadFieldsDifferValidator struct{}

func (JWTPayloadFieldsDifferValidator) ID() string {
	return "jwt.payload_fields_differ"
}

func (JWTPayloadFieldsDifferValidator) Validate(_ context.Context, input Input) Result {
	params, err := DecodeParams[struct {
		First  string `json:"first"`
		Second string `json:"second"`
	}](input.Params)
	if err != nil {
		return Result{Status: StatusError, Message: err.Error()}
	}
	if params.First == "" || params.Second == "" {
		return Result{Status: StatusError, Message: "first and second params are required"}
	}
	payload, err := compactJWTPart(input.Value, 1)
	if err != nil {
		return Result{Status: StatusFail, Message: err.Error()}
	}
	first, firstExists := payload[params.First]
	second, secondExists := payload[params.Second]
	if !firstExists || !secondExists {
		return Result{
			Status: StatusFail,
			Message: fmt.Sprintf(
				"JWT payload fields %q and %q must both be present",
				params.First,
				params.Second,
			),
		}
	}
	if reflect.DeepEqual(first, second) {
		return Result{
			Status: StatusFail,
			Message: fmt.Sprintf(
				"JWT payload fields %q and %q are equal",
				params.First,
				params.Second,
			),
		}
	}
	return Result{
		Status:  StatusPass,
		Message: fmt.Sprintf("JWT payload fields %q and %q differ", params.First, params.Second),
	}
}

func (JWTPayloadObjectKeysAllowedValidator) Validate(_ context.Context, input Input) Result {
	params, err := DecodeParams[struct {
		Field       string   `json:"field"`
		AllowedKeys []string `json:"allowed_keys"`
	}](input.Params)
	if err != nil {
		return Result{Status: StatusError, Message: err.Error()}
	}
	if params.Field == "" {
		return Result{Status: StatusError, Message: fieldParamRequired}
	}
	if len(params.AllowedKeys) == 0 {
		return Result{Status: StatusError, Message: "allowed_keys param is required"}
	}
	payload, err := compactJWTPart(input.Value, 1)
	if err != nil {
		return Result{Status: StatusFail, Message: err.Error()}
	}
	value, exists := payload[params.Field]
	if !exists {
		return Result{
			Status:  StatusFail,
			Message: fmt.Sprintf("JWT payload field %q is missing", params.Field),
		}
	}
	object, ok := value.(map[string]any)
	if !ok {
		return Result{
			Status:  StatusFail,
			Message: fmt.Sprintf("JWT payload field %q is not an object", params.Field),
		}
	}
	allowed := make(map[string]struct{}, len(params.AllowedKeys))
	for _, key := range params.AllowedKeys {
		allowed[key] = struct{}{}
	}
	for key := range object {
		if _, ok := allowed[key]; !ok {
			return Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					"JWT payload field %q contains undefined key %q",
					params.Field,
					key,
				),
			}
		}
	}
	return Result{
		Status:  StatusPass,
		Message: fmt.Sprintf("JWT payload field %q contains only allowed keys", params.Field),
	}
}

func compactJWTPart(value any, index int) (map[string]any, error) {
	token, ok := value.(string)
	if !ok {
		return nil, fmt.Errorf("input is %T, expected compact JWT", value)
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, fmt.Errorf("input is not a compact JWT")
	}
	partJSON, err := base64.RawURLEncoding.DecodeString(parts[index])
	if err != nil {
		return nil, fmt.Errorf("JWT part %d is not base64url encoded", index)
	}
	var part map[string]any
	if err := json.Unmarshal(partJSON, &part); err != nil {
		return nil, fmt.Errorf("JWT part %d is not a JSON object", index)
	}
	return part, nil
}

// Validate checks that input[field] equals value, or, with one_of instead of
// value, any of its elements.
func (JSONFieldEqualsValidator) Validate(_ context.Context, input Input) Result {
	params, err := DecodeParams[struct {
		Field string `json:"field"`
		Value any    `json:"value"`
		OneOf []any  `json:"one_of"`
	}](input.Params)
	if err != nil {
		return Result{Status: StatusError, Message: err.Error()}
	}
	if params.Field == "" {
		return Result{Status: StatusError, Message: fieldParamRequired}
	}
	_, hasValue := input.Params["value"]
	_, hasOneOf := input.Params["one_of"]
	if hasValue && hasOneOf {
		return Result{Status: StatusError, Message: "value and one_of are exclusive"}
	}
	obj, ok := input.Value.(map[string]any)
	if !ok {
		return Result{
			Status:  StatusFail,
			Message: fmt.Sprintf("input is %T, expected object", input.Value),
		}
	}
	actual, exists := obj[params.Field]
	if !exists {
		return Result{
			Status:  StatusFail,
			Message: fmt.Sprintf("field %q is missing", params.Field),
		}
	}
	if hasOneOf {
		if !slices.ContainsFunc(params.OneOf, func(value any) bool {
			return reflect.DeepEqual(actual, value)
		}) {
			return Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					"field %q is %v, expected one of %v",
					params.Field,
					actual,
					params.OneOf,
				),
			}
		}
		return Result{
			Status:  StatusPass,
			Message: fmt.Sprintf("field %q is one of %v", params.Field, params.OneOf),
		}
	}
	if !reflect.DeepEqual(actual, params.Value) {
		return Result{
			Status: StatusFail,
			Message: fmt.Sprintf(
				"field %q is %v, expected %v",
				params.Field,
				actual,
				params.Value,
			),
		}
	}
	return Result{
		Status:  StatusPass,
		Message: fmt.Sprintf("field %q equals %v", params.Field, params.Value),
	}
}

// Validate checks input[field]; with a select param, each selected value is
// the input (see onSelection).
func (JSONFieldRequiredValidator) Validate(_ context.Context, input Input) Result {
	return onSelection(input, validateJSONFieldRequired)
}

func validateJSONFieldRequired(input Input) Result {
	params, err := DecodeParams[struct {
		Field string `json:"field"`
	}](input.Params)
	if err != nil {
		return Result{Status: StatusError, Message: err.Error()}
	}
	if params.Field == "" {
		return Result{Status: StatusError, Message: fieldParamRequired}
	}
	obj, ok := input.Value.(map[string]any)
	if !ok {
		return Result{
			Status:  StatusFail,
			Message: fmt.Sprintf("input is %T, expected object", input.Value),
		}
	}
	if _, ok := obj[params.Field]; !ok {
		return Result{
			Status:  StatusFail,
			Message: fmt.Sprintf("required field %q is missing", params.Field),
		}
	}
	return Result{
		Status:  StatusPass,
		Message: fmt.Sprintf("required field %q is present", params.Field),
	}
}

type MDocNamespaceElementPresentValidator struct{}

func (MDocNamespaceElementPresentValidator) ID() string {
	return "mdoc.namespace_element_present"
}

func (MDocNamespaceElementPresentValidator) Validate(_ context.Context, input Input) Result {
	params, err := decodeMDocElementParams(input.Params)
	if err != nil {
		return Result{Status: StatusError, Message: err.Error()}
	}
	presentation, err := mdocPresentation(input.Value)
	if err != nil {
		return wrongMDocInput(input.Value, err)
	}
	if document, exists := presentation.Document(pidMDocType); exists {
		if code, hasError := document.Errors[params.Namespace][params.Element]; hasError {
			return invalidMDocElement(
				params,
				fmt.Errorf("document contains ErrorItem code %d", code),
			)
		}
	}
	if _, exists := presentation.Element(params.Namespace, params.Element); !exists {
		return invalidMDocElement(params, fmt.Errorf("element is missing"))
	}
	return validMDocElement(params, "is present without an ErrorItem")
}

type JOSEJWSSignedRequestValidator struct{}

func (JOSEJWSSignedRequestValidator) ID() string {
	return "jose.jws_signed_request"
}

func (JOSEJWSSignedRequestValidator) Validate(_ context.Context, input Input) Result {
	token, ok := input.Value.(string)
	if !ok {
		return Result{
			Status:  StatusFail,
			Message: fmt.Sprintf("input is %T, expected compact JWS", input.Value),
		}
	}
	if err := verifyJWSRequest(token); err != nil {
		return Result{
			Status:  StatusFail,
			Message: fmt.Sprintf("signed request verification failed: %v", err),
		}
	}
	return Result{Status: StatusPass, Message: "signed request JWS signature is valid"}
}

type JOSEJWSInvalidSignatureValidator struct{}

func (JOSEJWSInvalidSignatureValidator) ID() string {
	return "jose.jws_invalid_signature"
}

func (JOSEJWSInvalidSignatureValidator) Validate(_ context.Context, input Input) Result {
	token, ok := input.Value.(string)
	if !ok {
		return Result{
			Status:  StatusFail,
			Message: fmt.Sprintf("input is %T, expected compact JWS", input.Value),
		}
	}
	err := verifyJWSRequest(token)
	if err == nil {
		return Result{Status: StatusFail, Message: "signed request JWS signature is valid"}
	}
	if !errors.Is(err, jwt.ErrTokenSignatureInvalid) {
		return Result{
			Status: StatusFail,
			Message: fmt.Sprintf(
				"signed request is invalid for a reason other than its signature: %v",
				err,
			),
		}
	}
	return Result{Status: StatusPass, Message: "signed request JWS signature is invalid"}
}

// verifyJWSRequest checks only the signature against the x5c leaf key. Time
// claims are skipped: validation runs on captured evidence after the Request
// Object's short exp has passed.
func verifyJWSRequest(token string) error {
	_, err := jwt.Parse(token, func(parsed *jwt.Token) (any, error) {
		x5c, ok := parsed.Header["x5c"].([]any)
		if !ok || len(x5c) == 0 {
			return nil, fmt.Errorf("JWS header x5c certificate chain is missing")
		}
		certificateDER, ok := x5c[0].(string)
		if !ok {
			return nil, fmt.Errorf("JWS header x5c leaf certificate is not a string")
		}
		certificateBytes, err := base64.StdEncoding.DecodeString(certificateDER)
		if err != nil {
			return nil, fmt.Errorf("decode JWS x5c leaf certificate: %w", err)
		}
		certificate, err := x509.ParseCertificate(certificateBytes)
		if err != nil {
			return nil, fmt.Errorf("parse JWS x5c leaf certificate: %w", err)
		}
		return certificate.PublicKey, nil
	}, jwt.WithoutClaimsValidation())
	return err
}

type JOSEJWEEncryptedResponseValidator struct{}

func (JOSEJWEEncryptedResponseValidator) ID() string {
	return "jose.jwe_encrypted_response"
}

func (JOSEJWEEncryptedResponseValidator) Validate(_ context.Context, input Input) Result {
	switch typed := input.Value.(type) {
	case string:
		if len(strings.Split(typed, ".")) == 5 {
			return Result{Status: StatusPass, Message: "compact JWE response is present"}
		}
		return Result{Status: StatusFail, Message: "response is not a compact JWE"}
	case map[string]any:
		if _, ok := typed["ciphertext"]; ok {
			return Result{Status: StatusPass, Message: "JSON JWE response is present"}
		}
		return Result{Status: StatusFail, Message: "response does not contain JWE ciphertext"}
	default:
		return Result{
			Status:  StatusFail,
			Message: fmt.Sprintf("input is %T, expected string or object", input.Value),
		}
	}
}

// OID4VPNoPresentationValidator fails when a Verifier session shows that the
// Wallet answered an Authorization Request with a presentation. FCAF negative
// tests accept a rejection either as no Authorization Response at all or as an
// error response without a vp_token; any other response fails.
type OID4VPNoPresentationValidator struct{}

func (OID4VPNoPresentationValidator) ID() string {
	return "oid4vp.no_presentation_returned"
}

func (OID4VPNoPresentationValidator) Validate(_ context.Context, input Input) Result {
	return guardWalletEngagement(input.Value, validateNoPresentationReturned(input.Value))
}

func validateNoPresentationReturned(value any) Result {
	session, ok := value.(map[string]any)
	if !ok {
		return Result{
			Status:  StatusFail,
			Message: fmt.Sprintf("session evidence is %T, expected object", value),
		}
	}
	if _, submitted := session["decoded_presentations"]; submitted {
		return Result{
			Status:  StatusFail,
			Message: "wallet returned a presentation for a request it had to reject",
		}
	}
	if presentation, _ := findObjectKey(session, "vp_token"); isEmptyDCQLValue(presentation) {
		if code := normalizeString(findWalletError(session)); code != "" {
			return Result{
				Status:  StatusPass,
				Message: fmt.Sprintf("wallet rejected the request with error %q", code),
			}
		}
	}
	if checks, ok := session["checks"].(map[string]any); ok {
		if valid, recorded := checks["presentation_valid"]; recorded && valid != nil {
			return Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					"wallet submitted an authorization response (presentation_valid=%v) for a request it had to reject",
					valid,
				),
			}
		}
	}
	status, _ := session["status"].(string)
	switch status {
	case "presentation_validated", "presentation_invalid":
		return Result{
			Status: StatusFail,
			Message: fmt.Sprintf(
				"verifier session reached %q, so the wallet did not reject the request",
				status,
			),
		}
	case "":
		return Result{Status: StatusFail, Message: "session evidence does not contain status"}
	}
	return Result{
		Status:  StatusPass,
		Message: fmt.Sprintf("wallet returned no presentation; session stopped at %q", status),
	}
}

// SDJWTPresentationDigestAlgorithmValidator decides a source test whose
// requirement is conditional on the Wallet's supported hash functions: the
// Wallet must not present a credential digested with an algorithm it does not
// support. A Wallet that presents it has demonstrated support, which puts it
// outside the source's profile applicability instead of in breach of it, so
// that case is reported as not applicable rather than as a failure. With
// require_error, a Wallet inside the applicability must also have answered
// with an error and no presentation.
type SDJWTPresentationDigestAlgorithmValidator struct{}

func (SDJWTPresentationDigestAlgorithmValidator) ID() string {
	return "sdjwt.presentation_digest_algorithm_unsupported"
}

func (SDJWTPresentationDigestAlgorithmValidator) Validate(_ context.Context, input Input) Result {
	return guardWalletEngagement(input.Value, validatePresentationDigestAlgorithm(input))
}

func validatePresentationDigestAlgorithm(input Input) Result {
	params, err := DecodeParams[struct {
		DigestAlgorithm string `json:"digest_algorithm"`
		RequireError    bool   `json:"require_error"`
	}](input.Params)
	if err != nil {
		return Result{Status: StatusError, Message: err.Error()}
	}
	if params.DigestAlgorithm == "" {
		return Result{Status: StatusError, Message: "digest_algorithm param is required"}
	}
	session, ok := input.Value.(map[string]any)
	if !ok {
		return Result{
			Status:  StatusFail,
			Message: fmt.Sprintf("session evidence is %T, expected object", input.Value),
		}
	}
	if _, recorded := session["status"]; !recorded {
		return Result{Status: StatusFail, Message: "session evidence does not contain status"}
	}
	decoded, _ := session["decoded_presentations"].(map[string]any)
	for queryID, raw := range decoded {
		entries, ok := raw.([]any)
		if !ok {
			return Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					"decoded_presentations[%q] is %T, expected array",
					queryID,
					raw,
				),
			}
		}
		for index, entry := range entries {
			presentation, ok := entry.(map[string]any)
			if !ok {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"decoded_presentations[%q][%d] is %T, expected object",
						queryID,
						index,
						entry,
					),
				}
			}
			algorithm, _ := presentation["digest_algorithm"].(string)
			if algorithm == params.DigestAlgorithm {
				return Result{
					Status: StatusNotApplicable,
					Message: fmt.Sprintf(
						"wallet presented a credential digested with %q, so it supports that hash function and the source's profile applicability does not hold",
						params.DigestAlgorithm,
					),
				}
			}
		}
	}
	if params.RequireError {
		if presentation, _ := findObjectKey(session, "vp_token"); !isEmptyDCQLValue(presentation) {
			return Result{
				Status:  StatusFail,
				Message: "wallet returned vp_token instead of an error",
			}
		}
		errorValue := findWalletError(session)
		if code := normalizeString(errorValue); code != "" {
			return Result{
				Status: StatusPass,
				Message: fmt.Sprintf(
					"wallet answered the %q-digested credential request with error %q",
					params.DigestAlgorithm,
					code,
				),
			}
		}
		return Result{
			Status:  StatusFail,
			Message: "wallet returned neither a presentation nor an error",
		}
	}
	return Result{
		Status: StatusPass,
		Message: fmt.Sprintf(
			"wallet returned no presentation digested with %q",
			params.DigestAlgorithm,
		),
	}
}
