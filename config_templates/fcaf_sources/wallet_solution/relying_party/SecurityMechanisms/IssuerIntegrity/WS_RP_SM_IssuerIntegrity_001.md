# WS_RP_SM_IssuerIntegrity_001

## Objective

When an SD-JWT VC is presented to a Verifier, verify that the Issuer signature of the presented SD-JWT VC is valid, so that the Verifier can verify the authenticity of the data.

## References

- [CIR 2024/2982 amended] Article 5(2)
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-GEN-05
- [HAIP] section 6.1.1
- [SD-JWT VC] sections 3.4 and 3.5
- [RFC9901] section 7.1

## Profile applicability

None

## EUDI-wallet relevancy

EUDI_generic | EUDI_required

## Technology

Credential in SD-JWT VC format

## Preconditions

1. Wallet is set to `default_configuration_1`.
2. A Verifier requested a presentation of `default_credential_A` in SD-JWT VC format, using a valid, trusted request.
3. The wallet transmitted a presentation in the `vp_token` of the Authorization Response.

## Test Scenario

1. Verify the signature of the Issuer-signed JWT of the presentation using the public key of the end-entity certificate in its `x5c` header.

## Expected results

1. The signature is valid.
