# WS_RP_MS_ProtocolMessages_159

## Objective

Verify that if a `transaction_data` object references Credential(s) that are not available in the Wallet, the Wallet responds with an error (detailed or not) or discontinues the transaction.

## References

- [CIR 2024/2982 amended] Article 5(2)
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
3. The Wallet does not hold any Credential that satisfies the Verifier's request.

## Test Scenario

1. The Verifier sends an Authorization Request with a DCQL query for a Credential type that none of the Credentials held by the Wallet has, containing a `transaction_data` object of a type that the Wallet supports according to the information provided with its ICS, whose `credential_ids` reference that Credential Query.

## Expected results

1. The Wallet does not complete the presentation interaction, and
    1. informs, if applicable, the user of not having the requested credential, and
    2. aborts the interaction with the Verifier, either by
        1. responding with an error `invalid_transaction_data` or `access_denied`, or
        2. responding by returning an error without any details, or
        3. discontinuing the interaction, e.g. by closing the communication channel, if applicable.
    3. if any response is shared to the Verifier, the response does not include a `vp_token`.
