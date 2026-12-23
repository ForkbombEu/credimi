# WS_AP_MS_Metadata_046

## Objective

When a SD-JWT VC is issued to a wallet including the `svg_templates` rendering method, verify that the wallet will download the SVG template information using SVG template uri information.

## References

- [CIR 2024/2979 amended] Article 8
- [CIR 2024/2979 amended] Annex II EAA-5.2.1.2-01
- [ETSI TS 119 472-1] clause 5.2.1.2 EAA-5.2.1.2-01
- [SD-JWT VC] Section 8.1.2

## Profile applicability

Wallet retrieves SD-JWT VC Type Metadata from the URL in the vct claim.
Wallet supports SVG rendering of SD-JWT VC Type Metadata templates.

## EUDI-wallet relevancy

EUDI_generic | EUDI_optional

## Technology

Credential in SD-JWT VC format

## Preconditions

1. Wallet is set to `default_configuration_1`.

## Test Scenario

1. Issuer A issues `default_credential_E` to the wallet, with a `vct#integrity` claim that matches the served Type Metadata. The Type Metadata endpoint serves `default_type_metadata_A`, with a `rendering` member in its `display` object that uses the method `svg_templates` with one object whose `uri` is an HTTPS URL under the tester's control and that has no `uri#integrity`.
2. View the Credential in the wallet.

## Expected results

1. The wallet sends an HTTP `GET` request to retrieve the Type Metadata from the `vct` URL.
2. The wallet has sent an HTTP `GET` request to the `uri` of the SVG template.
