# WS_RP_SM_RpIntegrity_CryptographicSignature_007

## Objective

Verify that a Wallet supporting `PS384` validates a Request Object signed with `PS384` and proceeds with the presentation.

## References

- [CIR 2024/2982 amended] Article 3(3)
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-GEN-01
- [ETSI TS 119 472-2] section 6.3.1 OIDFVP-HAIP-GEN-01
- [HAIP] section 7
- [OpenID4VP] section 5.9.3

## Profile applicability

Wallet supports `PS384` (RSASSA-PSS using SHA-384 and MGF1 with SHA-384) for validating signed presentation requests.

## EUDI-wallet relevancy

EUDI_generic | EUDI_optional

## Technology

Presentation using OpenID4VP

## Preconditions

1. Wallet is set to `default_configuration_1`.
2. Wallet and Verifier are engaged, and a presentation using OpenID4VP has been initiated.

## Test Scenario

1. The Verifier sends a signed presentation request for 'default_credential_A' whose Request Object JWT is signed with `PS384`, and the End-User authorizes the presentation.

## Expected results

1. The Wallet validates the `PS384` signature and completes the presentation, returning an Authorization Response containing a `vp_token`.

## Comments

`PS384` is optional: [HAIP] section 7 mandates only `ES256`. A Wallet supporting only `ES256` is out of scope, not a failure.
