# WS_RP_MS_CredentialFormats_033f

## Objective

Verify that the Wallet includes a correctly formatted `idx` element in the `status_list` revocation mechanism in the `status` element in a mdoc presentation, when the issuer included the status information in the credential in Token Status List format.

## References

- [CIR 2024/2979 amended] Article 8
- [CIR 2024/2979 amended] Annex II EAA-6.2.10.1-13.1
- [Token Status List] section 6.3
- [RFC8949] section 3.1

## Profile applicability

None

## EUDI-wallet relevancy

EUDI_generic | EUDI_required

## Technology

Credential in mdoc format
Credential with revocation status information
Credential with Revocation status information in Token Status List Format

## Preconditions

1. Wallet is set to 'default_configuration_1'
2. Verifier requested a credential to be presented, using a valid, trusted request for 'default_credential_A' and requesting presentation in mdoc of all data elements.
3. The presentation value of the credential is a syntactically correct presentation of a mdoc.
4. The presentation value of the credential contains a valid signed MSO.
5. The MSO of the presented mdoc contains a correctly formatted `status` element.
6. The `status_list` element in the `status` element in the MSO of the presented mdoc contains the relevant elements.

## Test Scenario

1. Verify the `idx` element in the `status_list` element in the `status` element in the MSO of the presented mdoc credential.

## Expected results

1. The value of the `idx` element in the `status_list` element in the `status` element in the MSO is a non-negative integer (CBOR major type 0).

## Comments

- While the contents of the `status` claim is a responsibility of the issuer, the Wallet must pass the value unmodified.
