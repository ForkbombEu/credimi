# WS_AP_MS_Metadata_099

## Objective

When a SD-JWT-VC type extending another type is provisioned, if the child type claims metadata uses different display properties verify that those changed display properties are used not the base type display properties.

## References

- [CIR 2024/2979 amended] Article 8
- [CIR 2024/2979 amended] Annex II EAA-5.2.1.2-01
- [ETSI TS 119 472-1] clause 5.2.1.2 EAA-5.2.1.2-01
- [SD-JWT VC] Sections 6.4, 9.2 and 9.5

## Profile applicability

Wallet retrieves SD-JWT VC Type Metadata from the URL in the vct claim.
Wallet displays SD-JWT VCs with the display metadata of SD-JWT VC Type Metadata.

## EUDI-wallet relevancy

EUDI_generic | EUDI_optional

## Technology

Credential in SD-JWT VC format

## Preconditions

1. Wallet is set to `default_configuration_1`.
2. A `default_credential_E` whose `vct` is the URL of `default_type_metadata_B` and whose `vct#integrity` matches that document is provisioned into the wallet. `default_type_metadata_B` extends `default_type_metadata_A` and has, in addition, a `claims` member of its own with one object whose `path` addresses `attribute_A` and whose `display` holds one object with the `locale` used in `default_type_metadata_A` and a `label` that differs from the `label` in `default_type_metadata_A`.

## Test Scenario

1. Display the credential

## Expected results

1. The wallet displays `attribute_A` with the `label` of the claim metadata of `default_type_metadata_B` and not with the `label` of the claim metadata of `default_type_metadata_A`.

## Comments

TODO: This test requires a visual manual check and should be included in the test book (https://github.com/eu-digital-identity-wallet/eudi-doc-functional-conformance-assessment/issues/97).
