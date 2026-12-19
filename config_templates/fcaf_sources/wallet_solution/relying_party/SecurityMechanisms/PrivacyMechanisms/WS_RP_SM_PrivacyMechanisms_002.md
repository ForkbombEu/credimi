# WS_RP_SM_PrivacyMechanisms_002

## Objective

When an SD-JWT VC is issued and presented whose `cnf` claim contains a JWK with an `x5u` parameter, verify that the wallet does not retrieve key material from that URL.

## References

- [CIR 2024/2979 amended] Article 8
- [CIR 2024/2979 amended] Annex II EAA-5.5-03, EAA-5.5-04
- [ETSI TS 119 472-1] clause 5.5 EAA-5.5-03, EAA-5.5-04
- [SD-JWT VC] section 11.3
- [RFC7517] section 4.6

## Profile applicability

None

## EUDI-wallet relevancy

EUDI_generic | EUDI_required

## Technology

Credential in SD-JWT VC format

## Preconditions

1. Wallet is set to `default_configuration_1`.

## Test Scenario

1. Issuer A issues to the wallet the SD-JWT VC variant of `default_credential_A` whose `cnf` claim contains the wallet's public key as a `jwk` member with additional `x5u` and `x5t#S256` parameters, where the `x5u` URL is under the tester's control.
2. A Verifier requests a presentation of that SD-JWT VC, and the user approves it.

## Expected results

1. While the SD-JWT VC is issued, the wallet sends no request to the `x5u` URL.
2. While the SD-JWT VC is presented, the wallet sends no request to the `x5u` URL.

## Comments

This case tests a recommendation: [SD-JWT VC] section 11.3 advises Holders not to follow or resolve remote references for key material in the `cnf` claim, and states that only confirmation methods that do not require remote retrieval of key material SHOULD be supported.
