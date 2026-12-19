# WS_AP_MS_Metadata_081

## Objective

When a SD-JWT VC credential is issued, if it contains claim metadata that includes a `mandatory` property of a claim is set to `false`, verify that the wallet does not refuse a credential if the claim is missing.

## References

- [CIR 2024/2979 amended] Article 8
- [CIR 2024/2979 amended] Annex II EAA-5.2.1.2-01
- [ETSI TS 119 472-1] clause 5.2.1.2 EAA-5.2.1.2-01
- [SD-JWT VC] Sections 9, 9.1.2 and 9.3

## Profile applicability

Wallet retrieves SD-JWT VC Type Metadata from the URL in the vct claim.

## EUDI-wallet relevancy

EUDI_generic | EUDI_optional

## Technology

Credential in SD-JWT VC format

## Preconditions

1. Wallet is set to `default_configuration_1`.

## Test Scenario

1. Issuer A issues `default_credential_E` to the wallet, with a `vct#integrity` claim that matches the document served in step 2.
2. The Type Metadata endpoint responds with:
   - HTTP status code `200`
   - `application/json` content type
   - `default_type_metadata_A`, with one additional object in `claims`: `path` is `["attribute_X"]`, a claim that the Credential does not contain, and `mandatory` is `false`.

## Expected results

1. The wallet sends an HTTP `GET` request to retrieve the Type Metadata from the `vct` URL.
2. The SD-JWT VC is accepted and is made available for use.

## Comments

That a `path` whose key does not exist selects nothing, so that a claim that is not mandatory does not make the SD-JWT VC fail, is defined in SD-JWT VC draft-27, section 5.6.1.2. Under the pinned draft-13, section 9.1.2, the processing of such a path ends with an error, and no consequence for the SD-JWT VC is stated.
