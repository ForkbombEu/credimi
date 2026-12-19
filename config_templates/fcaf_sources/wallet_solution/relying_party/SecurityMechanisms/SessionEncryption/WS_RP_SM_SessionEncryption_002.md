# WS_RP_SM_SessionEncryption_002

## Objective

Verify that the Wallet does not produce an encrypted response when the Verifier's selected encryption JWK lacks the required `alg` parameter, returning an error or discontinuing the interaction.

## References

- [CIR 2024/2982 amended] Article 3(3), 5(2)
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-GEN-01
- [ETSI TS 119 472-2] section 6.3.1 OIDFVP-HAIP-GEN-01
- [OpenID4VP] section 8.3, 8.3.1, 8.5
- [HAIP] section 5
- [RFC6749] section 4.1.2.1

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

1. The Verifier sends an Authorization Request with `response_mode` set to `direct_post.jwt`, whose `client_metadata` `jwks` contains a single encryption key with no `alg` parameter.

## Expected results

1. The Wallet does not send an encrypted Authorization Response; instead it either answers with an error with details (`invalid_request`), answers with an error without providing details, or discontinues the interaction.
