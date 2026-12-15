# WS_RP_MS_ProtocolMessages_182

## Objective

Verify that the Wallet returns an error when, in a JWS JSON Serialization signed request over the DC API, a request parameter that must be in the payload (e.g. `nonce`) instead appears in the protected header of the signature object.

## References

- [CIR 2024/2982 amended] Article 3(3)
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-API-01
- [ETSI TS 119 472-2] section 6.5.1 OIDFVP-HAIP-API-01
- [OpenID4VP] sections 8.3, 8.5
- [OpenID4VP] Appendix A.2, A.3.2, A.3.2.2
- [RFC7515] section 7.2.1
- [RFC6749] sections 4.1.1, 4.1.2.1

## Profile applicability

None

## EUDI-wallet relevancy

EUDI_generic | EUDI_required

## Technology

Presentation via the W3C Digital Credentials API or equivalent platform API.
Presentation using OpenID4VP

## Preconditions

1. Wallet is set to `default_configuration_1`.
2. Wallet and Verifier are engaged via the DC API, and a presentation using OpenID4VP has been initiated

## Test Scenario

1. The Verifier submits a JWS JSON Serialization signed OpenID4VP Request over the DC API in which the `nonce` parameter is placed in the protected header of the signature object instead of in the payload.

## Expected results

1. The Wallet returns an error (e.g. `invalid_request`) or discontinues the interaction.
