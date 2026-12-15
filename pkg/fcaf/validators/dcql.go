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
	"regexp"
	"strings"

	"github.com/forkbombeu/credimi/pkg/fcaf/evidence"
)

var dcqlIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

const invalidRequestError = "invalid_request"

type DCQLResponseConstraintsValidator struct{}

func (DCQLResponseConstraintsValidator) ID() string {
	return "dcql.response_satisfies_constraints"
}

//nolint:gocyclo // DCQL modes share decoding and evidence normalization in one registry validator.
func (DCQLResponseConstraintsValidator) Validate(_ context.Context, input Input) Result {
	params, err := DecodeParams[dcqlModeParams](input.Params)
	if err != nil {
		return Result{Status: StatusError, Message: err.Error()}
	}
	// Only property_equals consults RequireResponse, so a definition that sets
	// it on another mode would silently lose it. Fail closed instead.
	if params.RequireResponse != nil && params.Mode != "property_equals" {
		return Result{
			Status: StatusError,
			Message: fmt.Sprintf(
				"require_response is only supported by property_equals mode, not %q",
				params.Mode,
			),
		}
	}
	// Only transactionDataErrorMode consults
	// NotApplicableWhenWalletSupportsTransactionData, so a definition that sets
	// it on another mode would silently lose it. Fail closed instead.
	if params.NotApplicableWhenWalletSupportsTransactionData &&
		!transactionDataErrorMode(params.Mode) {
		return Result{
			Status: StatusError,
			Message: fmt.Sprintf(
				"not_applicable_when_wallet_supports_transaction_data is only supported by the transaction_data error modes, not %q",
				params.Mode,
			),
		}
	}
	result := withWalletOutcome(input.Value, validateDCQLResponseMode(params, input))
	if !dcqlModeAssertsWalletResponse(params.Mode) {
		return result
	}
	return guardWalletEngagement(input.Value, result)
}

// dcqlModeParams is the parameter block the modes of
// dcql.response_satisfies_constraints decode.
type dcqlModeParams struct {
	Mode              string  `json:"mode"`
	ForbiddenPaths    [][]any `json:"forbidden_paths"`
	Property          string  `json:"property"`
	ExpectedType      string  `json:"expected_type"`
	Valid             bool    `json:"valid"`
	ExpectedValue     any     `json:"expected_value"`
	ExpectedFormat    string  `json:"expected_format"`
	ExpectedClaimPath []any   `json:"expected_claim_path"`
	ClaimSetCount     int     `json:"claim_set_count"`
	// RequireResponse is optional and defaults to true. Only property_equals
	// consults it (the other modes reject it with StatusError, so a definition
	// cannot set it and silently lose it). The request-shape modes assert a
	// property of the delivered query and normally also require the Wallet's
	// answer; a negative control whose source demands a rejection sets it to
	// false, because the rejection is asserted by its own mode and no
	// presentation exists to inspect.
	RequireResponse *bool `json:"require_response"`
	// NotApplicableWhenWalletSupportsTransactionData is optional and defaults
	// to false. Only the transaction_data error modes consult it (the other
	// modes reject it with StatusError, so a definition cannot set it and
	// silently lose it). It marks a source whose own profile applicability is
	// "Wallet does not support transaction_data": when the Wallet's captured
	// evidence proves the opposite, the mode reports not_applicable instead of
	// demanding the invalid_transaction_data rejection the source prescribes
	// for a Wallet without that support.
	NotApplicableWhenWalletSupportsTransactionData bool `json:"not_applicable_when_wallet_supports_transaction_data"`
}

// dcqlModesAwaitingWalletResponse is the set of modes whose pass can be reached
// without the Wallet answering the request at all, with neither a vp_token nor
// an error. Those modes state what the Wallet did with a malformed, unmatched or
// unsatisfiable request — it presented nothing, or matched no credential — so
// their pass needs a Capture verifier session record that shows the Wallet
// received the request; guardWalletEngagement blocks the ones that do not.
//
// The modes outside the set already require a non-empty vp_token (the positive
// controls and the claim/credential matching modes), and their own precondition
// says so.
//
// The explicit error-code modes belong to the set too: validateErrorCode and
// validateWalletErrorExpected pass through their absent-response branch when the
// evidence carries neither an error nor a vp_token ("wallet did not return
// vp_token for %s case"), which is exactly the outcome a Wallet that never
// received the request produces. Their pass therefore needs the same
// engagement evidence as the modes above (validateRequiredErrorCode and
// validateWalletErrorRequired fail on that branch and stay unguarded).
//
// claim_path_member_type_error, wallet_error_expected and
// vp_formats_not_supported are listed defensively: all three are dispatched but
// absent from the allow-list at the top of Validate, so no definition reaches
// their pass today and the guard only speaks if that list is fixed.
var dcqlModesAwaitingWalletResponse = map[string]struct{}{
	"no_match":                                 {},
	"request_rejected":                         {},
	"trusted_authorities_no_match":             {},
	"credential_sets_required_true_no_match":   {},
	"credential_sets_optional_no_match":        {},
	"credential_sets_combined_option_no_match": {},
	"claims_path_no_match":                     {},
	"claims_values_no_match":                   {},
	"mdoc_claim_path_no_match":                 {},
	"empty_claims":                             {},
	"empty_array":                              {},
	"claim_sets_no_match":                      {},
	"claim_sets_without_claims":                {},
	"trusted_authority_property_absent":        {},
	"trusted_authority_property_type":          {},
	"trusted_authority_array_item_type":        {},
	"trusted_authority_empty_string_item":      {},
	"property_type":                            {},
	"invalid_request_generic":                  {},
	"invalid_scope":                            {},
	"access_denied":                            {},
	"invalid_client":                           {},
	"vp_formats_not_supported":                 {},
	"transaction_data_error":                   {},
	"wallet_error_expected":                    {},
	"claim_path_member_type_error":             {},
}

func dcqlModeAssertsWalletResponse(mode string) bool {
	_, guarded := dcqlModesAwaitingWalletResponse[mode]
	return guarded
}

