# WS_RP_MS_ProtocolMessages_124

## Objective

Verify that the Wallet ignores unrecognized parameters in the Authorization Request and still returns a valid Authorization Response, when the Response Mode is `direct_post.jwt`.

## References

- [CIR 2024/2982 amended] Article 3(3), 5(2)
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-GEN-01
- [ETSI TS 119 472-2] section 6.3.1 OIDFVP-HAIP-GEN-01
- [HAIP] section 5
- [OpenID4VP] sections 5, 8.2, 8.3.1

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

1. The Verifier sends an Authorization Request with `response_mode=direct_post.jwt` that includes an additional, unrecognized parameter.

## Expected results

1. The Wallet ignores the unrecognized parameter and returns a valid Authorization Response (an encrypted `response`) to the Verifier's `response_uri`.
