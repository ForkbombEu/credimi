# WS_AP_MS_Metadata_058

## Objective

When a wallet is displaying a credential, verify that the wallet uses the 'properties' of SVG template properties of the SD-JWT-VC to find the best SVG template available for display to the user based on the display properties (landscape/portrait) and user preferences (color scheme, contrast).

## References

- [CIR 2024/2979 amended] Article 8
- [CIR 2024/2979 amended] Annex II EAA-5.2.1.2-01
- [ETSI TS 119 472-1] clause 5.2.1.2 EAA-5.2.1.2-01
- [SD-JWT VC] Sections 8.1.2 and 8.1.2.1

## Profile applicability

Wallet retrieves SD-JWT VC Type Metadata from the URL in the vct claim.
Wallet supports SVG rendering of SD-JWT VC Type Metadata templates.

## EUDI-wallet relevancy

EUDI_generic | EUDI_optional

## Technology

Credential in SD-JWT VC format

## Preconditions

1. Wallet is set to `default_configuration_1`.

2. `default_credential_E`, with a `vct#integrity` claim that matches its Type Metadata, is provisioned into the wallet. Its Type Metadata is `default_type_metadata_A` with a `rendering` member in its `display` object that uses the method `svg_templates` with eight objects, each with the `uri` of a different SVG template and the following properties specified:
    1. properties: `orientation` landscape, `color_scheme` dark, `contrast` high
    2. properties: `orientation` landscape, `color_scheme` dark, `contrast` normal
    3. properties: `orientation` landscape, `color_scheme` light, `contrast` high
    4. properties: `orientation` landscape, `color_scheme` light, `contrast` normal
    5. properties: `orientation` portrait, `color_scheme` dark, `contrast` high
    6. properties: `orientation` portrait, `color_scheme` dark, `contrast` normal
    7. properties: `orientation` portrait, `color_scheme` light, `contrast` high
    8. properties: `orientation` portrait, `color_scheme` light, `contrast` normal

3. The wallet is initially setup in the landscape orientation, with dark color scheme and high contrast display settings

## Test Scenario

1. The SD-JWT VC credential is viewed in the wallet.
2. The Wallet display is changed to landscape orientation, dark color scheme and normal contrast
3. The Wallet display is changed to landscape orientation, light color scheme and high contrast
4. The Wallet display is changed to landscape orientation, light color scheme and normal contrast
5. The Wallet display is changed to portrait orientation, dark color scheme and high contrast
6. The Wallet display is changed to portrait orientation, dark color scheme and normal contrast
7. The Wallet display is changed to portrait orientation, light color scheme and high contrast
8. The Wallet display is changed to portrait orientation, light color scheme and normal contrast

## Expected results

1. The SD-JWT VC credential is displayed using the SVG template appropriate for a landscape orientation, with dark color scheme and high contrast
2. The SD-JWT VC credential is displayed using the SVG template appropriate for a landscape orientation, with dark color scheme and normal contrast
3. The SD-JWT VC credential is displayed using the SVG template appropriate for a landscape orientation, with light color scheme and high contrast
4. The SD-JWT VC credential is displayed using the SVG template appropriate for a landscape orientation, with light color scheme and normal contrast
5. The SD-JWT VC credential is displayed using the SVG template appropriate for a portrait orientation, with dark color scheme and high contrast
6. The SD-JWT VC credential is displayed using the SVG template appropriate for a portrait orientation, with dark color scheme and normal contrast
7. The SD-JWT VC credential is displayed using the SVG template appropriate for a portrait orientation, with light color scheme and high contrast
8. The SD-JWT VC credential is displayed using the SVG template appropriate for a portrait orientation, with light color scheme and normal contrast

## Comments

TODO: This test requires a visual manual check and should be included in the test book (https://github.com/eu-digital-identity-wallet/eudi-doc-functional-conformance-assessment/issues/97).
