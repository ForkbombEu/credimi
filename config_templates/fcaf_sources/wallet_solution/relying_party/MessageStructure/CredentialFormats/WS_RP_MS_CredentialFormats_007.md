# WS_RP_MS_CredentialFormats_007

## Objective

When presenting an SD-JWT VC that contains no selectively disclosable claims, verify that the presented SD-JWT VC does not contain a `_sd` claim and does not include any Disclosures.

## References

- [CIR 2024/2982 amended] Article 5(2)
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-GEN-05
- [SD-JWT VC] sections 3.2 and 3.2.2.4
- [RFC9901] section 4

## Profile applicability

None

## EUDI-wallet relevancy

EUDI_generic | EUDI_required

## Technology

Credential in SD-JWT VC format

## Preconditions

1. Wallet is set to `default_configuration_1`.
2. The wallet holds the SD-JWT VC variant of `default_credential_A` in which no claim is selectively disclosable.

## Test Scenario

1. A Verifier sends a request with a valid DCQL query, with a `credentials` property that is an array containing one object with the following properties:
    1. the `format` property with the value `dc+sd-jwt`.
    2. the `meta` property, containing a `vct_values` property with as value an array containing one element that is a string with the verifiable credential type of the SD-JWT VC.
2. Verify the received presentation.

## Expected results

1. The wallet responds with a presentation of the SD-JWT VC.
2. The presentation has the following characteristics:
    1. The payload of the Issuer-signed JWT does not contain a `_sd` claim.
    2. The presentation does not contain any Disclosure.
