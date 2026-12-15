# WS_AP_MS_Metadata_065a

## Objective

When a wallet is displaying a SD-JWT VC credential, if the SVG template used includes placeholders, verify that the wallet preprocess the SVG template by replacing the placeholders with properly escaped values of the claims in the credential.

## References

- [CIR 2024/2979 amended] Article 8
- [CIR 2024/2979 amended] Annex II EAA-5.2.1.2-01
- [ETSI TS 119 472-1] clause 5.2.1.2 EAA-5.2.1.2-01
- [SD-JWT VC] Section 8.1.2.2

## Profile applicability

Wallet retrieves SD-JWT VC Type Metadata from the URL in the vct claim.
Wallet supports SVG rendering of SD-JWT VC Type Metadata templates.

## EUDI-wallet relevancy

EUDI_generic | EUDI_optional

## Technology

Credential in SD-JWT VC format

## Preconditions

1. Wallet is set to `default_configuration_1`.

2. `default_credential_E`, with a `vct#integrity` claim that matches its Type Metadata, is provisioned into the wallet. Its `attribute_B` has the value `John <"Mad Dog"> Smith, 1&2 Bart's Avenue`. Its Type Metadata is `default_type_metadata_A` in which the objects in `claims` for `attribute_A`, `attribute_B` and `attribute_C` have the `svg_id` `attribute_a`, `attribute_b` and `attribute_c`, with a `rendering` member in its `display` object that uses the method `svg_templates` with one object whose `uri` is an HTTPS URL under the tester's control.

3. The SVG template served at that `uri` is:

```
<svg xmlns="http://www.w3.org/2000/svg" width="300" height="600">
  <text x="10" y="20">Attribute A: {{attribute_a}}</text>
  <text x="10" y="40">Attribute B: {{attribute_b}}</text>
  <text x="10" y="60">Attribute C: {{attribute_c}}</text>
</svg>
```

## Test Scenario

1. The credential is viewed

## Expected results

1. The credential is displayed with the SVG template and shows the value of `attribute_B` as the text `John <"Mad Dog"> Smith, 1&2 Bart's Avenue`, with the characters `<`, `>`, `"`, `&` and `'` as in the value. The other lines of the template are displayed as in `WS_AP_MS_Metadata_065`.

## Comments

TODO: This test requires a visual manual check and should be included in the test book (https://github.com/eu-digital-identity-wallet/eudi-doc-functional-conformance-assessment/issues/97).
