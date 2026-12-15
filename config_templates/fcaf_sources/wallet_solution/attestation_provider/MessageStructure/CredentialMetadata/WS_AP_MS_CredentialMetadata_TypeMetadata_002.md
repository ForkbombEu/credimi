# WS_AP_MS_CredentialMetadata_TypeMetadata_002

## Objective

When an SD-JWT VC is provisioned and a claim metadata object in its Type Metadata contains a `display` property that is not a valid array of objects, verify that the SD-JWT VC is accepted.

## References

- [CIR 2024/2979 amended] Article 8
- [CIR 2024/2979 amended] Annex II EAA-5.2.1.2-01
- [ETSI TS 119 472-1] clause 5.2.1.2 EAA-5.2.1.2-01
- [SD-JWT VC] Section 6.2

## Profile applicability

Wallet retrieves SD-JWT VC Type Metadata from the URL in the vct claim.

## EUDI-wallet relevancy

EUDI_generic | EUDI_optional

## Technology

Credential in SD-JWT VC format

## Preconditions

1. Wallet is set to `default_configuration_1`.

## Test Scenario

1. Issuer A issues `default_credential_E` to the wallet.
2. The Type Metadata endpoint responds with:
  - HTTP status code `200`
  - `application/json` content type
  - `default_type_metadata_A`, with the `display` member of one object in `claims` replaced by the string `not-an-array`.

## Expected results

1. The wallet sends an HTTP GET request to the `vct` URL.
2. The SD-JWT VC is accepted and is made available for use.

## Comments

That a non-conforming `display` property of a claim metadata object does not make claim metadata processing fail is defined in SD-JWT VC draft-27, section 5.6, and not in the pinned draft-13.
