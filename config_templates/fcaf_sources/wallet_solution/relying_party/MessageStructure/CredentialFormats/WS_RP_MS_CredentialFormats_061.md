# WS_RP_MS_CredentialFormats_061

## Objective

Verify that when at least one element of a Credential Query's `vct_values` is not a valid type identifier as defined by SD-JWT VC, the Wallet rejects the request.

## References

- [CIR 2024/2982 amended] Article 3(3)
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-GEN-05
- [OpenID4VP] sections 6.1, 8.5
- [OpenID4VP] Appendix B.3.5
- [SD-JWT VC] section 3.2.2.1
- [RFC6749] sections 4.1.1, 4.1.2.1

## Profile applicability

None

## EUDI-wallet relevancy

EUDI_generic | EUDI_required

## Technology

Credential in SD-JWT VC format

## Preconditions

1. Wallet is set to `default_configuration_1`.
2. Wallet and Verifier are engaged, and a presentation using OpenID4VP has been initiated.
3. Wallet holds an SD-JWT VC Credential ('default_credential_A').

## Test Scenario

1. Verifier sends an Authorization Request with a DCQL Credential Query with the `format` `dc+sd-jwt`, whose `meta.vct_values` array contains exactly one element, and that element is not a string (for example the number `1`), so it is not a valid type identifier as defined by SD-JWT VC.

## Expected results

1. The Wallet rejects the request and returns an error (e.g. `invalid_request`) or discontinues the interaction; no Credential is presented.
