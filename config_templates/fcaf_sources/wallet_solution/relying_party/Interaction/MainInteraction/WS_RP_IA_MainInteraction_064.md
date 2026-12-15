# WS_RP_IA_MainInteraction_064

## Objective

Verify that, in the same-device presentation flow, after sending an Authorization Error Response to the `response_uri`, the Wallet navigates the user agent to the absolute `redirect_uri` returned by the Verifier.

## References

- [CIR 2024/2982 amended] Article 5(1)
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
Encrypted response ('direct_post.jwt')

## Preconditions

1. Wallet is set to `default_configuration_1`.
2. Wallet holds 'default_credential_A'.
3. Wallet and Verifier are engaged in a same-device presentation flow, and a presentation using OpenID4VP has been initiated with `response_mode=direct_post.jwt` and an absolute `response_uri`.

## Test Scenario

1. The tester simulates the End-User declining consent, forcing the Wallet to prepare an Authorization Error Response (`error=access_denied`) for the `response_uri`.
2. The Verifier's Response URI replies with HTTP 200, `Content-Type: application/json`, and a JSON body containing a `redirect_uri`.

## Expected results

1. The Wallet posts the Authorization Error Response to the `response_uri`.
2. The Wallet navigates the user agent to the `redirect_uri` returned by the Verifier.
