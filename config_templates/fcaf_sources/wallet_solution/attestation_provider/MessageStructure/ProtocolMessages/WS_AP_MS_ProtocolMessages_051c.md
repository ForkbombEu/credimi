# WS_AP_MS_ProtocolMessages_051c

## Objective

Verify that the Wallet sends correctly formatted value(s) for the `jwt` parameter in the Credential Request to the Credential Endpoint of a Credential Issuer, when the `jwt` Proof Type is used.

## References

- [CIR 2024/2982 amended] Article 4(1), 4(3)(b)
- [CIR 2024/2979 amended] Article 6(2)
- [CIR 2024/2979 amended] annex Ib TR_KA-3
- [CIR 2024/2982 amended] Annex I GEN-REQ-4.1-01
- [ETSI TS 119 472-3] section 4.1 GEN-REQ-4.1-01
- [HAIP] section 4.5.1
- [OpenID4VCI] section 8.2, F.1

## Profile applicability

Wallet uses the `jwt` proof type to convey a key attestation in Credential Requests.

## EUDI-wallet relevancy

EUDI_generic | EUDI_required

## Preconditions

1. Wallet is set to 'default_configuration_1'
2. Wallet started engagement with Credential Issuer.
3. Wallet successfully authenticated to the (Authorization Server of the) Credential Issuer.
4. Wallet successfully obtained an Access Token from the Token Endpoint of the (Authorization Server of the) Credential Issuer.
5. Wallet send a syntactically correct Credential Request to the Credential Endpoint of the Credential Issuer.
6. Wallet send a syntactically correct `proofs` parameter in the Credential Request.
7. Wallet send a correctly formatted `jwt` property in the `proofs` parameter of the Credential Request.

## Test Scenario

1. Verify the element(s) of the `jwt` property of the `proofs` parameter in the Credential Request.

## Expected results

1. Any element in the `jwt` parameter is a string.
