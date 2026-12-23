# WS_AP_MS_Metadata_080

## Objective

When displaying a SD-JWT VC credential, if the credential includes claim display metadata providing a description property, verify the wallet displays the claim using description to the user when required.

## References

- [CIR 2024/2979 amended] Article 8
- [CIR 2024/2979 amended] Annex II EAA-5.2.1.2-01
- [ETSI TS 119 472-1] clause 5.2.1.2 EAA-5.2.1.2-01
- [SD-JWT VC] Section 9.2

## Profile applicability

Wallet retrieves SD-JWT VC Type Metadata from the URL in the vct claim.
Wallet displays SD-JWT VCs with the display metadata of SD-JWT VC Type Metadata.

## EUDI-wallet relevancy

EUDI_generic | EUDI_optional

## Technology

Credential in SD-JWT VC format

## Preconditions

1. Wallet is set to `default_configuration_1`.
2. `default_credential_E`, with a `vct#integrity` claim that matches its Type Metadata, is provisioned into the wallet. Its Type Metadata is `default_type_metadata_A` in which the `display` array of every object in `claims` holds three objects, with the `locale` `en`, `fr` and `de`, each with a `label` and a different `description`.

## Test Scenario

1. Configure the wallet to use English language locale
2. Display the credential
3. Configure the wallet to use German language locale
4. Display the credential
5. Configure the wallet to use French language locale
6. Display the credential

## Expected results

1. This is the case.
2. Where the wallet displays a description of a claim, it displays the `description` value of the `display` object with the `locale` `en`.
3. This is the case.
4. Where the wallet displays a description of a claim, it displays the `description` value of the `display` object with the `locale` `de`.
5. This is the case.
6. Where the wallet displays a description of a claim, it displays the `description` value of the `display` object with the `locale` `fr`.

## Comments

TODO: This test requires a visual manual check and should be included in the test book (https://github.com/eu-digital-identity-wallet/eudi-doc-functional-conformance-assessment/issues/97).
