# WS_RP_MS_ProtocolMessages_155

## Objective

Verify that the Wallet returns an `invalid_transaction_data` error when an object in the `transaction_data` structure contains a field of the wrong type for its transaction data type.

## References

- [CIR 2024/2982 amended] Article 3(3), 5(2)
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-GEN-01
- [ETSI TS 119 472-2] section 6.3.1 OIDFVP-HAIP-GEN-01
- [OpenID4VP] sections 5.1, 8.4, 8.5
- [OpenID4VP] Appendix B

## Profile applicability

Wallet supports the `transaction_data` request parameter.

## EUDI-wallet relevancy

EUDI_generic | EUDI_required

## Technology

Presentation using OpenID4VP

## Preconditions

1. Wallet is set to `default_configuration_1`.
2. Wallet and Verifier are engaged, and a presentation using OpenID4VP has been initiated.
3. Wallet holds a credential that satisfies the Verifier's request.

## Test Scenario

1. The Verifier sends an Authorization Request including a `transaction_data` array where one object uses a type that the Wallet supports according to the information provided with its ICS, references the requested Credential in `credential_ids`, and has a field of that type whose value is of the wrong data type (for example a number where the definition of the type requires a string).

## Expected results

1. The Wallet does not proceed with the presentation flow (returns no `vp_token`) and returns an error response with `error` exactly `invalid_transaction_data`.
