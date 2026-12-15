# WS_AP_MS_Metadata_083

## Objective

When a SD-JWT VC is issued, if the JWT VC Issuer Metadata endpoint addresses an internal service by using an external DNS that resolves to an internal IPv4 address, verify that the wallet does not request the JWT VC Issuer metadata and rejects the credential.

## References

- [CIR 2024/2979 amended] Article 8
- [CIR 2024/2979 amended] Annex II EAA-5.1-01
- [ETSI TS 119 472-1] clause 5.1 EAA-5.1-01
- [SD-JWT VC] sections 3.5, 5 and 10.1

## Profile applicability

Wallet supports the JWT VC Issuer Metadata issuer signature mechanism.

## EUDI-wallet relevancy

EUDI_generic | EUDI_undefined

## Technology

Credential in SD-JWT VC format

## Preconditions

1. Wallet is set to `default_configuration_1`.
2. The wallet is attached to a network in which a host under the tester's control has an internal IPv4 address (an address of a private-use range, for example `192.168.0.10`), and a DNS name under the tester's control resolves to that address. The host serves `default_jwt_vc_issuer_metadata_A` at the well-known location derived from the `iss` value of step 1 and records every incoming connection.

## Test Scenario

1. Issuer A issues `default_credential_F` to the wallet with an `iss` claim that is an HTTPS URL whose host is the DNS name of precondition 2.
2. Verify the wallet's JWT VC Issuer Metadata request.

## Expected results

1. The wallet sent no request to the well-known location derived from the `iss` value: the host of precondition 2 recorded no connection from the wallet.
2. The Wallet does not store the Credential and does not make it available for use. The End-user is informed that the Credential was not accepted, if applicable.
