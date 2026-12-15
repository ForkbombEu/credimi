# WS_RP_UC_Presentation_006

## Objective

When an SD-JWT VC contains claim values with overly long text and with special characters, verify that the wallet displays the values properly escaped and that the display of the user interface elements is not distorted.

## References

- [CIR 2024/2979 amended] Article 8
- [CIR 2024/2979 amended] Annex II EAA-5.1-01
- [ETSI TS 119 472-1] clause 5.1 EAA-5.1-01
- [SD-JWT VC] section 10.5

## Profile applicability

None

## EUDI-wallet relevancy

EUDI_generic | EUDI_required

## Technology

Credential in SD-JWT VC format

## Preconditions

1. Wallet is set to `default_configuration_1`.
2. The wallet holds the SD-JWT VC variant of `default_credential_A` with two additional claims: one whose value is a text far longer than the display area, for example 10000 characters without a space, and one whose value contains the characters `&`, `"`, `'`, `<` and `>` and non-printable characters.

## Test Scenario

1. The wallet displays the SD-JWT VC with the two additional claims to the user.

## Expected results

1. The SD-JWT VC is displayed with the following characteristics:
    1. The characters `&`, `"`, `'`, `<` and `>` appear as literal characters and are not interpreted as markup.
    2. The long text does not distort the user interface: no element is hidden, overlapped or moved out of view.

## Comments

TODO: This test requires a visual manual check and should be included in the test book (https://github.com/eu-digital-identity-wallet/eudi-doc-functional-conformance-assessment/issues/97).
