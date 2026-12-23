# WS_RP_SM_SessionEncryption_010

## Objective

Verify that the Wallet returns an error (detailed or not) or discontinues the transaction when the Verifier requests an encrypted response but supplies no encryption public key in `client_metadata`.

## References

- [CIR 2024/2982 amended] Article 3(3), 5(2)
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-GEN-01
- [ETSI TS 119 472-2] section 6.3.1 OIDFVP-HAIP-GEN-01
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-COMMON-REQ-RO-19
- [ETSI TS 119 472-2] section 6.3.2.2 OIDFVP-HAIP-COMMON-REQ-RO-19
- [HAIP] section 5
- [OpenID4VP] sections 8.3, 8.3.1, 8.5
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

1. The Verifier sends an Authorization Request with `response_mode` set to `direct_post.jwt` whose `client_metadata` supplies no encryption public key (no `jwks`).
2. The Wallet processes the incoming request.

## Expected results

1. The Wallet rejects the request, does not complete the presentation flow, and ensures no encrypted Authorization Response or `vp_token` is transmitted to the Verifier.
2. The Wallet executes one of the following protective actions:
    1. The Wallet returns an Authorization Error Response to the Verifier with the specific error code `invalid_request` (as defined in [OpenID4VP] §8.5 via [RFC6749] §4.1.2.1).
    2. The Wallet returns an error response to the Verifier without providing details.
    3. The Wallet discontinues the interaction entirely (e.g., by closing the communication channel).
