<!--
SPDX-FileCopyrightText: 2026 Forkbomb BV

SPDX-License-Identifier: AGPL-3.0-or-later
-->

# FCAF assertion review backlog: attestation provider

Open work only. A completed item is removed from this file; its reasoning stays
in git history. Each entry names what is missing. The tests listed with an
entry assert `fcaf.skipped` naming that input, unless stated otherwise; the
reason is in the test itself.

Review baseline: the source mirror under
`config_templates/fcaf_sources/wallet_solution/attestation_provider/` holds 186
`WS_AP_*` sources, all with a Credimi definition. Of the definitions, 9 are
skipped.

The scenarios `credential-defects`, `claim-edits`, `issuer-configurations`,
`proof-type-policies`, `jwt-vc-issuer-metadata` and the `type-metadata-*` ones
use Capture `f3530d9d3e` (the `type-metadata-*` ones also the `fcaf_metadata_e`
fixture of a later build) and need a deployment of that
build with `FCAF_SCENARIOS_ENABLED=true` (and serving the issuer
configurations `eu-pid-no-request-encryption`,
`eu-pid-request-encryption-required`, `eu-pid-attestation-only`,
`eu-pid-jwt-proof-only` and `eu-pid-di-vp-only`). A deployment that ignores an
option still answers 201, so the validators require the session to echo the
option and to record its event, and report `blocked` otherwise.
`WS_AP_MS_Metadata_012`, `017` and `019` judge the Wallet's report to the
Notification Endpoint and need `OID4VCI_NOTIFICATIONS_ENABLED=true` as well;
without a report they are inconclusive.

## Blocked on Capture or on a Credimi fixture

- SD-JWT VC Type Metadata under the test's control (4 cases left). Capture
  `f3530d9d3e` serves it (`type_metadata`: documents, `{{url:name}}` and
  `{{integrity:name}}` placeholders, `vct_integrity` modes, `reuse_session`),
  and `pkg/fcaf/typefixtures` builds the request of each implemented case
  (`go run ./cmd/fcaf-type-metadata <ID>`). Left: `WS_AP_IA_MetadataExchange_006`
  and `010` (a second issuance with `reuse_session` while a test network makes
  only the metadata URL unreachable; a 404 or a missing GET is no proof of an
  outage), and `037` and `038` (a Wallet profile with another retrieval method).
- JWT VC Issuer Metadata for a credential whose `iss` is a host the tester
  controls: `WS_AP_MS_Metadata_082`, `083`, `084`. They still assert
  `fcaf.skipped`: the source needs an HTTPS `iss` that resolves to an internal
  address and the connections recorded outside Capture, whose ledger cannot show
  that the Wallet connected to no other host.
- An SD-JWT VC without `_sd_alg`: `WS_AP_SM_IssuerIntegrity_012`. Capture
  declares `_sd_alg` in every credential it issues, `sha-256` included.
- `WS_AP_MS_Metadata_021` needs an `iss` with host, port and path. It reports
  blocked while the deployment's issuer base URL has no port.
- A JPEG data URI above the Wallet's maximum in an issued credential:
  `WS_AP_MS_Metadata_108`. Capture accepts the claim (`claim_edits`, up to
  10 MB); the test needs the declared limit of the Wallet's ICS and visual
  evidence that the image is not displayed.

## Weaker than the source

- `WS_AP_MS_Metadata_050`, `068`, `069`, `070`, `076`, `080`, `087` and `099`
  read only the first screen of the added credential, in the run's locale.
- The other Type Metadata display cases (`WS_AP_MS_Metadata_035`, `037`, `046`,
  `049`, `044a`, `044b`, `051`, `052`, `053`, `054`, `058`, `059`, `061`, `063`,
  `065`, `065a`, `066`, `067`) check only that the
  Wallet requested the documents the source lists and that the screenshot of the
  credential's details was stored, and report `inconclusive`. Nobody judges that screenshot automatically:
  a reviewer compares it with the fixture (`go run ./cmd/fcaf-type-metadata
  <ID>`, and the review note in each test). It shows the Wallet's current
  settings, so the cases that change the locale, orientation, colour scheme or
  contrast (`044b`, `051`-`054`, `058`, `059`, `061`, `063`, `076`, `080`, `087`)
  need those settings changed by hand and the credential shown again; no Wallet
  action views a credential after such a change.
- `WS_AP_MS_Metadata_089` checks that the Wallet accepts Capture's PID, whose
  `vct` is a URN; the source's credential also carries a `vct#integrity` for a
  document the Wallet cannot dereference, which Capture does not add.
