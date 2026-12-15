# WS_AP_MS_Metadata_089

## Objective

When the wallet supports an alternative method for retrieving SD-JWT VC Type Metadata and the `vct` of an SD-JWT VC is a URN, verify that the wallet accepts the SD-JWT VC.

## References

- [CIR 2024/2979 amended] Article 8
- [CIR 2024/2979 amended] Annex II EAA-5.2.1.2-01
- [ETSI TS 119 472-1] clause 5.2.1.2 EAA-5.2.1.2-01
- [SD-JWT VC] section 6.3.2
- [SD-JWT VC] section 6.3.3

## Profile applicability

Wallet supports an alternative method for retrieving SD-JWT VC Type Metadata.

## EUDI-wallet relevancy

EUDI_generic | EUDI_optional

## Technology

Credential in SD-JWT VC format

## Preconditions

1. Wallet is set to `default_configuration_1`.

2. `default_type_metadata_A`, with the `vct` of the Credential of step 1, is available to the wallet through its alternative retrieval method.

## Test Scenario

1. Issuer A issues to the wallet a `default_credential_E` whose `vct` is a URN (for example `urn:example:credential:1`) and whose `vct#integrity` matches the document of precondition 2.

## Expected results

1. The SD-JWT VC is accepted and made available for use.

## Comments

An alternative method is any method of retrieving Type Metadata other than the `vct` URL, for example a registry ([SD-JWT VC] section 6.3.2) or a retrieval method defined for the type (section 6.3.3).
