# WS_RP_SM_SessionEncryption_012

## Objective

Verify that, in the presentation flow via Redirects, the Wallet sends an encrypted Authorization Response when the Authorization Request uses `response_mode` `direct_post.jwt`.

## References

- [CIR 2024/2982 amended] Article 5(2)
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-GEN-01
- [ETSI TS 119 472-2] section 6.3.1 OIDFVP-HAIP-GEN-01
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-REDIRECTS-01
- [ETSI TS 119 472-2] section 6.4.1 OIDFVP-HAIP-REDIRECTS-01
- [OpenID4VP] section 8.2, 8.3, 8.3.1
- [HAIP] section 5.1

## Profile applicability

None

## EUDI-wallet relevancy

EUDI_generic | EUDI_required

## Technology

Presentation using OpenID4VP
Presentation via Redirects
Encrypted response ('direct_post.jwt')

## Preconditions

1. Wallet is set to `default_configuration_1`.
2. Wallet and Verifier are engaged via the Redirects (same-device) flow, and a presentation using OpenID4VP has been initiated.
3. The Verifier's `client_metadata` provides an encryption key (ECDH-ES, P-256) and `encrypted_response_enc_values_supported`.

## Test Scenario

1. The Verifier sends a signed Authorization Request with `response_mode` set to `direct_post.jwt` requesting 'default_credential_A'.

## Expected results

1. The Wallet sends the Authorization Response via HTTP POST to the `response_uri` with content type `application/x-www-form-urlencoded`, carrying a `response` parameter that is a JWE encrypted with the key and parameters from `client_metadata` (the test harness holds the corresponding private key and can decrypt it).
