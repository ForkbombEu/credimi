# WS_AP_SM_DeviceBinding_010a

## Objective

Verify that the Wallet sends a correctly serialized JWT as proof with Key Attestation in the Credential Request to the Credential Endpoint of a Credential Issuer, when the `jwt` Proof Type is used.

## References

- [CIR 2024/2982 amended] Article 4(1), 4(3)(b)
- [CIR 2024/2979 amended] Article 6(2)
- [CIR 2024/2979 amended] annex Ib TR_KA-3, TR_KA_3.1
- [CIR 2024/2982 amended] Annex I CRED-REQ-4.6.1.2-07
- [ETSI TS 119 472-3] section 4.6.1.2 CRED-REQ-4.6.1.2-07
- [HAIP] section 4.5.1
- [OpenID4VCI] section 8.2, F.1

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
6. Wallet send a syntactically correct `proofs` parameter in the Credential Request.
7. Wallet send a JWT as value of the  `jwt` property in the `proofs` parameter of the Credential Request.

## Test Scenario

1. Perform all Shared_JWT_JWS test cases on the value of the `jwt` property of the `proofs` parameter in the Credential Request.

## Expected results

1. All test cases pass.