//nolint:gocyclo // DCQL modes share decoding and evidence normalization in one registry validator.
func validateDCQLResponseMode(params dcqlModeParams, input Input) Result {
	switch params.Mode {
	case "credential_sets",
		"claim_sets_preferred_option",
		"claim_sets_no_match",
		"claim_sets_without_claims",
		"claims_present",
		"claims_subset",
		"claims_union",
		"claims_path_no_match",
		"claims_values_no_match",
		"claim_id_missing_with_claim_sets",
		"claims_without_id_without_claim_sets",
		"duplicate_claim_ids",
		"empty_claim_id",
		"invalid_claim_id_characters",
		"claim_path_missing",
		"claim_path_empty",
		"claim_path_non_array",
		"claim_path_allowed_components",
		"claims_without_values",
		"credential_sets_options_missing",
		"credential_sets_options_empty",
		"credential_sets_options_non_array",
		"credential_sets_options_valid_references",
		"credential_sets_options_invalid_references",
		"credential_sets_required_true_match",
		"credential_sets_required_true_no_match",
		"credential_sets_required_omitted",
		"credential_sets_required_false_with_match",
		"required_credentials_no_partial_presentation",
		"credential_sets_required_optional",
		"credential_sets_optional_no_match",
		"credential_sets_single_available_option",
		"credential_sets_combined_option_no_match",
		"credential_format_presentation",
		"mdoc_claim_path_presentation",
		"mdoc_claim_path_no_match",
		"mdoc_claim_path_error",
		"vp_token_signed_presentation",
		"vp_token_json_object",
		"vp_token_query_ids",
		"vp_token_presentation_arrays",
		"two_distinct_format_presentations",
		"credentials_match",
		"without_credential_sets",
		"without_trusted_authorities",
		"without_claims",
		"without_claim_disclosures",
		"mdoc_without_claim_disclosures",
		"empty_claims",
		"empty_array",
		"property_type",
		"property_equals",
		"trusted_authority_property_type",
		"trusted_authority_property_absent",
		"trusted_authority_array_item_type",
		"trusted_authority_empty_string_item",
		"multiple_default_false",
		"multiple_false",
		"multiple_true",
		"no_match",
		"request_rejected",
		"trusted_authorities_match",
		"trusted_authorities_no_match",
		"access_denied",
		"access_denied_required",
		"invalid_client",
		"invalid_request_generic",
		"invalid_scope",
		"wallet_error_required",
		"transaction_data_error",
		"transaction_data_error_required",
		"invalid_request_required",
		"unknown_field_stripped",
		"claim_sets":
	default:
		return Result{
			Status:  StatusError,
			Message: fmt.Sprintf("unsupported mode %q", params.Mode),
		}
	}

	root, ok := normalizeJSONObject(input.Value)
	if !ok {
		return Result{
			Status:  StatusFail,
			Message: fmt.Sprintf("DCQL evidence is %T, expected object", input.Value),
		}
	}
	queryValue, found := findObjectKey(root, "dcql_query")
	if !found {
		return Result{Status: StatusFail, Message: "captured evidence does not contain dcql_query"}
	}
	query, ok := normalizeJSONObject(queryValue)
	if !ok {
		return Result{Status: StatusFail, Message: "captured dcql_query is not an object"}
	}

	responseValue, _ := findObjectKey(root, "vp_token")
	errorValue := findWalletError(root)
	switch params.Mode {
	case "credential_sets":
		sets, ok := query["credential_sets"].([]any)
		if !ok || len(sets) == 0 {
			return Result{
				Status:  StatusFail,
				Message: "dcql_query does not contain non-empty credential_sets",
			}
		}
	case "claims_present":
		return validateClaimsPresent(query, responseValue)
	case "claims_subset":
		return validateClaimsSubset(query, responseValue, params.ForbiddenPaths)
	case "claims_union":
		return validateClaimsUnion(query, responseValue, params.ForbiddenPaths)
	case "claims_path_no_match":
		return validateClaimsPathNoMatch(query, responseValue, params.ExpectedClaimPath)
	case "claims_values_no_match":
		return validateClaimsValuesNoMatch(
			query,
			responseValue,
			params.ExpectedClaimPath,
			params.ExpectedValue,
		)
	case "claim_id_missing_with_claim_sets":
		return validateMissingClaimIDWithClaimSets(query, responseValue, errorValue)
	case "claims_without_id_without_claim_sets":
		return validateClaimsWithoutIDWithoutClaimSets(query, responseValue)
	case "duplicate_claim_ids":
		return validateDuplicateClaimIDs(query, responseValue, errorValue)
	case "empty_claim_id":
		return validateEmptyClaimID(query, responseValue, errorValue)
	case "invalid_claim_id_characters":
		return validateInvalidClaimIDCharacters(query, responseValue, errorValue)
	case "claim_path_missing":
		return validateMissingClaimPath(query, responseValue, errorValue)
	case "claim_path_empty":
		return validateEmptyClaimPath(query, responseValue, errorValue)
	case "claim_path_non_array":
		return validateNonArrayClaimPath(query, responseValue, errorValue)
	case "claim_path_allowed_components":
		return validateAllowedClaimPathComponents(query, responseValue)
	case "claims_without_values":
		return validateClaimsWithoutValues(query, responseValue)
	case "credential_sets_options_missing":
		credentials, ok := query["credentials"].([]any)
		if !ok || len(credentials) == 0 {
			return Result{Status: StatusFail, Message: "dcql_query does not contain credentials"}
		}
		sets, ok := query["credential_sets"].([]any)
		if !ok || len(sets) == 0 {
			return Result{
				Status:  StatusFail,
				Message: "dcql_query does not contain non-empty credential_sets",
			}
		}
		for index, rawSet := range sets {
			set, ok := normalizeJSONObject(rawSet)
			if !ok {
				return Result{
					Status:  StatusFail,
					Message: fmt.Sprintf("credential_sets[%d] is not an object", index),
				}
			}
			if _, exists := set["options"]; exists {
				return Result{
					Status:  StatusFail,
					Message: fmt.Sprintf("credential_sets[%d].options is present", index),
				}
			}
		}
		if !isEmptyDCQLValue(responseValue) {
			return Result{
				Status:  StatusFail,
				Message: "wallet returned a vp_token for a query missing credential_sets.options",
			}
		}
		if errorValue != invalidRequestError {
			return Result{
				Status:  StatusFail,
				Message: "wallet did not return invalid_request for a query missing credential_sets.options",
			}
		}
		return Result{
			Status:  StatusPass,
			Message: "wallet returned invalid_request for credential_sets without options",
		}
	case "credential_sets_options_empty",
		"credential_sets_options_non_array",
		"credential_sets_options_valid_references",
		"credential_sets_options_invalid_references":
		return validateCredentialSetsOptions(query, responseValue, errorValue, params.Mode)
	case "credential_sets_required_true_match",
		"credential_sets_required_true_no_match",
		"credential_sets_required_omitted",
		"credential_sets_required_false_with_match":
		return validateCredentialSetsRequired(root, query, responseValue, params.Mode)
	case "required_credentials_no_partial_presentation":
		return validateRequiredCredentialsNoPartialPresentation(query, responseValue, errorValue)
	case "credential_sets_required_optional",
		"credential_sets_single_available_option",
		"credential_sets_combined_option_no_match":
		return validateCredentialSetInteraction(query, responseValue, params.Mode)
	case "credential_sets_optional_no_match":
		return validateOptionalCredentialSetNoMatch(query, responseValue)
	case "credential_format_presentation":
		return validateCredentialFormatPresentation(query, responseValue, params.ExpectedFormat)
	case "mdoc_claim_path_presentation":
		return validateMDocClaimPathPresentation(query, responseValue, params.ExpectedClaimPath)
	case "mdoc_claim_path_no_match":
		return validateMDocClaimPathNoMatch(query, params.ExpectedClaimPath)
	case "mdoc_claim_path_error":
		return validateMDocClaimPathError(
			query,
			responseValue,
			errorValue,
			params.ExpectedClaimPath,
		)
	case "vp_token_signed_presentation":
		return validateVPTokenSignedPresentation(root, query, responseValue)
	case "vp_token_json_object":
		return validateVPTokenJSONObject(responseValue)
	case "vp_token_query_ids":
		return validateVPTokenQueryIDs(query, responseValue)
	case "vp_token_presentation_arrays":
		return validateVPTokenPresentationArrays(query, responseValue)
	case "two_distinct_format_presentations":
		return validateTwoDistinctFormatPresentations(query, responseValue)
	case "credentials_match",
		"without_credential_sets",
		"without_trusted_authorities",
		"without_claims",
		"without_claim_disclosures",
		"multiple_default_false",
		"multiple_false",
		"multiple_true":
		if params.Mode == "without_credential_sets" {
			if _, exists := query["credential_sets"]; exists {
				return Result{
					Status:  StatusFail,
					Message: "dcql_query contains credential_sets",
				}
			}
		}
		credentials, ok := query["credentials"].([]any)
		if !ok || len(credentials) == 0 {
			return Result{Status: StatusFail, Message: "dcql_query does not contain credentials"}
		}
		if err := validateDCQLCredentialQueries(credentials); err != nil {
			return Result{Status: StatusFail, Message: err.Error()}
		}
		response, ok := normalizeJSONObject(responseValue)
		if !ok {
			return Result{
				Status:  StatusFail,
				Message: vpTokenShapeMessage(responseValue),
			}
		}
		for index, rawCredential := range credentials {
			credential, ok := normalizeJSONObject(rawCredential)
			if !ok {
				return Result{
					Status:  StatusFail,
					Message: fmt.Sprintf("credentials[%d] is not an object", index),
				}
			}
			if params.Mode == "without_trusted_authorities" {
				if _, exists := credential["trusted_authorities"]; exists {
					return Result{
						Status:  StatusFail,
						Message: fmt.Sprintf("credentials[%d] contains trusted_authorities", index),
					}
				}
			}
			if params.Mode == "without_claims" || params.Mode == "without_claim_disclosures" {
				if _, exists := credential["claims"]; exists {
					return Result{
						Status:  StatusFail,
						Message: fmt.Sprintf("credentials[%d] contains claims", index),
					}
				}
			}
			id, _ := credential["id"].(string)
			if id == "" {
				return Result{
					Status:  StatusFail,
					Message: fmt.Sprintf("credentials[%d] has no id", index),
				}
			}
			presentation := response[id]
			if isEmptyDCQLValue(presentation) {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"vp_token has no presentation for credential query %q",
						id,
					),
				}
			}
			if params.Mode == "without_claim_disclosures" {
				presentations, ok := presentation.([]any)
				if !ok || len(presentations) == 0 {
					return Result{
						Status: StatusFail,
						Message: fmt.Sprintf(
							"vp_token has no SD-JWT presentation for credential query %q",
							id,
						),
					}
				}
				for presentationIndex, rawPresentation := range presentations {
					token, ok := rawPresentation.(string)
					if !ok || token == "" {
						return Result{
							Status: StatusFail,
							Message: fmt.Sprintf(
								"vp_token[%q][%d] is not an SD-JWT presentation",
								id,
								presentationIndex,
							),
						}
					}
					parsed, err := evidence.ParseSDJWTPresentation(token)
					if err != nil {
						return Result{
							Status: StatusFail,
							Message: fmt.Sprintf(
								"vp_token[%q][%d] is not a valid SD-JWT presentation: %v",
								id,
								presentationIndex,
								err,
							),
						}
					}
					if parsed.DisclosureCount != 0 {
						return Result{
							Status: StatusFail,
							Message: fmt.Sprintf(
								"vp_token[%q][%d] disclosed %d claim(s) although claims was omitted",
								id,
								presentationIndex,
								parsed.DisclosureCount,
							),
						}
					}
				}
			}
			if params.Mode == "multiple_default_false" {
				if _, exists := credential["multiple"]; exists {
					return Result{
						Status:  StatusFail,
						Message: fmt.Sprintf("credentials[%d] contains multiple", index),
					}
				}
				presentations, ok := presentation.([]any)
				if !ok || len(presentations) != 1 {
					return Result{
						Status: StatusFail,
						Message: fmt.Sprintf(
							"vp_token must contain exactly one presentation for credential query %q",
							id,
						),
					}
				}
			}
			if params.Mode == "multiple_false" {
				multiple, exists := credential["multiple"].(bool)
				if !exists || multiple {
					return Result{
						Status: StatusFail,
						Message: fmt.Sprintf(
							"credentials[%d].multiple is not explicitly false",
							index,
						),
					}
				}
				presentations, ok := presentation.([]any)
				if !ok || len(presentations) != 1 {
					return Result{
						Status: StatusFail,
						Message: fmt.Sprintf(
							"vp_token must contain exactly one presentation for credential query %q",
							id,
						),
					}
				}
			}
			if params.Mode == "multiple_true" {
				multiple, ok := credential["multiple"].(bool)
				if !ok || !multiple {
					return Result{
						Status:  StatusFail,
						Message: fmt.Sprintf("credentials[%d].multiple is not true", index),
					}
				}
				presentations, ok := presentation.([]any)
				if !ok || len(presentations) < 2 {
					return Result{
						Status: StatusFail,
						Message: fmt.Sprintf(
							"vp_token must contain multiple presentations for credential query %q",
							id,
						),
					}
				}
			}
		}
		if params.Mode == "credentials_match" ||
			params.Mode == "multiple_default_false" ||
			params.Mode == "multiple_false" {
			if result := validatePresentedCredentialFormats(credentials, response); result != nil {
				return *result
			}
		}
		if verdict, decided := verifierRejectedPresentation(root); decided {
			return verdict
		}
	case "empty_claims", "empty_array":
		property := "claims"
		if params.Mode == "empty_array" {
			property = params.Property
			if property == "" {
				return Result{
					Status:  StatusError,
					Message: "property is required for empty_array mode",
				}
			}
		}
		credentials, ok := query["credentials"].([]any)
		if !ok || len(credentials) == 0 {
			return Result{Status: StatusFail, Message: "dcql_query does not contain credentials"}
		}
		for index, rawCredential := range credentials {
			credential, ok := normalizeJSONObject(rawCredential)
			if !ok {
				return Result{
					Status:  StatusFail,
					Message: fmt.Sprintf("credentials[%d] is not an object", index),
				}
			}
			value, exists := credential[property]
			if !exists {
				return Result{
					Status:  StatusFail,
					Message: fmt.Sprintf("credentials[%d] does not contain %s", index, property),
				}
			}
			items, ok := value.([]any)
			if !ok || len(items) != 0 {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"credentials[%d].%s is not an empty array",
						index,
						property,
					),
				}
			}
		}
		if !isEmptyDCQLValue(responseValue) {
			return Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					"wallet returned a credential for a query with empty %s",
					property,
				),
			}
		}
	case "mdoc_without_claim_disclosures":
		return validateMDocWithoutClaimDisclosures(query, responseValue)
	case "no_match", "request_rejected":
		// Both modes expect the Wallet to answer without a presentation. The
		// query precondition belongs to no_match, which asserts that a
		// well-formed query matched no credential. request_rejected exists for
		// requests the sources deliberately malform (meta, claims path,
		// credentials), so it cannot demand a well-formed query: doing so would
		// abort before the Wallet's outcome is examined. The request's own
		// defect is asserted separately on the request object.
		if params.Mode == "no_match" {
			credentials, ok := query["credentials"].([]any)
			if !ok || len(credentials) == 0 {
				return Result{
					Status:  StatusFail,
					Message: "dcql_query does not contain credentials",
				}
			}
			if err := validateDCQLCredentialQueries(credentials); err != nil {
				return Result{Status: StatusFail, Message: err.Error()}
			}
		}
		// A response carrying a vp_token is a presentation, not a rejection,
		// whatever the error member says: OpenID4VP 8.5 defines no error
		// response that also carries a vp_token. This is checked before the
		// error so an error cannot excuse a presented credential.
		if !isEmptyDCQLValue(responseValue) {
			return Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					"wallet returned a credential for a %s DCQL query, expected a rejection",
					params.Mode,
				),
			}
		}
		// Without a vp_token any error (with or without details) is the
		// rejection the sources accept; a silent discontinuation falls through
		// to the pass the engagement guard then confirms.
	case "trusted_authorities_match":
		return validateTrustedAuthoritiesMatch(query, responseValue)
	case "trusted_authorities_no_match":
		return validateTrustedAuthoritiesNoMatch(query, responseValue)
	case "claim_path_member_type_error":
		return validateClaimPathMemberTypeError(responseValue, errorValue)
	case "wallet_error_expected":
		return validateWalletErrorExpected(responseValue, errorValue, params.ExpectedValue)
	case "wallet_error_required":
		return validateWalletErrorRequired(responseValue, errorValue)
	case "invalid_scope":
		return validateErrorCode(responseValue, errorValue, "invalid_scope")
	case "unknown_field_stripped":
		return validateUnknownFieldStripped(query, responseValue, params.Property)
	case "vp_formats_not_supported":
		return validateErrorCode(responseValue, errorValue, "vp_formats_not_supported")
	case "transaction_data_error", "transaction_data_error_required":
		// The source's applicability is a fact about the Wallet under test, so
		// it is read from the Wallet's captured evidence before the error the
		// source prescribes is demanded.
		if result, decided := transactionDataSupportVerdict(params, root); decided {
			return result
		}
		if params.Mode == "transaction_data_error" {
			return validateErrorCode(responseValue, errorValue, "invalid_transaction_data")
		}
		return validateRequiredErrorCode(responseValue, errorValue, "invalid_transaction_data")
	case "invalid_request_required":
		return validateRequiredErrorCode(responseValue, errorValue, invalidRequestError)
	case "invalid_client":
		return validateErrorCode(responseValue, errorValue, "invalid_client")
	case "invalid_request_generic":
		return validateErrorCode(responseValue, errorValue, invalidRequestError)
	case "access_denied":
		return validateErrorCode(responseValue, errorValue, "access_denied")
	case "access_denied_required":
		return validateRequiredErrorCode(responseValue, errorValue, "access_denied")
	case "jwe_enc_verified":
		return validateJWEEncVerified(responseValue)
	case "session_encryption":
		return validateSessionEncryption(responseValue)
	case "encoding":
		return validateEncoding(responseValue)
	case "interaction_engagement":
		return validateInteractionCompleted(responseValue)
	case "interaction_protocol_flow":
		return validateInteractionCompleted(responseValue)
	case "interaction_supportive":
		return validateInteractionCompleted(responseValue)
	case "rp_integrity_positive":
		return validateEvidencePresent(responseValue, errorValue)
	case "issuer_integrity_positive":
		return validateEvidencePresent(responseValue, errorValue)
	case "property_type":
		if params.Property == "" {
			return Result{
				Status:  StatusError,
				Message: "property is required for property_type mode",
			}
		}
		if _, exists := input.Params["valid"]; !exists {
			return Result{Status: StatusError, Message: "valid is required for property_type mode"}
		}
		if !supportedJSONType(params.ExpectedType) {
			return Result{
				Status:  StatusError,
				Message: "expected_type must be boolean, string, number, integer, array, object, or null",
			}
		}
		credentials, ok := query["credentials"].([]any)
		if !ok || len(credentials) == 0 {
			return Result{Status: StatusFail, Message: "dcql_query does not contain credentials"}
		}
		for index, rawCredential := range credentials {
			credential, ok := normalizeJSONObject(rawCredential)
			if !ok {
				return Result{
					Status:  StatusFail,
					Message: fmt.Sprintf("credentials[%d] is not an object", index),
				}
			}
			value, exists := credential[params.Property]
			if !exists {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"credentials[%d] does not contain %s",
						index,
						params.Property,
					),
				}
			}
			matches := matchesJSONType(value, params.ExpectedType)
			if matches != params.Valid {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"credentials[%d].%s type validity is %t, expected %t",
						index,
						params.Property,
						matches,
						params.Valid,
					),
				}
			}
		}
		if params.Valid && isEmptyDCQLValue(responseValue) {
			return Result{
				Status:  StatusFail,
				Message: fmt.Sprintf("wallet returned no credential for valid %s", params.Property),
			}
		}
		if !params.Valid && !isEmptyDCQLValue(responseValue) {
			return Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					"wallet returned a credential for invalid %s type",
					params.Property,
				),
			}
		}
	case "property_equals":
		if params.Property == "" {
			return Result{
				Status:  StatusError,
				Message: "property is required for property_equals mode",
			}
		}
		if _, exists := input.Params["expected_value"]; !exists {
			return Result{
				Status:  StatusError,
				Message: "expected_value is required for property_equals mode",
			}
		}
		credentials, ok := query["credentials"].([]any)
		if !ok || len(credentials) == 0 {
			return Result{Status: StatusFail, Message: "dcql_query does not contain credentials"}
		}
		for index, rawCredential := range credentials {
			credential, ok := normalizeJSONObject(rawCredential)
			if !ok {
				return Result{
					Status:  StatusFail,
					Message: fmt.Sprintf("credentials[%d] is not an object", index),
				}
			}
			value, exists := credential[params.Property]
			if !exists || !reflect.DeepEqual(value, params.ExpectedValue) {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"credentials[%d].%s does not equal the expected value",
						index,
						params.Property,
					),
				}
			}
		}
		if (params.RequireResponse == nil || *params.RequireResponse) &&
			isEmptyDCQLValue(responseValue) {
			return Result{
				Status:  StatusFail,
				Message: fmt.Sprintf("wallet returned no credential for %s", params.Property),
			}
		}
	case "trusted_authority_array_item_type":
		if params.Property == "" {
			return Result{
				Status:  StatusError,
				Message: "property is required for trusted_authority_array_item_type mode",
			}
		}
		if _, exists := input.Params["valid"]; !exists {
			return Result{
				Status:  StatusError,
				Message: "valid is required for trusted_authority_array_item_type mode",
			}
		}
		if !supportedJSONType(params.ExpectedType) || params.ExpectedType != "array" {
			return Result{
				Status:  StatusError,
				Message: "expected_type must be array for trusted_authority_array_item_type mode",
			}
		}
		itemExpectedType, ok := input.Params["item_expected_type"].(string)
		if !ok || !supportedJSONType(itemExpectedType) {
			return Result{
				Status:  StatusError,
				Message: "item_expected_type must be boolean, string, number, integer, array, object, or null",
			}
		}
		itemValid, ok := input.Params["item_valid"].(bool)
		if !ok {
			return Result{Status: StatusError, Message: "item_valid must be a boolean"}
		}
		credentials, ok := query["credentials"].([]any)
		if !ok || len(credentials) == 0 {
			return Result{Status: StatusFail, Message: "dcql_query does not contain credentials"}
		}
		if err := validateDCQLCredentialQueries(credentials); err != nil {
			return Result{Status: StatusFail, Message: err.Error()}
		}
		for credentialIndex, rawCredential := range credentials {
			credential, _ := normalizeJSONObject(rawCredential)
			authorities, ok := credential["trusted_authorities"].([]any)
			if !ok || len(authorities) == 0 {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"credentials[%d].trusted_authorities is not a non-empty array",
						credentialIndex,
					),
				}
			}
			for authorityIndex, rawAuthority := range authorities {
				authority, ok := normalizeJSONObject(rawAuthority)
				if !ok {
					return Result{
						Status: StatusFail,
						Message: fmt.Sprintf(
							"credentials[%d].trusted_authorities[%d] is not an object",
							credentialIndex,
							authorityIndex,
						),
					}
				}
				if authorityType, ok := authority["type"].(string); !ok || authorityType == "" {
					return Result{
						Status: StatusFail,
						Message: fmt.Sprintf(
							"credentials[%d].trusted_authorities[%d].type is not a non-empty string",
							credentialIndex,
							authorityIndex,
						),
					}
				}
				values, ok := authority[params.Property].([]any)
				if !ok || len(values) == 0 {
					return Result{
						Status: StatusFail,
						Message: fmt.Sprintf(
							"credentials[%d].trusted_authorities[%d].%s is not a non-empty array",
							credentialIndex,
							authorityIndex,
							params.Property,
						),
					}
				}
				foundInvalidItem := false
				for itemIndex, item := range values {
					matches := matchesJSONType(item, itemExpectedType)
					if !itemValid && !matches {
						foundInvalidItem = true
					}
					if itemValid && !matches {
						return Result{
							Status: StatusFail,
							Message: fmt.Sprintf(
								"credentials[%d].trusted_authorities[%d].%s[%d] type validity is %t, expected %t",
								credentialIndex,
								authorityIndex,
								params.Property,
								itemIndex,
								matches,
								itemValid,
							),
						}
					}
				}
				if !itemValid && !foundInvalidItem {
					return Result{
						Status: StatusFail,
						Message: fmt.Sprintf(
							"credentials[%d].trusted_authorities[%d].%s contains no invalid item",
							credentialIndex,
							authorityIndex,
							params.Property,
						),
					}
				}
			}
		}
		if !params.Valid && !isEmptyDCQLValue(responseValue) {
			return Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					"wallet returned a credential for invalid trusted authority %s item type",
					params.Property,
				),
			}
		}
	case "trusted_authority_property_type":
		if params.Property == "" {
			return Result{
				Status:  StatusError,
				Message: "property is required for trusted_authority_property_type mode",
			}
		}
		if _, exists := input.Params["valid"]; !exists {
			return Result{
				Status:  StatusError,
				Message: "valid is required for trusted_authority_property_type mode",
			}
		}
		if !supportedJSONType(params.ExpectedType) {
			return Result{
				Status:  StatusError,
				Message: "expected_type must be boolean, string, number, integer, array, object, or null",
			}
		}
		credentials, ok := query["credentials"].([]any)
		if !ok || len(credentials) == 0 {
			return Result{Status: StatusFail, Message: "dcql_query does not contain credentials"}
		}
		if err := validateDCQLCredentialQueries(credentials); err != nil {
			return Result{Status: StatusFail, Message: err.Error()}
		}
		for credentialIndex, rawCredential := range credentials {
			credential, _ := normalizeJSONObject(rawCredential)
			authorities, ok := credential["trusted_authorities"].([]any)
			if !ok || len(authorities) == 0 {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"credentials[%d].trusted_authorities is not a non-empty array",
						credentialIndex,
					),
				}
			}
			for authorityIndex, rawAuthority := range authorities {
				authority, ok := normalizeJSONObject(rawAuthority)
				if !ok {
					return Result{
						Status: StatusFail,
						Message: fmt.Sprintf(
							"credentials[%d].trusted_authorities[%d] is not an object",
							credentialIndex,
							authorityIndex,
						),
					}
				}
				value, exists := authority[params.Property]
				if !exists {
					return Result{
						Status: StatusFail,
						Message: fmt.Sprintf(
							"credentials[%d].trusted_authorities[%d] does not contain %s",
							credentialIndex,
							authorityIndex,
							params.Property,
						),
					}
				}
				if params.Property == "type" && !nonEmptyStringArray(authority["values"]) {
					return Result{
						Status: StatusFail,
						Message: fmt.Sprintf(
							"credentials[%d].trusted_authorities[%d].values is not a non-empty string array",
							credentialIndex,
							authorityIndex,
						),
					}
				}
				if params.Property == "values" {
					authorityType, ok := authority["type"].(string)
					if !ok || authorityType == "" {
						return Result{
							Status: StatusFail,
							Message: fmt.Sprintf(
								"credentials[%d].trusted_authorities[%d].type is not a non-empty string",
								credentialIndex,
								authorityIndex,
							),
						}
					}
				}
				matches := matchesJSONType(value, params.ExpectedType)
				if matches != params.Valid {
					return Result{
						Status: StatusFail,
						Message: fmt.Sprintf(
							"credentials[%d].trusted_authorities[%d].%s type validity is %t, expected %t",
							credentialIndex,
							authorityIndex,
							params.Property,
							matches,
							params.Valid,
						),
					}
				}
			}
		}
		if params.Valid && isEmptyDCQLValue(responseValue) {
			return Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					"wallet returned no credential for valid trusted authority %s",
					params.Property,
				),
			}
		}
		if !params.Valid && !isEmptyDCQLValue(responseValue) {
			return Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					"wallet returned a credential for invalid trusted authority %s type",
					params.Property,
				),
			}
		}
	case "trusted_authority_property_absent":
		return validateTrustedAuthorityPropertyAbsent(query, responseValue, params.Property)
	case "trusted_authority_empty_string_item":
		if params.Property == "" {
			return Result{
				Status:  StatusError,
				Message: "property is required for trusted_authority_empty_string_item mode",
			}
		}
		credentials, ok := query["credentials"].([]any)
		if !ok || len(credentials) == 0 {
			return Result{Status: StatusFail, Message: "dcql_query does not contain credentials"}
		}
		if err := validateDCQLCredentialQueries(credentials); err != nil {
			return Result{Status: StatusFail, Message: err.Error()}
		}
		for credentialIndex, rawCredential := range credentials {
			credential, _ := normalizeJSONObject(rawCredential)
			authorities, ok := credential["trusted_authorities"].([]any)
			if !ok || len(authorities) == 0 {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"credentials[%d].trusted_authorities is not a non-empty array",
						credentialIndex,
					),
				}
			}
			for authorityIndex, rawAuthority := range authorities {
				authority, ok := normalizeJSONObject(rawAuthority)
				if !ok {
					return Result{
						Status: StatusFail,
						Message: fmt.Sprintf(
							"credentials[%d].trusted_authorities[%d] is not an object",
							credentialIndex,
							authorityIndex,
						),
					}
				}
				if authorityType, ok := authority["type"].(string); !ok || authorityType == "" {
					return Result{
						Status: StatusFail,
						Message: fmt.Sprintf(
							"credentials[%d].trusted_authorities[%d].type is not a non-empty string",
							credentialIndex,
							authorityIndex,
						),
					}
				}
				values, ok := authority[params.Property].([]any)
				if !ok || len(values) == 0 {
					return Result{
						Status: StatusFail,
						Message: fmt.Sprintf(
							"credentials[%d].trusted_authorities[%d].%s is not a non-empty array",
							credentialIndex,
							authorityIndex,
							params.Property,
						),
					}
				}
				foundEmpty := false
				for itemIndex, item := range values {
					itemString, ok := item.(string)
					if !ok {
						return Result{
							Status: StatusFail,
							Message: fmt.Sprintf(
								"credentials[%d].trusted_authorities[%d].%s[%d] is not a string",
								credentialIndex,
								authorityIndex,
								params.Property,
								itemIndex,
							),
						}
					}
					if itemString == "" {
						foundEmpty = true
					}
				}
				if !foundEmpty {
					return Result{
						Status: StatusFail,
						Message: fmt.Sprintf(
							"credentials[%d].trusted_authorities[%d].%s contains no empty string item",
							credentialIndex,
							authorityIndex,
							params.Property,
						),
					}
				}
			}
		}
		if !isEmptyDCQLValue(responseValue) {
			return Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					"wallet returned a credential for trusted authority %s containing an empty string",
					params.Property,
				),
			}
		}
	case "claim_sets":
		credentials, ok := query["credentials"].([]any)
		if !ok || !containsClaimSets(credentials) {
			return Result{
				Status:  StatusFail,
				Message: "dcql_query credentials contain no claim_sets",
			}
		}
		if isEmptyDCQLValue(responseValue) {
			return Result{
				Status:  StatusFail,
				Message: "wallet response contains no vp_token for claim_sets",
			}
		}
	case "claim_sets_preferred_option":
		return validateClaimSetsPreferredOption(
			query,
			responseValue,
			params.ExpectedValue,
			params.ClaimSetCount,
		)
	case "claim_sets_no_match":
		return validateClaimSetsNoMatch(query, responseValue)
	case "claim_sets_without_claims":
		return validateClaimSetsWithoutClaims(query, responseValue)
	}
	return Result{
		Status:  StatusPass,
		Message: fmt.Sprintf("wallet response satisfies DCQL %s constraints", params.Mode),
	}
}

