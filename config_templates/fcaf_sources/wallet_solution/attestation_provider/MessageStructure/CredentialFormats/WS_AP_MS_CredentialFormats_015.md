# WS_AP_MS_CredentialFormats_015

## Objective

When processing the `path` property for a claim in SD-JWT VC Type Metadata, verify that if a `path` component is `null`, the wallet evaluates all elements of the currently selected array.

## References

- [CIR 2024/2979 amended] Article 8
- [CIR 2024/2979 amended] Annex II EAA-5.2.1.2-01
- [ETSI TS 119 472-1] clause 5.2.1.2 EAA-5.2.1.2-01
- [SD-JWT VC] Section 9.1.2
- [SD-JWT VC] Section 9.3

## Profile applicability

Wallet retrieves SD-JWT VC Type Metadata from the URL in the vct claim.

## EUDI-wallet relevancy

EUDI_generic | EUDI_optional

## Technology

Credential in SD-JWT VC format

## Preconditions

1. Wallet is set to `default_configuration_1`.

## Test Scenario

1. Issuer A issues `default_credential_E` to the wallet, with an additional claim `degrees`, an array of two objects of which the first has the members `type` and `university` and the second has only the member `university`, and with a `vct#integrity` claim that matches the document served in step 2.
2. The Type Metadata endpoint responds with:
   - HTTP status code `200`
   - `application/json` content type
   - `default_type_metadata_A`, with one additional object in `claims`: `path` is `["degrees", null, "type"]` and `mandatory` is `true`.

## Expected results

1. The wallet sends an HTTP `GET` request to retrieve the Type Metadata from the `vct` URL.
2. The SD-JWT VC is rejected and is not made available for use.

## Comments

Rejection for a mandatory claim that is missing in one of the selected elements is defined in SD-JWT VC draft-27, sections 5.6, 5.6.1.2 and 5.7, and not in the pinned draft-13, under which the processing of this path does not fail.
