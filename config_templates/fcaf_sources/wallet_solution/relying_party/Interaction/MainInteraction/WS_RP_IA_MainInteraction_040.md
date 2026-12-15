# WS_RP_IA_MainInteraction_040

## Objective

Test that if the `multiple` parameter is omitted from a Credential Query in a DCQL query, the Wallet treats it as `false` by default and returns exactly one Presentation in the corresponding `vp_token` array for credentials in SD-JWT VC format.

## References

- [CIR 2024/2982 amended] Article 5(2)
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-GEN-01
- [ETSI TS 119 472-2] section 6.3.1 OIDFVP-HAIP-GEN-01
- [OpenID4VP] Section 6.1, 8.1

## Profile applicability

None

## EUDI-wallet relevancy

EUDI_generic | EUDI_required

## Technology

Presentation using OpenID4VP

## Preconditions

1. Wallet is set to `default_configuration_4`.
2. Wallet and Verifier are engaged, and a presentation using OpenID4VP has been initiated.
3. Wallet holds two distinct Credentials of the same Credential type, identified by the same SD-JWT VC `vct`.

## Test Scenario

1. The Verifier sends an Authorization Request containing a valid DCQL query with a single Credential Query `id` that matches the held credentials, but completely omits the optional `multiple` parameter from this query.
2. The End-User authorizes the presentation of the requested credential.
3. The Wallet generates and transmits the Authorization Response to the Verifier.

## Expected results

1. The Wallet successfully completes the interaction without throwing an error.
2. In the received Authorization Response, the value associated with the Credential Query `id` within the `vp_token` object is a valid JSON array.
3. This JSON array contains exactly one Presentation (SD-JWT VC token string), proving that the Wallet correctly defaulted `multiple` to `false`.
