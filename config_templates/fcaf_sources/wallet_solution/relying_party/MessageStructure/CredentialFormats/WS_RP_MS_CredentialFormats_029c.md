# WS_RP_MS_CredentialFormats_029c

## Objective

Verify that the Wallet includes the `status_list` status mechanism in the `status` claim in a SD-JWT VC presentation, when the issuer included the status information in the credential.

## References

- [CIR 2024/2979 amended] Article 8
- [CIR 2024/2982 amended] Article 5(2)
- [CIR 2024/2979 amended] Annex II EAA-5.2.10.1-06
- [CIR 2024/2982 amended] Annex II OIDFVP-HAIP-GEN-05
- [HAIP] section 6.1
- [Token Status List] section 6.2

## Profile applicability

None

## EUDI-wallet relevancy

EUDI_generic | EUDI_required

## Technology

Credential in SD-JWT VC format
Credential with revocation status information

## Preconditions

1. Wallet is set to 'default_configuration_1'
2. Verifier requested a credential to be presented, using a valid, trusted request for 'default_credential_A' and requesting presentation in SD-JWT VC format of all claims.
3. The presentation value of the credential is a syntactically correct serialization in compact serialization format of an SD-JWT VC.
4. The presentation value of the credential contains a valid signed SD-JWT.
5. The presented SD-JWT VC contains a correctly formatted `status` claim.

## Test Scenario

1. Verify the `status` claim in the presented SD-JWT VC credential.

## Expected results

1. The top-level `status` claim in the presented SD-JWT VC contains a `status_list` member.

## Comments

- While the contents of the `status` claim is a responsibility of the issuer, the Wallet must pass the value unmodified.
