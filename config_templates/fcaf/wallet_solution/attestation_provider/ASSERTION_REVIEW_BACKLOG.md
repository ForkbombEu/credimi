<!--
SPDX-FileCopyrightText: 2026 Forkbomb BV

SPDX-License-Identifier: AGPL-3.0-or-later
-->

# FCAF assertion review backlog: attestation provider

Open work only. A completed item is removed from this file; its reasoning stays
in git history. Everything below waits on a missing Capture feature, and each
entry names what is missing. The tests listed with an entry assert
`fcaf.skipped` naming that input, unless stated otherwise; the reason is in the
test itself.

Review baseline: the source mirror under
`config_templates/fcaf_sources/wallet_solution/attestation_provider/` holds 186
`WS_AP_*` sources, all with a Credimi definition. Of the definitions, 118 are
skipped and 3 more cannot pass on the current Capture (listed first).

## Blocked on Capture

- `WS_AP_IA_MainInteraction_030b`: evaluating a Wallet that encrypts its
  Credential Request needs an issuer configuration without
  `credential_request_encryption` (current handling: the test's comment; source
  question: `TEST-AUTHOR-FEEDBACK.md` Issue 31).
- `WS_AP_IA_MainInteraction_030c`: reports `blocked` until an issuer sets
  `credential_request_encryption.encryption_required: true`; Capture advertises
  `false`.
- `WS_AP_IA_ProtocolFlow_010d`: reports `blocked` because no configuration
  advertises only the attestation proof type; every Capture configuration also
  advertises `jwt`.
- SD-JWT VC Type Metadata under the test's control (79 cases): Capture issues
  the PID and its test configurations with URN `vct` values (`urn:eudi:pid:1`
  and similar), serves no Type Metadata, and has no option to set `vct`,
  `vct#integrity` or a Type Metadata document. `WS_AP_IA_MetadataExchange_004`,
  `005`, `006`, `007`, `008`, `010`, `037`, `038`;
  `WS_AP_MS_CredentialFormats_005`, `006`, `010`, `011`, `012`, `013`, `014`,
  `015`, `016`, `017`, `018`, `019`;
  `WS_AP_MS_CredentialMetadata_TypeMetadata_001`, `TypeMetadata_002`,
  `TypeMetadata_003`, `TypeMetadata_005`, `TypeMetadata_006`,
  `TypeMetadata_007`; `WS_AP_MS_Metadata_026`, `027`, `028`, `029`, `033`,
  `034`, `035`, `036`, `037`, `044a`, `044b`, `046`, `048`, `049`, `050`, `051`,
  `052`, `053`, `054`, `058`, `059`, `061`, `063`, `065`, `065a`, `066`, `067`,
  `068`, `069`, `070`, `072`, `073`, `074`, `076`, `080`, `081`, `085`, `087`,
  `093`, `094`, `095`, `096`, `097`, `098`, `099`, `100`, `101`, `102`, `103`,
  `104`, `105`, `106`, `107`. 22 of them also judge how the Wallet draws the
  credential (display, SVG templates, locales, colours), and screenshots are
  stored as evidence only: `WS_AP_MS_Metadata_044a`, `044b`, `050`, `051`,
  `052`, `053`, `054`, `058`, `059`, `061`, `063`, `065`, `065a`, `066`, `067`,
  `068`, `069`, `070`, `076`, `080`, `087`, `099`.
- JWT VC Issuer Metadata for a credential with a tester-chosen `iss` (12 cases):
  Capture signs with an `x5c` chain and serves no `/.well-known/jwt-vc-issuer`
  document; `WS_AP_MS_Metadata_082`, `083`, `084` also need an `iss` that
  resolves to an internal address. `WS_AP_IA_MetadataExchange_001`, `003`;
  `WS_AP_MS_Metadata_020`, `021`, `022`, `082`, `083`, `084`;
  `WS_AP_SM_IssuerIntegrity_002`, `006`, `006c`, `010`.
- A deliberately defective SD-JWT VC (11 cases: serialization, signature,
  digests, certificate chain, an explicit `_sd_alg: sha-256`). The issuance
  session options are `fixture_id`, `document_number`, status list options,
  `digest_algorithm`, `offer_mutation` and `issuance_response_scenario`;
  `issuance_response_scenario` only replaces a response with a static body,
  which cannot carry a credential Capture signed.
  `WS_AP_MS_CredentialFormats_002a`, `002b`, `002c`, `002d`;
  `WS_AP_SM_IssuerIntegrity_001`, `002a`, `004`, `005`, `009`, `011`, `013`.
- An SD-JWT VC with registered claims (`vct`, `sub`, `iat` and similar) placed
  in Disclosures, retyped or removed (10 cases): `WS_AP_MS_Metadata_012`, `013`,
  `014`, `015`, `016`, `017`, `017a`, `018`, `019`, `086`.
- Additional or special claims in an issued credential (3 cases): a
  collision-resistant claim name, a JPEG data URI above the Wallet's maximum:
  `WS_AP_MS_Metadata_108`; `WS_AP_UC_Provisioning_002`, `005`.
- Issuer metadata whose `proof_types_supported` lacks the proof type the Wallet
  uses, per session (3 cases): `WS_AP_IA_ProtocolFlow_010e_UF`, `010f_UF`,
  `010g_UF`. Every Capture configuration advertises `jwt` and/or `attestation`.

## Weaker than the source

- `WS_AP_MS_Metadata_089` checks that the Wallet accepts Capture's PID, whose
  `vct` is a URN; the source's credential also carries a `vct#integrity` for a
  document the Wallet cannot dereference, which Capture does not add.
