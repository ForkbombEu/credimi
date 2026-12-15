# WS_AP_IA_ProtocolFlow_010f_UF

## Objective

Verify that the Wallet aborts the transaction, when the Wallet supports the `attestation` Proof Type for Credential Request for issuance and the `proof_types_supported` in the Credential Issuer Metadata does not support that type, for a Credential with Key Binding.

## References

- [CIR 2024/2982 amended] Article 4(1), 4(3)(b)
- [CIR 2024/2979 amended] Article 6(2)
- [CIR 2024/2979 amended] annex Ib TR_KA-3
- [CIR 2024/2982 amended] Annex I CRED-REQ-4.6.1.1-01, CRED-REQ-4.6.1.1-02
- [ETSI TS 119 472-3] section 4.6.1 CRED-REQ-4.6.1.1-01, CRED-REQ-4.6.1.1-02
- [HAIP] section 4.5.1
- [OpenID4VCI] section 8.2, 12.2.4

## Profile applicability

Wallet uses the `attestation` proof type to convey a key attestation in Credential Requests.
Wallet does not use the `jwt` proof type to convey a key attestation in Credential Requests.

## EUDI-wallet relevancy

EUDI_generic | EUDI_optional

## Technology

Credential with Key Binding.

## Preconditions

1. Wallet is set to 'default_configuration_1'
2. Wallet started engagement with Credential Issuer.
3. A request for the Credential Issuer Metadata is received from the Wallet by the Credential Issuer.

## Test Scenario

1. Issuer provides valid, signed and trusted Metadata in response to the request for Metadata to the Wallet. The Metadata in particular:
    1. contains a Nonce Endpoint as value for the `nonce_endpoint` parameter.
    2. contains a credential configuration:
        1. with the `cryptographic_binding_methods_supported` set to a valid value.
        2. with the `proof_types_supported` parameter with the value `jwt`.

## Expected results

1. The Wallet does not send a Credential Request to the endpoint identified by the `credential_endpoint` parameter in the Credential Issuer Metadata.

## Comments

* Be cautious about caching of Credential Issuer Metadata by the Wallet; this test relies on the Wallet obtaining fresh metadata.
* The Credential Issuer Metadata of this test case deviates from [CIR 2024/2979 amended] annex Ib TR_KA-4, which requires a Credential Issuer of device-bound Credentials to support both the `jwt` and the `attestation` proof type.
