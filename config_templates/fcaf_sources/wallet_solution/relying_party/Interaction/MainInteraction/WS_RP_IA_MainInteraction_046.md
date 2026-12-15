# WS_RP_IA_MainInteraction_046

## Objective

Verify that the Wallet submits a large Authorization Response, the presentation of 'default_credential_C', using `response_mode=direct_post.jwt` in the body of an HTTP POST request to the Verifier's `response_uri`.

## References

- [CIR 2024/2982 amended] Article 5(2)
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-REDIRECTS-01
- [OpenID4VP] section 8.2, 8.3.1
- [HAIP] section 5.1
- [ETSI TS 119 472-2] section 6.4.1 OIDFVP-HAIP-REDIRECTS-01

## Profile applicability

None

## EUDI-wallet relevancy

EUDI_generic | EUDI_required

## Technology

Presentation using OpenID4VP
Encrypted response ('direct_post.jwt')

## Preconditions

1. Wallet is set to `default_configuration_1`.
2. Wallet and Verifier are engaged, and a presentation using OpenID4VP has been initiated.
3. Wallet holds 'default_credential_C'.

## Test Scenario

1. Verifier sends an Authorization Request for the large Credential with `response_mode=direct_post.jwt` and a `response_uri`, and the End-User authorizes the presentation.

## Expected results

1. The Verifier receives the large Authorization Response at the supplied `response_uri` in the body of an HTTP POST request.