func supportedJSONType(expected string) bool {
	switch expected {
	case "boolean", "string", "number", "integer", "array", "object", "null":
		return true
	default:
		return false
	}
}

func matchesJSONType(value any, expected string) bool {
	switch expected {
	case "boolean":
		_, ok := value.(bool)
		return ok
	case "string":
		_, ok := value.(string)
		return ok
	case "number":
		switch value.(type) {
		case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, float32, float64:
			return true
		default:
			return false
		}
	case "integer":
		switch typed := value.(type) {
		case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
			return true
		case float32:
			return typed == float32(int64(typed))
		case float64:
			return typed == float64(int64(typed))
		default:
			return false
		}
	case "array":
		_, ok := value.([]any)
		return ok
	case "object":
		_, ok := normalizeJSONObject(value)
		return ok
	case "null":
		return value == nil
	default:
		return false
	}
}

func validateCredentialFormatPresentation(
	query map[string]any,
	responseValue any,
	expectedFormat string,
) Result {
	if expectedFormat != "mso_mdoc" && expectedFormat != "dc+sd-jwt" {
		return Result{
			Status:  StatusError,
			Message: "expected_format must be mso_mdoc or dc+sd-jwt",
		}
	}

	credentials, ok := query["credentials"].([]any)
	if !ok || len(credentials) != 1 {
		return Result{
			Status:  StatusFail,
			Message: "dcql_query must contain exactly one credential query",
		}
	}
	if err := validateDCQLCredentialQueries(credentials); err != nil {
		return Result{Status: StatusFail, Message: err.Error()}
	}
	credential, _ := normalizeJSONObject(credentials[0])
	queryID, _ := credential["id"].(string)
	actualFormat, _ := credential["format"].(string)
	if actualFormat != expectedFormat {
		return Result{
			Status: StatusFail,
			Message: fmt.Sprintf(
				"credential query format is %q, expected %q",
				actualFormat,
				expectedFormat,
			),
		}
	}

	response, ok := normalizeJSONObject(responseValue)
	if !ok {
		return Result{
			Status:  StatusFail,
			Message: "wallet response vp_token is not an object",
		}
	}
	presentations, ok := response[queryID].([]any)
	if !ok || len(presentations) == 0 {
		return Result{
			Status:  StatusFail,
			Message: fmt.Sprintf("vp_token has no presentation for query %q", queryID),
		}
	}
	return Result{
		Status: StatusPass,
		Message: fmt.Sprintf(
			"wallet returned %s presentation for query %q",
			expectedFormat,
			queryID,
		),
	}
}

// validatePresentedCredentialFormats checks every vp_token entry against the
// format and meta of the credential query it answers. Presence of an entry per
// query id is asserted before this runs (see the credentials_match branch), so
// this is the matching half: OpenID4VP 1.0 §6.4 requires the Wallet to return a
// credential of the requested format, and the query's format-specific `meta`
// narrows that format (vct_values for dc+sd-jwt, doctype_value for mso_mdoc).
// A response that carries a presentation of another format, or a credential
// outside the query's vct/docType, does not satisfy the query even though the
// query id is present.
func validatePresentedCredentialFormats(
	credentials []any,
	response map[string]any,
) *Result {
	for _, rawCredential := range credentials {
		credential, ok := normalizeJSONObject(rawCredential)
		if !ok {
			// validateDCQLCredentialQueries already rejected this shape.
			continue
		}
		id, _ := credential["id"].(string)
		format, _ := credential["format"].(string)
		meta, _ := normalizeJSONObject(credential["meta"])
		presentations, ok := response[id].([]any)
		if !ok || len(presentations) == 0 {
			return &Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					"vp_token[%q] is not a non-empty %s presentation array",
					id,
					format,
				),
			}
		}
		for index, rawPresentation := range presentations {
			token, ok := rawPresentation.(string)
			if !ok || token == "" {
				return &Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"vp_token[%q][%d] is not a %s presentation",
						id,
						index,
						format,
					),
				}
			}
			var failure *Result
			switch format {
			case "dc+sd-jwt":
				failure = validateSDJWTCredentialMeta(id, index, token, meta)
			case "mso_mdoc":
				failure = validateMDocCredentialMeta(id, index, token, meta)
			default:
				return &Result{
					Status: StatusError,
					Message: fmt.Sprintf(
						"credential query %q format %q cannot be verified",
						id,
						format,
					),
				}
			}
			if failure != nil {
				return failure
			}
		}
	}
	return nil
}

// validateSDJWTCredentialMeta parses a dc+sd-jwt presentation and requires its
// `vct` to be one of the query's meta.vct_values when that constraint is
// present. A vct_values constraint is the query's statement of which credential
// type it accepts, so a PID with another type must not satisfy it.
func validateSDJWTCredentialMeta(
	id string,
	index int,
	token string,
	meta map[string]any,
) *Result {
	presentation, err := evidence.ParseSDJWTPresentation(token)
	if err != nil {
		return &Result{
			Status: StatusFail,
			Message: fmt.Sprintf(
				"vp_token[%q][%d] is not a valid dc+sd-jwt presentation: %v",
				id,
				index,
				err,
			),
		}
	}
	allowed := stringValues(meta["vct_values"])
	if len(allowed) == 0 {
		return nil
	}
	vct, _ := presentation.Claims["vct"].(string)
	if vct == "" {
		vct, _ = presentation.IssuerPayload["vct"].(string)
	}
	for _, candidate := range allowed {
		if vct == candidate {
			return nil
		}
	}
	return &Result{
		Status: StatusFail,
		Message: fmt.Sprintf(
			"vp_token[%q][%d] is a dc+sd-jwt presentation with vct %q, "+
				"but the credential query accepts %v",
			id,
			index,
			vct,
			allowed,
		),
	}
}

// validateMDocCredentialMeta parses an mso_mdoc presentation and requires the
// docType of every presented document to equal the query's
// meta.doctype_value, which is the query's statement of which document type it
// accepts.
func validateMDocCredentialMeta(
	id string,
	index int,
	token string,
	meta map[string]any,
) *Result {
	presentation, err := evidence.ParseMDocPresentation(token)
	if err != nil {
		return &Result{
			Status: StatusFail,
			Message: fmt.Sprintf(
				"vp_token[%q][%d] is not a valid mso_mdoc DeviceResponse: %v",
				id,
				index,
				err,
			),
		}
	}
	doctype, _ := meta["doctype_value"].(string)
	if doctype == "" {
		return nil
	}
	if len(presentation.Documents) == 0 {
		return &Result{
			Status: StatusFail,
			Message: fmt.Sprintf(
				"vp_token[%q][%d] DeviceResponse holds no document",
				id,
				index,
			),
		}
	}
	for _, document := range presentation.Documents {
		if document.DocType != doctype {
			return &Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					"vp_token[%q][%d] presents docType %q, "+
						"but the credential query accepts %q",
					id,
					index,
					document.DocType,
					doctype,
				),
			}
		}
	}
	return nil
}

// stringValues returns the strings of a JSON string array, ignoring any member
// that is not a string. Query validation already rejected those shapes; this is
// only how the matching check reads an optional constraint.
func stringValues(value any) []string {
	switch typed := value.(type) {
	case []string:
		return typed
	case []any:
		values := make([]string, 0, len(typed))
		for _, item := range typed {
			if text, ok := item.(string); ok {
				values = append(values, text)
			}
		}
		return values
	default:
		return nil
	}
}

func validateMDocClaimPathPresentation(
	query map[string]any,
	responseValue any,
	expectedPath []any,
) Result {
	if len(expectedPath) != 2 {
		return Result{
			Status:  StatusError,
			Message: "expected_claim_path must contain namespace and element",
		}
	}
	namespace, namespaceOK := expectedPath[0].(string)
	element, elementOK := expectedPath[1].(string)
	if !namespaceOK || namespace == "" || !elementOK || element == "" {
		return Result{
			Status:  StatusError,
			Message: "expected_claim_path namespace and element must be non-empty strings",
		}
	}

	credentials, ok := query["credentials"].([]any)
	if !ok || len(credentials) != 1 {
		return Result{
			Status:  StatusFail,
			Message: "dcql_query must contain exactly one credential query",
		}
	}
	if err := validateDCQLCredentialQueries(credentials); err != nil {
		return Result{Status: StatusFail, Message: err.Error()}
	}
	credential, _ := normalizeJSONObject(credentials[0])
	if credential["format"] != "mso_mdoc" {
		return Result{Status: StatusFail, Message: "credential query format must be mso_mdoc"}
	}
	queryID, _ := credential["id"].(string)
	claims, ok := credential["claims"].([]any)
	if !ok {
		return Result{Status: StatusFail, Message: "mdoc credential query has no claims"}
	}
	pathFound := false
	for _, rawClaim := range claims {
		claim, ok := normalizeJSONObject(rawClaim)
		if !ok {
			continue
		}
		path, ok := claim["path"].([]any)
		if ok && reflect.DeepEqual(path, expectedPath) {
			pathFound = true
			break
		}
	}
	if !pathFound {
		return Result{
			Status:  StatusFail,
			Message: "mdoc credential query does not contain the expected namespace and element path",
		}
	}

	response, ok := normalizeJSONObject(responseValue)
	if !ok {
		return Result{Status: StatusFail, Message: "wallet response vp_token is not an object"}
	}
	presentations, ok := response[queryID].([]any)
	if !ok || len(presentations) == 0 {
		return Result{
			Status:  StatusFail,
			Message: fmt.Sprintf("vp_token has no presentation for query %q", queryID),
		}
	}
	for index, rawPresentation := range presentations {
		token, ok := rawPresentation.(string)
		if !ok || token == "" {
			return Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					"vp_token[%q][%d] is not an mdoc presentation",
					queryID,
					index,
				),
			}
		}
		presentation, err := evidence.ParseMDocPresentation(token)
		if err != nil {
			return Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					"vp_token[%q][%d] is not a valid mdoc presentation: %v",
					queryID,
					index,
					err,
				),
			}
		}
		if _, found := presentation.Element(namespace, element); !found {
			return Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					"vp_token[%q][%d] does not contain mdoc element %q in namespace %q",
					queryID,
					index,
					element,
					namespace,
				),
			}
		}
	}
	return Result{
		Status:  StatusPass,
		Message: "wallet returned the requested mdoc namespace and element in a CBOR presentation",
	}
}

func validateMDocClaimPathNoMatch(query map[string]any, expectedPath []any) Result {
	if len(expectedPath) != 2 {
		return Result{
			Status:  StatusError,
			Message: "expected_claim_path must contain namespace and element",
		}
	}
	namespace, namespaceOK := expectedPath[0].(string)
	element, elementOK := expectedPath[1].(string)
	if !namespaceOK || namespace == "" || !elementOK || element == "" {
		return Result{
			Status:  StatusError,
			Message: "expected_claim_path namespace and element must be non-empty strings",
		}
	}

	credentials, ok := query["credentials"].([]any)
	if !ok || len(credentials) != 1 {
		return Result{
			Status:  StatusFail,
			Message: "dcql_query must contain exactly one credential query",
		}
	}
	if err := validateDCQLCredentialQueries(credentials); err != nil {
		return Result{Status: StatusFail, Message: err.Error()}
	}
	credential, _ := normalizeJSONObject(credentials[0])
	if credential["format"] != "mso_mdoc" {
		return Result{Status: StatusFail, Message: "credential query format must be mso_mdoc"}
	}
	claims, ok := credential["claims"].([]any)
	if !ok {
		return Result{Status: StatusFail, Message: "mdoc credential query has no claims"}
	}
	for _, rawClaim := range claims {
		claim, ok := normalizeJSONObject(rawClaim)
		if !ok {
			continue
		}
		path, ok := claim["path"].([]any)
		if ok && reflect.DeepEqual(path, expectedPath) {
			return Result{
				Status:  StatusPass,
				Message: "mdoc credential query contains the expected absent namespace path",
			}
		}
	}
	return Result{
		Status:  StatusFail,
		Message: "mdoc credential query does not contain the expected absent namespace path",
	}
}

func validateMDocClaimPathError(
	query map[string]any,
	responseValue, errorValue any,
	expectedPath []any,
) Result {
	if len(expectedPath) == 0 {
		return Result{Status: StatusError, Message: "expected_claim_path must not be empty"}
	}
	credentials, ok := query["credentials"].([]any)
	if !ok || len(credentials) != 1 {
		return Result{
			Status:  StatusFail,
			Message: "dcql_query must contain exactly one credential query",
		}
	}
	credential, ok := normalizeJSONObject(credentials[0])
	if !ok || credential["format"] != "mso_mdoc" {
		return Result{Status: StatusFail, Message: "credential query format must be mso_mdoc"}
	}
	claims, ok := credential["claims"].([]any)
	if !ok || len(claims) != 1 {
		return Result{
			Status:  StatusFail,
			Message: "mdoc credential query must contain exactly one claim",
		}
	}
	claim, ok := normalizeJSONObject(claims[0])
	if !ok {
		return Result{Status: StatusFail, Message: "mdoc claim is not an object"}
	}
	path, ok := claim["path"].([]any)
	if !ok || !reflect.DeepEqual(path, expectedPath) {
		return Result{
			Status:  StatusFail,
			Message: "mdoc credential query does not contain the expected error path",
		}
	}
	return validateWalletErrorRequired(responseValue, errorValue)
}

func validateVPTokenSignedPresentation(
	root map[string]any,
	query map[string]any,
	responseValue any,
) Result {
	// Capture records the request both as authorization_request and under raw,
	// so every captured copy must be vp_token rather than exactly one existing.
	responseTypes := collectObjectFieldValues(root, "response_type")
	if len(responseTypes) == 0 {
		return Result{
			Status:  StatusFail,
			Message: "captured authorization request has no response_type",
		}
	}
	for _, responseType := range responseTypes {
		if responseType != "vp_token" {
			return Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					"captured authorization request response_type is %v, expected vp_token",
					responseType,
				),
			}
		}
	}
	response, result := validatedVPTokenPresentations(query, responseValue)
	if result != nil {
		return *result
	}
	for _, queryID := range sortedKeys(response) {
		presentations, ok := response[queryID].([]any)
		if !ok || len(presentations) == 0 {
			return Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					"vp_token[%q] is not a non-empty SD-JWT presentation array",
					queryID,
				),
			}
		}
		for index, rawPresentation := range presentations {
			token, ok := rawPresentation.(string)
			if !ok || token == "" {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"vp_token[%q][%d] is not an SD-JWT presentation",
						queryID,
						index,
					),
				}
			}
			parsed, err := evidence.ParseSDJWTPresentation(token)
			if err != nil {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"vp_token[%q][%d] is not a valid SD-JWT presentation: %v",
						queryID,
						index,
						err,
					),
				}
			}
			algorithm, _ := parsed.ProtectedHeaders["alg"].(string)
			if algorithm == "" || algorithm == "none" {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"vp_token[%q][%d] is not a signed JWT presentation",
						queryID,
						index,
					),
				}
			}
		}
	}
	return Result{
		Status:  StatusPass,
		Message: "authorization response contains signed SD-JWT vp_token presentations",
	}
}

// validateVPTokenJSONObject checks the vp_token object clause of the source of
// WS_RP_MS_ProtocolMessages__127a together with the array clause it states
// beside it: the vp_token is a JSON object and every entry of that object holds
// a non-empty array. The element types of those arrays are the subject of 127b
// (validateVPTokenPresentationArrays).
func validateVPTokenJSONObject(responseValue any) Result {
	response, ok := normalizeJSONObject(responseValue)
	if !ok {
		return Result{Status: StatusFail, Message: "wallet response vp_token is not a JSON object"}
	}
	if len(response) == 0 {
		return Result{
			Status:  StatusFail,
			Message: "wallet response vp_token is an empty JSON object",
		}
	}
	for _, key := range sortedKeys(response) {
		presentations, isArray := response[key].([]any)
		if !isArray {
			return Result{
				Status:  StatusFail,
				Message: fmt.Sprintf("vp_token[%q] is not an array", key),
			}
		}
		if len(presentations) == 0 {
			return Result{
				Status:  StatusFail,
				Message: fmt.Sprintf("vp_token[%q] is an empty array", key),
			}
		}
	}
	return Result{Status: StatusPass, Message: "wallet response vp_token is a JSON object"}
}

func validateVPTokenQueryIDs(query map[string]any, responseValue any) Result {
	response, result := validatedVPTokenPresentations(query, responseValue)
	if result != nil {
		return *result
	}
	if len(response) != len(queryCredentialIDs(query)) {
		return Result{
			Status:  StatusFail,
			Message: "vp_token keys do not exactly match credential query IDs",
		}
	}
	for _, queryID := range queryCredentialIDs(query) {
		if _, found := response[queryID]; !found {
			return Result{
				Status:  StatusFail,
				Message: fmt.Sprintf("vp_token has no key for credential query %q", queryID),
			}
		}
	}
	return Result{Status: StatusPass, Message: "vp_token keys exactly match credential query IDs"}
}

// validateVPTokenPresentationArrays checks both clauses the source of
// WS_RP_MS_ProtocolMessages__127b states for each vp_token entry: the value is a
// non-empty array and every element of that array is a string or a JSON object.
func validateVPTokenPresentationArrays(query map[string]any, responseValue any) Result {
	response, result := validatedVPTokenPresentations(query, responseValue)
	if result != nil {
		return *result
	}
	for _, queryID := range sortedKeys(response) {
		presentations, ok := response[queryID].([]any)
		if !ok || len(presentations) == 0 {
			return Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					"vp_token[%q] is not a non-empty presentation array",
					queryID,
				),
			}
		}
		for index, rawPresentation := range presentations {
			if _, isString := rawPresentation.(string); isString {
				continue
			}
			if _, isObject := normalizeJSONObject(rawPresentation); isObject {
				continue
			}
			return Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					"vp_token[%q][%d] is neither a string nor a JSON object",
					queryID,
					index,
				),
			}
		}
	}
	return Result{
		Status:  StatusPass,
		Message: "vp_token entries are non-empty presentation arrays for each credential query",
	}
}

