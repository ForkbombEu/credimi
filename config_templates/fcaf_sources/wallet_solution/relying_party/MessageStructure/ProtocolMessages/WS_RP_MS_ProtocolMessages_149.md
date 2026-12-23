# WS_RP_MS_ProtocolMessages_149

## Objective

Verify that if the Wallet fails to authenticate the End-User, the Wallet responds with an error (detailed or not) or discontinues the transaction.

## References

- [CIR 2024/2982 amended] Article 5(2)
- [CIR 2024/2979 amended] Article 3(1)
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-GEN-01
- [ETSI TS 119 472-2] section 6.3.1 OIDFVP-HAIP-GEN-01
- [OpenID4VP] section 8.5

## Profile applicability

None

## EUDI-wallet relevancy

EUDI_generic | EUDI_required

## Technology

Presentation using OpenID4VP

## Preconditions

1. Wallet is set to `default_configuration_1`.
2. Wallet and Verifier are engaged, and a presentation using OpenID4VP has been initiated.
3. The Wallet holds a Credential that satisfies the Verifier's request.

## Test Scenario

1. The Verifier sends a valid Authorization Request for a Credential the Wallet holds.
2. The End-User fails Wallet user authentication.

## Expected results

1. The Wallet prompts for End-User authentication.
2. The Wallet does not complete the presentation interaction, and
    1. aborts the interaction with the Verifier, either by
        1. responding with an error `access_denied`, or
        2. responding by returning an error without any details, or
        3. discontinuing the interaction, e.g. by closing the communication channel, if applicable.
    2. if any response is shared to the Verifier, the response does not include a `vp_token`.
