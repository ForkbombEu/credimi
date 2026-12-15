# WS_RP_MS_ProtocolMessages_046

## Objective

Verify that when the Wallet includes a `wallet_nonce` in its POST to the `request_uri` endpoint and the returned Request Object carries a different or missing `wallet_nonce` claim, the Wallet terminates request processing.

## References

- [CIR 2024/2982 amended] Article 3(3)
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-REDIRECTS-01
- [ETSI TS 119 472-2] section 6.4.1 OIDFVP-HAIP-REDIRECTS-01
- [HAIP] section 5.1
- [OpenID4VP] sections 5.10, 5.10.1

## Profile applicability

Wallet supports the Request URI Method `post`.
Wallet includes a `wallet_nonce` in its request to the Request URI endpoint.

## EUDI-wallet relevancy

EUDI_generic | EUDI_required

## Technology

Presentation using OpenID4VP

## Preconditions

1. Wallet is set to `default_configuration_1`.
2. Wallet and Verifier are engaged, and a presentation using OpenID4VP has been initiated.

## Test Scenario

1. The Verifier sends an Authorization Request with `request_uri_method` = `post`, and returns a signed Request Object whose `wallet_nonce` claim differs from the `wallet_nonce` value the Wallet sent in its POST request.
2. In a new presentation, the Verifier sends an Authorization Request with `request_uri_method` = `post`, and returns a signed Request Object without a `wallet_nonce` claim.

## Expected results

1. The Wallet terminates request processing and does not initiate the presentation flow; no `vp_token` is returned and no response is sent to the Verifier.
2. The Wallet terminates request processing and does not initiate the presentation flow; no `vp_token` is returned and no response is sent to the Verifier.

## Comments

That a Wallet that terminates request processing returns no response to the Verifier, also no error response, is stated in OpenID4VP 1.1 (Editor's draft), section 5.10.1.
