# WS_AP_MS_CredentialFormats_002d

## Objective

When processing an issued SD-JWT VC, verify that the wallet accepts the SD-JWT VC if its `_sd` claim contains a digest for which no Disclosure is provided.

## References

- [CIR 2024/2979 amended] Article 8
- [CIR 2024/2979 amended] Annex II EAA-5.1-01, EAA-5.4.1.1-01, EAA-5.4.1.4-01
- [ETSI TS 119 472-1] clause 5.1 EAA-5.1-01
- [ETSI TS 119 472-1] clause 5.4.1.1 EAA-5.4.1.1-01
- [ETSI TS 119 472-1] clause 5.4.1.4 EAA-5.4.1.4-01
- [SD-JWT VC] Section 3.4
- [RFC9901] Section 4.2.5, Section 7.1

## Profile applicability

None

## EUDI-wallet relevancy

EUDI_generic | EUDI_required

## Technology

Credential in SD-JWT VC format

## Preconditions

1. Wallet is set to `default_configuration_1`.

## Test Scenario

1. Issue an SD-JWT VC to the wallet whose issuer-signed JWT contains an `_sd` claim with the digests of the Disclosures that are provided and at least one further digest for which no Disclosure is provided.

## Expected results

1. The SD-JWT VC is accepted and is made available for use.
