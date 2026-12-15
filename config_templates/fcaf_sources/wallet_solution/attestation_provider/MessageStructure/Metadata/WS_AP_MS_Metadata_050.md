# WS_AP_MS_Metadata_050

## Objective

When displaying an SD-JWT VC, verify that the wallet displays the Credential with the name of the `display` object of its Type Metadata for the user's language.

## References

- [CIR 2024/2979 amended] Article 8
- [CIR 2024/2979 amended] Annex II EAA-5.2.1.2-01
- [ETSI TS 119 472-1] clause 5.2.1.2 EAA-5.2.1.2-01
- [SD-JWT VC] Section 8

## Profile applicability

Wallet retrieves SD-JWT VC Type Metadata from the URL in the vct claim.
Wallet displays SD-JWT VCs with the display metadata of SD-JWT VC Type Metadata.

## EUDI-wallet relevancy

EUDI_generic | EUDI_optional

## Technology

Credential in SD-JWT VC format

## Preconditions

1. Wallet is set to `default_configuration_1`.
2. `default_credential_E`, with a `vct#integrity` claim that matches its Type Metadata, is issued to the wallet. Its Type Metadata is `default_type_metadata_A` with two objects in `display`, one with the `locale` `en-US` and one with the `locale` `de-DE`, with different `name` values.
3. Wallet setup to locale `en-US`.

## Test Scenario

1. View the credential details.

## Expected results

1. The credential is displayed with the `name` of the `display` object with the `locale` `en-US`.

## Comments

TODO: This test requires a visual manual check and should be included in the test book (https://github.com/eu-digital-identity-wallet/eudi-doc-functional-conformance-assessment/issues/97).
