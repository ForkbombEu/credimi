# WS_RP_MS_Metadata_001

## Objective

When presenting an SD-JWT VC, verify that the presented SD-JWT VC uses the media type `application/dc+sd-jwt` and a corresponding `typ` header value.

## References

- [CIR 2024/2979 amended] Article 8
- [CIR 2024/2979 amended] Annex II EAA-5.1-01
- [ETSI TS 119 472-1] clause 5.1 EAA-5.1-01
- [SD-JWT VC] sections 3.1 and 3.2.1
- [RFC7515] section 4.1.9

## Profile applicability

None

## EUDI-wallet relevancy

EUDI_generic | EUDI_required

## Technology

Credential in SD-JWT VC format

## Preconditions

1. Wallet is set to `default_configuration_1`.

## Test Scenario

1. A Verifier requests a presentation of `default_credential_A` in SD-JWT VC format.
2. The JOSE header of the Issuer-signed JWT of the presented SD-JWT VC is decoded.

## Expected results

1. The wallet presents the SD-JWT VC.
2. The `typ` header value is `dc+sd-jwt` or `application/dc+sd-jwt`. Both declare the media type `application/dc+sd-jwt`.
