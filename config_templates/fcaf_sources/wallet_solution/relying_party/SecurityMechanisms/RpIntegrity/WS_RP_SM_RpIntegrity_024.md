# WS_RP_SM_RpIntegrity_024

## Objective

Verify that, for signed requests, if the Verifier does not use Client Identifier Prefix `x509_hash`, the Wallet responds with an error (detailed or not) or discontinues the transaction.

## References

- [CIR 2024/2982 amended] Article 3(3)
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-GEN-01
- [ETSI TS 119 472-2] section 6.3.1 OIDFVP-HAIP-GEN-01
- [HAIP] section 5
- [OpenID4VP] sections 5.9.3, 8.5
- [RFC6749] section 4.1.2.1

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

1. The Verifier sends a signed presentation request where the Request Object JWT is cryptographically signed, but the Verifier fails to use the required Client Identifier Prefix `x509_hash`.
2. The Wallet processes the incoming request.

## Expected results

1. The Wallet rejects the request, does not complete the presentation flow, and ensures no presentation data or `vp_token` is transmitted to the Verifier.
2. The Wallet executes one of the following protective actions:
    1. The Wallet returns an Authorization Error Response to the Verifier with the specific error code `invalid_request` (as defined in [OpenID4VP] §8.5 via [RFC6749] §4.1.2.1).
    2. The Wallet returns an error response to the Verifier without providing details.
    3. The Wallet discontinues the interaction entirely (e.g., by closing the communication channel).
