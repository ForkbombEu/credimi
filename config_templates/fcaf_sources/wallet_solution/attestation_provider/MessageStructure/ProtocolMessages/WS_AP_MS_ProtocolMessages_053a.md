# WS_AP_MS_ProtocolMessages_053a

## Objective

Verify that the Wallet sends a syntactically correct body of the proof with Key Attestation in the Credential Request, when the `jwt` Proof Type is used.

## References

- [CIR 2024/2982 amended] Article 4(1), 4(3)(b)
- [CIR 2024/2979 amended] Article 6(2)
- [CIR 2024/2979 amended] annex Ib TR_KA-3
- [CIR 2024/2982 amended] Annex I CRED-REQ-4.6.1.2-02
- [ETSI TS 119 472-3] section 4.6.1.2 CRED-REQ-4.6.1.2-02
- [HAIP] section 4.5.1
- [OpenID4VCI] section F.1
- [RFC7519] section 4

## Profile applicability

Wallet uses the `jwt` proof type to convey a key attestation in Credential Requests.

## EUDI-wallet relevancy

EUDI_generic | EUDI_required

## Technology

Credential with Key Binding.

## Preconditions

1. Wallet is set to 'default_configuration_1'
2. Wallet started engagement with Credential Issuer.
3. Wallet successfully authenticated to the (Authorization Server of the) Credential Issuer.
4. Wallet successfully obtained an Access Token from the Token Endpoint of the (Authorization Server of the) Credential Issuer.
5. Wallet send a syntactically correct Credential Request to the Credential Endpoint of the Credential Issuer.
6. Wallet send a valid signed proof with Key Attestation in the Credential Request.

## Test Scenario

1. Verify the presence of parameters in the body of the proof with Key Attestation.

## Expected results

1. The presence of parameters in the body of the proof with Key Attestation is as follows:
    1. (optionally) `iss` can be present.
    2. `aud` is present.
    3. `iat` is present.
    4. `nonce` is present.
