# WS_AP_MS_Metadata_033

## Objective

When processing Type Metadata with an 'extends' claim that is accompanied by an 'extends#integrity' claim, verify that if the wallet is unable to validate the integrity claim, the processing of the SD-JWT-VC fails with an integrity failure.

## References

- [CIR 2024/2979 amended] Article 8
- [CIR 2024/2979 amended] Annex II EAA-5.2.1.2-01
- [ETSI TS 119 472-1] clause 5.2.1.2 EAA-5.2.1.2-01
- [SD-JWT VC] Sections 6.4 and 7

## Profile applicability

Wallet retrieves SD-JWT VC Type Metadata from the URL in the vct claim.
Wallet requires SD-JWT VC Type Metadata to accept an SD-JWT VC.

## EUDI-wallet relevancy

EUDI_generic | EUDI_optional

## Technology

Credential in SD-JWT VC format

## Preconditions

1. Wallet is set to `default_configuration_1`.

## Test Scenario

1. Issuer A issues to the wallet a `default_credential_E` whose `vct` is the URL of `default_type_metadata_B` and whose `vct#integrity` matches the content served in step 2.
2. The Type Metadata endpoint responds with:
   - HTTP status code `200`
   - `application/json` content type
   - `default_type_metadata_B`, with an `extends#integrity` value whose digest is not the digest of `default_type_metadata_A`.
3. The Type Metadata endpoint of the extended type responds with:
   - HTTP status code `200`
   - `application/json` content type
   - `default_type_metadata_A`, unchanged.

## Expected results

1. The wallet sends an HTTP `GET` request to retrieve the Type Metadata from the `vct` URL.
2. The wallet sends an HTTP `GET` request to retrieve the Type Metadata of the extended type from the URL in the `extends` property.
3. The Wallet does not store the Credential and does not make it available for use. The End-user is informed that the Credential was not accepted, if applicable.

## Comments

Rejection of a Type Metadata document whose integrity check fails is defined in SD-JWT VC draft-27, section 6, and rejection of the SD-JWT VC when Type Metadata is required and cannot be processed in section 5.7 of that draft; neither is defined in the pinned draft-13.
