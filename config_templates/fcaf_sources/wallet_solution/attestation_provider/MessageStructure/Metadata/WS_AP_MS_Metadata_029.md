# WS_AP_MS_Metadata_029

## Objective

When processing an issued SD-JWT VC, Verify the wallet will reject the credential if `vct#integrity` is present in a SD-JWT VC, and its value is not an "integrity metadata" string.

## References

- [CIR 2024/2979 amended] Article 8
- [CIR 2024/2979 amended] Annex II EAA-5.2.1.2-01
- [ETSI TS 119 472-1] clause 5.2.1.2 EAA-5.2.1.2-01
- [SD-JWT VC] Sections 6.3.1 and 7
- [W3C.SRI] Section 3.1

## Profile applicability

Wallet retrieves SD-JWT VC Type Metadata from the URL in the vct claim.
Wallet requires SD-JWT VC Type Metadata to accept an SD-JWT VC.

## EUDI-wallet relevancy

EUDI_generic | EUDI_optional

## Technology

Credential in SD-JWT VC format

## Preconditions

1. Wallet is set to `default_configuration_1`.

## Test Scenario

1. Issuer A issues `default_credential_E` to the wallet with a `vct#integrity` claim whose value is `invalid`, which is not an "integrity metadata" string.

## Expected results

1. The Wallet does not store the Credential and does not make it available for use. The End-user is informed that the Credential was not accepted, if applicable.

## Comments

Rejection of a Type Metadata document whose integrity cannot be verified is defined in SD-JWT VC draft-27, section 6, and rejection of the SD-JWT VC when Type Metadata is required and cannot be processed in section 5.7 of that draft; neither is defined in the pinned draft-13.
