# WS_AP_MS_Metadata_087

## Objective

When a SD-JWT VC is being displayed to the holder, if the credential includes display metadata, verify that the wallet uses the language tag considered most appropriate for the user.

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

2. `default_credential_E`, with a `vct#integrity` claim that matches its Type Metadata, is provisioned into the wallet. Its Type Metadata is `default_type_metadata_A` with three objects in `display`, with the `locale` `en-US`, `de-DE` and `fr-FR`, each with a different `description`.

3. Wallet initially setup to locale `de-DE`.

## Test Scenario

1. View the credential
2. Wallet setup changed to locale `en-US`
3. View the credential

## Expected results

1. Where the wallet displays a description of the credential type, it displays the `description` of the `display` object with the `locale` `de-DE`.
2. The wallet switches to using locale `en-US`
3. Where the wallet displays a description of the credential type, it displays the `description` of the `display` object with the `locale` `en-US`.

## Comments

TODO: This test requires a visual manual check and should be included in the test book (https://github.com/eu-digital-identity-wallet/eudi-doc-functional-conformance-assessment/issues/97).
