# WS_RP_MS_ProtocolMessages_135

## Objective

Verify that when a supported `transaction_data` parameter is provided in the request, the Wallet includes a reference to the transaction data in the credential presentation.

## References

- [CIR 2024/2982 amended] Article 5(2)
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-GEN-01
- [ETSI TS 119 472-2] section 6.3.1 OIDFVP-HAIP-GEN-01
- [OpenID4VP] sections 5.1, 8.4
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

1. The Verifier sends an Authorization Request containing a `transaction_data` parameter of a type that the Wallet supports according to the information provided with its ICS.

## Expected results

1. The Wallet returns a presentation whose payload includes a reference to the transaction data (e.g. a `transaction_data_hashes` value) binding the presentation to the `transaction_data` from the request.
