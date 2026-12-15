# WS_AP_MS_Metadata_044b

## Objective

When a wallet is displaying a SD-JWT-VC credential that includes rendering Method `svg_templates`, verify the wallet uses the `svg_templates` array to display information to the user from credential using the appropriate locale

## References

- [CIR 2024/2979 amended] Article 8
- [CIR 2024/2979 amended] Annex II EAA-5.2.1.2-01
- [ETSI TS 119 472-1] clause 5.2.1.2 EAA-5.2.1.2-01
- [SD-JWT VC] Sections 8 and 8.1.2

## Profile applicability

Wallet retrieves SD-JWT VC Type Metadata from the URL in the vct claim.
Wallet supports SVG rendering of SD-JWT VC Type Metadata templates.

## EUDI-wallet relevancy

EUDI_generic | EUDI_optional

## Technology

Credential in SD-JWT VC format

## Preconditions

1. Wallet is set to `default_configuration_1`.
2. `default_credential_E`, with a `vct#integrity` claim that matches its Type Metadata, is provisioned into the wallet. Its Type Metadata is `default_type_metadata_A` with two objects in `display`, one with the `locale` `en-US` and one with the `locale` `de-DE`; each has a `rendering` member that uses the method `svg_templates` with one object that has the `uri` of a different SVG template.
3. Wallet setup to locale `de-DE`.

## Test Scenario

1. View the credential.

## Expected results

1. When viewed the credential is displayed with the svg template appropriate for `de-DE`.

## Comments

TODO: This test requires a visual manual check and should be included in the test book (https://github.com/eu-digital-identity-wallet/eudi-doc-functional-conformance-assessment/issues/97).
