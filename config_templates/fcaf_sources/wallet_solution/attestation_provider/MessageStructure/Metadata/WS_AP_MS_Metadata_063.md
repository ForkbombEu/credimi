# WS_AP_MS_Metadata_063

## Objective

When a wallet is displaying a SD-JWT VC that includes a 'SVG_templates' property including `contrast` properties for normal and high, verify it will display the SVG template of the appropriate contrast for the users display settings.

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

2. `default_credential_E`, with a `vct#integrity` claim that matches its Type Metadata, is provisioned into the wallet. Its Type Metadata is `default_type_metadata_A` with a `rendering` member in its `display` object that uses the method `svg_templates` with 2 objects with different templates and properties for the contrast of normal and high, each with a `uri#integrity` that matches the served template, for example:
```json
...
"svg_templates": [
    {
        "uri": "https://betelgeuse.example.com/public/credential-english-normal-contrast.svg",
        "uri#integrity": "sha256-I4JcBGO7UfrkOBrsV7ytNJAfGuKLQh+e+Z31mc7iAb4=",
        "properties": {
            "contrast": "normal"
        }
    },
    {
        "uri": "https://betelgeuse.example.com/public/credential-english-high-contrast.svg",
        "uri#integrity": "sha256-4sBT7mMLylHLWrrS/qQ8aHpRAxoraWVmWX6eUVMlrrA=",
        "properties": {
            "contrast": "high"
        }
    }
]
...
```

3. The wallet is initially setup with a normal contrast display option

## Test Scenario

1. View the SD-JWT VC credential
2. Wallet contrast display option changed to high
3. View the SD-JWT VC credential

## Expected results

1. The credential is displayed using the SVG template appropriate for a normal contrast display setting
2. This is the case.
3. The credential is displayed using the SVG template appropriate for a high contrast setting

## Comments

TODO: This test requires a visual manual check and should be included in the test book (https://github.com/eu-digital-identity-wallet/eudi-doc-functional-conformance-assessment/issues/97).