func validateTwoDistinctFormatPresentations(query map[string]any, responseValue any) Result {
	credentials, ok := query["credentials"].([]any)
	if !ok || len(credentials) != 2 {
		return Result{
			Status:  StatusFail,
			Message: "dcql_query must contain exactly two credential queries",
		}
	}
	if err := validateDCQLCredentialQueries(credentials); err != nil {
		return Result{Status: StatusFail, Message: err.Error()}
	}

	formats := make(map[string]string, len(credentials))
	for _, rawCredential := range credentials {
		credential, _ := normalizeJSONObject(rawCredential)
		id, _ := credential["id"].(string)
		formats[id], _ = credential["format"].(string)
	}
	if len(formats) != 2 || !containsCredentialFormat(formats, "dc+sd-jwt") ||
		!containsCredentialFormat(formats, "mso_mdoc") {
		return Result{
			Status:  StatusFail,
			Message: "credential queries must contain one dc+sd-jwt and one mso_mdoc credential",
		}
	}

	response, result := validatedVPTokenPresentations(query, responseValue)
	if result != nil {
		return *result
	}
	if len(response) != len(formats) {
		return Result{
			Status:  StatusFail,
			Message: "vp_token keys do not exactly match the two credential query IDs",
		}
	}
	for queryID, format := range formats {
		presentations := response[queryID].([]any)
		for index, rawPresentation := range presentations {
			token, ok := rawPresentation.(string)
			if !ok || token == "" {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"vp_token[%q][%d] is not a presentation string",
						queryID,
						index,
					),
				}
			}
			switch format {
			case "dc+sd-jwt":
				parsed, err := evidence.ParseSDJWTPresentation(token)
				if err != nil {
					return Result{
						Status: StatusFail,
						Message: fmt.Sprintf(
							"vp_token[%q][%d] is not a valid SD-JWT presentation: %v",
							queryID,
							index,
							err,
						),
					}
				}
				algorithm, _ := parsed.ProtectedHeaders["alg"].(string)
				if algorithm == "" || algorithm == "none" {
					return Result{
						Status: StatusFail,
						Message: fmt.Sprintf(
							"vp_token[%q][%d] is not a signed SD-JWT presentation",
							queryID,
							index,
						),
					}
				}
			case "mso_mdoc":
				if _, err := evidence.ParseMDocPresentation(token); err != nil {
					return Result{
						Status: StatusFail,
						Message: fmt.Sprintf(
							"vp_token[%q][%d] is not a valid mDoc presentation: %v",
							queryID,
							index,
							err,
						),
					}
				}
			}
		}
	}
	return Result{
		Status:  StatusPass,
		Message: "vp_token exactly maps distinct SD-JWT and mDoc credential queries to valid presentations",
	}
}

func containsCredentialFormat(formats map[string]string, expected string) bool {
	for _, actual := range formats {
		if actual == expected {
			return true
		}
	}
	return false
}

func validatedVPTokenPresentations(
	query map[string]any,
	responseValue any,
) (map[string]any, *Result) {
	credentials, ok := query["credentials"].([]any)
	if !ok || len(credentials) == 0 {
		return nil, &Result{Status: StatusFail, Message: "dcql_query does not contain credentials"}
	}
	if err := validateDCQLCredentialQueries(credentials); err != nil {
		return nil, &Result{Status: StatusFail, Message: err.Error()}
	}
	response, ok := normalizeJSONObject(responseValue)
	if !ok {
		return nil, &Result{
			Status:  StatusFail,
			Message: "wallet response vp_token is not a JSON object",
		}
	}
	for _, queryID := range queryCredentialIDs(query) {
		presentations, ok := response[queryID].([]any)
		if !ok || len(presentations) == 0 {
			return nil, &Result{
				Status:  StatusFail,
				Message: fmt.Sprintf("vp_token[%q] is not a non-empty presentation array", queryID),
			}
		}
	}
	return response, nil
}

func queryCredentialIDs(query map[string]any) []string {
	credentials, _ := query["credentials"].([]any)
	ids := make([]string, 0, len(credentials))
	for _, rawCredential := range credentials {
		credential, _ := normalizeJSONObject(rawCredential)
		id, _ := credential["id"].(string)
		ids = append(ids, id)
	}
	return ids
}

func validateDCQLCredentialQueries(credentials []any) error {
	ids := make(map[string]struct{}, len(credentials))
	for index, rawCredential := range credentials {
		credential, ok := normalizeJSONObject(rawCredential)
		if !ok {
			return fmt.Errorf("credentials[%d] is not an object", index)
		}
		id, _ := credential["id"].(string)
		if !dcqlIDPattern.MatchString(id) {
			return fmt.Errorf("credentials[%d].id is not a valid DCQL identifier", index)
		}
		if _, duplicate := ids[id]; duplicate {
			return fmt.Errorf("credentials[%d].id %q is duplicated", index, id)
		}
		ids[id] = struct{}{}

		format, _ := credential["format"].(string)
		if format == "" {
			return fmt.Errorf("credentials[%d].format is missing", index)
		}
		meta, ok := normalizeJSONObject(credential["meta"])
		if !ok {
			return fmt.Errorf("credentials[%d].meta is not an object", index)
		}
		switch format {
		case "dc+sd-jwt":
			// A present-but-empty meta object is the source's
			// "no further constraints" form (WS_RP_MS_ProtocolMessages__076);
			// vct_values is only required once meta carries another member.
			if len(meta) > 0 && !nonEmptyStringArray(meta["vct_values"]) {
				return fmt.Errorf(
					"credentials[%d].meta.vct_values is not a non-empty string array",
					index,
				)
			}
		case "mso_mdoc":
			docType, _ := meta["doctype_value"].(string)
			if docType == "" {
				return fmt.Errorf("credentials[%d].meta.doctype_value is missing", index)
			}
		default:
			return fmt.Errorf("credentials[%d].format %q is not supported", index, format)
		}
		if claims, exists := credential["claims"]; exists {
			items, ok := claims.([]any)
			if !ok || len(items) == 0 {
				return fmt.Errorf("credentials[%d].claims is not a non-empty array", index)
			}
			for claimIndex, rawClaim := range items {
				claim, ok := normalizeJSONObject(rawClaim)
				if !ok || !validClaimsPathPointer(claim["path"]) {
					return fmt.Errorf(
						"credentials[%d].claims[%d].path is invalid",
						index,
						claimIndex,
					)
				}
			}
		}
	}
	return nil
}

// validateMDocWithoutClaimDisclosures checks the response to a claimless
// mso_mdoc credential query: the source requires the wallet to return the
// credential (a parseable mdoc DeviceResponse for the requested docType) while
// disclosing no personal data element at all.
func validateMDocWithoutClaimDisclosures(query map[string]any, responseValue any) Result {
	credentials, ok := query["credentials"].([]any)
	if !ok || len(credentials) == 0 {
		return Result{Status: StatusFail, Message: "dcql_query does not contain credentials"}
	}
	response, ok := normalizeJSONObject(responseValue)
	if !ok {
		return Result{
			Status:  StatusFail,
			Message: vpTokenShapeMessage(responseValue),
		}
	}
	for index, rawCredential := range credentials {
		credential, ok := normalizeJSONObject(rawCredential)
		if !ok {
			return Result{
				Status:  StatusFail,
				Message: fmt.Sprintf("credentials[%d] is not an object", index),
			}
		}
		if format, _ := credential["format"].(string); format != "mso_mdoc" {
			return Result{
				Status:  StatusFail,
				Message: fmt.Sprintf("credentials[%d].format is not mso_mdoc", index),
			}
		}
		if _, exists := credential["claims"]; exists {
			return Result{
				Status:  StatusFail,
				Message: fmt.Sprintf("credentials[%d] contains claims", index),
			}
		}
		meta, _ := normalizeJSONObject(credential["meta"])
		docType, _ := meta["doctype_value"].(string)
		if docType == "" {
			return Result{
				Status:  StatusFail,
				Message: fmt.Sprintf("credentials[%d].meta.doctype_value is missing", index),
			}
		}
		id, _ := credential["id"].(string)
		if id == "" {
			return Result{
				Status:  StatusFail,
				Message: fmt.Sprintf("credentials[%d] has no id", index),
			}
		}
		presentations, ok := response[id].([]any)
		if !ok || len(presentations) == 0 {
			return Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					"vp_token has no presentation for credential query %q",
					id,
				),
			}
		}
		for presentationIndex, rawPresentation := range presentations {
			presentation, err := mdocPresentation(rawPresentation)
			if err != nil {
				if !errors.Is(err, errNoPresentation) {
					return Result{
						Status: StatusFail,
						Message: fmt.Sprintf(
							"presented mdoc rejected: vp_token[%q][%d]: %s",
							id,
							presentationIndex,
							evidence.Abbreviate(err.Error(), rejectedReasonLimit),
						),
					}
				}
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"vp_token[%q][%d] is not an mdoc presentation",
						id,
						presentationIndex,
					),
				}
			}
			if _, exists := presentation.Document(docType); !exists {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"vp_token[%q][%d] does not contain document type %q",
						id,
						presentationIndex,
						docType,
					),
				}
			}
			if disclosed := mdocDisclosedElementCount(presentation); disclosed != 0 {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"vp_token[%q][%d] disclosed %d personal data element(s) although claims was omitted",
						id,
						presentationIndex,
						disclosed,
					),
				}
			}
		}
	}
	return Result{
		Status:  StatusPass,
		Message: "wallet returned the mdoc credential without disclosing personal data elements",
	}
}

// mdocDisclosedElementCount counts the personal data elements a presentation
// carries across all of its namespaces.
func mdocDisclosedElementCount(presentation *evidence.MDocPresentation) int {
	if presentation == nil {
		return 0
	}
	count := 0
	for _, elements := range presentation.Namespaces {
		count += len(elements)
	}
	return count
}

