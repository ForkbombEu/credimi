# WS_AP_IA_MainInteraction_030d

## Objective

Verify that the Wallet sends a Credential Request using a correctly formatted HTTP Request to the Credential Endpoint of the Credential Issuer, when the Credential Issuer supports encryption of Credential Requests and does not require it.

## References

- [CIR 2024/2982 amended] Article 4(1)
- [CIR 2024/2982 amended] Annex I GEN-REQ-4.1-01
- [ETSI TS 119 472-3] section 4.1 GEN-REQ-4.1-01
- [HAIP] section 4
- [OpenID4VCI] section 8.2, 10

## Profile applicability

None

## EUDI-wallet relevancy

EUDI_generic | EUDI_required

## Technology

OpenID4VCI Credential Endpoint requests.

## Preconditions

1. Wallet is set to `default_configuration_1`.
2. Wallet started engagement with Credential Issuer.
3. Wallet successfully authenticated to the (Authorization Server of the) Credential Issuer.
4. Wallet successfully obtained an Access Token from the Token Endpoint of the (Authorization Server of the) Credential Issuer.
5. Wallet sent a HTTP Request to the Credential Endpoint.
6. The Credential Issuer Metadata contains a `credential_request_encryption` parameter, in which `encryption_required` has the value `false`.

## Test Scenario

1. Verify the header of the HTTP Request of the Credential Request.
2. Perform all Shared_JSON test cases on the contents of the Body of the HTTP Request if the Credential Request is not encrypted, or all Shared_JWT_JWE test cases if it is encrypted.
3. If the Credential Request is not encrypted, verify whether it contains the `credential_response_encryption` parameter.

## Expected results

1. The Wallet sends a HTTP Request with a `Content-Type` header with the value `application/json` (the Credential Request is not encrypted) or with the value `application/jwt` (the Credential Request is encrypted).
2. All test cases pass.
3. A Credential Request that is not encrypted does not contain the `credential_response_encryption` parameter.
