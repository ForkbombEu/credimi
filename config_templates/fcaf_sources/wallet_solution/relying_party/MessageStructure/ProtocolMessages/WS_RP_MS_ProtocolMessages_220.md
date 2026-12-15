# WS_RP_MS_ProtocolMessages_220

## Objective

Verify that when the Wallet presents multiple ISO mdoc Credentials, the `vp_token` contains a separate `DeviceResponse` instance for each, matching its respective DCQL Credential Query.

## References

- [CIR 2024/2982 amended] Article 5(2)
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-GEN-01
- [ETSI TS 119 472-2] section 6.3.1 OIDFVP-HAIP-GEN-01
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-GEN-04
- [OpenID4VP] section 8.1, Appendix B.2
- [HAIP] section 5.3.1
- [ISO/IEC 18013-5] clause 8.3.2.1.2.2

## Profile applicability

None

## EUDI-wallet relevancy

EUDI_generic | EUDI_required

## Technology

Presentation using OpenID4VP
Credential in mdoc format

## Preconditions

1. Wallet is set to `default_configuration_1`.
2. Wallet holds two distinct valid Credentials in mdoc format, 'default_credential_A' and 'default_credential_B'.
3. Wallet and Verifier are engaged, and a presentation using OpenID4VP has been initiated.

## Test Scenario

1. The Verifier sends a Request Object with a valid DCQL query containing two Credential Queries, each with `format` `mso_mdoc` and a distinct query identifier, matching 'default_credential_A' and 'default_credential_B' respectively.
2. Verify the `vp_token` in the Authorization Response returned upon the user's approval.

## Expected results

1. The Authorization Response presents both 'default_credential_A' and 'default_credential_B'.
2. The `vp_token` contains two separate `DeviceResponse` instances, each matching its respective Credential Query identifier.