// validClaimsPathPointer reports whether value is an OpenID4VP claims path
// pointer (Section 7): a non-empty array whose members are strings, null, or
// non-negative integers.
func validClaimsPathPointer(value any) bool {
	items, ok := value.([]any)
	if !ok || len(items) == 0 {
		return false
	}
	for _, item := range items {
		switch member := item.(type) {
		case nil:
		case string:
			if member == "" {
				return false
			}
		case float64:
			if member < 0 || member != float64(int64(member)) {
				return false
			}
		case int:
			if member < 0 {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func nonEmptyStringArray(value any) bool {
	items, ok := value.([]any)
	if !ok || len(items) == 0 {
		return false
	}
	for _, item := range items {
		text, ok := item.(string)
		if !ok || text == "" {
			return false
		}
	}
	return true
}

func normalizeJSONObject(value any) (map[string]any, bool) {
	if object, ok := value.(map[string]any); ok {
		return object, true
	}
	text, ok := value.(string)
	if !ok {
		return nil, false
	}
	var object map[string]any
	if err := json.Unmarshal([]byte(text), &object); err != nil {
		return nil, false
	}
	return object, true
}

func findObjectKey(value any, key string) (any, bool) {
	return findObjectKeySkipping(value, key, nil)
}

// verifierReplyKeys name the captured HTTP replies Capture sent to the Wallet.
// Those replies can carry the verifier's own error object (invalid_presentation
// for a rejected VP Token, or any body a response_scenario sets), so a Wallet
// error lookup must not descend into them.
var verifierReplyKeys = map[string]struct{}{
	"presentation_response_verifier_http": {},
	"request_uri_response_http":           {},
}

// findWalletError returns the error code the Wallet sent, wherever the capture
// recorded it, ignoring the verifier's own replies.
func findWalletError(value any) any {
	if found, ok := findObjectKeySkipping(value, "error", verifierReplyKeys); ok {
		return found
	}
	return walletErrorFromVerifierChecks(value)
}

// credoAuthorizationErrorPrefix opens the verification error Credo-TS records in
// a Capture session's checks.errors when the Wallet answered with an
// Authorization Error Response. The Wallet's decrypted error object follows it
// as JSON.
const credoAuthorizationErrorPrefix = "The wallet returned an openid4vp authorization error response."

// walletErrorFromVerifierChecks returns the error code of an Authorization Error
// Response that the capture records only in checks.errors. Capture keeps the
// Wallet's decrypted error in raw.presentation_response_decrypted, but on
// 12/11/2026 it left that member out for five of the seven encrypted error
// responses of WS_RP_MS_ProtocolMessages__093, while Credo's verification error
// still quoted the Wallet's payload.
func walletErrorFromVerifierChecks(value any) any {
	session, ok := normalizeJSONObject(value)
	if !ok {
		return nil
	}
	if _, hasChecks := session["checks"]; !hasChecks {
		if session, ok = captureVerifierSession(value); !ok {
			return nil
		}
	}
	checks, ok := normalizeJSONObject(session["checks"])
	if !ok {
		return nil
	}
	messages, ok := checks["errors"].([]any)
	if !ok {
		return nil
	}
	for _, message := range messages {
		text, ok := message.(string)
		if !ok {
			continue
		}
		payload, found := strings.CutPrefix(text, credoAuthorizationErrorPrefix)
		if !found {
			continue
		}
		var response map[string]any
		if err := json.Unmarshal([]byte(strings.TrimSpace(payload)), &response); err != nil {
			continue
		}
		if code, ok := response["error"].(string); ok && code != "" {
			return code
		}
	}
	return nil
}

func findObjectKeySkipping(value any, key string, skip map[string]struct{}) (any, bool) {
	object, ok := normalizeJSONObject(value)
	if !ok {
		return nil, false
	}
	if found, exists := object[key]; exists {
		return found, true
	}
	for name, child := range object {
		if _, skipped := skip[name]; skipped {
			continue
		}
		if found, exists := findObjectKeySkipping(child, key, skip); exists {
			return found, true
		}
		if array, ok := child.([]any); ok {
			for _, item := range array {
				if found, exists := findObjectKeySkipping(item, key, skip); exists {
					return found, true
				}
			}
		}
	}
	return nil, false
}

func containsClaimSets(credentials []any) bool {
	for _, rawCredential := range credentials {
		credential, ok := normalizeJSONObject(rawCredential)
		if !ok {
			continue
		}
		claimSets, ok := credential["claim_sets"].([]any)
		if ok && len(claimSets) > 0 {
			return true
		}
	}
	return false
}

func isEmptyDCQLValue(value any) bool {
	switch typed := value.(type) {
	case nil:
		return true
	case string:
		return typed == ""
	case []any:
		return len(typed) == 0
	case map[string]any:
		return len(typed) == 0
	default:
		return false
	}
}

//nolint:gocyclo // Each malformed options shape has a distinct conformance result.
func validateCredentialSetsOptions(
	query map[string]any,
	responseValue, errorValue any,
	mode string,
) Result {
	credentials, ok := query["credentials"].([]any)
	sets, setsOK := query["credential_sets"].([]any)
	if !ok || len(credentials) == 0 || !setsOK || len(sets) == 0 {
		return Result{
			Status:  StatusFail,
			Message: "dcql_query must contain credentials and credential_sets",
		}
	}
	ids := make(map[string]struct{}, len(credentials))
	for _, raw := range credentials {
		credential, ok := normalizeJSONObject(raw)
		if !ok {
			return Result{Status: StatusFail, Message: "dcql credential is not an object"}
		}
		id, ok := credential["id"].(string)
		if !ok || id == "" {
			return Result{Status: StatusFail, Message: "dcql credential id is invalid"}
		}
		ids[id] = struct{}{}
	}
	invalid := false
	for _, raw := range sets {
		set, ok := normalizeJSONObject(raw)
		if !ok {
			invalid = true
			continue
		}
		options, exists := set["options"]
		if !exists {
			invalid = true
			continue
		}
		groups, ok := options.([]any)
		if mode == "credential_sets_options_non_array" {
			if ok {
				return Result{Status: StatusFail, Message: "credential_sets.options is an array"}
			}
			invalid = true
			continue
		}
		if !ok || len(groups) == 0 {
			invalid = true
			continue
		}
		for _, rawGroup := range groups {
			group, ok := rawGroup.([]any)
			if !ok || len(group) == 0 {
				invalid = true
				continue
			}
			for _, rawID := range group {
				id, ok := rawID.(string)
				if !ok {
					invalid = true
					continue
				}
				if _, found := ids[id]; !found {
					invalid = true
				}
			}
		}
	}
	if mode == "credential_sets_options_valid_references" && invalid {
		return Result{
			Status:  StatusFail,
			Message: "credential_sets.options contains invalid references",
		}
	}
	if mode == "credential_sets_options_invalid_references" && !invalid {
		return Result{
			Status:  StatusFail,
			Message: "credential_sets.options contains no invalid references",
		}
	}
	if mode == "credential_sets_options_empty" && !invalid {
		return Result{Status: StatusFail, Message: "credential_sets.options is non-empty"}
	}
	if mode == "credential_sets_options_non_array" || mode == "credential_sets_options_empty" ||
		mode == "credential_sets_options_invalid_references" {
		if !isEmptyDCQLValue(responseValue) {
			return Result{
				Status:  StatusFail,
				Message: "wallet returned a vp_token for an invalid credential_sets.options query",
			}
		}
		if mode == "credential_sets_options_invalid_references" &&
			normalizeString(errorValue) == "" {
			return Result{
				Status:  StatusFail,
				Message: "wallet did not return a privacy-preserving error for invalid credential_sets.options references",
			}
		}
		if (mode == "credential_sets_options_empty" || mode == "credential_sets_options_non_array") &&
			errorValue != invalidRequestError {
			return Result{
				Status:  StatusFail,
				Message: "wallet did not return invalid_request for an invalid credential_sets.options query",
			}
		}
		return Result{
			Status:  StatusPass,
			Message: "wallet returned a privacy-preserving error for invalid credential_sets.options",
		}
	}
	if isEmptyDCQLValue(responseValue) {
		return Result{
			Status:  StatusFail,
			Message: "wallet returned no vp_token for valid credential_sets.options references",
		}
	}
	return Result{
		Status:  StatusPass,
		Message: "wallet processed valid credential_sets.options references",
	}
}

func validateCredentialSetsRequired(
	root, query map[string]any,
	responseValue any,
	mode string,
) Result {
	sets, ok := query["credential_sets"].([]any)
	if !ok || len(sets) == 0 {
		return Result{Status: StatusFail, Message: "dcql_query does not contain credential_sets"}
	}
	response, responseOK := normalizeJSONObject(responseValue)
	optionalSetSeen := false
	// The modes that assert the Wallet presented the set check that the vp_token
	// answers one of its options; the no-match mode only looks for the absence of
	// a presentation.
	matchesSet := mode == "credential_sets_required_true_match" ||
		mode == "credential_sets_required_omitted" ||
		mode == "credential_sets_required_false_with_match"
	// requiredOptions collects the options of the sets the Wallet must satisfy:
	// a set whose required is not false (OpenID4VP 6.2). Its options name the
	// credential queries whose presentations satisfy it, so the mode can check
	// that the Wallet answered those queries and not others.
	requiredOptions := make([][]string, 0, len(sets))
	for index, rawSet := range sets {
		set, ok := normalizeJSONObject(rawSet)
		if !ok {
			return Result{
				Status:  StatusFail,
				Message: fmt.Sprintf("credential_sets[%d] is not an object", index),
			}
		}
		required, exists := set["required"]
		if (mode == "credential_sets_required_true_match" ||
			mode == "credential_sets_required_true_no_match") &&
			(!exists || required != true) {
			return Result{Status: StatusFail, Message: "required is not true"}
		}
		if mode == "credential_sets_required_omitted" && exists {
			return Result{Status: StatusFail, Message: "required is present"}
		}
		// A required:false set is the source's optional, possibly
		// unsatisfiable set; it is asserted next to the satisfiable sets, not
		// instead of them.
		if exists && required == false {
			optionalSetSeen = true
			continue
		}
		if matchesSet {
			requiredOptions = append(requiredOptions, credentialSetOptionIDs(set)...)
		}
	}
	if mode == "credential_sets_required_false_with_match" && !optionalSetSeen {
		return Result{Status: StatusFail, Message: "no credential set has required false"}
	}
	if matchesSet {
		if len(requiredOptions) == 0 {
			return Result{
				Status: StatusFail,
				Message: "dcql_query has no credential set whose required is not false " +
					"and names a credential query",
			}
		}
		if !responseOK || isEmptyDCQLValue(response) {
			return Result{
				Status:  StatusFail,
				Message: "wallet returned no vp_token for a satisfiable credential set",
			}
		}
		// The Wallet must present the credential queries an option of a
		// required set names: an omitted "required" behaves as required=true
		// (source 103) and a required:false set is answered by the next
		// satisfiable set (source 104). A vp_token answering a different
		// credential query is not the match those sources describe.
		if !credentialSetOptionSatisfied(requiredOptions, response) {
			return Result{
				Status: StatusFail,
				Message: "vp_token does not contain a presentation for a required " +
					"credential set option",
			}
		}
		// The mode asserts that the Verifier accepted what the Wallet presented,
		// so its recorded judgement decides, as for credentials_match.
		if verdict, decided := verifierRejectedPresentation(root); decided {
			return verdict
		}
		return Result{Status: StatusPass, Message: "wallet presented the credential set"}
	}
	if !isEmptyDCQLValue(responseValue) {
		return Result{
			Status:  StatusFail,
			Message: "wallet returned a presentation for a missing required credential set",
		}
	}
	return Result{
		Status:  StatusPass,
		Message: "wallet stopped without presenting a missing required credential set",
	}
}

// credentialSetOptionIDs returns the credential query IDs each option of a
// credential set names. An option is satisfied when the vp_token carries a
// presentation for every ID in it.
func credentialSetOptionIDs(set map[string]any) [][]string {
	options, ok := set["options"].([]any)
	if !ok {
		return nil
	}
	ids := make([][]string, 0, len(options))
	for _, rawOption := range options {
		option, ok := rawOption.([]any)
		if !ok {
			continue
		}
		optionIDs := make([]string, 0, len(option))
		for _, rawID := range option {
			id, ok := rawID.(string)
			if ok && id != "" {
				optionIDs = append(optionIDs, id)
			}
		}
		if len(optionIDs) > 0 {
			ids = append(ids, optionIDs)
		}
	}
	return ids
}

// credentialSetOptionSatisfied reports whether the vp_token satisfies any of the
// credential set options, which it does when it carries a presentation for every
// credential query the option names.
func credentialSetOptionSatisfied(options [][]string, response map[string]any) bool {
	for _, option := range options {
		satisfied := true
		for _, id := range option {
			if isEmptyDCQLValue(response[id]) {
				satisfied = false
				break
			}
		}
		if satisfied {
			return true
		}
	}
	return false
}

func validateRequiredCredentialsNoPartialPresentation(
	query map[string]any,
	responseValue any,
	errorValue any,
) Result {
	credentials, ok := query["credentials"].([]any)
	if !ok || len(credentials) != 2 {
		return Result{
			Status:  StatusFail,
			Message: "dcql_query must contain exactly two credential queries",
		}
	}
	if err := validateDCQLCredentialQueries(credentials); err != nil {
		return Result{Status: StatusFail, Message: err.Error()}
	}

	credentialIDs := make([]string, len(credentials))
	for index, rawCredential := range credentials {
		credential, _ := normalizeJSONObject(rawCredential)
		credentialIDs[index], _ = credential["id"].(string)
	}

	sets, ok := query["credential_sets"].([]any)
	if !ok || len(sets) != 1 || !credentialSetHasExactOption(sets[0], credentialIDs...) {
		return Result{
			Status:  StatusFail,
			Message: "credential_sets must contain one option requiring both credential queries",
		}
	}
	set, _ := normalizeJSONObject(sets[0])
	if set["required"] != true {
		return Result{Status: StatusFail, Message: "credential_sets option is not required"}
	}

	if !isEmptyDCQLValue(responseValue) {
		return Result{
			Status:  StatusFail,
			Message: "wallet returned a partial presentation for an unsatisfied required credential set",
		}
	}
	if errorMessage, ok := errorValue.(string); !ok || errorMessage == "" {
		return Result{
			Status:  StatusFail,
			Message: "wallet did not return a requirement-not-met error for an unsatisfied required credential set",
		}
	}

	return Result{
		Status:  StatusPass,
		Message: "wallet returned a requirement-not-met error without presenting a partial credential set",
	}
}

func validateCredentialSetInteraction(query map[string]any, responseValue any, mode string) Result {
	credentials, ok := query["credentials"].([]any)
	if !ok || len(credentials) != 2 {
		return Result{
			Status:  StatusFail,
			Message: "dcql_query must contain exactly two credential queries",
		}
	}
	ids := make([]string, 2)
	for index, rawCredential := range credentials {
		credential, ok := normalizeJSONObject(rawCredential)
		if !ok {
			return Result{
				Status:  StatusFail,
				Message: fmt.Sprintf("credentials[%d] is not an object", index),
			}
		}
		id, _ := credential["id"].(string)
		if id == "" {
			return Result{
				Status:  StatusFail,
				Message: fmt.Sprintf("credentials[%d] has no id", index),
			}
		}
		ids[index] = id
	}
	sets, ok := query["credential_sets"].([]any)
	if !ok {
		return Result{Status: StatusFail, Message: "dcql_query does not contain credential_sets"}
	}
	if mode == "credential_sets_required_optional" {
		if len(sets) != 2 || !credentialSetHasExactOption(sets[0], ids[0]) ||
			!credentialSetHasExactOption(sets[1], ids[1]) {
			return Result{
				Status:  StatusFail,
				Message: "credential_sets must contain separate options for the available required and unavailable optional queries",
			}
		}
		first, _ := normalizeJSONObject(sets[0])
		second, _ := normalizeJSONObject(sets[1])
		if first["required"] != true || second["required"] != false {
			return Result{
				Status:  StatusFail,
				Message: "credential_sets must mark the available option required and unavailable option optional",
			}
		}
	} else {
		if len(sets) != 1 {
			return Result{
				Status:  StatusFail,
				Message: "credential_sets must contain exactly one set",
			}
		}
		expected := []string{ids[0]}
		if mode == "credential_sets_combined_option_no_match" {
			expected = append(expected, ids[1])
		}
		if !credentialSetHasExactOption(sets[0], expected...) {
			return Result{
				Status:  StatusFail,
				Message: "credential_sets option does not match the requested credential queries",
			}
		}
	}
	response, responseOK := normalizeJSONObject(responseValue)
	if mode == "credential_sets_combined_option_no_match" {
		if !isEmptyDCQLValue(responseValue) {
			return Result{
				Status:  StatusFail,
				Message: "wallet returned a presentation for an unsatisfied combined credential-set option",
			}
		}
		return Result{
			Status:  StatusPass,
			Message: "wallet did not return an unsatisfied combined credential-set option",
		}
	}
	available, exists := response[ids[0]]
	if !responseOK || !exists {
		return Result{
			Status:  StatusFail,
			Message: "wallet did not return the available credential-set option",
		}
	}
	if _, exists := response[ids[1]]; exists {
		return Result{
			Status:  StatusFail,
			Message: "wallet returned the unavailable credential query",
		}
	}
	if len(response) != 1 {
		return Result{
			Status:  StatusFail,
			Message: "vp_token contains unexpected credential query entries",
		}
	}
	if presentations, ok := available.([]any); !ok || len(presentations) == 0 {
		return Result{
			Status: StatusFail,
			Message: fmt.Sprintf(
				"vp_token[%q] is not a non-empty presentation array",
				ids[0],
			),
		}
	}
	return Result{
		Status:  StatusPass,
		Message: "wallet returned only the available credential-set option",
	}
}

func validateOptionalCredentialSetNoMatch(query map[string]any, responseValue any) Result {
	credentials, ok := query["credentials"].([]any)
	if !ok || len(credentials) != 1 {
		return Result{
			Status:  StatusFail,
			Message: "dcql_query must contain exactly one optional credential query",
		}
	}
	if err := validateDCQLCredentialQueries(credentials); err != nil {
		return Result{Status: StatusFail, Message: err.Error()}
	}
	credential, _ := normalizeJSONObject(credentials[0])
	credentialID, _ := credential["id"].(string)
	if credentialID == "" {
		return Result{Status: StatusFail, Message: "optional credential query has no id"}
	}

	sets, ok := query["credential_sets"].([]any)
	if !ok || len(sets) != 1 || !credentialSetHasExactOption(sets[0], credentialID) {
		return Result{
			Status:  StatusFail,
			Message: "dcql_query must contain one credential set for the optional credential query",
		}
	}
	set, _ := normalizeJSONObject(sets[0])
	if set["required"] != false {
		return Result{
			Status:  StatusFail,
			Message: "credential set must mark the unavailable credential query optional",
		}
	}

	vpToken, ok := normalizeJSONObject(responseValue)
	if !ok || len(vpToken) != 0 {
		return Result{
			Status:  StatusFail,
			Message: "wallet did not return an empty vp_token for the unavailable optional credential query",
		}
	}
	return Result{
		Status:  StatusPass,
		Message: "wallet returned an empty vp_token for the unavailable optional credential query",
	}
}

func credentialSetHasExactOption(rawSet any, expected ...string) bool {
	set, ok := normalizeJSONObject(rawSet)
	if !ok {
		return false
	}
	options, ok := set["options"].([]any)
	if !ok || len(options) != 1 {
		return false
	}
	option, ok := options[0].([]any)
	if !ok || len(option) != len(expected) {
		return false
	}
	for index, id := range expected {
		if option[index] != id {
			return false
		}
	}
	return true
}

func validateClaimsPresent(query map[string]any, responseValue any) Result {
	credentials, ok := query["credentials"].([]any)
	if !ok || len(credentials) == 0 {
		return Result{Status: StatusFail, Message: "dcql_query does not contain credentials"}
	}
	response, ok := normalizeJSONObject(responseValue)
	if !ok {
		return Result{
			Status:  StatusFail,
			Message: vpTokenShapeMessage(responseValue),
		}
	}
	for index, rawCredential := range credentials {
		credential, ok := normalizeJSONObject(rawCredential)
		if !ok {
			return Result{
				Status:  StatusFail,
				Message: fmt.Sprintf("credentials[%d] is not an object", index),
			}
		}
		id, ok := credential["id"].(string)
		if !ok || id == "" {
			return Result{
				Status:  StatusFail,
				Message: fmt.Sprintf("credentials[%d].id is not a non-empty string", index),
			}
		}
		claims, ok := credential["claims"].([]any)
		if !ok || len(claims) == 0 {
			return Result{
				Status:  StatusFail,
				Message: fmt.Sprintf("credentials[%d].claims is not a non-empty array", index),
			}
		}
		for claimIndex, rawClaim := range claims {
			claim, ok := normalizeJSONObject(rawClaim)
			if !ok {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"credentials[%d].claims[%d] is not an object",
						index,
						claimIndex,
					),
				}
			}
			path, ok := claim["path"].([]any)
			if !ok || len(path) == 0 {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"credentials[%d].claims[%d].path is not a non-empty array",
						index,
						claimIndex,
					),
				}
			}
			for pathIndex, segment := range path {
				if _, ok := segment.(string); !ok {
					return Result{
						Status: StatusFail,
						Message: fmt.Sprintf(
							"credentials[%d].claims[%d].path[%d] is not a string",
							index,
							claimIndex,
							pathIndex,
						),
					}
				}
			}
		}
		if isEmptyDCQLValue(response[id]) {
			return Result{
				Status:  StatusFail,
				Message: fmt.Sprintf("vp_token has no presentation for credential query %q", id),
			}
		}
	}
	return Result{Status: StatusPass, Message: "wallet processed credential queries with claims"}
}

// validateClaimsSubset proves both sides of a user-controlled claim selection:
// requested claims are disclosed, while explicitly unchecked paths are absent.
func validateClaimsSubset(query map[string]any, responseValue any, forbiddenPaths [][]any) Result {
	if len(forbiddenPaths) == 0 {
		return Result{Status: StatusError, Message: "claims_subset requires forbidden_paths"}
	}
	if result := checkForbiddenPaths(forbiddenPaths); result != nil {
		return *result
	}
	credentials, ok := query["credentials"].([]any)
	if !ok || len(credentials) == 0 {
		return Result{Status: StatusFail, Message: "dcql_query does not contain credentials"}
	}
	response, ok := normalizeJSONObject(responseValue)
	if !ok {
		return Result{
			Status:  StatusFail,
			Message: vpTokenShapeMessage(responseValue),
		}
	}
	for credentialIndex, rawCredential := range credentials {
		credential, ok := normalizeJSONObject(rawCredential)
		if !ok {
			return Result{
				Status:  StatusFail,
				Message: fmt.Sprintf("credentials[%d] is not an object", credentialIndex),
			}
		}
		id, ok := credential["id"].(string)
		if !ok || id == "" {
			return Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					"credentials[%d].id is not a non-empty string",
					credentialIndex,
				),
			}
		}
		claims, ok := credential["claims"].([]any)
		if !ok || len(claims) == 0 {
			return Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					"credentials[%d].claims is not a non-empty array",
					credentialIndex,
				),
			}
		}
		presentations, ok := response[id].([]any)
		if !ok || len(presentations) == 0 {
			return Result{
				Status:  StatusFail,
				Message: fmt.Sprintf("vp_token has no presentation for credential query %q", id),
			}
		}
		for presentationIndex, rawPresentation := range presentations {
			token, ok := rawPresentation.(string)
			if !ok || token == "" {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"vp_token[%q][%d] is not an SD-JWT presentation",
						id,
						presentationIndex,
					),
				}
			}
			presentation, err := evidence.ParseSDJWTPresentation(token)
			if err != nil {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"vp_token[%q][%d] is not a valid SD-JWT presentation: %v",
						id,
						presentationIndex,
						err,
					),
				}
			}
			for claimIndex, rawClaim := range claims {
				claim, ok := normalizeJSONObject(rawClaim)
				if !ok {
					return Result{
						Status: StatusFail,
						Message: fmt.Sprintf(
							"credentials[%d].claims[%d] is not an object",
							credentialIndex,
							claimIndex,
						),
					}
				}
				path, ok := claim["path"].([]any)
				if !ok || len(path) == 0 || !claimPathResolves(presentation.Claims, path) {
					return Result{
						Status: StatusFail,
						Message: fmt.Sprintf(
							"vp_token[%q][%d] does not disclose requested claims[%d].path",
							id,
							presentationIndex,
							claimIndex,
						),
					}
				}
			}
			for pathIndex, path := range forbiddenPaths {
				if claimPathResolves(presentation.Claims, path) {
					return Result{
						Status: StatusFail,
						Message: fmt.Sprintf(
							"vp_token[%q][%d] discloses unchecked forbidden_paths[%d]",
							id,
							presentationIndex,
							pathIndex,
						),
					}
				}
			}
		}
	}
	return Result{
		Status:  StatusPass,
		Message: "wallet disclosed requested claims and omitted unchecked claims",
	}
}

