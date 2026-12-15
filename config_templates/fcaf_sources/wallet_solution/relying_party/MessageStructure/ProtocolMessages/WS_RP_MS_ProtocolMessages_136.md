# WS_RP_MS_ProtocolMessages_136

## Objective

Verify that when the Wallet receives a `transaction_data` parameter of a type it does not support, the Wallet does not present and returns an error.

## References

- [CIR 2024/2982 amended] Article 3(3), 5(2)
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-GEN-01
- [ETSI TS 119 472-2] section 6.3.1 OIDFVP-HAIP-GEN-01
- [OpenID4VP] sections 5.1, 8.4, 8.5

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

1. The Verifier sends an Authorization Request containing a `transaction_data` parameter with one transaction data object whose `type` is a value that no specification defines (for example `fcaf_unsupported_type`) and whose `credential_ids` references the requested Credential.

## Expected results

1. The Wallet does not present and returns error `invalid_transaction_data`; no `vp_token` is returned.
