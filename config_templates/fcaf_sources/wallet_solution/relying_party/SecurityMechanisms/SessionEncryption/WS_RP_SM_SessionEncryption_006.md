# WS_RP_SM_SessionEncryption_006

## Objective

Verify that the Wallet returns an error or discontinues the interaction when the Verifier's `client_metadata` provides one `P-256` key whose `alg` is not a JWE key management `alg` (e.g. `ES256`).

## References

- [CIR 2024/2982 amended] Article 3(3), 5(2)
- [HAIP] section 5
- [OpenID4VP] section 8.3, 8.3.1, 8.5
- [RFC6749] section 4.1.2.1
- [RFC7516] section 4.1.1
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-GEN-01
- [ETSI TS 119 472-2] section 6.3.1 OIDFVP-HAIP-GEN-01
- [ETSI TS 119 472-2] section 6.3.2.2 OIDFVP-HAIP-COMMON-REQ-RO-19
- [ETSI TS 119 472-2] section 6.3.2.2 OIDFVP-HAIP-COMMON-REQ-RO-20
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-COMMON-REQ-RO-19
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-COMMON-REQ-RO-20

## Profile applicability

None

## EUDI-wallet relevancy

EUDI_generic | EUDI_required

## Technology

Presentation using OpenID4VP
Encrypted response ('direct_post.jwt')

## Preconditions

1. Wallet is set to `default_configuration_1`.
2. Wallet and Verifier are engaged, and a presentation using OpenID4VP has been initiated.

## Test Scenario

1. The Verifier sends an Authorization Request with `response_mode` set to `direct_post.jwt`, whose `client_metadata` `jwks` contains one `P-256` key whose `alg` is not a JWE key management `alg` (e.g. `ES256`).

## Expected results

1. The Wallet does not send an encrypted Authorization Response; instead it either answers with an error with details, answers with an error without providing details, or discontinues the interaction.
