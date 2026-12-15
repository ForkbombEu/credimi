# WS_AP_SM_DeviceBinding_003b

## Objective

Verify that the Wallet correctly signs the Client Attestation Proof of Possession used to authenticate at the PAR Endpoint of the Authorization Server, when using Pushed Authentication Requests in the Authorization Code Flow for issuance.

## References

- [CIR 2024/2982 amended] Article 4(1), 4(3)(b)
- [CIR 2024/2979 amended] Article 6(2)
- [CIR 2024/2979 amended] annex Ib TR-WIA-3.1, TR-WIA-4.3
- [CIR 2024/2982 amended] Annex I AUTH-REQ-4.4.2-02
- [ETSI TS 119 472-3] section 4.4.2 AUTH-REQ-4.4.2-02
- [HAIP] section 4.3
- [OpenID4VCI] section 5.1.4, E
- [IETF draft-attestation-based-client-auth] section 5.2
- [ECCG ACM] section 5.2

## Profile applicability

None

## EUDI-wallet relevancy

EUDI_generic | EUDI_required

## Technology

Credential Issuance using the Authorization Code Flow.

## Preconditions

1. Wallet is set to 'default_configuration_1'
2. Wallet started engagement with Credential Issuer.
3. Wallet successfully obtained Credential Issuer Metadata.
4. Wallet send an HTTP POST Request for a Pushed Authorization Request to the PAR Endpoint of the selected Authorization Server.
5. The HTTP Request to the PAR Endpoint of the Authorization Server contains a syntactically correct `OAuth-Client-Attestation-PoP` HTTP header.
6. The Client Attestation Proof of Possession used to authenticate to the PAR Endpoint is a correctly serialized signed JWT.
7. The Client Attestation Proof of Possession uses an acceptable signature algorithm.

## Test Scenario

1. Verify the signature of the Client Attestation Proof of Possession, using the public key from the `cnf` claim in the Client Attestation.

## Expected results

1. The signature is valid.
