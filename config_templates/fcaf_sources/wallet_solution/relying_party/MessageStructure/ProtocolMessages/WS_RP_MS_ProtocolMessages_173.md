# WS_RP_MS_ProtocolMessages_173

## Objective

Verify that the Wallet returns an error when the Origin does not match any entry in the `expected_origins` parameter of a signed Authorization Request over the DC API.

## References

- [CIR 2024/2982 amended] Article 3(3), 5(2)
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-API-01
- [ETSI TS 119 472-2] section 6.5.1 OIDFVP-HAIP-API-01
- [OpenID4VP] sections 8.3, 8.5
- [OpenID4VP] Appendix A.2, A.3.2, A.3.2.2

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

1. The Verifier submits a signed OpenID4VP Request over the DC API with an `expected_origins` parameter containing multiple entries, none of which matches the actual Origin.

## Expected results

1. The Wallet returns an error `invalid_request`.
