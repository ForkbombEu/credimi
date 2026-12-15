# WS_RP_MS_ProtocolMessages_185

## Objective

Verify that the Wallet rejects a request carrying transaction data in a Credential Query where `require_cryptographic_holder_binding` is set to `false`.

## References

- [CIR 2024/2982 amended] Article 3(3)
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-GEN-05
- [OpenID4VP] sections 8.4, 8.5
- [OpenID4VP] Appendix B.3.3

## Profile applicability

Wallet supports the `transaction_data` request parameter.

## EUDI-wallet relevancy

EUDI_generic | EUDI_required

## Technology

Presentation using OpenID4VP
Credential in SD-JWT VC format

## Preconditions

1. Wallet is set to `default_configuration_1`.
2. Wallet holds 'default_credential_A' in SD-JWT VC format.
3. Wallet and Verifier are engaged, and a presentation using OpenID4VP has been initiated.

## Test Scenario

1. The Verifier sends an Authorization Request with a DCQL Credential Query for 'default_credential_A' in SD-JWT VC format in which `require_cryptographic_holder_binding` is set to `false`, containing a `transaction_data` object of a type that the Wallet supports according to the information provided with its ICS, whose `credential_ids` reference that Credential Query.

## Expected results

1. The Wallet does not complete the presentation interaction, and
    1. aborts the interaction with the Verifier, either by
        1. responding with an error `invalid_request` or `invalid_transaction_data`, or
        2. responding by returning an error without any details, or
        3. discontinuing the interaction, e.g. by closing the communication channel, if applicable.
    2. if any response is shared to the Verifier, the response does not include a `vp_token`.
