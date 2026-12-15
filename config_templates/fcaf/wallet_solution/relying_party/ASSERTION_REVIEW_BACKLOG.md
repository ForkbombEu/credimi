<!--
SPDX-FileCopyrightText: 2026 Forkbomb BV

SPDX-License-Identifier: AGPL-3.0-or-later
-->

# FCAF assertion review backlog

Open work only. A completed item is removed from this file; its reasoning stays
in git history. Everything below waits on a
maintainer decision, on the test environment, or on a missing Capture feature,
and each entry names what is missing.

A test that already has a Credimi definition keeps running in the generated
aggregate pipeline. Listing it here means its assertions or its evidence are not
yet trustworthy, not that it is absent from execution.

Review baseline: the source mirror under
`config_templates/fcaf_sources/wallet_solution/relying_party/` holds 619 distinct
`WS_RP_*` sources against 615 Credimi definitions. The four sources without a
definition are `WS_RP_SM_RpIntegrity_013c_UF`,
`WS_RP_SM_TrustMechanisms_101`, `101b_UF`, `101c_UF` (blocked on Capture).
Definitions that kept an identifier from the earlier baseline (a double
underscore, such as `WS_RP_IA_MainInteraction__066`) name their current source
page in `source.path`; the sources of the 33 retired cases are under each
suite's `archive/`.
Scenarios and probes now target `https://test-issuer-verifier.credimi.io`.
Undated observations below are from 14/10/2026, before the hostname change.

## Maintainer decision

- `WS_RP_SM_RpIntegrity__001`: Capture can deliver a `verifier_info`
  attestation with a corrupted signature (no signing key needed), so it is not
  Capture-blocked. The source applies only to a Wallet that uses `verifier_info`,
  and no evidence shows whether a Wallet does: a rejection passes, but a
  presentation cannot be told apart between "ignores the attestation"
  (`not_applicable`) and "accepts a bad one" (fail). Decide which verdict a
  presentation gets before implementing.
- `WS_RP_IA_MainInteraction__066`, `WS_RP_MS_ProtocolMessages__125`: their
  sources accept an error or a termination, and the DSL cannot express the
  termination branch, so the flows assert a named error screenshot and fail a
  Wallet that stays on its success screen while satisfying the source's
  alternative. Extend the accepted-outcome vocabulary or accept the strict
  failure.
- `mdoc_without_claim_disclosures` (`WS_RP_IA_MainInteraction__017`): the
  `credentials_match` family now consults `checks.dcql_query_matched`; add the
  same verifier-verdict check to this mode or leave it deliberately out.
- `WS_RP_MS_CredentialFormats__032`: decide which
  `applicability.credential_format` it should declare; it keeps `iso_mdoc`
  although its source names a CWT Referenced Token (see the test's comment).
- Three optional validators were deliberately left out (14/10/2026), so no
  test can use them: `oid4vp.transaction_data_support`,
  `oid4vp.request_uri_method_fallback`, `mdoc.mso_status_member_absent`.

## Pending a reference Wallet run

- The five positive presentation flows `fcaf-present-all-credentials`,
  `fcaf-present-allowed-claim-path-components`, `fcaf-present-claims-union`,
  `fcaf-present-two-credentials` and
  `fcaf-present-same-credential-multiple-queries` may be replaceable by the
  generic share action `fcaf-engagement-haip-vp`, once a run shows their card
  taps are not needed for Share.

## Weaker than the source

These tests run, but check less than their source asks.

- `WS_RP_MS_ProtocolMessages_173` checks that the Wallet refuses an
  unexpected-origin DC API request, not the OpenID4VP error code: the page sees
  only a `DOMException`.
- `WS_RP_SM_SessionEncryption__007`, `008`: cannot isolate a Wallet that
  supports only one GCM key length.
- `WS_RP_MS_CredentialFormats__045a`, `045b`, `045d` still bind the
  single-claim scenario; the shared JSON check of `045c` reads SHA-256 only.

## Review

- The section numbers in `normative_references` were not re-checked against
  the sources. Check them against the mirror under
  `config_templates/fcaf_sources/wallet_solution/relying_party/`.

## Not buildable by the harness (environment), maintainer decision

- `WS_RP_UC_Presentation__004`: needs an independently controllable second
  device (cross-device transfer); the pipeline drives one device.
- `WS_RP_MS_ProtocolMessages__044`: the harness supplies no verifier-controlled
  value to the POST Request URI form, whose only names and values are the
  Wallet's own ASCII `wallet_metadata` and `wallet_nonce`, so a non-UTF-8 name
  or value cannot be delivered and the encoding property is unobservable.
- `WS_RP_SM_PrivacyMechanisms_001`: the verdict is the consent screen's text
  (the Wallet must tell the user that `vct` is shared besides the requested
  claim); screenshots are stored as evidence and the suite reads no text from
  them.

## Blocked on Capture

Each entry names the input Capture does not supply; the test IDs listed with it
assert `fcaf.skipped` naming that input, unless stated otherwise.

- `x509_san_dns` sessions: production answers `500 internal_error`, "there are
  no SAN-DNS names" (re-probed 22/10/2026; the verifier certificate then
  carried the production origin as a URI SAN and no `dNSName`).
  `WS_RP_MS_Metadata__125`, `127`, `128` additionally need a registry-issued
  `dNSName` certificate, which upstream states does not exist.
