# WS_RP_IA_MainInteraction_042

## Objective

Verify that the Wallet omits `vp_token` entries for optional Credential Queries that have no matching Credential, while still returning entries for matched Credential Queries.

## References

- [CIR 2024/2982 amended] Article 5(2)
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-GEN-01
- [OpenID4VP] section 6.2, 8.1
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
3. Wallet holds 'default_credential_B' (matching the mandatory Credential Query) but does NOT hold a Credential matching the optional Credential Query (for 'default_credential_Z').
4. Verifier sent an Authorization Request with a DCQL query containing a Credential Query for 'default_credential_B', a Credential Query for 'default_credential_Z', and a `credential_sets` array with two entries: one whose only option is the Credential Query for 'default_credential_B', and one whose only option is the Credential Query for 'default_credential_Z' and whose `required` member is `false`.
5. End-User authorizes the presentation.
6. Wallet sent an Authorization Response containing a `vp_token` object.

## Test Scenario

1. Verify that the `vp_token` object contains an entry only for the matched Credential Query ('default_credential_B') and contains no key for the optional, unmatched Credential Query ('default_credential_Z').

## Expected results

1. The `vp_token` object contains an entry whose key is the `id` of the Credential Query for 'default_credential_B' and no entry whose key is the `id` of the optional Credential Query for 'default_credential_Z'.
