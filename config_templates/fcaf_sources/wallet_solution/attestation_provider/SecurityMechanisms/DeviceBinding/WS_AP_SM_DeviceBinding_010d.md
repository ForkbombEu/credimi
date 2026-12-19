# WS_AP_SM_DeviceBinding_010d

## Objective

Verify that the Wallet signs the proof with Key Attestation in the Credential Request to the Credential Endpoint of a Credential Issuer with an algorithm that the Credential Issuer supports for the proof type, when the `jwt` Proof Type is used.

## References

- [CIR 2024/2982 amended] Article 4(1), 4(3)(b)
- [CIR 2024/2982 amended] Annex I GEN-REQ-4.1-01
- [ETSI TS 119 472-3] section 4.1 GEN-REQ-4.1-01
- [HAIP] section 4
- [OpenID4VCI] section 12.2.4, F.1

## Profile applicability

Wallet uses the `jwt` proof type to convey a key attestation in Credential Requests.

## EUDI-wallet relevancy

EUDI_generic | EUDI_required

## Technology

Credential with Key Binding.

## Preconditions

1. Wallet is set to `default_configuration_1`.
2. Wallet started engagement with Credential Issuer.
3. Wallet successfully authenticated to the (Authorization Server of the) Credential Issuer.
4. Wallet successfully obtained an Access Token from the Token Endpoint of the (Authorization Server of the) Credential Issuer.
5. Wallet sent a syntactically correct Credential Request to the Credential Endpoint of the Credential Issuer.
6. Wallet sent a syntactically correct `proofs` parameter in the Credential Request.
7. Wallet sent a correctly serialized JWT as proof with Key Attestation in the Credential Request.
8. Wallet successfully obtained Credential Issuer Metadata, including the `proof_signing_alg_values_supported` of the `jwt` proof type for the requested Credential.

## Test Scenario

1. Verify the signature algorithm (`alg` in protected header) used for signing the proof with Key Attestation.

## Expected results

1. The signature algorithm in `alg` is one of the values of that `proof_signing_alg_values_supported` parameter.
