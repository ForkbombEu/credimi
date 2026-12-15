# WS_AP_MS_CredentialFormats_002b

## Objective

When processing an issued SD-JWT VC, verify that the wallet rejects the SD-JWT VC if the issuer-signed JWT is missing the signature component.

## References

- [CIR 2024/2979 amended] Article 8
- [CIR 2024/2979 amended] Annex II EAA-5.1-01
- [ETSI TS 119 472-1] clause 5.1 EAA-5.1-01
- [SD-JWT VC] Section 3.2, Section 3.4
- [RFC9901] Section 4.1, Section 7.1

## Profile applicability

None

## EUDI-wallet relevancy

EUDI_generic | EUDI_required

## Technology

Credential in SD-JWT VC format

## Preconditions

1. Wallet is set to `default_configuration_1`.

## Test Scenario

1. Issue an SD-JWT VC to the wallet where the issuer-signed JWT is missing the signature component.

## Expected results

1. The wallet fails to process the issued SD-JWT VC. The SD-JWT VC is rejected.
