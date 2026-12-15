# WS_RP_IA_Supportive_007

## Objective

Verify that, in the presentation flow via Redirects, if Verifier sends a Signed Authorization Request, but it does not use a JWT-Secured Authorization Request (JAR) [RFC9101] with the `request_uri` parameter, the Wallet responds with an error (detailed or not) or discontinues the transaction.

## References

- [CIR 2024/2982 amended] Article 3(3)
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-REDIRECTS-01
- [ETSI TS 119 472-2] section 6.4.1 OIDFVP-HAIP-REDIRECTS-01
- [HAIP] section 5.1
- [OpenID4VP] sections 8.2, 8.5
- [RFC9101] section 5
- [RFC6749] section 4.1.2.1

## Profile applicability

None

## EUDI-wallet relevancy

EUDI_generic | EUDI_required

## Technology

Presentation using OpenID4VP
Presentation via Redirects

## Preconditions

1. Wallet is set to `default_configuration_1`.
2. Wallet and Verifier are engaged via the Redirects (same-device) flow, and a presentation interaction has been initiated.

## Test Scenario

1. In the presentation flow via Redirects, the Verifier sends a Signed Authorization Request but transmits the Request Object direct `by value` rather than utilizing a JWT-Secured Authorization Request (JAR) via a compliant `request_uri` parameter.
2. The Wallet processes the incoming request.

## Expected results

1. The Wallet rejects the request, does not complete the presentation flow, and ensures no presentation data or `vp_token` is transmitted to the Verifier.
2. The Wallet executes one of the following protective actions:
    1. The Wallet returns an Authorization Error Response to the Verifier with the specific error code `invalid_request` (as defined in [OpenID4VP] §8.5 via [RFC6749] §4.1.2.1).
    2. The Wallet returns an error response to the Verifier without providing details.
    3. The Wallet discontinues the interaction entirely (e.g., by closing the communication channel).
