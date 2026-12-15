# WS_RP_SM_TrustMechanisms_101b_UF

## Objective

Verify that the Wallet warns the user and does not present a credential to a Relying Party without the user's approval, if a Wallet Relying Party Registration Certificate with an invalid signature is used, when using OpenID4VP presentation.

## References

- [CIR 2024/2982 amended] Article 3(4)
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-COMMON-REQ-RO-13
- [ETSI TS 119 472-2] section 6.3.2.2 OIDFVP-HAIP-COMMON-REQ-RO-13
- [CIR 2024/2982 amended] Annex II WRP-VALIDATION-01
- [CIR 2024/2982 amended] Annex II WRP-VALIDATION-02
- [CIR 2024/2982 amended] Annex II WRP-VALIDATION-03
- [ETSI TS 119 475] section 5.1.3, 5.2.4
- [OpenID4VP] sections 5.1 and 5.11.1

## Profile applicability

None

## EUDI-wallet relevancy

EUDI_specific | EUDI_required

## Technology

WRPRC

## Preconditions

1. Wallet is set to 'default_configuration_1'
2. Wallet trusts the CA issuing a Relying Party's WRPAC (i.e. through the EUDI trust lists).
3. Wallet trusts the CA issuing a Relying Party's WRPRC (i.e. through the EUDI trust lists).
4. Wallet and Verifier are engaged, and a presentation using OpenID4VP has been triggered.

## Test Scenario

1. Verifier sends a Request Object to the Wallet. The Request Object:
    1. contains all required parameters with valid values to request 'default_credential_A'.
    2. has a valid WRPAC.
    3. is signed by the Verifier using the private key corresponding to the public key in the valid WRPAC.
    4. contains a `verifier_info` property that is an array containing one object with the following properties:
        1. has a `format` property with the value `registration_cert`,
        2. has a `data` property with as value a string with the base64url encoding of a WRPRC, where
            1. the WRPRC has an invalid signature value (e.g. using a XOR pattern on a valid signature value).
            2. the WRPRC's `sub` field has the same value as the WRPAC's `organizationIdentifier`.
            3. the WRPRC does not contain an `intermediary` field.
2. The user heeds the warning and does not approve the request.

## Expected results

1. Wallet warns the user that the Relying Party could not be validated, and does not show the request as successfully validated.
2. Wallet does not complete the presentation interaction, and
    1. aborting the interaction with the Verifier, either by
        1. responding with an error `invalid_request` or `access_denied`, or
        2. responding by returning an error without any details, or
        3. discontinuing the interaction, e.g. by closing the communication channel, if applicable.
    2. if any response is shared to the Verifier, the response does not include a `vp_token`.
