# WS_AP_MS_Metadata_093

## Objective

When a SD-JWT VC credential is being provisioned, if the SD-JWT VC claim metadata includes at least one sd property set to a value of always, for a claim which the issuer has not made the claim selectively disclosable, verify that the credential is rejected and not made available for use by the wallet.

## References

- [CIR 2024/2979 amended] Article 8
- [CIR 2024/2979 amended] Annex II EAA-5.2.1.2-01
- [ETSI TS 119 472-1] clause 5.2.1.2 EAA-5.2.1.2-01
- [SD-JWT VC] Sections 9 and 9.4

## Profile applicability

Wallet retrieves SD-JWT VC Type Metadata from the URL in the vct claim.

## EUDI-wallet relevancy

EUDI_generic | EUDI_optional

## Technology

Credential in SD-JWT VC format

## Preconditions

1. Wallet is set to `default_configuration_1`.

## Test Scenario

1. Issuer A issues `default_credential_E` to the wallet, with `attribute_A` conveyed in the Issuer-signed JWT payload and not in a Disclosure, and with a `vct#integrity` claim that matches the document served in step 2.
2. The Type Metadata endpoint responds with:
   - HTTP status code `200`
   - `application/json` content type
   - `default_type_metadata_A`, with `sd` set to `always` in the object in `claims` whose `path` addresses `attribute_A`.

## Expected results

1. The wallet sends an HTTP `GET` request to retrieve the Type Metadata from the `vct` URL.
2. The SD-JWT VC is rejected and is not made available for use.

## Comments

Rejection for a claim that is not selectively disclosable although its `sd` value is `always` is defined in SD-JWT VC draft-27, sections 5.6 and 5.7, and not in the pinned draft-13.
