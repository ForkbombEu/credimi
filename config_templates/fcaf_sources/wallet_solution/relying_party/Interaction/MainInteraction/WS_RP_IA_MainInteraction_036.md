# WS_RP_IA_MainInteraction_036

## Objective

Test that the `vp_token` parameter returned by the Wallet must be a JSON-encoded object.

## References

- [CIR 2024/2982 amended] Article 5(2)
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-GEN-01
- [ETSI TS 119 472-2] section 6.3.1 OIDFVP-HAIP-GEN-01
- [OpenID4VP] section 8.1, 8.3
- [HAIP] section 5

## Profile applicability

None

## EUDI-wallet relevancy

EUDI_generic | EUDI_required

## Technology

Presentation using OpenID4VP

## Preconditions

1. Wallet is set to `default_configuration_1`.

## Test Scenario

1. Verifier sends an Authorization Request with a valid DCQL query for 'default_credential_A', and the End-User authorizes the presentation.

## Expected results

1. The Authorization Response contains a `vp_token` parameter that is a well-formed JSON object:
    1. each entry in the object has a key that is a string,
    2. each entry in the object has a value that is an array.
