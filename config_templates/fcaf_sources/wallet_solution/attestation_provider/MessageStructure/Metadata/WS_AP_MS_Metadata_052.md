# WS_AP_MS_Metadata_052

## Objective

When displaying a SD-JWT VC credential, verify the wallet displays the credential using appropriate background image if the SD-JWT VC credential display metadata includes rendering metadata specifying simple rendering and different background image for 2 different locales.

## References

- [CIR 2024/2979 amended] Article 8
- [CIR 2024/2979 amended] Annex II EAA-5.2.1.2-01
- [ETSI TS 119 472-1] clause 5.2.1.2 EAA-5.2.1.2-01
- [SD-JWT VC] Sections 8 and 8.1.1.2

## Profile applicability

Wallet retrieves SD-JWT VC Type Metadata from the URL in the vct claim.
Wallet displays SD-JWT VCs with the display metadata of SD-JWT VC Type Metadata.

## EUDI-wallet relevancy

EUDI_generic | EUDI_optional

## Technology

Credential in SD-JWT VC format

## Preconditions

1. Wallet is set to `default_configuration_1`.
2. `default_credential_E`, with a `vct#integrity` claim that matches its Type Metadata, is issued to the wallet. Its Type Metadata is `default_type_metadata_A` with two objects in `display`, one with the `locale` `en-US` and one with the `locale` `de-DE`; each has a `rendering` member that uses the method `simple` and contains a `background_image` whose `uri` points to a different image.

## Test Scenario

1. View the credential using the locale `en-US`.
2. View the credential using the locale `de-DE`.

## Expected results

1. The credential is displayed with the background image of the `display` object with the `locale` `en-US`.
2. The credential is displayed with the background image of the `display` object with the `locale` `de-DE`.

## Comments

TODO: This test requires a visual manual check and should be included in the test book (https://github.com/eu-digital-identity-wallet/eudi-doc-functional-conformance-assessment/issues/97).
