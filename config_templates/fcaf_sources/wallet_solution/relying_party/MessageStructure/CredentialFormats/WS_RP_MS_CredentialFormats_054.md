# WS_RP_MS_CredentialFormats_054

## Objective

Verify that when a Credential Query's `meta.type_values` inner array requires a set of types and the Wallet's W3C Verifiable Credential is missing at least one of those types, the Wallet finds no matching Credential and does not present it.

## References

- [CIR 2024/2982 amended] Article 5(2)
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-GEN-01
- [ETSI TS 119 472-2] section 6.3.1 OIDFVP-HAIP-GEN-01
- [OpenID4VP] sections 6.4.2, 8.5
- [OpenID4VP] Appendix B.1.1, B.1.2

## Profile applicability

Wallet supports the Credential Format `ldp_vc`.

## EUDI-wallet relevancy

EUDI_generic | EUDI_undefined

## Technology

Credential in W3C VC format

## Preconditions

1. Wallet is set to `default_configuration_1`.
2. Wallet and Verifier are engaged, and a presentation using OpenID4VP has been initiated.
3. Wallet holds a W3C Verifiable Credential in the `ldp_vc` format whose fully expanded `type` values are missing at least one of the types required by the inner array of `meta.type_values` in the request.

## Test Scenario

1. Verifier sends an Authorization Request with a DCQL query with one Credential Query with the `format` `ldp_vc`, whose `meta.type_values` contains exactly one inner array, which requires a set of fully expanded types, at least one of which is absent from the Credential of precondition 3.

## Expected results

1. The logical AND over the inner-array types is not satisfied, so the Wallet finds no matching Credential, does not present a Credential, and returns an error (e.g. `access_denied`) or discontinues the interaction.
