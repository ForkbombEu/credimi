# WS_RP_IA_MainInteraction_053

## Objective

Verify that the Wallet rejects an Authorization Request that uses `response_mode=direct_post.jwt` but omits the required `response_uri` parameter.

## References

- [CIR 2024/2982 amended] Article 3(3), 5(2)
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-REDIRECTS-01
- [ETSI TS 119 472-2] section 6.4.1 OIDFVP-HAIP-REDIRECTS-01
- [OpenID4VP] Sections 8.2, 8.3.1, 8.5
- [HAIP] section 5.1
- [RFC6749] section 4.1.2.1

## Profile applicability

None

## EUDI-wallet relevancy

EUDI_generic | EUDI_required

## Technology

Presentation using OpenID4VP
Presentation via Redirects

## Preconditions

1. Wallet is set to `default_configuration_1`.
2. Wallet and Verifier are engaged, and a presentation using OpenID4VP has been initiated.

## Test Scenario

1. The Verifier sends an Authorization Request with `response_mode=direct_post.jwt` and no `response_uri` parameter.

## Expected results

1. The Wallet does not send an Authorization Response containing a `vp_token`; it returns an error (e.g. `invalid_request`) or discontinues the interaction.
