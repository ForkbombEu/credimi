# WS_RP_SM_SessionEncryption_001

## Objective

Verify that, when encrypting the Authorization Response, the Wallet returns the `response` parameter as an unsigned, encrypted JWT (JWE).

## References

- [CIR 2024/2982 amended] Article 5(2)
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-GEN-01
- [ETSI TS 119 472-2] section 6.3.1 OIDFVP-HAIP-GEN-01
- [OpenID4VP] section 8.3, 8.3.1
- [HAIP] section 5
- [RFC7519] section 3
- [RFC7516] section 3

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
3. The Verifier's `client_metadata` provides a `jwks` encryption key (ECDH-ES, P-256) with an `alg` parameter; the test harness holds the corresponding private key.

## Test Scenario

1. The Verifier sends an Authorization Request with `response_mode` set to `direct_post.jwt` requesting 'default_credential_A'.

## Expected results

1. The Wallet's Authorization Response contains a `response` parameter that is an unsigned, encrypted JWT: a single JWE in compact serialization (five base64url parts) whose plaintext, once decrypted, is a JSON object carrying the Authorization Response parameters (e.g. `vp_token`). The response is not a signed JWT (no JWS wrapping).
