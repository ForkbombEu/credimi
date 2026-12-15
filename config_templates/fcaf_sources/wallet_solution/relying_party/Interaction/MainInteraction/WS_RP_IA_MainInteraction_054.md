# WS_RP_IA_MainInteraction_054

## Objective

Verify that the Wallet sends the Authorization Response to the provided `response_uri` in an HTTP POST request whose `application/x-www-form-urlencoded` body carries the `response` parameter containing the JWT.

## References

- [CIR 2024/2982 amended] Article 5(2)
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-REDIRECTS-01
- [ETSI TS 119 472-2] section 6.4.1 OIDFVP-HAIP-REDIRECTS-01
- [OpenID4VP] section 8.2, 8.3.1
- [HAIP] section 5.1

## Profile applicability

None

## EUDI-wallet relevancy

EUDI_generic | EUDI_required

## Technology

Presentation using OpenID4VP
Presentation via Redirects

## Preconditions

1. Wallet is set to `default_configuration_1`.
2. Wallet holds 'default_credential_A'.
3. Wallet and Verifier are engaged, and a presentation using OpenID4VP has been initiated.

## Test Scenario

1. The Verifier sends an Authorization Request with `response_mode=direct_post.jwt` and a `response_uri`, requesting 'default_credential_A'.

## Expected results

1. The Wallet sends the Authorization Response to the `response_uri` in an HTTP POST request, and the request has the following characteristics:
    1. its content type is `application/x-www-form-urlencoded`;
    2. its body contains the `response` parameter, whose value is the JWT defined in [OpenID4VP] section 8.3;
    3. the names and values in its body are encoded using UTF-8.
