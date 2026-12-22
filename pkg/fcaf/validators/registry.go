// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package validators

import "fmt"

type Registry struct {
	validators map[string]Validator
}

func NewRegistry(validators ...Validator) (*Registry, error) {
	registry := &Registry{validators: map[string]Validator{}}
	for _, validator := range validators {
		if err := registry.Register(validator); err != nil {
			return nil, err
		}
	}
	return registry, nil
}

func DefaultRegistry() (*Registry, error) {
	return NewRegistry(
		EvidencePresentValidator{},
		FCAFSkippedValidator{},
		FCAFNotApplicableValidator{},
		EvidenceNonEmptyValidator{},
		EvidenceScreenshotNamedValidator{},
		EvidenceScreenshotShowsValidator{},
		EvidenceCustomSchemeInvokedValidator{},
		EvidenceMinimumItemsValidator{},
		JSONFieldRequiredValidator{},
		JSONFieldEqualsValidator{},
		JSONFieldPresenceValidator{},
		JSONFieldStringPrefixValidator{},
		JSONFieldTypeValidator{},
		JSONObjectExactlyOneMemberValidator{},
		JWTHeaderFieldEqualsValidator{},
		JWTHeaderFieldPresenceValidator{},
		JWTPayloadFieldEqualsValidator{},
		JWTPayloadObjectKeysAllowedValidator{},
		JWTPayloadFieldPresenceValidator{},
		JWTPayloadFieldsDifferValidator{},
		MDocNamespaceElementPresentValidator{},
		MDocExactNamespaceElementsValidator{},
		PIDMDocTypeValidator{},
		PIDMDocMandatoryElementsValidator{},
		MDocDigestAlgorithmValidator{},
		MDocElementCBORTypeValidator{},
		MDocElementUTF8StringValidator{},
		MDocElementEqualsValidator{},
		MDocElementDateEncodingValidator{},
		MDocElementDateFormatValidator{},
		MDocElementValidDateValidator{},
		MDocElementCountryCodeValidator{},
		MDocElementRFC5322EmailValidator{},
		MDocElementInternationalPhoneValidator{},
		MDocElementStringArrayValidator{},
		MDocElementCountryCodeArrayValidator{},
		MDocElementMapShapeValidator{},
		MDocElementMapTextValuesValidator{},
		MDocElementMapMemberCountryCodeValidator{},
		MDocElementMapMemberUTF8MaxLengthValidator{},
		MDocElementUnsignedIntegerAllowedValidator{},
		MDocElementJPEGValidator{},
		MDocDomesticNamespaceValidator{},
		MDocElementCountrySubdivisionValidator{},
		JOSEJWSSignedRequestValidator{},
		JOSEJWSInvalidSignatureValidator{},
		JOSEJWEEncryptedResponseValidator{},
		JOSEJWEProtectedHeaderValidator{},
		HTTPResponseMediaTypeValidator{},
		OID4VPPresentationResponseHTTPValidator{},
		OID4VPResponseEncryptionValidator{},
		OID4VPRequestEncryptionJWKValidator{},
		OID4VPRequestJWKValueAbsentValidator{},
		OID4VPDistinctRequestEncryptionKeysValidator{},
		OID4VCIFixturesStoredValidator{},
		OID4VCIWalletRequestValidator{},
		OID4VCIPARScopeSupportedValidator{},
		OID4VCICredentialConfigurationScopeRequestedValidator{},
		OID4VCIIssuedCredentialPresentedValidator{},
		OID4VCIRequestValuesEqualValidator{},
		OID4VCIIssuerResponseValidator{},
		OID4VCINonceFromNonceEndpointValidator{},
		OID4VCICredentialRequestEncryptionAbsentValidator{},
		OID4VCICredentialRequestEncryptionValidator{},
		OID4VCIProofAlgInMetadataValidator{},
		OID4VCIProofTypeUsedValidator{},
		OID4VCINoRequestAfterValidator{},
		OID4VCICredentialDeliveredValidator{},
		OID4VCITypeMetadataValidator{},
		OID4VCIJWTVCIssuerMetadataValidator{},
		OID4VCITypeMetadataRefetchValidator{},
		OID4VCINoCredentialRequestValidator{},
		OID4VCIWalletNotificationValidator{},
		OID4VCIOfferEngagementValidator{},
		OID4VCICredentialRequestBodyValidator{},
		HTTPHeaderCountValidator{},
		JSONValueShapeValidator{},
		URISyntaxValidator{},
		SharedJSONValidator{},
		SharedJWTJWSValidator{},
		SharedJWTJWEValidator{},
		JOSEMemberValidator{},
		JOSESignatureAlgorithmValidator{},
		JOSESignatureValidator{},
		OID4VPNoPresentationValidator{},
		SDJWTPresentationDigestAlgorithmValidator{},
		SDJWTKBJWTAlgorithmNotNoneValidator{},
		SDJWTKeyBindingSDHashValidator{},
		SDJWTDisclosureJSONArraysValidator{},
		SDJWTDisclosureIntegrityValidator{},
		SDJWTIssuerHeaderValueValidator{},
		SDJWTIssuerSignatureX5CValidator{},
		OID4VPDCQLValueConstraintsSatisfiedValidator{},
		OID4VPDCAPIInvocationValidator{},
		OID4VPDCAPIExpectedOriginsValidator{},
		OID4VPRequestObjectMemberValidator{},
		OID4VPRequestCertificateChainValidator{},
		OID4VPResponseEndpointCallbackValidator{},
		OID4VPResponseParametersTopLevelValidator{},
		OID4VPResponseURIClientIDMismatchValidator{},
		OID4VPRedirectURIVisitedValidator{},
		OID4VPErrorResponseRequiredValidator{},
		OID4VPRequestRejectedValidator{},
		OID4VPWalletMetadataValidator{},
		OID4VPUnencryptedRequestObjectRejectedValidator{},
		OID4VPEncryptedRequestObjectProcessedValidator{},
		OID4VPVerifierAttestationRequestValidator{},
		OID4VCIRevocationPrecedesRequestValidator{},
		OID4VPWalletErrorConcealsReasonValidator{},
		OID4VPRequestAudienceValidator{},
		OID4VPX509ClientIDLeafMismatchValidator{},
		OID4VPDIDSigningKeyUnlistedValidator{},
		OID4VPSessionEventCountValidator{},
		OID4VPClientIDMatchValidator{},
		OID4VPX509HashClientIDValidator{},
		OID4VPDIDSignedRequestValidator{},
		OID4VPVerifierInfoAllCredentialsValidator{},
		OID4VPTransactionDataCredentialIDsValidator{},
		OID4VPTransactionDataCredentialIDsMismatchValidator{},
		OID4VPTransactionDataCredentialIDsNonArrayValidator{},
		OID4VPTransactionDataTypeNonStringValidator{},
		OID4VPDCQLCredentialsNonArrayValidator{},
		OID4VPDCQLEmptyClaimPathValidator{},
		OID4VPDCQLMetaFormatMismatchValidator{},
		OID4VPDCQLMetaEmptyValidator{},
		OID4VPDCQLMetaOmittedValidator{},
		OID4VPDCQLTrustedAuthoritiesEmptyValidator{},
		OID4VPDCQLTrustedAuthoritiesNonArrayValidator{},
		OID4VPDCQLTrustedAuthoritiesInvalidObjectValidator{},
		OID4VPDCQLTrustedAuthoritiesUnsupportedTypeValidator{},
		OID4VPDCQLTrustedAuthoritiesMissingTypeValidator{},
		OID4VPDCQLMultipleNonBooleanValidator{},
		OID4VPDCQLArraySelectorFilterValidator{},
		OID4VPDCQLObjectPropertyFilterValidator{},
		OID4VPDCQLRequestedClaimPathsValidator{},
		MDocMSOStatusMemberPresentValidator{},
		MDocMSOStatusCBORTypeValidator{},
		MDocMSOStatusURIValidator{},
		MDocMSOStatusListStructureValidator{},
		OID4VPMDocDeviceResponsePerQueryValidator{},
		OID4VPWalletMetadataHashAlgorithmsValidator{},
		OID4VPPresentedDigestAlgorithmsValidator{},
		OID4VPClientMetadataHashAlgorithmsValidator{},
		OID4VPResponseEncUnsupportedErrorRequiredValidator{},
		SDJWTClaimNonNegativeIntegerValidator{},
		SDJWTClaimURIValidator{},
		OID4VPWalletNonceMatchValidator{},
		OID4VPWalletNonceMismatchValidator{},
		OID4VPRequestURIRetrievalValidator{},
		OID4VPStateEchoValidator{},
		OID4VPRequestURINotRetrievedValidator{},
		OID4VPUnsupportedResponseTypeValidator{},
		OID4VPVerifierMetadataExclusiveValidator{},
		SDJWTClaimPresenceValidator{},
		DCQLResponseConstraintsValidator{},
		SDJWTClaimPresentValidator{},
		SDJWTClaimTypeValidator{},
		SDJWTClaimStringPrefixValidator{},
		SDJWTClaimUTF8StringValidator{},
		SDJWTClaimRFC5322EmailValidator{},
		SDJWTClaimNonEmptyUTF8StringValidator{},
		SDJWTClaimInternationalPhoneValidator{},
		SDJWTClaimCountryCodeValidator{},
		SDJWTClaimDateFormatValidator{},
		SDJWTClaimValidDateValidator{},
		SDJWTClaimStringArrayValidator{},
		SDJWTClaimCountryCodeArrayValidator{},
		SDJWTClaimObjectValidator{},
		SDJWTClaimObjectKeysValidator{},
		SDJWTClaimObjectStringValuesValidator{},
		SDJWTClaimNestedStringMaxLengthValidator{},
		SDJWTClaimIntegerAllowedValidator{},
		SDJWTClaimJPEGDataURLValidator{},
		SDJWTClaimCountrySubdivisionValidator{},
		SDJWTDomesticNamespaceValidator{},
		SDJWTIssuerX509HeaderValidator{},
		SDJWTIssuerTrustAnchorExcludedValidator{},
		SDJWTCNFConformsValidator{},
		SDJWTKeyBindingMatchesCNFValidator{},
		SDJWTKBJWTPresentValidator{},
		SDJWTPresentationShapeValidator{},
		SDJWTKBJWTAlgorithmAllowedValidator{},
		SDJWTKBJWTClaimStringPrefixValidator{},
		SDJWTCompactSerializationValidator{},
		SDJWTDisclosureDigestsSHA256Validator{},
		PIDSDJWTVCTValidator{},
		PIDSDJWTMandatoryClaimsValidator{},
	)
}

func (r *Registry) Register(validator Validator) error {
	if validator == nil {
		return fmt.Errorf("validator is nil")
	}
	id := validator.ID()
	if id == "" {
		return fmt.Errorf("validator id is required")
	}
	if _, exists := r.validators[id]; exists {
		return fmt.Errorf("duplicate validator id %q", id)
	}
	r.validators[id] = validator
	return nil
}

func (r *Registry) Get(id string) (Validator, bool) {
	if r == nil {
		return nil, false
	}
	validator, ok := r.validators[id]
	return validator, ok
}
