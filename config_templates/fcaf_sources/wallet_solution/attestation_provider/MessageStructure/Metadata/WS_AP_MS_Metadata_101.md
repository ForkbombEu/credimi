# WS_AP_MS_Metadata_101

## Objective

When a SD-JWT-VC type extending another type is provisioned, if the child type claims metadata sets previously mandatory claim to be non-mandatory and the credential does not include that claim, verify the wallet will reject the credential.

## References

- [CIR 2024/2979 amended] Article 8
- [CIR 2024/2979 amended] Annex II EAA-5.2.1.2-01
- [ETSI TS 119 472-1] clause 5.2.1.2 EAA-5.2.1.2-01
- [SD-JWT VC] Sections 6.4, 9.3, 9.5 and 9.5.1

## Profile applicability

Wallet retrieves SD-JWT VC Type Metadata from the URL in the vct claim.

## EUDI-wallet relevancy

EUDI_generic | EUDI_optional

## Technology

Credential in SD-JWT VC format

## Preconditions

1. Wallet is set to `default_configuration_1`.

## Test Scenario

1. Issuer A issues to the wallet a `default_credential_E` whose `vct` is the URL of `default_type_metadata_B`. Its `vct#integrity` claim and the `extends#integrity` of `default_type_metadata_B` match the documents served in step 2.
2. The Type Metadata endpoints respond with HTTP status code `200` and `application/json` content type:
   - at the `vct` URL, `default_type_metadata_B` with an additional `claims` member that holds one object: its `path` is `["attribute_X"]` and its `mandatory` is `false`;
   - at the URL in the `extends` property, `default_type_metadata_A`, with one additional object in `claims`: `path` is `["attribute_X"]`, a claim that the Credential does not contain, and `mandatory` is `true`.

## Expected results

1. The wallet sends an HTTP `GET` request to retrieve the Type Metadata from the `vct` URL and from the URL in the `extends` property.
2. The SD-JWT VC is rejected and is not made available for use.

## Comments

Rejection for a claim that is mandatory in the extended type and is not included is defined in SD-JWT VC draft-27, sections 5.6, 5.6.5 and 5.7, and not in the pinned draft-13.
