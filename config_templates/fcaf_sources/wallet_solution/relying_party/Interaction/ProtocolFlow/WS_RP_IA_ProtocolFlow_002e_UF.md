# WS_RP_IA_ProtocolFlow_002e_UF

## Objective

Verify that, in the presentation flow via Redirects, the Wallet rejects receiving a Signed Authorization Request using JWT-Secured Authorization Request (JAR, [RFC9101]) through the `request_uri` parameter, when the `request_uri_method` parameter has an invalid value.

## References

- [CIR 2024/2982 amended] Article 3(3)
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-REDIRECTS-01
- [ETSI TS 119 472-2] section 6.4.1 OIDFVP-HAIP-REDIRECTS-01
- [HAIP] section 5.1
- [OpenID4VP] section 5, 5.1, 8.5
- [RFC9101] section 5

## Profile applicability

Wallet supports the Request URI Method `post`.

## EUDI-wallet relevancy

EUDI_generic | EUDI_required

## Technology

Presentation via Redirects
Same-device flow

## Preconditions

1. Wallet is set to 'default_configuration_1'
2. End-user interacts with Verifier using a User-agent.

## Test Scenario

1. The Verifier provides an invocation URL for a OID4VP request via redirects using Request Object by reference (i.e. `eu-eaap://` link), with
    1. a valid HTTPS link as value for the `request_uri` parameter,
    2. an invalid value, i.e. anything other than `get` or `post`, for the `request_uri_method` parameter,
    3. the `client_id` parameter with the Client Identifier of the Verifier.
2. End-user triggers the provided link to be followed.
    NOTE: If the Wallet requests the Request Object, the Verifier responds at the `request_uri` endpoint with a valid Signed Request Object requesting 'default_credential_A'.

## Expected results

1. User-agent presents option to End-user to engage presentation.
2. The Wallet is invoked and does not complete the presentation interaction, and
    1. informs, if applicable, the user of the invalid link provided, and
    2. aborting the interaction with the Verifier, either by
        1. responding with an error `invalid_request_uri_method`, or
        2. responding by returning an error without any details, or
        3. discontinuing the interaction, e.g. by closing the communication channel, if applicable.
    3. if any response is shared to the Verifier, the response does not include a `vp_token`.
