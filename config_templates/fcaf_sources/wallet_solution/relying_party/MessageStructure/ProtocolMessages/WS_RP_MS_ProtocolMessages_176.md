# WS_RP_MS_ProtocolMessages_176

## Objective

Verify that the Wallet rejects a signed Request Object over the DC API that improperly contains a nested `request` parameter.

## References

- [CIR 2024/2982 amended] Article 3(3)
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-API-01
- [ETSI TS 119 472-2] section 6.5.1 OIDFVP-HAIP-API-01
- [OpenID4VP] Appendix A.2, A.3.2
- [OpenID4VP] section 8.5
- [RFC9101] sections 4, 6.3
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
2. Wallet and Verifier are engaged via the DC API, and a presentation using OpenID4VP has been initiated.

## Test Scenario

1. The Verifier submits a signed OpenID4VP Request over the DC API whose Request Object contains a nested `request` parameter.

## Expected results

1. The Wallet returns an error (e.g. `invalid_request` or `invalid_request_object`) or discontinues the interaction.
