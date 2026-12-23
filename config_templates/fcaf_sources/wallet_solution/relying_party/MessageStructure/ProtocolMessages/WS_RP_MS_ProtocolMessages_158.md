# WS_RP_MS_ProtocolMessages_158

## Objective

Verify that if an object in the `transaction_data` structure has `credential_ids` that do not match the Credentials requested, the Wallet responds with an error (detailed or not) or discontinues the transaction.

## References

- [CIR 2024/2982 amended] Article 3(3)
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

1. The Verifier sends an Authorization Request including a `transaction_data` object of a type that the Wallet supports according to the information provided with its ICS, whose `credential_ids` contain only a value that is not the `id` of any Credential Query in the DCQL query.

## Expected results

1. The Wallet does not complete the presentation interaction, and
    1. aborts the interaction with the Verifier, either by
        1. responding with an error `invalid_transaction_data`, or
        2. responding by returning an error without any details, or
        3. discontinuing the interaction, e.g. by closing the communication channel, if applicable.
    2. if any response is shared to the Verifier, the response does not include a `vp_token`.
