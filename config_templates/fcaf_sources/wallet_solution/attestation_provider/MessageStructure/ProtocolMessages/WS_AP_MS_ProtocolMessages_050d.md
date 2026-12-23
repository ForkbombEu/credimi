# WS_AP_MS_ProtocolMessages_050d

## Objective

Verify that the Wallet sends a correctly formatted `proofs` parameter in the Credential Request to the Credential Endpoint of the Credential Issuer, when requesting issuance of a Credential with Key Binding.

## References

- [CIR 2024/2982 amended] Article 4(1), 4(3)(b)
- [CIR 2024/2979 amended] Article 6(2)
- [CIR 2024/2979 amended] annex Ib TR_KA-3
- [CIR 2024/2982 amended] Annex I CRED-REQ-4.6.1.1-01
- [ETSI TS 119 472-3] section 4.6.1.1 CRED-REQ-4.6.1.1-01
- [HAIP] section 4.5
- [OpenID4VCI] section 8.2

## Profile applicability

None

## EUDI-wallet relevancy

EUDI_generic | EUDI_required

## Technology

Issuance via Redirects.

## Preconditions

1. Wallet is set to 'default_configuration_1'
2. Wallet started engagement with Credential Issuer.
3. Wallet successfully authenticated to the (Authorization Server of the) Credential Issuer.
4. Wallet successfully obtained an Access Token from the Token Endpoint of the (Authorization Server of the) Credential Issuer.
5. Wallet send a HTTP Request to the Credential Endpoint.
6. Wallet send a Credential Request containing the `proofs` parameter to the Credential Endpoint.

## Test Scenario

1. Verify the `proofs` parameter in the HTTP Request send to the Credential Endpoint.

## Expected results

1. The `proofs` parameter in the HTTP Request is a JSON object.