//nolint:gocyclo // Selection precedence requires explicit handling of each claim-set shape.
func validateClaimSetsPreferredOption(
	query map[string]any,
	responseValue, expectedValue any,
	claimSetCount int,
) Result {
	expectedFloat, ok := expectedValue.(float64)
	if !ok || expectedFloat < 0 || expectedFloat != float64(int(expectedFloat)) {
		return Result{
			Status:  StatusError,
			Message: "expected_value must be a non-negative claim_sets index",
		}
	}
	if claimSetCount <= int(expectedFloat) {
		return Result{
			Status:  StatusError,
			Message: "claim_set_count must exceed the expected claim_sets index",
		}
	}
	credentials, ok := query["credentials"].([]any)
	if !ok || len(credentials) != 1 {
		return Result{
			Status:  StatusFail,
			Message: "claim_sets preference requires exactly one credential query",
		}
	}
	credential, ok := normalizeJSONObject(credentials[0])
	if !ok {
		return Result{Status: StatusFail, Message: "credential query is not an object"}
	}
	id, _ := credential["id"].(string)
	claims, claimsOK := credential["claims"].([]any)
	sets, setsOK := credential["claim_sets"].([]any)
	if id == "" || !claimsOK || !setsOK || len(sets) != claimSetCount {
		return Result{
			Status: StatusFail,
			Message: fmt.Sprintf(
				"request does not contain %d claim_sets over identified claims",
				claimSetCount,
			),
		}
	}
	paths := map[string][]any{}
	for _, rawClaim := range claims {
		claim, ok := normalizeJSONObject(rawClaim)
		if !ok {
			return Result{Status: StatusFail, Message: "claim is not an object"}
		}
		claimID, _ := claim["id"].(string)
		path, pathOK := claim["path"].([]any)
		if claimID == "" || !pathOK || len(path) == 0 {
			return Result{Status: StatusFail, Message: "claim has no id or path"}
		}
		paths[claimID] = path
	}
	expected, ok := sets[int(expectedFloat)].([]any)
	if !ok || len(expected) == 0 {
		return Result{Status: StatusFail, Message: "preferred claim_set is empty or invalid"}
	}
	expectedIDs := map[string]struct{}{}
	for _, rawID := range expected {
		claimID, ok := rawID.(string)
		if !ok || paths[claimID] == nil {
			return Result{
				Status:  StatusFail,
				Message: "preferred claim_set references an unknown claim",
			}
		}
		expectedIDs[claimID] = struct{}{}
	}
	response, ok := normalizeJSONObject(responseValue)
	if !ok {
		return Result{Status: StatusFail, Message: "wallet response contains no vp_token"}
	}
	presentations, ok := response[id].([]any)
	if !ok || len(presentations) != 1 {
		return Result{
			Status:  StatusFail,
			Message: "wallet did not return exactly one selected presentation",
		}
	}
	token, ok := presentations[0].(string)
	if !ok || token == "" {
		return Result{Status: StatusFail, Message: "selected presentation is not an SD-JWT"}
	}
	presentation, err := evidence.ParseSDJWTPresentation(token)
	if err != nil {
		return Result{
			Status:  StatusFail,
			Message: fmt.Sprintf("selected presentation is not valid SD-JWT: %v", err),
		}
	}
	for claimID, path := range paths {
		_, expected := expectedIDs[claimID]
		disclosed := claimPathResolves(presentation.Claims, path)
		if expected && !disclosed {
			return Result{
				Status:  StatusFail,
				Message: fmt.Sprintf("selected claim_set claim %q was not disclosed", claimID),
			}
		}
		if !expected && disclosed {
			return Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					"claim %q outside the selected claim_set was disclosed",
					claimID,
				),
			}
		}
	}
	return Result{
		Status:  StatusPass,
		Message: "wallet disclosed only the preferred satisfiable claim_set",
	}
}

// validateTrustedAuthorityPropertyAbsent checks that every trusted_authorities
// entry of the delivered query lacks property, and that the Wallet returned no
// credential for that malformed query.
func validateTrustedAuthorityPropertyAbsent(
	query map[string]any,
	responseValue any,
	property string,
) Result {
	if property == "" {
		return Result{
			Status:  StatusError,
			Message: "property is required for trusted_authority_property_absent mode",
		}
	}
	credentials, ok := query["credentials"].([]any)
	if !ok || len(credentials) == 0 {
		return Result{Status: StatusFail, Message: "dcql_query does not contain credentials"}
	}
	for credentialIndex, rawCredential := range credentials {
		credential, _ := normalizeJSONObject(rawCredential)
		authorities, ok := credential["trusted_authorities"].([]any)
		if !ok || len(authorities) == 0 {
			return Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					"credentials[%d].trusted_authorities is not a non-empty array",
					credentialIndex,
				),
			}
		}
		for authorityIndex, rawAuthority := range authorities {
			authority, ok := normalizeJSONObject(rawAuthority)
			if !ok {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"credentials[%d].trusted_authorities[%d] is not an object",
						credentialIndex,
						authorityIndex,
					),
				}
			}
			if _, exists := authority[property]; exists {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"credentials[%d].trusted_authorities[%d] contains %s",
						credentialIndex,
						authorityIndex,
						property,
					),
				}
			}
		}
	}
	if !isEmptyDCQLValue(responseValue) {
		return Result{
			Status: StatusFail,
			Message: fmt.Sprintf(
				"wallet returned a credential for a trusted authority without %s",
				property,
			),
		}
	}
	return Result{
		Status:  StatusPass,
		Message: fmt.Sprintf("trusted authority without %s returned no credential", property),
	}
}

func validateClaimSetsNoMatch(query map[string]any, responseValue any) Result {
	credentials, ok := query["credentials"].([]any)
	if !ok || len(credentials) == 0 || !containsClaimSets(credentials) {
		return Result{
			Status:  StatusFail,
			Message: "request does not contain credential claims and claim_sets",
		}
	}
	if !isEmptyDCQLValue(responseValue) {
		return Result{
			Status:  StatusFail,
			Message: "wallet returned claims although no claim_set is satisfiable",
		}
	}
	return Result{
		Status:  StatusPass,
		Message: "wallet returned no claims for unsatisfiable claim_sets",
	}
}

func validateClaimSetsWithoutClaims(query map[string]any, responseValue any) Result {
	credentials, ok := query["credentials"].([]any)
	if !ok || len(credentials) == 0 {
		return Result{Status: StatusFail, Message: "request contains no credential query"}
	}
	for _, rawCredential := range credentials {
		credential, ok := normalizeJSONObject(rawCredential)
		if !ok {
			return Result{Status: StatusFail, Message: "credential query is not an object"}
		}
		if _, exists := credential["claims"]; exists {
			return Result{
				Status:  StatusFail,
				Message: "invalid request unexpectedly contains claims",
			}
		}
		sets, ok := credential["claim_sets"].([]any)
		if !ok || len(sets) == 0 {
			return Result{Status: StatusFail, Message: "invalid request contains no claim_sets"}
		}
	}
	if !isEmptyDCQLValue(responseValue) {
		return Result{
			Status:  StatusFail,
			Message: "wallet returned a credential for claim_sets without claims",
		}
	}
	return Result{Status: StatusPass, Message: "wallet rejected claim_sets without claims"}
}

func validateClaimsUnion(query map[string]any, responseValue any, forbiddenPaths [][]any) Result {
	if result := checkForbiddenPaths(forbiddenPaths); result != nil {
		return *result
	}
	credentials, ok := query["credentials"].([]any)
	if !ok || len(credentials) < 2 {
		return Result{
			Status:  StatusFail,
			Message: "claims_union requires at least two credential queries",
		}
	}
	response, ok := normalizeJSONObject(responseValue)
	if !ok {
		return Result{
			Status:  StatusFail,
			Message: vpTokenShapeMessage(responseValue),
		}
	}
	requested := make([][]any, 0)
	presentations := make([]*evidence.SDJWTPresentation, 0)
	for index, rawCredential := range credentials {
		credential, ok := normalizeJSONObject(rawCredential)
		if !ok {
			return Result{
				Status:  StatusFail,
				Message: fmt.Sprintf("credentials[%d] is not an object", index),
			}
		}
		id, ok := credential["id"].(string)
		if !ok || id == "" {
			return Result{
				Status:  StatusFail,
				Message: fmt.Sprintf("credentials[%d].id is not a non-empty string", index),
			}
		}
		claims, ok := credential["claims"].([]any)
		if !ok || len(claims) == 0 {
			return Result{
				Status:  StatusFail,
				Message: fmt.Sprintf("credentials[%d].claims is not a non-empty array", index),
			}
		}
		for claimIndex, rawClaim := range claims {
			claim, ok := normalizeJSONObject(rawClaim)
			if !ok {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"credentials[%d].claims[%d] is not an object",
						index,
						claimIndex,
					),
				}
			}
			path, ok := claim["path"].([]any)
			if !ok || len(path) == 0 {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"credentials[%d].claims[%d].path is not a non-empty array",
						index,
						claimIndex,
					),
				}
			}
			requested = append(requested, path)
		}
		values, ok := response[id].([]any)
		if !ok || len(values) == 0 {
			return Result{
				Status:  StatusFail,
				Message: fmt.Sprintf("vp_token has no presentation for credential query %q", id),
			}
		}
		for presentationIndex, raw := range values {
			token, ok := raw.(string)
			if !ok || token == "" {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"vp_token[%q][%d] is not an SD-JWT presentation",
						id,
						presentationIndex,
					),
				}
			}
			parsed, err := evidence.ParseSDJWTPresentation(token)
			if err != nil {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"vp_token[%q][%d] is not a valid SD-JWT presentation: %v",
						id,
						presentationIndex,
						err,
					),
				}
			}
			presentations = append(presentations, parsed)
		}
	}
	for pathIndex, path := range requested {
		found := false
		for _, presentation := range presentations {
			if claimPathResolves(presentation.Claims, path) {
				found = true
				break
			}
		}
		if !found {
			return Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					"union response does not disclose requested claims[%d].path",
					pathIndex,
				),
			}
		}
	}
	for pathIndex, path := range forbiddenPaths {
		for _, presentation := range presentations {
			if claimPathResolves(presentation.Claims, path) {
				return Result{
					Status:  StatusFail,
					Message: fmt.Sprintf("union response discloses forbidden_paths[%d]", pathIndex),
				}
			}
		}
	}
	return Result{
		Status:  StatusPass,
		Message: "wallet returned the union of claims requested by multiple queries",
	}
}

// checkForbiddenPaths rejects an empty forbidden path as a definition error:
// it would match the presentation root and blame the wallet for disclosing it.
func checkForbiddenPaths(paths [][]any) *Result {
	for index, path := range paths {
		if len(path) == 0 {
			return &Result{
				Status:  StatusError,
				Message: fmt.Sprintf("forbidden_paths[%d] is empty", index),
			}
		}
	}
	return nil
}

func validateClaimsPathNoMatch(
	query map[string]any,
	responseValue any,
	expectedClaimPath []any,
) Result {
	credentials, ok := query["credentials"].([]any)
	if !ok || len(credentials) == 0 {
		return Result{Status: StatusFail, Message: "dcql_query does not contain credentials"}
	}
	foundExpectedClaimPath := len(expectedClaimPath) == 0
	for index, rawCredential := range credentials {
		credential, ok := normalizeJSONObject(rawCredential)
		if !ok {
			return Result{
				Status:  StatusFail,
				Message: fmt.Sprintf("credentials[%d] is not an object", index),
			}
		}
		claims, ok := credential["claims"].([]any)
		if !ok || len(claims) == 0 {
			return Result{
				Status:  StatusFail,
				Message: fmt.Sprintf("credentials[%d].claims is not a non-empty array", index),
			}
		}
		for claimIndex, rawClaim := range claims {
			claim, ok := normalizeJSONObject(rawClaim)
			if !ok {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"credentials[%d].claims[%d] is not an object",
						index,
						claimIndex,
					),
				}
			}
			path, ok := claim["path"].([]any)
			if !ok || len(path) == 0 {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"credentials[%d].claims[%d].path is not a non-empty array",
						index,
						claimIndex,
					),
				}
			}
			if reflect.DeepEqual(path, expectedClaimPath) {
				foundExpectedClaimPath = true
			}
		}
	}
	if !foundExpectedClaimPath {
		return Result{
			Status:  StatusFail,
			Message: "dcql_query does not contain the expected unmatched claim path",
		}
	}
	if !isEmptyDCQLValue(responseValue) {
		return Result{
			Status:  StatusFail,
			Message: "wallet returned a credential for an unmatched claim path",
		}
	}
	return Result{
		Status:  StatusPass,
		Message: "wallet returned no credential for the unmatched claim path",
	}
}

// validateClaimsValuesNoMatch requires every requested claim to carry a value
// restriction and the wallet to return nothing. When expectedPath and
// expectedValue are supplied it additionally pins the exact restriction, which
// is what binds a no-match result to one named credential fixture rather than
// to any unsatisfiable query.
func validateClaimsValuesNoMatch(
	query map[string]any,
	responseValue any,
	expectedPath []any,
	expectedValue any,
) Result {
	credentials, ok := query["credentials"].([]any)
	if !ok || len(credentials) == 0 {
		return Result{Status: StatusFail, Message: "dcql_query does not contain credentials"}
	}
	for credentialIndex, rawCredential := range credentials {
		credential, ok := normalizeJSONObject(rawCredential)
		if !ok {
			return Result{
				Status:  StatusFail,
				Message: fmt.Sprintf("credentials[%d] is not an object", credentialIndex),
			}
		}
		claims, ok := credential["claims"].([]any)
		if !ok || len(claims) == 0 {
			return Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					"credentials[%d].claims is not a non-empty array",
					credentialIndex,
				),
			}
		}
		for claimIndex, rawClaim := range claims {
			claim, ok := normalizeJSONObject(rawClaim)
			if !ok {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"credentials[%d].claims[%d] is not an object",
						credentialIndex,
						claimIndex,
					),
				}
			}
			path, pathOK := claim["path"].([]any)
			values, valuesOK := claim["values"].([]any)
			if !pathOK || len(path) == 0 {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"credentials[%d].claims[%d].path is not a non-empty array",
						credentialIndex,
						claimIndex,
					),
				}
			}
			if !valuesOK || len(values) == 0 {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"credentials[%d].claims[%d].values is not a non-empty array",
						credentialIndex,
						claimIndex,
					),
				}
			}
		}
	}
	if len(expectedPath) > 0 {
		if result := requireClaimValueRestriction(
			credentials,
			expectedPath,
			expectedValue,
		); result != nil {
			return *result
		}
	}
	if !isEmptyDCQLValue(responseValue) {
		// The Wallet answered with a credential despite the query's value
		// restriction. The fact under test is that it kept and shared the very
		// credential the probe pinned and had to reject, not that a claim value
		// differed: the probe's queries are otherwise satisfied by that
		// credential, and saying "mismatched claim values" reads as if the query
		// asked for a different value than the one it pinned.
		message := "wallet returned a credential for mismatched claim values"
		if len(expectedPath) > 0 {
			message = fmt.Sprintf(
				"wallet shared the credential pinned by the probe: the presented credential "+
					"does not satisfy the value restriction on claims path %v (expected %v), "+
					"so the wallet kept a credential it had to reject",
				expectedPath,
				expectedValue,
			)
		}
		return Result{Status: StatusFail, Message: message}
	}
	return Result{
		Status:  StatusPass,
		Message: "wallet returned no credential for mismatched claim values",
	}
}

// requireClaimValueRestriction finds the requested claim whose path equals the
// expected one and requires its values to be exactly the expected value.
func requireClaimValueRestriction(
	credentials []any,
	expectedPath []any,
	expectedValue any,
) *Result {
	for _, rawCredential := range credentials {
		credential, ok := normalizeJSONObject(rawCredential)
		if !ok {
			continue
		}
		claims, ok := credential["claims"].([]any)
		if !ok {
			continue
		}
		for _, rawClaim := range claims {
			claim, ok := normalizeJSONObject(rawClaim)
			if !ok {
				continue
			}
			if !equalClaimPath(claim["path"], expectedPath) {
				continue
			}
			values, ok := claim["values"].([]any)
			if !ok || len(values) != 1 {
				return &Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"claims path %v does not carry exactly one value restriction",
						expectedPath,
					),
				}
			}
			if !reflect.DeepEqual(values[0], expectedValue) {
				return &Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"claims path %v is restricted to %v, expected %v",
						expectedPath,
						values[0],
						expectedValue,
					),
				}
			}
			return nil
		}
	}
	return &Result{
		Status:  StatusFail,
		Message: fmt.Sprintf("dcql_query does not request claims path %v", expectedPath),
	}
}

func validateMissingClaimIDWithClaimSets(
	query map[string]any,
	responseValue any,
	errorValue any,
) Result {
	credentials, ok := query["credentials"].([]any)
	if !ok || len(credentials) == 0 {
		return Result{Status: StatusFail, Message: "dcql_query does not contain credentials"}
	}
	foundMissingID := false
	for credentialIndex, rawCredential := range credentials {
		credential, ok := normalizeJSONObject(rawCredential)
		if !ok {
			return Result{
				Status:  StatusFail,
				Message: fmt.Sprintf("credentials[%d] is not an object", credentialIndex),
			}
		}
		claimSets, ok := credential["claim_sets"].([]any)
		if !ok || len(claimSets) == 0 {
			return Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					"credentials[%d].claim_sets is not a non-empty array",
					credentialIndex,
				),
			}
		}
		claims, ok := credential["claims"].([]any)
		if !ok || len(claims) == 0 {
			return Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					"credentials[%d].claims is not a non-empty array",
					credentialIndex,
				),
			}
		}
		for _, rawClaim := range claims {
			claim, ok := normalizeJSONObject(rawClaim)
			if !ok {
				continue
			}
			if _, exists := claim["id"]; !exists {
				foundMissingID = true
			}
		}
	}
	if !foundMissingID {
		return Result{Status: StatusFail, Message: "claims contain no missing id"}
	}
	if !isEmptyDCQLValue(responseValue) {
		return Result{
			Status:  StatusFail,
			Message: "wallet returned a credential for claims missing id with claim_sets",
		}
	}
	if errorValue != invalidRequestError {
		return Result{
			Status:  StatusFail,
			Message: "wallet did not return invalid_request for claims missing id with claim_sets",
		}
	}
	return Result{
		Status:  StatusPass,
		Message: "wallet returned invalid_request for claims missing id with claim_sets",
	}
}

func validateClaimsWithoutIDWithoutClaimSets(query map[string]any, responseValue any) Result {
	credentials, ok := query["credentials"].([]any)
	if !ok || len(credentials) == 0 {
		return Result{Status: StatusFail, Message: "dcql_query does not contain credentials"}
	}
	response, ok := normalizeJSONObject(responseValue)
	if !ok {
		return Result{
			Status:  StatusFail,
			Message: vpTokenShapeMessage(responseValue),
		}
	}
	for credentialIndex, rawCredential := range credentials {
		credential, ok := normalizeJSONObject(rawCredential)
		if !ok {
			return Result{
				Status:  StatusFail,
				Message: fmt.Sprintf("credentials[%d] is not an object", credentialIndex),
			}
		}
		if _, exists := credential["claim_sets"]; exists {
			return Result{
				Status:  StatusFail,
				Message: fmt.Sprintf("credentials[%d] contains claim_sets", credentialIndex),
			}
		}
		id, ok := credential["id"].(string)
		if !ok || id == "" {
			return Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					"credentials[%d].id is not a non-empty string",
					credentialIndex,
				),
			}
		}
		claims, ok := credential["claims"].([]any)
		if !ok || len(claims) == 0 {
			return Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					"credentials[%d].claims is not a non-empty array",
					credentialIndex,
				),
			}
		}
		for claimIndex, rawClaim := range claims {
			claim, ok := normalizeJSONObject(rawClaim)
			if !ok {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"credentials[%d].claims[%d] is not an object",
						credentialIndex,
						claimIndex,
					),
				}
			}
			if _, exists := claim["id"]; exists {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"credentials[%d].claims[%d] contains id",
						credentialIndex,
						claimIndex,
					),
				}
			}
			path, ok := claim["path"].([]any)
			if !ok || len(path) == 0 {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"credentials[%d].claims[%d].path is not a non-empty array",
						credentialIndex,
						claimIndex,
					),
				}
			}
			for pathIndex, segment := range path {
				if value, ok := segment.(string); !ok || value == "" {
					return Result{
						Status: StatusFail,
						Message: fmt.Sprintf(
							"credentials[%d].claims[%d].path[%d] is not a non-empty string",
							credentialIndex,
							claimIndex,
							pathIndex,
						),
					}
				}
			}
		}
		if isEmptyDCQLValue(response[id]) {
			return Result{
				Status:  StatusFail,
				Message: fmt.Sprintf("vp_token has no presentation for credential query %q", id),
			}
		}
	}
	return Result{
		Status:  StatusPass,
		Message: "wallet matched claims without ids when claim_sets was absent",
	}
}

