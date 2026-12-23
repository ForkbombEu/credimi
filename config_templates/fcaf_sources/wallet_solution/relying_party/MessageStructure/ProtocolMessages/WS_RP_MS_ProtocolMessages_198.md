# WS_RP_MS_ProtocolMessages_198

## Objective

Verify that the Wallet returns an error when the `vp_formats_supported` Verifier metadata object uses names that do not correspond to any known Credential Format Identifier.

## References

- [CIR 2024/2982 amended] Article 3(3)
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-GEN-05
- [OpenID4VP] sections 5.1, 8.5, 11.1
- [OpenID4VP] Appendix B.3.4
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

1. The Verifier sends an Authorization Request with a DCQL query for 'default_credential_A' in the `dc+sd-jwt` format, whose `client_metadata` parameter includes a `vp_formats_supported` object whose only name is a value that no specification defines as a Credential Format Identifier (for example `fcaf_unknown_format`).

## Expected results

1. The Wallet returns an error (e.g. `vp_formats_not_supported` or `invalid_request`) or discontinues the interaction.
