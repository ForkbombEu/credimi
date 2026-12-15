# WS_AP_MS_Metadata_037

## Objective

When processing a simple rendering `background_image` `uri` property that is accompanied by a `uri#integrity` property, verify that if the wallet is not able to validate the integrity value, the wallet does not display the background image.

## References

- [CIR 2024/2979 amended] Article 8
- [CIR 2024/2979 amended] Annex II EAA-5.2.1.2-01
- [ETSI TS 119 472-1] clause 5.2.1.2 EAA-5.2.1.2-01
- [SD-JWT VC] Sections 7 and 8.1.1.2

## Profile applicability

Wallet retrieves SD-JWT VC Type Metadata from the URL in the vct claim.
Wallet displays SD-JWT VCs with the display metadata of SD-JWT VC Type Metadata.

## EUDI-wallet relevancy

EUDI_generic | EUDI_optional

## Technology

Credential in SD-JWT VC format

## Preconditions

1. Wallet is set to `default_configuration_1`.

## Test Scenario

1. Issuer A issues `default_credential_E` to the wallet, with a `vct#integrity` claim that matches the served Type Metadata. The Type Metadata endpoint serves `default_type_metadata_A`, with a `rendering` member in its `display` object that uses the method `simple` and contains a `background_image` whose `uri` is an HTTPS URL under the tester's control and whose `uri#integrity` has a digest that is not the digest of the image served there.
2. View the Credential in the wallet.

## Expected results

1. The wallet sends an HTTP `GET` request to retrieve the Type Metadata from the `vct` URL.
2. The wallet has sent an HTTP `GET` request to the `uri` of the background image and does not display the background image.

## Comments

TODO: This test requires a visual manual check and should be included in the test book (https://github.com/eu-digital-identity-wallet/eudi-doc-functional-conformance-assessment/issues/97).

That a referenced document whose integrity check fails is rejected and not processed further is stated in SD-JWT VC draft-27, section 6. The pinned draft-13, section 7, requires the check and states no consequence. No text requires the wallet to reject the SD-JWT VC in this situation, so this test case does not assert whether the SD-JWT VC is accepted; a wallet that did not store the Credential does not display the background image either.
