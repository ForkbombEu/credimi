# WS_RP_MS_ProtocolMessages_196

## Objective

Verify that the Wallet returns an error when the Verifier metadata omits the required `vp_formats_supported` parameter.

## References

- [CIR 2024/2982 amended] Article 3(3)
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-GEN-01
- [ETSI TS 119 472-2] section 6.3.1 OIDFVP-HAIP-GEN-01
- [OpenID4VP] sections 5.1, 5.9.3, 8.5, 11.1
- [RFC6749] sections 4.1.1, 4.1.2.1

## Profile applicability

None

## EUDI-wallet relevancy

EUDI_generic | EUDI_required

## Technology

Presentation using OpenID4VP

## Preconditions

1. Wallet is set to `default_configuration_1`.
2. Wallet and Verifier are engaged, and a presentation using OpenID4VP has been initiated.

## Test Scenario

1. The Verifier sends an Authorization Request whose `client_metadata` parameter does not include the `vp_formats_supported` parameter.

## Expected results

1. The Wallet returns an error (e.g. `invalid_request` or `vp_formats_not_supported`) or discontinues the interaction.
