# WS_RP_MS_Metadata_067

## Objective

When an SD-JWT VC is presented to a Verifier, if the SD-JWT VC's claim metadata sets the `mandatory` property to `true` for a claim that is not selectively disclosable, verify that the SD-JWT VC presented by the wallet includes that claim.

## References

- [CIR 2024/2982 amended] Article 5(2)
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-GEN-05
- [SD-JWT VC] sections 9 and 9.3
- [RFC9901] section 7.2

## Profile applicability

None

## EUDI-wallet relevancy

EUDI_generic | EUDI_required

## Technology

Credential in SD-JWT VC format

## Preconditions

1. Wallet is set to `default_configuration_1`.
2. Issuer A has issued `default_credential_E` to the wallet. In `default_type_metadata_A`, `mandatory` is set to `true` in the object in `claims` whose `path` addresses `attribute_A`, and `attribute_A` is not selectively disclosable in the SD-JWT VC.

## Test Scenario

1. A Verifier requests a presentation of `default_credential_E`.
2. The payload of the Issuer-signed JWT of the presented SD-JWT VC is decoded.

## Expected results

1. The wallet presents the SD-JWT VC.
2. The payload contains `attribute_A`, with the claim value as issued.
