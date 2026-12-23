# WS_RP_MS_ProtocolMessages_183

## Objective

Verify that the Wallet rejects a request whose `transaction_data` type has a data element that is unauthorized for the requested mdoc Credential.

## References

- [CIR 2024/2982 amended] Article 3(3), 5(2)
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-GEN-04
- [OpenID4VP] sections 5.1, 8.4, 8.5
- [OpenID4VP] Appendix B.2.1

## Profile applicability

Wallet supports the `transaction_data` request parameter.

## EUDI-wallet relevancy

EUDI_generic | EUDI_required

## Technology

Presentation using OpenID4VP
Credential in mdoc format

## Preconditions

1. Wallet is set to `default_configuration_1`.
2. Wallet holds 'default_credential_A' in mdoc format.
3. Wallet and Verifier are engaged, and a presentation using OpenID4VP has been initiated.

## Test Scenario

1. The Verifier sends an Authorization Request requesting 'default_credential_A' in mdoc format, containing a `transaction_data` object of a type that the Wallet supports according to the information provided with its ICS, whose `credential_ids` reference that Credential Query and whose data element is not authorized in the `KeyAuthorizations` of the Mobile Security Object of the Credential.

## Expected results

1. The Wallet rejects the request with an `invalid_transaction_data` error and does not initiate the presentation flow.
