# WS_RP_MS_CredentialFormats_004

## Objective

When presenting an SD-JWT VC that contains a public claim, verify that the presentation includes the public claim that the Verifier requests.

## References

- [CIR 2024/2982 amended] Article 5(2)
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-GEN-05
- [OpenID4VP] sections 6.4.1 and 7.1
- [SD-JWT VC] section 3.2.2.3
- [RFC7519] section 4.2

## Profile applicability

None

## EUDI-wallet relevancy

EUDI_generic | EUDI_required

## Technology

Credential in SD-JWT VC format

## Preconditions

1. Wallet is set to `default_configuration_1`.
2. The wallet holds the SD-JWT VC variant of `default_credential_A` with one additional selectively disclosable public claim whose name is a collision-resistant name, for example a URI under the tester's control.

## Test Scenario

1. A Verifier sends a request with a valid DCQL query, with a `credentials` property that is an array containing one object with the following properties:
    1. the `format` property with the value `dc+sd-jwt`.
    2. the `claims` property, as an array with one object containing a `path` property with as value an array containing one element that is a string, with the name of the public claim.
    3. the `meta` property, containing a `vct_values` property with as value an array containing one element that is a string with the verifiable credential type of the SD-JWT VC.
2. Verify the received presentation.

## Expected results

1. The wallet responds with a presentation of the SD-JWT VC.
2. The presentation has the following characteristics:
    1. The presentation contains the Disclosure of the public claim, with the claim name and the claim value as issued.
    2. The presentation does not contain any other Disclosure.
