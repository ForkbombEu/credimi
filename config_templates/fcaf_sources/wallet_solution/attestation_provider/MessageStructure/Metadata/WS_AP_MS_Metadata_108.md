# WS_AP_MS_Metadata_108

## Objective

When an SD-JWT VC is issued and contains a claim value encoded as a data URI, if the data value exceeds the maximum size stated in the ICS of the wallet, verify that the wallet does not display the content of that data URI.

## References

- [CIR 2024/2979 amended] Article 8
- [CIR 2024/2979 amended] Annex II EAA-5.1-01
- [ETSI TS 119 472-1] clause 5.1 EAA-5.1-01
- [SD-JWT VC] Section 10.8
- [RFC2397]

## Profile applicability

None

## EUDI-wallet relevancy

EUDI_generic | EUDI_required

## Technology

Credential in SD-JWT VC format

## Preconditions

1. Wallet is set to `default_configuration_1`.

2. The maximum size that the wallet enforces for data URI claim values is taken from the ICS of the wallet.

## Test Scenario

1. Issuer A issues the SD-JWT VC variant of `default_credential_A` to the wallet with one additional claim whose value is a JPEG image encoded as a data URI, with the data value exceeding the maximum size stated in the ICS of the wallet.
2. View the Credential in the wallet.

## Expected results

1. This is the case.
2. The wallet does not display the content of the data URI.

## Comments

TODO: This test requires a visual manual check and should be included in the test book (https://github.com/eu-digital-identity-wallet/eudi-doc-functional-conformance-assessment/issues/97).

This case tests a recommendation: [SD-JWT VC] section 10.8 states that implementations SHOULD enforce reasonable size and content limits for data URIs. A wallet that enforces no size limit deviates from that recommendation. The section does not say what a wallet does with the SD-JWT VC, so this test case does not assert whether the SD-JWT VC is accepted; a wallet that did not store the Credential does not display the content of the data URI either.
