# WS_AP_MS_Metadata_086

## Objective

When a SD-JWT VC credential that supports 'sub' and 'iat' claims is being provisioned, if the 'sub' and 'iat' claims are selectively disclosable, verify that the wallet accepts the SD-JWT VC credential.

## References

- [CIR 2024/2979 amended] Article 8
- [CIR 2024/2979 amended] Annex II EAA-5.1-01, EAA-5.2.5.1-02, EAA-5.2.6-02
- [ETSI TS 119 472-1] clause 5.1 EAA-5.1-01
- [ETSI TS 119 472-1] clause 5.2.5.1 EAA-5.2.5.1-02
- [ETSI TS 119 472-1] clause 5.2.6 EAA-5.2.6-02
- [SD-JWT VC] sections 3.2.2.2 and 3.4
- [RFC9901] sections 7.1 and 7.2

## Profile applicability

None

## EUDI-wallet relevancy

EUDI_generic | EUDI_required

## Technology

Credential in SD-JWT VC format

## Preconditions

1. Wallet is set to `default_configuration_1`.

## Test Scenario

1. Issuer A issues the SD-JWT VC variant of `default_credential_A` to the wallet with a `sub` claim and an `iat` claim, both conveyed in Disclosures instead of in the Issuer-signed JWT payload.

## Expected results

1. The SD-JWT VC is accepted and made available for use.
