# WS_AP_MS_Metadata_027

## Objective

When processing an issued SD-JWT VC, verify that the wallet rejects the SD-JWT VC if the retrieval of Type Metadata from the vct claim URL fails.

## References

- [CIR 2024/2979 amended] Article 8
- [CIR 2024/2979 amended] Annex II EAA-5.2.1.2-01
- [ETSI TS 119 472-1] clause 5.2.1.2 EAA-5.2.1.2-01
- [SD-JWT VC] Sections 6.2 and 6.3.1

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

1. Issuer A issues `default_credential_E` to the wallet, with a `vct#integrity` claim that matches the content served in step 2.
2. The Type Metadata endpoint responds with:
   - HTTP status code `200`
   - `application/json` content type
   - `default_type_metadata_A` without its final closing brace, which is not well-formed JSON.

## Expected results

1. The wallet sends an HTTP `GET` request to retrieve the Type Metadata from the `vct` URL.
2. The Wallet does not store the Credential and does not make it available for use. The End-user is informed that the Credential was not accepted, if applicable.

## Comments

Rejection of the SD-JWT VC when Type Metadata is required and cannot be processed is defined in SD-JWT VC draft-27, section 5.7, and not in the pinned draft-13.
