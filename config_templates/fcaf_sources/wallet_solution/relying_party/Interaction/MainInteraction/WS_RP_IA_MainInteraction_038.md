# WS_RP_IA_MainInteraction_038

## Objective

Verify that each value in the returned `vp_token` object is an array of one or more Presentations for the corresponding Credential Query.

## References

- [CIR 2024/2982 amended] Article 5(2)
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-GEN-01
- [OpenID4VP] Sections 6.1, 8.1
- [ETSI TS 119 472-2] section 6.3.1 OIDFVP-HAIP-GEN-01

## Profile applicability

None

## EUDI-wallet relevancy

EUDI_generic | EUDI_required

## Technology

Presentation using OpenID4VP

## Preconditions

1. Wallet is set to `default_configuration_1`.
2. Wallet and Verifier are engaged, and a presentation using OpenID4VP has been initiated.
3. Wallet holds 'default_credential_A' matching the request.

## Test Scenario

1. Verifier sends an Authorization Request with a valid DCQL query for 'default_credential_A' using a specific Credential Query `id`, and the End-User authorizes the presentation.

## Expected results

1. In the `vp_token` object, the value associated with the Credential Query `id` key is an array containing one or more Presentations of the requested Credential.
