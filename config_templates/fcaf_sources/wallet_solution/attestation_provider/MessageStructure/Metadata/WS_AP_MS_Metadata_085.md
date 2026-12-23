# WS_AP_MS_Metadata_085

## Objective

When a SD-JWT VC is issued, if the SD-JWT VC type extends a type that extends the first type (i.e. creates a circular extension dependency), verify that a wallet will detect the circular dependency of types and will reject the credential.

## References

- [CIR 2024/2979 amended] Article 8
- [CIR 2024/2979 amended] Annex II EAA-5.2.1.2-01
- [ETSI TS 119 472-1] clause 5.2.1.2 EAA-5.2.1.2-01
- [SD-JWT VC] section 6.4
- [SD-JWT VC] section 10.3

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
   - at the `vct` URL, `default_type_metadata_B`;
   - at the URL in the `extends` property of `default_type_metadata_B`, `default_type_metadata_A` with one additional member: `extends`, whose value is the `vct` of `default_type_metadata_B`.

## Expected results

1. The wallet sends an HTTP `GET` request to retrieve the Type Metadata from the `vct` URL.
2. The SD-JWT VC is rejected and is not made available for use.
