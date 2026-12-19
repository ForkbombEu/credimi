# WS_RP_SM_RpIntegrity_025

## Objective

Verify that if X.509 certificate of the trust anchor is included in the `x5c` JOSE header of the signed request, the Wallet responds with an error (detailed or not) or discontinues the transaction.

## References

- [CIR 2024/2982 amended] Article 3(1), 3(3)
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-GEN-01
- [ETSI TS 119 472-2] section 6.3.1 OIDFVP-HAIP-GEN-01
- [HAIP] section 5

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

1. The Verifier sends a cryptographically signed presentation request and improperly includes the X.509 certificate of the trust anchor (Root CA) directly within the `x5c` JOSE header of the signed request.
2. The Wallet processes the incoming request.

## Expected results

1. The Wallet rejects the request, does not complete the presentation flow, and ensures no presentation data or `vp_token` is transmitted to the Verifier.
2. The Wallet executes one of the following protective actions:
    1. The Wallet returns an error response with details to the Verifier.
    2. The Wallet returns an error response to the Verifier without providing details.
    3. The Wallet discontinues the interaction entirely (e.g., by closing the communication channel).
