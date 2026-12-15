# WS_RP_MS_ProtocolMessages_221

## Objective

Verify that if a request includes the `transaction_data` parameter and the Wallet does not support it, the Wallet responds with an error (detailed or not) or discontinues the transaction.

## References

- [CIR 2024/2982 amended] Article 5(2)
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-GEN-01
- [ETSI TS 119 472-2] section 6.3.1 OIDFVP-HAIP-GEN-01
- [OpenID4VP] sections 5, 8.4, 8.5
- [OpenID4VP] Appendix B

## Profile applicability

Wallet does not support the `transaction_data` request parameter.

## EUDI-wallet relevancy

EUDI_generic | EUDI_required

## Technology

Presentation using OpenID4VP

## Preconditions

1. Wallet is set to `default_configuration_1`.
2. Wallet and Verifier are engaged, and a presentation using OpenID4VP has been initiated.
3. Wallet holds a credential that satisfies the Verifier's request.

## Test Scenario

1. The Verifier sends an Authorization Request including a `transaction_data` array with one transaction data object whose `credential_ids` references the requested Credential.

## Expected results

1. The Wallet does not complete the presentation interaction, and
    1. aborts the interaction with the Verifier, either by
        1. responding with an error `invalid_transaction_data`, or
        2. responding by returning an error without any details, or
        3. discontinuing the interaction, e.g. by closing the communication channel, if applicable.
    2. if any response is shared to the Verifier, the response does not include a `vp_token`.

## Comments

That a Wallet without support for the `transaction_data` parameter may cancel the flow instead of returning an error response, and that the error code is `invalid_transaction_data`, is stated in OpenID4VP 1.1 (Editor's draft), sections 8.4 and 8.5.