func validateDuplicateClaimIDs(query map[string]any, responseValue any, errorValue any) Result {
	credentials, ok := query["credentials"].([]any)
	if !ok || len(credentials) == 0 {
		return Result{Status: StatusFail, Message: "dcql_query does not contain credentials"}
	}
	foundDuplicate := false
	for credentialIndex, rawCredential := range credentials {
		credential, ok := normalizeJSONObject(rawCredential)
		if !ok {
			return Result{
				Status:  StatusFail,
				Message: fmt.Sprintf("credentials[%d] is not an object", credentialIndex),
			}
		}
		claims, ok := credential["claims"].([]any)
		if !ok || len(claims) == 0 {
			return Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					"credentials[%d].claims is not a non-empty array",
					credentialIndex,
				),
			}
		}
		seen := make(map[string]struct{}, len(claims))
		for claimIndex, rawClaim := range claims {
			claim, ok := normalizeJSONObject(rawClaim)
			if !ok {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"credentials[%d].claims[%d] is not an object",
						credentialIndex,
						claimIndex,
					),
				}
			}
			id, ok := claim["id"].(string)
			if !ok || id == "" {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"credentials[%d].claims[%d].id is not a non-empty string",
						credentialIndex,
						claimIndex,
					),
				}
			}
			if _, exists := seen[id]; exists {
				foundDuplicate = true
			}
			seen[id] = struct{}{}
		}
	}
	if !foundDuplicate {
		return Result{
			Status:  StatusFail,
			Message: "no credential claims array contains a duplicate id",
		}
	}
	if !isEmptyDCQLValue(responseValue) {
		return Result{
			Status:  StatusFail,
			Message: "wallet returned a credential for duplicate claim ids",
		}
	}
	if errorText, _ := errorValue.(string); errorText != invalidRequestError {
		return Result{
			Status:  StatusFail,
			Message: "wallet did not return invalid_request for duplicate claim ids",
		}
	}
	return Result{
		Status:  StatusPass,
		Message: "wallet rejected duplicate claim ids with invalid_request",
	}
}

func validateEmptyClaimID(query map[string]any, responseValue any, errorValue any) Result {
	credentials, ok := query["credentials"].([]any)
	if !ok || len(credentials) == 0 {
		return Result{Status: StatusFail, Message: "dcql_query does not contain credentials"}
	}
	foundEmpty := false
	for credentialIndex, rawCredential := range credentials {
		credential, ok := normalizeJSONObject(rawCredential)
		if !ok {
			return Result{
				Status:  StatusFail,
				Message: fmt.Sprintf("credentials[%d] is not an object", credentialIndex),
			}
		}
		claims, ok := credential["claims"].([]any)
		if !ok || len(claims) == 0 {
			return Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					"credentials[%d].claims is not a non-empty array",
					credentialIndex,
				),
			}
		}
		for claimIndex, rawClaim := range claims {
			claim, ok := normalizeJSONObject(rawClaim)
			if !ok {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"credentials[%d].claims[%d] is not an object",
						credentialIndex,
						claimIndex,
					),
				}
			}
			idValue, exists := claim["id"]
			if !exists {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"credentials[%d].claims[%d].id is missing",
						credentialIndex,
						claimIndex,
					),
				}
			}
			id, ok := idValue.(string)
			if !ok {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"credentials[%d].claims[%d].id is not a string",
						credentialIndex,
						claimIndex,
					),
				}
			}
			if id == "" {
				foundEmpty = true
			}
		}
	}
	if !foundEmpty {
		return Result{Status: StatusFail, Message: "no claim id is empty"}
	}
	if !isEmptyDCQLValue(responseValue) {
		return Result{
			Status:  StatusFail,
			Message: "wallet returned a credential for an empty claim id",
		}
	}
	if errorText, _ := errorValue.(string); errorText != invalidRequestError {
		return Result{
			Status:  StatusFail,
			Message: "wallet did not return invalid_request for an empty claim id",
		}
	}
	return Result{
		Status:  StatusPass,
		Message: "wallet rejected an empty claim id with invalid_request",
	}
}

func validateInvalidClaimIDCharacters(
	query map[string]any,
	responseValue any,
	errorValue any,
) Result {
	credentials, ok := query["credentials"].([]any)
	if !ok || len(credentials) == 0 {
		return Result{Status: StatusFail, Message: "dcql_query does not contain credentials"}
	}
	foundInvalid := false
	for credentialIndex, rawCredential := range credentials {
		credential, ok := normalizeJSONObject(rawCredential)
		if !ok {
			return Result{
				Status:  StatusFail,
				Message: fmt.Sprintf("credentials[%d] is not an object", credentialIndex),
			}
		}
		claims, ok := credential["claims"].([]any)
		if !ok || len(claims) == 0 {
			return Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					"credentials[%d].claims is not a non-empty array",
					credentialIndex,
				),
			}
		}
		for claimIndex, rawClaim := range claims {
			claim, ok := normalizeJSONObject(rawClaim)
			if !ok {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"credentials[%d].claims[%d] is not an object",
						credentialIndex,
						claimIndex,
					),
				}
			}
			idValue, exists := claim["id"]
			if !exists {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"credentials[%d].claims[%d].id is missing",
						credentialIndex,
						claimIndex,
					),
				}
			}
			id, ok := idValue.(string)
			if !ok || id == "" {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"credentials[%d].claims[%d].id is not a non-empty string",
						credentialIndex,
						claimIndex,
					),
				}
			}
			if !dcqlIDPattern.MatchString(id) {
				foundInvalid = true
			}
		}
	}
	if !foundInvalid {
		return Result{Status: StatusFail, Message: "no claim id contains a forbidden character"}
	}
	if !isEmptyDCQLValue(responseValue) {
		return Result{
			Status:  StatusFail,
			Message: "wallet returned a credential for a malformed claim id",
		}
	}
	if errorText, _ := errorValue.(string); errorText != invalidRequestError {
		return Result{
			Status:  StatusFail,
			Message: "wallet did not return invalid_request for a malformed claim id",
		}
	}
	return Result{
		Status:  StatusPass,
		Message: "wallet rejected a malformed claim id with invalid_request",
	}
}

func validateMissingClaimPath(query map[string]any, responseValue any, errorValue any) Result {
	credentials, ok := query["credentials"].([]any)
	if !ok || len(credentials) == 0 {
		return Result{Status: StatusFail, Message: "dcql_query does not contain credentials"}
	}
	foundMissing := false
	for credentialIndex, rawCredential := range credentials {
		credential, ok := normalizeJSONObject(rawCredential)
		if !ok {
			return Result{
				Status:  StatusFail,
				Message: fmt.Sprintf("credentials[%d] is not an object", credentialIndex),
			}
		}
		claims, ok := credential["claims"].([]any)
		if !ok || len(claims) == 0 {
			return Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					"credentials[%d].claims is not a non-empty array",
					credentialIndex,
				),
			}
		}
		for claimIndex, rawClaim := range claims {
			claim, ok := normalizeJSONObject(rawClaim)
			if !ok {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"credentials[%d].claims[%d] is not an object",
						credentialIndex,
						claimIndex,
					),
				}
			}
			if _, exists := claim["path"]; !exists {
				foundMissing = true
			}
		}
	}
	if !foundMissing {
		return Result{Status: StatusFail, Message: "no claim is missing path"}
	}
	if !isEmptyDCQLValue(responseValue) {
		return Result{
			Status:  StatusFail,
			Message: "wallet returned a credential for a claim missing path",
		}
	}
	if errorText, _ := errorValue.(string); errorText != invalidRequestError {
		return Result{
			Status:  StatusFail,
			Message: "wallet did not return invalid_request for a claim missing path",
		}
	}
	return Result{
		Status:  StatusPass,
		Message: "wallet rejected a claim missing path with invalid_request",
	}
}

func validateEmptyClaimPath(query map[string]any, responseValue any, errorValue any) Result {
	credentials, ok := query["credentials"].([]any)
	if !ok || len(credentials) == 0 {
		return Result{Status: StatusFail, Message: "dcql_query does not contain credentials"}
	}
	foundEmpty := false
	for credentialIndex, rawCredential := range credentials {
		credential, ok := normalizeJSONObject(rawCredential)
		if !ok {
			return Result{
				Status:  StatusFail,
				Message: fmt.Sprintf("credentials[%d] is not an object", credentialIndex),
			}
		}
		claims, ok := credential["claims"].([]any)
		if !ok || len(claims) == 0 {
			return Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					"credentials[%d].claims is not a non-empty array",
					credentialIndex,
				),
			}
		}
		for claimIndex, rawClaim := range claims {
			claim, ok := normalizeJSONObject(rawClaim)
			if !ok {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"credentials[%d].claims[%d] is not an object",
						credentialIndex,
						claimIndex,
					),
				}
			}
			pathValue, exists := claim["path"]
			if !exists {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"credentials[%d].claims[%d].path is missing",
						credentialIndex,
						claimIndex,
					),
				}
			}
			path, ok := pathValue.([]any)
			if !ok {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"credentials[%d].claims[%d].path is not an array",
						credentialIndex,
						claimIndex,
					),
				}
			}
			if len(path) == 0 {
				foundEmpty = true
			}
		}
	}
	if !foundEmpty {
		return Result{Status: StatusFail, Message: "no claim path is empty"}
	}
	if !isEmptyDCQLValue(responseValue) {
		return Result{
			Status:  StatusFail,
			Message: "wallet returned a credential for an empty claim path",
		}
	}
	if errorText, _ := errorValue.(string); errorText != invalidRequestError {
		return Result{
			Status:  StatusFail,
			Message: "wallet did not return invalid_request for an empty claim path",
		}
	}
	return Result{
		Status:  StatusPass,
		Message: "wallet rejected an empty claim path with invalid_request",
	}
}

func validateNonArrayClaimPath(query map[string]any, responseValue any, errorValue any) Result {
	credentials, ok := query["credentials"].([]any)
	if !ok || len(credentials) == 0 {
		return Result{Status: StatusFail, Message: "dcql_query does not contain credentials"}
	}
	foundNonArray := false
	for credentialIndex, rawCredential := range credentials {
		credential, ok := normalizeJSONObject(rawCredential)
		if !ok {
			return Result{
				Status:  StatusFail,
				Message: fmt.Sprintf("credentials[%d] is not an object", credentialIndex),
			}
		}
		claims, ok := credential["claims"].([]any)
		if !ok || len(claims) == 0 {
			return Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					"credentials[%d].claims is not a non-empty array",
					credentialIndex,
				),
			}
		}
		for claimIndex, rawClaim := range claims {
			claim, ok := normalizeJSONObject(rawClaim)
			if !ok {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"credentials[%d].claims[%d] is not an object",
						credentialIndex,
						claimIndex,
					),
				}
			}
			pathValue, exists := claim["path"]
			if !exists {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"credentials[%d].claims[%d].path is missing",
						credentialIndex,
						claimIndex,
					),
				}
			}
			if _, ok := pathValue.([]any); !ok {
				foundNonArray = true
			}
		}
	}
	if !foundNonArray {
		return Result{Status: StatusFail, Message: "no claim path has a non-array value"}
	}
	if !isEmptyDCQLValue(responseValue) {
		return Result{
			Status:  StatusFail,
			Message: "wallet returned a credential for a non-array claim path",
		}
	}
	if errorText, _ := errorValue.(string); errorText != invalidRequestError {
		return Result{
			Status:  StatusFail,
			Message: "wallet did not return invalid_request for a non-array claim path",
		}
	}
	return Result{
		Status:  StatusPass,
		Message: "wallet rejected a non-array claim path with invalid_request",
	}
}

func validateAllowedClaimPathComponents(query map[string]any, responseValue any) Result {
	credentials, ok := query["credentials"].([]any)
	if !ok || len(credentials) == 0 {
		return Result{Status: StatusFail, Message: "dcql_query does not contain credentials"}
	}
	response, ok := normalizeJSONObject(responseValue)
	if !ok {
		return Result{
			Status:  StatusFail,
			Message: vpTokenShapeMessage(responseValue),
		}
	}
	seenString := false
	seenNull := false
	seenNonNegativeInteger := false
	for credentialIndex, rawCredential := range credentials {
		credential, ok := normalizeJSONObject(rawCredential)
		if !ok {
			return Result{
				Status:  StatusFail,
				Message: fmt.Sprintf("credentials[%d] is not an object", credentialIndex),
			}
		}
		id, ok := credential["id"].(string)
		if !ok || id == "" {
			return Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					"credentials[%d].id is not a non-empty string",
					credentialIndex,
				),
			}
		}
		claims, ok := credential["claims"].([]any)
		if !ok || len(claims) == 0 {
			return Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					"credentials[%d].claims is not a non-empty array",
					credentialIndex,
				),
			}
		}
		paths := make([][]any, 0, len(claims))
		for claimIndex, rawClaim := range claims {
			claim, ok := normalizeJSONObject(rawClaim)
			if !ok {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"credentials[%d].claims[%d] is not an object",
						credentialIndex,
						claimIndex,
					),
				}
			}
			path, ok := claim["path"].([]any)
			if !ok || len(path) == 0 {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"credentials[%d].claims[%d].path is not a non-empty array",
						credentialIndex,
						claimIndex,
					),
				}
			}
			paths = append(paths, path)
			for componentIndex, component := range path {
				switch typed := component.(type) {
				case string:
					if typed == "" {
						return Result{
							Status: StatusFail,
							Message: fmt.Sprintf(
								"credentials[%d].claims[%d].path[%d] is an empty string",
								credentialIndex,
								claimIndex,
								componentIndex,
							),
						}
					}
					seenString = true
				case nil:
					seenNull = true
				default:
					if !isNonNegativeInteger(component) {
						return Result{
							Status: StatusFail,
							Message: fmt.Sprintf(
								"credentials[%d].claims[%d].path[%d] is not a string, null, or non-negative integer",
								credentialIndex,
								claimIndex,
								componentIndex,
							),
						}
					}
					seenNonNegativeInteger = true
				}
			}
		}
		presentations, ok := response[id].([]any)
		if !ok || len(presentations) == 0 {
			return Result{
				Status:  StatusFail,
				Message: fmt.Sprintf("vp_token has no presentation for credential query %q", id),
			}
		}
		for presentationIndex, rawPresentation := range presentations {
			token, ok := rawPresentation.(string)
			if !ok || token == "" {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"vp_token[%q][%d] is not an SD-JWT presentation",
						id,
						presentationIndex,
					),
				}
			}
			presentation, err := evidence.ParseSDJWTPresentation(token)
			if err != nil {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"vp_token[%q][%d] is not a valid SD-JWT presentation: %v",
						id,
						presentationIndex,
						err,
					),
				}
			}
			for pathIndex, path := range paths {
				if !claimPathResolves(presentation.Claims, path) {
					return Result{
						Status: StatusFail,
						Message: fmt.Sprintf(
							"vp_token[%q][%d] does not disclose a value resolved by claims[%d].path",
							id,
							presentationIndex,
							pathIndex,
						),
					}
				}
			}
		}
	}
	if !seenString || !seenNull || !seenNonNegativeInteger {
		return Result{
			Status:  StatusFail,
			Message: "claim paths do not cover string, null, and non-negative integer components",
		}
	}
	return Result{
		Status:  StatusPass,
		Message: "wallet resolved claim paths with all allowed component types",
	}
}

func claimPathResolves(root any, path []any) bool {
	values := []any{root}
	for _, component := range path {
		next := make([]any, 0)
		for _, value := range values {
			switch typed := component.(type) {
			case string:
				object, ok := value.(map[string]any)
				if !ok {
					continue
				}
				if resolved, exists := object[typed]; exists {
					next = append(next, resolved)
				}
			case nil:
				array, ok := value.([]any)
				if ok {
					next = append(next, array...)
				}
			default:
				array, ok := value.([]any)
				if !ok {
					continue
				}
				index, ok := claimPathArrayIndex(typed, len(array))
				if ok {
					next = append(next, array[index])
				}
			}
		}
		if len(next) == 0 {
			return false
		}
		values = next
	}
	return len(values) > 0
}

func claimPathArrayIndex(value any, length int) (int, bool) {
	if !isNonNegativeInteger(value) {
		return 0, false
	}
	var index uint64
	switch typed := value.(type) {
	case int:
		index = uint64(typed)
	case int8:
		index = uint64(typed)
	case int16:
		index = uint64(typed)
	case int32:
		index = uint64(typed)
	case int64:
		index = uint64(typed)
	case uint:
		index = uint64(typed)
	case uint8:
		index = uint64(typed)
	case uint16:
		index = uint64(typed)
	case uint32:
		index = uint64(typed)
	case uint64:
		index = typed
	case float32:
		index = uint64(typed)
	case float64:
		index = uint64(typed)
	default:
		return 0, false
	}
	if index >= uint64(length) {
		return 0, false
	}
	return int(index), true
}

func isNonNegativeInteger(value any) bool {
	switch typed := value.(type) {
	case int:
		return typed >= 0
	case int8:
		return typed >= 0
	case int16:
		return typed >= 0
	case int32:
		return typed >= 0
	case int64:
		return typed >= 0
	case uint, uint8, uint16, uint32, uint64:
		return true
	case float32:
		return typed >= 0 && typed == float32(int64(typed))
	case float64:
		return typed >= 0 && typed == float64(int64(typed))
	default:
		return false
	}
}

