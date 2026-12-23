# WS_RP_MS_CredentialFormats_033a

## Objective

Verify that the Wallet includes the `status` element in a mdoc presentation, when the issuer included the status information in the credential.

## References

- [CIR 2024/2979 amended] Article 8
- [CIR 2024/2979 amended] Annex II EAA-6.2.10.1-01
- [Token Status List] section 6.3

## Profile applicability

None

## EUDI-wallet relevancy

EUDI_generic | EUDI_required

## Technology

Credential in mdoc format
Credential with revocation status information

## Preconditions

1. Wallet is set to 'default_configuration_1'
2. Verifier requested a credential to be presented, using a valid, trusted request for 'default_credential_A' and requesting presentation in mdoc of all data elements.
3. The presentation value of the credential is a syntactically correct presentation of a mdoc.
4. The presentation value of the credential contains a valid signed MSO.

## Test Scenario

1. Verify the MSO of the presented mdoc credential.

## Expected results

1. The MSO of the presented mdoc contains a `status` key in the MSO.
