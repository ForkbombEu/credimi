# WS_RP_IA_MainInteraction_041

## Objective

Verify that when a Credential Query sets `multiple` to `false`, the corresponding `vp_token` array contains exactly one Presentation even if multiple held Credentials match.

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

1. Wallet is set to `default_configuration_4`.
2. Wallet and Verifier are engaged, and a presentation using OpenID4VP has been initiated.
3. Wallet holds at least two distinct Credentials ('default_credential_A' and 'default_credential_G') that both satisfy the same Credential Query.
4. Verifier sent an Authorization Request with a valid DCQL query whose Credential Query has `multiple` explicitly set to `false` and that is satisfied by more than one held Credential.
5. End-User authorizes the presentation.
6. Wallet sent an Authorization Response containing a valid `vp_token` object.

## Test Scenario

1. Verify the array associated with that Credential Query `id` in the `vp_token` object.

## Expected results

1. The array associated with the Credential Query `id` in the `vp_token` object is a valid JSON array and contains exactly one presentation.
