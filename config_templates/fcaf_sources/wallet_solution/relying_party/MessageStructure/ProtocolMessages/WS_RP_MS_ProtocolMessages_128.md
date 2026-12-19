# WS_RP_MS_ProtocolMessages_128

## Objective

Verify that the Wallet ignores unrecognized parameters in the Verifier's `response_uri` JSON response and follows the `redirect_uri` returned by the Verifier.

## References

- [CIR 2024/2982 amended] Article 5(1)
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-REDIRECTS-01
- [ETSI TS 119 472-2] section 6.4.1 OIDFVP-HAIP-REDIRECTS-01
- [HAIP] section 5.1
- [OpenID4VP] sections 8.2, 8.3.1

## Profile applicability

None

## EUDI-wallet relevancy

EUDI_generic | EUDI_required

## Technology

Presentation using OpenID4VP

## Preconditions

1. Wallet is set to `default_configuration_1`.
2. Wallet and Verifier are engaged, and a presentation using OpenID4VP has been initiated.
3. Wallet holds a credential that satisfies the Verifier's request.

## Test Scenario

1. The Verifier sends an Authorization Request with `response_type=vp_token` and Response Mode `direct_post.jwt` (a `response_uri` is present).
2. After the Wallet POSTs its Authorization Response to the `response_uri`, the Verifier replies with HTTP 200 and a JSON object containing a `redirect_uri` plus an unrecognized parameter.

## Expected results

1. The Wallet submits its Authorization Response to the `response_uri`.
2. The Wallet ignores the unrecognized response parameter and redirects the user agent to the `redirect_uri`.
