# WS_RP_SM_SessionEncryption_008

## Objective

Verify that a Wallet supporting A256GCM sets the JWE `enc` header of its encrypted Authorization Response to `A256GCM`.

## References

- [CIR 2024/2982 amended] Article 5(2)
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-GEN-01
- [ETSI TS 119 472-2] section 6.3.1 OIDFVP-HAIP-GEN-01
- [OpenID4VP] section 8.3
- [HAIP] section 5
- [RFC7516] section 4.1.2

## Profile applicability

Wallet supports `A256GCM` as the JWE `enc` of encrypted Authorization Responses.
Wallet does not support `A128GCM` as the JWE `enc` of encrypted Authorization Responses.

## EUDI-wallet relevancy

EUDI_generic | EUDI_required

## Technology

Presentation using OpenID4VP
Encrypted response ('direct_post.jwt')

## Preconditions

1. Wallet is set to `default_configuration_1`.
2. Wallet and Verifier are engaged, and a presentation using OpenID4VP has been initiated.
3. The Verifier's `client_metadata` lists both `A128GCM` and `A256GCM` in `encrypted_response_enc_values_supported`.

## Test Scenario

1. The Verifier sends an Authorization Request with `response_mode` set to `direct_post.jwt` requesting 'default_credential_A'.

## Expected results

1. The Wallet's encrypted Authorization Response is a JWE whose header `enc` value is `A256GCM`.
