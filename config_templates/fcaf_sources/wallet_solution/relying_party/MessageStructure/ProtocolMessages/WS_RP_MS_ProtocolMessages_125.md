# WS_RP_MS_ProtocolMessages_125

## Objective

Verify that, in the same-device presentation flow, if the Verifier answers the Wallet's Authorization Response with an HTTP 200 whose body is not valid JSON, the Wallet does not navigate the user agent to a Verifier frontend and either shows an error to the End-User or discontinues the transaction.

## References

- [CIR 2024/2982 amended] Article 5(1)
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-REDIRECTS-01
- [ETSI TS 119 472-2] section 6.4.1 OIDFVP-HAIP-REDIRECTS-01
- [HAIP] section 5.1
- [OpenID4VP] section 8.2

## Profile applicability

None

## EUDI-wallet relevancy

EUDI_generic | EUDI_required

## Technology

Presentation using OpenID4VP

## Preconditions

1. Wallet is set to `default_configuration_1`.
2. Wallet and Verifier are engaged in a same-device presentation flow, and a presentation using OpenID4VP has been initiated.
3. Wallet holds a credential that satisfies the Verifier's request.

## Test Scenario

1. The Verifier sends an Authorization Request with `response_mode=direct_post.jwt`.
2. After the Wallet POSTs its Authorization Response to the `response_uri`, the Verifier replies with HTTP 200 and a non-JSON (plain text) body.

## Expected results

1. The Wallet submits its Authorization Response to the Verifier's `response_uri`.
2. The Wallet does not navigate the user agent to a Verifier frontend and either:
    - (a) shows an error to the End-User, or
    - (b) discontinues the interaction.
