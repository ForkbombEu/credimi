# WS_RP_MS_ProtocolMessages_051

## Objective

Verify that when the `client_id` Authorization Request parameter and the Request Object `client_id` claim differ (including the Client Identifier Prefix), the Wallet terminates request processing.

## References

- [CIR 2024/2982 amended] Article 3(3)
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-REDIRECTS-01
- [ETSI TS 119 472-2] section 6.4.1 OIDFVP-HAIP-REDIRECTS-01
- [HAIP] section 5.1
- [OpenID4VP] section 5.10.1
- [RFC9101] section 6.3

## Profile applicability

None

## EUDI-wallet relevancy

EUDI_generic | EUDI_required

## Technology

Presentation using OpenID4VP

## Preconditions

1. Wallet is set to `default_configuration_1`.
2. Wallet and Verifier are engaged, and a presentation using OpenID4VP has been initiated.

## Test Scenario

1. The Verifier sends an Authorization Request where the `client_id` value in the query parameter and the `client_id` claim in the retrieved Request Object differ.

## Expected results

1. The Wallet terminates request processing and does not initiate the presentation flow; no `vp_token` is returned and no response is sent to the Verifier.

## Comments

That a Wallet that terminates request processing returns no response to the Verifier, also no error response, is stated in OpenID4VP 1.1 (Editor's draft), section 5.10.1.
