# WS_RP_IA_MainInteraction_039

## Objective

Verify that for a multi-credential request, the returned `vp_token` object contains a distinct top-level key for each unique Credential Query `id` from the DCQL query, and that no additional or unexpected keys are present.

## References

- [CIR 2024/2982 amended] Article 5(2)
- [OpenID4VP] section 8.1
- [ETSI TS 119 472-2] section 6.3.1 OIDFVP-HAIP-GEN-01
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-GEN-01

## Profile applicability

None

## EUDI-wallet relevancy

EUDI_generic | EUDI_required

## Technology

Presentation using OpenID4VP

## Preconditions

1. Wallet is set to `default_configuration_1`.
2. Wallet and Verifier are engaged, and a presentation using OpenID4VP has been initiated.
3. Wallet holds two distinct Credentials, 'default_credential_A' and 'default_credential_B', each matching a separate Credential Query.

## Test Scenario

1. Verifier sends an Authorization Request with a valid DCQL query requesting two Credentials using two distinct Credential Query `id`s, and the End-User authorizes the presentation of both.
2. The Wallet generates and transmits the Authorization Response to the Verifier.

## Expected results

1. The Wallet completes the presentation interaction and returns an Authorization Response.
2. The `vp_token` parameter in the response is a JSON object where:
    1. The object contains exactly two top-level keys, which correspond literally to the two distinct `id`s specified in the DCQL query.
    2. Each key maps directly to a JSON array containing the Presentation of its respective Credential.
    3. The `vp_token` object contains no additional keys outside of those two defined query identifiers.
