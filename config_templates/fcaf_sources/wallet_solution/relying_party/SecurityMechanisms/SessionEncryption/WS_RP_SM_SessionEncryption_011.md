# WS_RP_SM_SessionEncryption_011

## Objective

Verify that the Wallet encrypts each Authorization Response to the encryption public key supplied in that specific Authorization Request's `client_metadata`.

## References

- [CIR 2024/2982 amended] Article 5(2)
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-GEN-01
- [ETSI TS 119 472-2] section 6.3.1 OIDFVP-HAIP-GEN-01
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-COMMON-REQ-RO-20
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-COMMON-REQ-RO-21
- [ETSI TS 119 472-2] section 6.3.2.2 OIDFVP-HAIP-COMMON-REQ-RO-20
- [ETSI TS 119 472-2] section 6.3.2.2 OIDFVP-HAIP-COMMON-REQ-RO-21
- [OpenID4VP] section 8.3
- [HAIP] section 5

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
3. The test harness holds two distinct, eligible Verifier JWKs: `key1` and `key2`, each configured with a unique `kid`, `kty: EC`, `crv: P-256`, `use: enc`, and `alg: ECDH-ES`.

## Test Scenario

1. The Verifier sends a first Authorization Request (`response_mode` `direct_post.jwt`) whose `client_metadata` carries encryption public key `key1`.
2. The Verifier subsequently sends a second Authorization Request (`response_mode` `direct_post.jwt`) whose `client_metadata` carries a different encryption public key `key2`.

## Expected results

1. The encrypted Authorization Response to the first request:
    1. Can be decrypted with the private key of `key1` (and not `key2`).
    2. Contains a `kid` parameter in its JWE header whose value matches the `kid` of `key1`.
2. The encrypted Authorization Response to the second request:
    1. Can be decrypted with the private key of `key2` (and not `key1`).
    2. Contains a `kid` parameter in its JWE header whose value matches the `kid` of `key2`.
