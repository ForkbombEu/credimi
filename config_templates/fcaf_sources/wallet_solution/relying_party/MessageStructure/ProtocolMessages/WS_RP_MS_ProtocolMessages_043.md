# WS_RP_MS_ProtocolMessages_043

## Objective

Verify that when the Verifier's `request_uri` endpoint is only reachable over plain HTTP (not HTTPS), the Wallet does not retrieve or accept the Request Object and returns an error or discontinues the interaction.

## References

- [CIR 2024/2982 amended] Article 3(3)
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-REDIRECTS-01
- [ETSI TS 119 472-2] section 6.4.1 OIDFVP-HAIP-REDIRECTS-01
- [HAIP] section 5.1
- [OpenID4VP] sections 5.10, 8.5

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

1. The Verifier sends an Authorization Request containing a `request_uri` that uses the `http://` scheme (not `https://`) with `request_uri_method` = `post`.

## Expected results

1. The Wallet does not proceed with the presentation flow and returns an error (e.g. `invalid_request`) or discontinues the interaction; no `vp_token` is returned.