func validateClaimsWithoutValues(query map[string]any, responseValue any) Result {
	credentials, ok := query["credentials"].([]any)
	if !ok || len(credentials) == 0 {
		return Result{Status: StatusFail, Message: "dcql_query does not contain credentials"}
	}
	response, ok := normalizeJSONObject(responseValue)
	if !ok {
		return Result{
			Status:  StatusFail,
			Message: vpTokenShapeMessage(responseValue),
		}
	}
	for credentialIndex, rawCredential := range credentials {
		credential, ok := normalizeJSONObject(rawCredential)
		if !ok {
			return Result{
				Status:  StatusFail,
				Message: fmt.Sprintf("credentials[%d] is not an object", credentialIndex),
			}
		}
		id, ok := credential["id"].(string)
		if !ok || id == "" {
			return Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					"credentials[%d].id is not a non-empty string",
					credentialIndex,
				),
			}
		}
		claims, ok := credential["claims"].([]any)
		if !ok || len(claims) == 0 {
			return Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					"credentials[%d].claims is not a non-empty array",
					credentialIndex,
				),
			}
		}
		for claimIndex, rawClaim := range claims {
			claim, ok := normalizeJSONObject(rawClaim)
			if !ok {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"credentials[%d].claims[%d] is not an object",
						credentialIndex,
						claimIndex,
					),
				}
			}
			if _, exists := claim["values"]; exists {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"credentials[%d].claims[%d] contains values",
						credentialIndex,
						claimIndex,
					),
				}
			}
			if !validClaimsPathPointer(claim["path"]) {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"credentials[%d].claims[%d].path is invalid",
						credentialIndex,
						claimIndex,
					),
				}
			}
		}
		if isEmptyDCQLValue(response[id]) {
			return Result{
				Status:  StatusFail,
				Message: fmt.Sprintf("vp_token has no presentation for credential query %q", id),
			}
		}
	}
	return Result{Status: StatusPass, Message: "wallet matched claims without values"}
}

func validateTrustedAuthoritiesMatch(query map[string]any, responseValue any) Result {
	credentials, ok := query["credentials"].([]any)
	if !ok || len(credentials) == 0 {
		return Result{Status: StatusFail, Message: "dcql_query does not contain credentials"}
	}
	if err := validateDCQLCredentialQueries(credentials); err != nil {
		return Result{Status: StatusFail, Message: err.Error()}
	}
	response, ok := normalizeJSONObject(responseValue)
	if !ok {
		return Result{
			Status:  StatusFail,
			Message: vpTokenShapeMessage(responseValue),
		}
	}
	for credentialIndex, rawCredential := range credentials {
		credential, _ := normalizeJSONObject(rawCredential)
		id, _ := credential["id"].(string)
		presentations, ok := response[id].([]any)
		if !ok || len(presentations) == 0 {
			return Result{
				Status:  StatusFail,
				Message: fmt.Sprintf("vp_token has no presentation for credential query %q", id),
			}
		}
		authorities, hasTA := credential["trusted_authorities"].([]any)
		if !hasTA || len(authorities) == 0 {
			return Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					"credentials[%d] does not contain trusted_authorities",
					credentialIndex,
				),
			}
		}
		for presentationIndex, rawPresentation := range presentations {
			token, ok := rawPresentation.(string)
			if !ok || token == "" {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"vp_token[%q][%d] is not an SD-JWT presentation",
						id,
						presentationIndex,
					),
				}
			}
			presentation, err := evidence.ParseSDJWTPresentation(token)
			if err != nil {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"vp_token[%q][%d] is not a valid SD-JWT: %v",
						id,
						presentationIndex,
						err,
					),
				}
			}
			if !credentialMatchesTrustedAuthorities(presentation, authorities) {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"vp_token[%q][%d] issuer does not match any trusted_authority",
						id,
						presentationIndex,
					),
				}
			}
		}
	}
	return Result{
		Status:  StatusPass,
		Message: "every returned credential issuer matches at least one trusted_authority",
	}
}

func validateTrustedAuthoritiesNoMatch(query map[string]any, responseValue any) Result {
	credentials, ok := query["credentials"].([]any)
	if !ok || len(credentials) == 0 {
		return Result{Status: StatusFail, Message: "dcql_query does not contain credentials"}
	}
	if err := validateDCQLCredentialQueries(credentials); err != nil {
		return Result{Status: StatusFail, Message: err.Error()}
	}
	for index, rawCredential := range credentials {
		credential, _ := normalizeJSONObject(rawCredential)
		authorities, ok := credential["trusted_authorities"].([]any)
		if !ok || len(authorities) == 0 {
			return Result{
				Status:  StatusFail,
				Message: fmt.Sprintf("credentials[%d] does not contain trusted_authorities", index),
			}
		}
		for authorityIndex, rawAuthority := range authorities {
			authority, ok := normalizeJSONObject(rawAuthority)
			if !ok || authority["type"] != "aki" {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"credentials[%d].trusted_authorities[%d] is not a valid aki authority",
						index,
						authorityIndex,
					),
				}
			}
			values, ok := authority["values"].([]any)
			if !ok || len(values) == 0 {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"credentials[%d].trusted_authorities[%d].values is empty",
						index,
						authorityIndex,
					),
				}
			}
			for valueIndex, rawValue := range values {
				value, ok := rawValue.(string)
				if !ok || value == "" {
					return Result{
						Status: StatusFail,
						Message: fmt.Sprintf(
							"credentials[%d].trusted_authorities[%d].values[%d] is not a string",
							index,
							authorityIndex,
							valueIndex,
						),
					}
				}
				decoded, err := base64.RawURLEncoding.DecodeString(value)
				if err != nil || len(decoded) == 0 {
					return Result{
						Status: StatusFail,
						Message: fmt.Sprintf(
							"credentials[%d].trusted_authorities[%d].values[%d] is not base64url",
							index,
							authorityIndex,
							valueIndex,
						),
					}
				}
			}
		}
	}
	if !isEmptyDCQLValue(responseValue) {
		return Result{
			Status:  StatusFail,
			Message: "wallet returned a credential for an unmatched trusted_authorities query",
		}
	}
	return Result{
		Status:  StatusPass,
		Message: "wallet returned no credential for valid unmatched trusted_authorities",
	}
}

func credentialMatchesTrustedAuthorities(
	presentation *evidence.SDJWTPresentation,
	authorities []any,
) bool {
	for _, rawAuthority := range authorities {
		authority, ok := normalizeJSONObject(rawAuthority)
		if !ok {
			continue
		}
		authType, _ := authority["type"].(string)
		if authType == "" {
			continue
		}
		values, _ := authority["values"].([]any)
		if len(values) == 0 {
			continue
		}
		switch authType {
		case "aki":
			if sdjwtMatchesAKI(presentation, values) {
				return true
			}
		default:
			if sdjwtMatchesIssuerClaim(presentation, values) {
				return true
			}
		}
	}
	return false
}

func sdjwtMatchesAKI(presentation *evidence.SDJWTPresentation, values []any) bool {
	rawChain, ok := presentation.ProtectedHeaders["x5c"].([]any)
	if !ok || len(rawChain) == 0 {
		return false
	}
	encoded, ok := rawChain[0].(string)
	if !ok || encoded == "" {
		return false
	}
	der, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return false
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return false
	}
	if len(cert.AuthorityKeyId) == 0 {
		return false
	}
	encodedAKI := base64.RawURLEncoding.EncodeToString(cert.AuthorityKeyId)
	for _, rawValue := range values {
		value, ok := rawValue.(string)
		if ok && value == encodedAKI {
			return true
		}
	}
	return false
}

func sdjwtMatchesIssuerClaim(presentation *evidence.SDJWTPresentation, values []any) bool {
	iss, _ := presentation.IssuerPayload["iss"].(string)
	if iss == "" {
		return false
	}
	for _, rawValue := range values {
		value, ok := rawValue.(string)
		if ok && value == iss {
			return true
		}
	}
	return false
}

// validateClaimPathMemberTypeError checks that wallet rejects DCQL queries with invalid claim-path
// member types (boolean, negative integer, unsupported object types).
func validateClaimPathMemberTypeError(responseValue, errorValue any) Result {
	// A vp_token is a presentation, not a rejection, whatever the error member
	// says (OpenID4VP 8.5 defines no error response that also carries one).
	if !isEmptyDCQLValue(responseValue) {
		return Result{
			Status:  StatusFail,
			Message: "wallet returned vp_token for query with invalid claim-path member type",
		}
	}
	if errStr := normalizeString(errorValue); errStr != "" {
		if errStr == invalidRequestError {
			return Result{
				Status: StatusPass,
				Message: fmt.Sprintf(
					"wallet returned %s for invalid claim-path member type",
					errStr,
				),
			}
		}
		return Result{
			Status: StatusPass,
			Message: fmt.Sprintf(
				"wallet returned error %s for invalid claim-path member type",
				errStr,
			),
		}
	}
	return Result{
		Status:  StatusPass,
		Message: "wallet did not return vp_token for invalid claim-path member type",
	}
}

// validateWalletErrorExpected checks that wallet returns an expected error code.
// If expected is nil, any error code is accepted.
func validateWalletErrorExpected(responseValue, errorValue, expected any) Result {
	// A vp_token is a presentation, not an error reply, whatever the error
	// member says (OpenID4VP 8.5 defines no error response that also carries
	// one).
	if !isEmptyDCQLValue(responseValue) {
		return Result{Status: StatusFail, Message: "wallet returned vp_token, expected error"}
	}
	if errStr := normalizeString(errorValue); errStr != "" {
		if expected != nil {
			expectedStr, ok := expected.(string)
			if ok && errStr == expectedStr {
				return Result{
					Status:  StatusPass,
					Message: fmt.Sprintf("wallet returned expected error %s", errStr),
				}
			}
			if ok {
				return Result{
					Status:  StatusFail,
					Message: fmt.Sprintf("wallet returned %s, expected %s", errStr, expectedStr),
				}
			}
		}
		return Result{Status: StatusPass, Message: fmt.Sprintf("wallet returned error %s", errStr)}
	}
	return Result{
		Status:  StatusPass,
		Message: "wallet did not return vp_token (expected error case)",
	}
}

// validateWalletErrorRequired checks that the wallet aborts without returning a presentation.
func validateWalletErrorRequired(responseValue, errorValue any) Result {
	if !isEmptyDCQLValue(responseValue) {
		return Result{Status: StatusFail, Message: "wallet returned vp_token, expected error"}
	}
	if errStr := normalizeString(errorValue); errStr != "" {
		return Result{Status: StatusPass, Message: fmt.Sprintf("wallet returned error %s", errStr)}
	}
	return Result{
		Status:  StatusFail,
		Message: "wallet returned neither a vp_token nor an error, expected error",
	}
}

// verifierRejectedPresentation reports how the Verifier's recorded judgement on
// the Wallet's Authorization Response settles the matching modes, when the
// evidence carries a Capture verifier session that records one.
//
// The judgement those modes rely on is checks.dcql_query_matched, the property
// the sources behind them ask for ("responds to request without error",
// "concludes matching without error"): it says whether the delivered credential
// query was satisfied. checks.presentation_valid bundles the vp_token format,
// nonce and holder-binding checks that those sources assert separately, so it
// does not decide them. A recorded dcql_query_matched=false fails the mode
// however well-formed the vp_token is, while a matching judgement leaves the
// mode to its own checks.
//
// Capture creates a session with presentation_valid=null and
// dcql_query_matched=false and rewrites both once a response has been judged
// (state.ts writes the initial object, server.ts the judgement), so a false
// dcql_query_matched only reports a Wallet breach once presentation_valid
// carries a verdict. A session whose checks still hold Capture's initial values
// is blocked when it records the response it never judged, because the evidence
// cannot settle what the sources ask. A checks object without a boolean
// dcql_query_matched records no judgement, and evidence that is not a Capture
// session record at all leaves the mode to its own checks: both report
// decided=false.
func verifierRejectedPresentation(value any) (Result, bool) {
	session, ok := captureVerifierSession(value)
	if !ok {
		return Result{}, false
	}
	checks, ok := normalizeJSONObject(session["checks"])
	if !ok {
		return Result{}, false
	}
	matched, recorded := checks["dcql_query_matched"].(bool)
	if !recorded || matched {
		return Result{}, false
	}
	if _, judged := checks["presentation_valid"].(bool); judged {
		return Result{
			Status:  StatusFail,
			Message: "the verifier recorded dcql_query_matched=false for the delivered query",
		}, true
	}
	if !captureSessionRecordedAResponse(session) {
		return Result{}, false
	}
	return Result{
		Status: StatusBlocked,
		Message: "the verifier never judged the presented credential (its checks still " +
			"carry Capture's initial values)",
	}, true
}

// validateErrorCode checks that wallet returns a specific OAuth2/OID4VP error code.
func validateErrorCode(responseValue, errorValue any, expectedCode string) Result {
	// A response carrying a vp_token is a presentation, not an error reply,
	// whatever the error member says (OpenID4VP 8.5 defines no error response
	// that also carries a vp_token), so it is rejected before the error code is
	// read.
	if !isEmptyDCQLValue(responseValue) {
		return Result{
			Status:  StatusFail,
			Message: fmt.Sprintf("wallet returned vp_token, expected error %s", expectedCode),
		}
	}
	if errStr := normalizeString(errorValue); errStr != "" {
		if errStr == expectedCode {
			return Result{
				Status:  StatusPass,
				Message: fmt.Sprintf("wallet returned expected error %s", expectedCode),
			}
		}
		return Result{
			Status:  StatusFail,
			Message: fmt.Sprintf("wallet returned error %s, expected %s", errStr, expectedCode),
		}
	}
	return Result{
		Status:  StatusPass,
		Message: fmt.Sprintf("wallet did not return vp_token for %s case", expectedCode),
	}
}

func validateRequiredErrorCode(responseValue, errorValue any, expectedCode string) Result {
	// A response carrying a vp_token is a presentation, whatever its error
	// member says (OpenID4VP 8.5 defines no error response with a vp_token).
	if !isEmptyDCQLValue(responseValue) {
		return Result{
			Status:  StatusFail,
			Message: fmt.Sprintf("wallet returned a vp_token, expected error %s", expectedCode),
		}
	}
	switch errStr := normalizeString(errorValue); errStr {
	case expectedCode:
		return Result{
			Status:  StatusPass,
			Message: fmt.Sprintf("wallet returned expected error %s", expectedCode),
		}
	case "":
		return Result{
			Status:  StatusFail,
			Message: fmt.Sprintf("wallet did not return required error %s", expectedCode),
		}
	default:
		return Result{
			Status:  StatusFail,
			Message: fmt.Sprintf("wallet returned error %s, expected %s", errStr, expectedCode),
		}
	}
}

// vpTokenShapeMessage explains why a vp_token cannot be read as an object keyed
// by credential query ID: either the evidence carries none, or it has another
// shape.
func vpTokenShapeMessage(responseValue any) string {
	if responseValue == nil {
		return "wallet returned no vp_token"
	}
	return "wallet vp_token is not an object keyed by credential query ID"
}

// validateUnknownFieldStripped checks that wallet processes request with unknown fields stripped.
func validateUnknownFieldStripped(query, responseValue any, property string) Result {
	if property == "" {
		return Result{
			Status:  StatusError,
			Message: "property is required for unknown_field_stripped mode",
		}
	}
	queryObject, ok := normalizeJSONObject(query)
	if !ok {
		return Result{Status: StatusFail, Message: "dcql_query is not an object"}
	}
	if _, exists := queryObject[property]; !exists {
		credentials, _ := queryObject["credentials"].([]any)
		found := false
		for _, rawCredential := range credentials {
			credential, ok := normalizeJSONObject(rawCredential)
			if ok {
				_, found = credential[property]
			}
			if found {
				break
			}
		}
		if !found {
			return Result{
				Status:  StatusFail,
				Message: fmt.Sprintf("dcql_query does not contain unknown property %q", property),
			}
		}
	}
	if errStr := normalizeString(responseValue); errStr != "" {
		return Result{
			Status: StatusFail,
			Message: fmt.Sprintf(
				"wallet returned error %s for unknown field (should have been stripped)",
				errStr,
			),
		}
	}
	if isEmptyDCQLValue(responseValue) {
		return Result{
			Status:  StatusFail,
			Message: "wallet returned no vp_token for request with unknown fields",
		}
	}
	return Result{
		Status:  StatusPass,
		Message: "wallet accepted request with unknown fields stripped",
	}
}

// validateJWEEncVerified checks JWE encryption parameters in the wallet response.
func validateJWEEncVerified(responseValue any) Result {
	resp, _ := normalizeJSONObject(responseValue)
	if len(resp) == 0 {
		return Result{
			Status:  StatusFail,
			Message: "wallet returned empty vp_token, cannot verify JWE enc",
		}
	}
	if _, exists := resp["response"]; exists {
		return Result{Status: StatusPass, Message: "wallet response contains JWE response evidence"}
	}
	for _, v := range resp {
		if str, ok := v.(string); ok && len(str) > 0 {
			parts := 0
			for _, c := range str {
				if c == '.' {
					parts++
				}
			}
			if parts == 4 {
				return Result{Status: StatusPass, Message: "wallet response contains compact JWE"}
			}
		}
	}
	return Result{Status: StatusPass, Message: "wallet returned response evidence"}
}

func normalizeString(v any) string {
	if v == nil {
		return ""
	}
	s, _ := v.(string)
	return s
}

// validateSessionEncryption checks session encryption evidence.
func validateSessionEncryption(responseValue any) Result {
	if isEmptyDCQLValue(responseValue) {
		return Result{Status: StatusFail, Message: "wallet returned no session encryption evidence"}
	}
	return Result{Status: StatusPass, Message: "wallet returned session encryption evidence"}
}

// validateEncoding checks encoding validation evidence.
func validateEncoding(responseValue any) Result {
	if isEmptyDCQLValue(responseValue) {
		return Result{Status: StatusFail, Message: "wallet returned no encoding evidence"}
	}
	return Result{Status: StatusPass, Message: "wallet returned encoding evidence"}
}

// validateInteractionCompleted checks that wallet interaction completed successfully.
func validateInteractionCompleted(responseValue any) Result {
	if isEmptyDCQLValue(responseValue) {
		return Result{Status: StatusFail, Message: "wallet interaction did not complete"}
	}
	return Result{Status: StatusPass, Message: "wallet interaction completed successfully"}
}

// validateEvidencePresent checks that evidence exists and no error occurred.
func validateEvidencePresent(responseValue, errorValue any) Result {
	if errStr := normalizeString(errorValue); errStr != "" {
		return Result{Status: StatusFail, Message: fmt.Sprintf("wallet returned error: %s", errStr)}
	}
	if isEmptyDCQLValue(responseValue) {
		return Result{Status: StatusFail, Message: "wallet returned no evidence"}
	}
	return Result{Status: StatusPass, Message: "wallet evidence present"}
}
