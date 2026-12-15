# WS_RP_MS_ProtocolMessages_048

## Objective

Verify that when the Request URI response has a Content-Type other than `application/oauth-authz-req+jwt`, the Wallet rejects it as an invalid Request Object and does not proceed.

## References

- [CIR 2024/2982 amended] Article 3(3)
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-REDIRECTS-01
- [ETSI TS 119 472-2] section 6.4.1 OIDFVP-HAIP-REDIRECTS-01
- [HAIP] section 5.1
- [OpenID4VP] sections 5.10.1, 8.5
- [RFC9101] sections 7, 10.4

## Profile applicability

Wallet supports the Request URI Method `post`.

## EUDI-wallet relevancy

EUDI_generic | EUDI_required

## Technology

Presentation using OpenID4VP

## Preconditions

1. Wallet is set to `default_configuration_1`.
2. Wallet and Verifier are engaged, and a presentation using OpenID4VP has been initiated.

## Test Scenario

1. The Verifier sends an Authorization Request with `request_uri_method` = `post`, and the Request URI response is returned with the Content-Type `text/plain`.

## Expected results

1. The Wallet rejects the response as an invalid Request Object and returns an error or discontinues the interaction; no `vp_token` is returned.
