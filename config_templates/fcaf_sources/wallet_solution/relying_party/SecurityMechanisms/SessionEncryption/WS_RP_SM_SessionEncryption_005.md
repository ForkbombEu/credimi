# WS_RP_SM_SessionEncryption_005

## Objective

Verify that the JWE `alg` header of the Wallet's encrypted Authorization Response equals the `alg` of the selected Verifier JWK, here `ECDH-ES` with a key on the P-256 curve.

## References

- [CIR 2024/2982 amended] Article 5(2)
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-GEN-01
- [ETSI TS 119 472-2] section 6.3.1 OIDFVP-HAIP-GEN-01
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-COMMON-REQ-RO-20
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-COMMON-REQ-RO-21
- [ETSI TS 119 472-2] section 6.3.2.2 OIDFVP-HAIP-COMMON-REQ-RO-20
- [ETSI TS 119 472-2] section 6.3.2.2 OIDFVP-HAIP-COMMON-REQ-RO-21
- [HAIP] sections 5, 5.1
- [OpenID4VP] section 8.3
- [RFC7516] section 4.1.1
- [RFC7518] sections 4.6, 6.2.1.1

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
3. The Verifier's `client_metadata` `jwks` provides a single encryption key with `kty` `EC`, `crv` `P-256`, `use` `enc`, `alg` `ECDH-ES`, and a unique `kid` (Key ID).

## Test Scenario

1. The Verifier sends an Authorization Request with `response_mode` set to `direct_post.jwt` requesting 'default_credential_A'.

## Expected results

1. The Wallet's encrypted Authorization Response is a JWE whose header `alg` value is `ECDH-ES` (equal to the `alg` of the selected JWK).
    1. The JWE header contains the ephemeral public key (`epk`) on curve `P-256`.
    2. The JWE header contains a `kid` parameter whose value matches (echoes) the `kid` of the selected Verifier JWK.
