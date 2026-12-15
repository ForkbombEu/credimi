# WS_RP_IA_MainInteraction_055

## Objective

Verify that the Wallet returns an `invalid_request` Authorization Error Response and sends no `vp_token` if an Authorization Request with `response_mode=direct_post.jwt` contains a `redirect_uri` parameter in addition to the `response_uri`.

## References

- [CIR 2024/2982 amended] Article 3(3), 5(2)
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-REDIRECTS-01
- [OpenID4VP] section 8.2, 8.5
- [HAIP] section 5.1
- [ETSI TS 119 472-2] section 6.4.1 OIDFVP-HAIP-REDIRECTS-01

## Profile applicability

None

## EUDI-wallet relevancy

EUDI_generic | EUDI_required

## Technology

Presentation using OpenID4VP
Presentation via Redirects

## Preconditions

1. Wallet is set to `default_configuration_1`.
2. Wallet holds 'default_credential_A'.
3. Wallet and Verifier are engaged, and a presentation using OpenID4VP has been initiated.

## Test Scenario

1. The Verifier sends an Authorization Request whose signed Request Object, served at the `request_uri`, contains `response_mode=direct_post.jwt`, a valid `response_uri` and a `redirect_uri` parameter, requesting 'default_credential_A'.
2. The Wallet fetches and processes the Request Object.

## Expected results

1. The Wallet fetches the Request Object from the `request_uri`.
2. The Wallet sends an `invalid_request` Authorization Error Response as an HTTP POST to the `response_uri` and does not send a `vp_token`.
