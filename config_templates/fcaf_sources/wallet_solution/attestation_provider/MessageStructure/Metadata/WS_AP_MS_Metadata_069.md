# WS_AP_MS_Metadata_069

## Objective

When a wallet displays a SD-JWT VC if the SD-JWT-VC that extends another type but defines its own `display` property, verify the credential is displayed using the `display` property of the extending type.

## References

- [CIR 2024/2979 amended] Article 8
- [CIR 2024/2979 amended] Annex II EAA-5.2.1.2-01
- [ETSI TS 119 472-1] clause 5.2.1.2 EAA-5.2.1.2-01
- [SD-JWT VC] Sections 6.4 and 8.2

## Profile applicability

Wallet retrieves SD-JWT VC Type Metadata from the URL in the vct claim.
Wallet displays SD-JWT VCs with the display metadata of SD-JWT VC Type Metadata.

## EUDI-wallet relevancy

EUDI_generic | EUDI_optional

## Technology

Credential in SD-JWT VC format

## Preconditions

1. Wallet is set to `default_configuration_1`.

2. A `default_credential_E` whose `vct` is the URL of `default_type_metadata_B` and whose `vct#integrity` matches that document is provisioned into the wallet. `default_type_metadata_B` extends `default_type_metadata_A` and has, in addition, a `display` member of its own with one object whose `locale` is the `locale` of the `display` object of `default_type_metadata_A` and whose `name` differs from the `name` in `default_type_metadata_A`.

## Test Scenario

1. The credential is viewed

## Expected results

1. The wallet displays the credential with the `name` of the `display` object of `default_type_metadata_B` and not with the `name` of the `display` object of `default_type_metadata_A`.

## Comments

TODO: This test requires a visual manual check and should be included in the test book (https://github.com/eu-digital-identity-wallet/eudi-doc-functional-conformance-assessment/issues/97).
