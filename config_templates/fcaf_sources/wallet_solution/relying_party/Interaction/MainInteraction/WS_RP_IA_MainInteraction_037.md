# WS_RP_IA_MainInteraction_037

## Objective

Verify that for a credential request using a DCQL query, the returned `vp_token` object contains top-level keys exactly equal to the `id` of the corresponding Credential Query, and that no additional keys are present.

## References

- [CIR 2024/2982 amended] Article 5(2)
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-GEN-01
- [ETSI TS 119 472-2] section 6.3.1 OIDFVP-HAIP-GEN-01
- [OpenID4VP] section 8.1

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
2. The Wallet generates and transmits the Authorization Response to the Verifier.

## Expected results

1. The Wallet completes the presentation interaction and returns an Authorization Response.
2. The `vp_token` parameter in the response is a JSON object where:
    1. Each top-level key (property) within the `vp_token` object is exactly equal to the `id` of the corresponding Credential Query specified in the DCQL query.
    2. The `vp_token` object contains no additional keys outside of those defined in the DCQL query.
