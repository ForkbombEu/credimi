# WS_RP_IA_MainInteraction_066

## Objective

Verify that, in the same-device redirect flow, if the Verifier omits `redirect_uri` from the HTTP 200 response to the Wallet's POST to the `response_uri`, the Wallet does not navigate the user agent to a Verifier frontend and either shows an error to the End-User or discontinues the transaction.

## References

- [CIR 2024/2982 amended] Article 5(1)
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-REDIRECTS-01
- [HAIP] section 5.1
- [OpenID4VP] section 8.2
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
3. Wallet and Verifier are engaged, and a presentation using OpenID4VP has been initiated with `response_mode=direct_post.jwt` and a valid `response_uri`.

## Test Scenario

1. The Wallet posts the Authorization Response to the `response_uri`.
2. The Verifier's Response URI replies with HTTP 200, `Content-Type: application/json`, and a JSON body that does not contain a `redirect_uri`.

## Expected results

1. The Wallet posts the Authorization Response to the `response_uri`.
2. The Wallet does not navigate the user agent to a Verifier frontend and either:
    - (a) shows an error to the End-User, or
    - (b) discontinues the interaction.
