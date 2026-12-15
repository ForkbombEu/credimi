# WS_RP_MS_ProtocolMessages_141

## Objective

Verify that if an Authorization Request contains both a `dcql_query` parameter and a `scope` parameter referencing a DCQL query, the Wallet responds with an error (detailed or not) or discontinues the transaction.

## References

- [CIR 2024/2982 amended] Article 3(3)
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-GEN-01
- [ETSI TS 119 472-2] section 6.3.1 OIDFVP-HAIP-GEN-01
- [HAIP] section 5
- [OpenID4VP] sections 5.1, 5.5, 8.5
- [RFC6749] section 4.1.2.1

## Profile applicability

Wallet supports requesting presentations using `scope` values.

## EUDI-wallet relevancy

EUDI_generic | EUDI_undefined

## Technology

Presentation using OpenID4VP

## Preconditions

1. Wallet is set to `default_configuration_1`.
2. Wallet and Verifier are engaged, and a presentation using OpenID4VP has been initiated.

## Test Scenario

1. The Verifier sends an Authorization Request that includes both a valid `dcql_query` object and a `scope` value that the Wallet maps to a DCQL query according to the information provided with its ICS.

## Expected results

1. The Wallet does not complete the presentation interaction, and
    1. aborts the interaction with the Verifier, either by
        1. responding with an error `invalid_request`, or
        2. responding by returning an error without any details, or
        3. discontinuing the interaction, e.g. by closing the communication channel, if applicable.
    2. if any response is shared to the Verifier, the response does not include a `vp_token`.