- Wallet-trusted Verifier attestation issuer: `WS_RP_SM_RpIntegrity__010`
  runs on the default `verifier_attestation` session (since 13/11/2026) and
  assumes the operator configured the Wallet to trust the fixture attestation
  issuer at `/openid4vp/verifier-attestation-issuer/jwks.json`; a Wallet left
  without that configuration fails it. `verifier_attestation` sessions are
  deployed (probed 22/10/2026).
- `openid_federation`: Capture rejects the prefix with `400
  unsupported_client_id_scheme` and publishes no entity statements:
  `WS_RP_MS_Metadata__114`, `115`.
- PS384 Request Object (`WS_RP_SM_RpIntegrity_CryptographicSignature_007`):
  Capture's KMS generates EC keys only and signs Request Objects with ES256;
  the session has no signing algorithm option.
- Multi-element `x5c` for `WS_RP_SM_RpIntegrity__016`, `018`, `020`: Capture
  serves the deployed certificate as a single-element `x5c` (leaf only,
  re-checked 14/10/2026) and `request_behavior.certificate_chain` only generates
  synthetic untrusted chains. Needs a control that serves the deployed chain
  (leaf plus `PID Issuer CA 02`). Note, unreviewed against these sources:
  `certificate_chain: "with_trust_anchor"` (built for 025) serves exactly
  [leaf, `PID Issuer CA 02`] since 22/10/2026.
- Verifier certificates issued by a trust registry: a WRPAC/WRPRC access or
  registration certificate for `WS_RP_SM_TrustMechanisms_101`, `101b_UF`,
  `101c_UF`, and a Wallet-trusted certificate for an EdDSA signing key for
  `WS_RP_SM_RpIntegrity_013c_UF` (without it the Wallet rejects on trust, not on
  the algorithm). No Credimi definitions yet.
- Credentials with content the issuance session cannot set. Its options are
  `fixture_id`, `document_number`, status list options, `digest_algorithm`,
  `offer_mutation` and `issuance_response_scenario`, none of which adds or
  changes claims:
  - `WS_RP_MS_CredentialFormats_004` (an extra selectively disclosable claim
    with a collision-resistant name), `_006` (a binary data URI claim), `_007`
    (an SD-JWT VC with no selectively disclosable claim);
  - `WS_RP_MS_Metadata_067` (type metadata with `mandatory: true` on a claim
    that is not selectively disclosable);
  - `WS_RP_SM_PrivacyMechanisms_002` (`cnf` jwk with `x5u` and `x5t#S256` and a
    tester-controlled `x5u` listener that logs requests);
  - `WS_RP_UC_Presentation_006` (a 10000-character claim and one with markup;
    the display verdict also cannot be read from screenshots);
  - `WS_RP_MS_ProtocolMessages_183` (an mdoc whose MSO lists
    `KeyAuthorizations`; the Wallet's supported transaction data types are not
    readable from any evidence either).
- A credential with an invalid issuer signature or an unresolvable `x5c`:
  `WS_RP_SM_IssuerIntegrity__013`. A valid credential is accepted whether or
  not the Wallet validates it, so the discriminating precondition cannot be
  built.
- Multisigned (JWS JSON Serialization) DC API requests with controlled
  headers and payload: `WS_RP_MS_ProtocolMessages_179` (`client_id` only in the
  payload), `_180` (`verifier_info` only in the payload) and `_182` (`nonce` in
  a protected header). `request_mutation.request_object_header` answers `400
  signature_behavior_unsupported_for_multisigned`, `verifier_info` is rejected
  for multisigned delivery, and the multisigned payload omits `client_id` by
  construction (probed 15/12/2026).
- W3C Verifiable Credentials (`ldp_vc`): Capture issues only SD-JWT VC and
  mdoc, so `WS_RP_MS_CredentialFormats_054` cannot be run.
- Credential without cryptographic holder binding: Credo refuses
  `require_cryptographic_holder_binding: false` on issuance
  (credo-ts#2936, open 13/10/2026): `WS_RP_IA_MainInteraction__006`, `008`,
  `010`, `WS_RP_MS_CredentialFormats__046`.
- Credential without selective disclosure, so an empty `claims` object means
  full disclosure: `WS_RP_IA_MainInteraction__028`.
- Credential whose data the Wallet cannot parse ("Encrypted data" profile):
  `WS_RP_IA_MainInteraction__024`.
- Credential large enough to exceed user-agent URL limits:
  `WS_RP_IA_MainInteraction__046`.
- COSE CWT Referenced Token fixture: `WS_RP_MS_Metadata__101`, `102`,
  `WS_RP_MS_CredentialFormats__032`.
- SD-JWT VC JSON serialization: Capture's issuer and verifier support compact
  serialization only, so the credential cannot be delivered in JSON form.
  `WS_RP_MS_CredentialFormats__048` is also profile-conditional (a Wallet profile
  that requires JSON serialization), so a Wallet whose profile does not require
  it reports `not_applicable` rather than `skipped`.
- Issuer chain of depth 3 or more with a controlled Authority Key Identifier in
  the leaf, a sub-CA or the CA (Capture's chain is the issuer leaf plus `PID
  Issuer CA 02`): `WS_RP_SM_TrustMechanisms__005`–`007`.
- ETSI Trust List fixture (Capture publishes no Trust List):
  `WS_RP_SM_TrustMechanisms__009`–`013`, `015`,
  `WS_RP_MS_ProtocolMessages__095`.
- Signing of a profile-conformant `verifier_info` attestation: Capture delivers
  it verbatim and signs none, and the EUDI Relying Party Registration
  Certificate has no TS5 attachment structure, so no profile format exists for
  the caller to sign: `WS_RP_SM_DeviceBinding__002`–`006`.
