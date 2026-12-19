# WS_RP_SM_PrivacyMechanisms_001

## Objective

Before an SD-JWT VC is presented to a Verifier, verify that the user is informed that, besides the requested claims, the `vct` information is shared with the Verifier.

## References

- [CIR 2024/2982 amended] Article 3(6)
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-GEN-05
- [SD-JWT VC] section 11.2

## Profile applicability

None

## EUDI-wallet relevancy

EUDI_generic | EUDI_required

## Technology

Credential in SD-JWT VC format

## Preconditions

1. Wallet is set to `default_configuration_1`.

## Test Scenario

1. A Verifier requests a presentation of one selectively disclosable claim of `default_credential_A` in SD-JWT VC format.
2. The user approves the presentation.

## Expected results

1. Before the user approves, the wallet informs the user that, besides the requested claim, the `vct` information is shared with the Verifier.
2. The wallet presents the SD-JWT VC to the Verifier.

## Comments

[SD-JWT VC] section 11.2 states this as a privacy consideration: Holders have to be informed that the `vct` information is shared with the Verifier. This case requires a visual check by the tester.
