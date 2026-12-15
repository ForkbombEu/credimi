# WS_AP_MS_Metadata_036

## Objective

When processing a simple rendering `background_image` 'uri' claim that is accompanied by a 'uri#integrity' claim, verify that if the wallet is able to validate the integrity claim, the processing of the SD-JWT-VC completes without an integrity failure.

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

1. Issuer A issues `default_credential_E` to the wallet, with a `vct#integrity` claim that matches the served Type Metadata. The Type Metadata endpoint serves `default_type_metadata_A`, with a `rendering` member in its `display` object that uses the method `simple` and contains a `background_image` whose `uri` is an HTTPS URL under the tester's control and whose `uri#integrity` matches the image served there.
2. View the Credential in the wallet.

## Expected results

1. The wallet sends an HTTP `GET` request to retrieve the Type Metadata from the `vct` URL, and the SD-JWT VC is accepted and made available for use.
2. The wallet has sent an HTTP `GET` request to the `uri` of the background image.
