# WS_AP_MS_Metadata_070

## Objective

When displaying a SD-JWT VC in a wallet, if the claims property of a SD-JWT VC's metadata includes a `display` property for the claims, verify that the wallet uses the display property data to display claims to the user.

## References

- [CIR 2024/2979 amended] Article 8
- [CIR 2024/2979 amended] Annex II EAA-5.2.1.2-01
- [ETSI TS 119 472-1] clause 5.2.1.2 EAA-5.2.1.2-01
- [SD-JWT VC] Sections 9 and 9.2

## Profile applicability

Wallet retrieves SD-JWT VC Type Metadata from the URL in the vct claim.
Wallet displays SD-JWT VCs with the display metadata of SD-JWT VC Type Metadata.

## EUDI-wallet relevancy

EUDI_generic | EUDI_optional

## Technology

Credential in SD-JWT VC format

## Preconditions

1. Wallet is set to `default_configuration_1`.

2. `default_credential_E`, with a `vct#integrity` claim that matches its Type Metadata, is provisioned into the wallet. Its Type Metadata is `default_type_metadata_A`, whose `claims` member has, for each Attribute, a `display` array with `locale` and `label`.

## Test Scenario

1. The credential is viewed

## Expected results

1. The wallet displays the credential and displays the Attributes using the `label` values of the `display` properties of their claim metadata.

## Comments

TODO: This test requires a visual manual check and should be included in the test book (https://github.com/eu-digital-identity-wallet/eudi-doc-functional-conformance-assessment/issues/97).
