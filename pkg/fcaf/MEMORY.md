<!--
SPDX-FileCopyrightText: 2026 Forkbomb BV

SPDX-License-Identifier: AGPL-3.0-or-later
-->

# FCAF parallel-work memory

Temporary coordination state for agents implementing FCAF definitions. Read `.agents/skills/fcaf-definitions/SKILL.md` for the durable workflow. Update this file as work advances; do not put credentials or secrets here.

Upstream and local quality findings are maintained as copy-paste-ready issue drafts in `pkg/fcaf/TEST-AUTHOR-FEEDBACK.md`.

## fcaf-1 is the FCAF reference organization, 26/11/2026

The import bundle moved to `config_templates/fcaf/imports/fcaf-1/` (manifest `organization: fcaf-1`), and every scenario, generated pipeline, `aggregate.DefaultDeviceID`/`DefaultVersionID` and `fcafSourceOrg` name `fcaf-1/` instead of `forkbomb-bv-andrea/`. Production `fcaf-1` holds the reference wallet, its actions and the published credentials `fcaf-1/misc-issuer-integration-demo/capture-issuer-pid-{dc-sd-jwt,mdoc}`; only `fcaf-1` is synced with `fcaf sync`. Entries below keep the paths of their date.

## Run review fixes, 20/11/2026

A review of the 18/11/2026 relying-party run (`fcaf_assessment_b7og605gj3`) applied one rule throughout: a test follows what the FCAF source requires, never what the reference Wallet can do; `not_applicable`/`skipped` only where the source limits applicability or the harness cannot build a source precondition; `error_description` is never matched (optional in OpenID4VP 8.5).

- Verdict precedence (`pkg/fcaf/engine/verdict.go`, `executor.go`): one ranking, `error > blocked > fail > skipped/inconclusive > not_applicable > pass`, so a harness gap hides a co-recorded fail. `engine/input_evidence.go` reports blocked for nil/empty screenshot evidence ("the mobile step stored no screenshots") and for any other nil evidence ("evidence <name> was not captured"), except `*wallet_response` (nil there is the Wallet's silence). The wallet-engagement guard now also turns a fail into blocked on a by_reference session that stayed `created`; plain/by_value sessions are not guarded. On the 18/11 evidence: Engagement 001b, ProtocolMessages 087, 145, 146, 150, 152, RpIntegrity 028, 030 → blocked.
- `credentials_match` now checks each presented credential's format and `meta` (`vct_values`, `doctype_value`), not only that a `vp_token` entry exists. `claims_values_no_match` with a value restriction says the wallet shared the credential pinned by the probe (status-reference 084–100).
- Source requires an error, wallet silent → now fails: MainInteraction 056 and 022 (`wallet_error_required`), CredentialStructure 009 (response event required). Silence audit of every other silent pass found sources that allow discontinuation. No error channel: MainInteraction 053, ProtocolMessages 152 (TEST-AUTHOR-FEEDBACK Issues 32/33); also Issues 34 (SessionEncryption 003), 35 (RpIntegrity 011/012 `invalid_client`), 36 (ProtocolMessages 159 lacks a supported-type precondition).
- TextualEncoding 011 now requires `presentation_valid`: the wallet disclosed the out-of-range array instead of removing it (fails). 001e, Metadata 108/109 assert the response encryption against the delivered keys. IssuerIntegrity 013, ProtocolMessages 044, MainInteraction 052 → `fcaf.skipped` (no Capture control for a bad issuer signature; no verifier-controlled non-ASCII form value).
- RpIntegrity 016/018/020 run on `signed-x509-hash` (leaf-only `x5c` issued by `PID Issuer CA 02`, new `oid4vp.request_certificate_chain` shape `trust_anchor_excluded`), consistent with 025, which requires rejecting the anchor in `x5c`. DeviceBinding 006 runs on `verifier-info-all-credentials`; 002–005 skip reasons name the missing profile attestation format.
- Transaction data: 026/027 run (their precondition constrains the request; 027 binds 158's session); 154–157 scenarios now carry `credential_ids` and the tested field defect and use `fcaf-expect-request-rejected`, `not_applicable` on their source preconditions (Wallet schema/range/required fields); 159 keeps the error-code check plus a delivered-entry assertion.
- No-match negatives MainInteraction 012c/012d/021/023/027/031/034h/034i prove possession with a matching `fcaf-engagement-haip-vp` presentation in the same scenario (new control steps in 021/023/027/031).
- Wallet actions take a screenshot before every wait or assert that can fail (`fcaf-dc-api-present` now passes Chrome's trust prompt and stores `dc-api-picker`); `fcaf-reset-and-onboard`/`fcaf-issue-pid` stay screenshot-free, so a composed prerequisite failure leaves no screenshots and the test reports blocked. The ~26 changed actions must be re-synced with `fcaf sync`.
- 345 visual-evidence assertions on `fcaf-expect-request-rejected` / `fcaf-engagement-haip-vp` steps use `evidence.screenshot_named` (`request-refused`, `fcaf-engagement-haip-vp-shared`) instead of `evidence.non_empty`; 23 keep `non_empty` because their generated step id leaves no room for the name in the 100-character stem, and gated (`not_applicable`/`skipped`) tests keep `non_empty`.
- Not run on the reference Wallet: the emulator was unreachable.

## Wallet flows follow the FCAF expected outcome, 20/11/2026

`fcaf-exercise-wallet-generic` accepted any final screen (success, no-match, `invalid request`, `Oups! Something went wrong`, Home) and shared whenever consent appeared, so a DNS failure (ProtocolMessages 145 on 18/11, unable to resolve the production host) or a refusal ended in a successful step. 112 of its 116 relying-party steps now use the action matching what the consuming tests' FCAF sources require, never what the reference Wallet does:

- 56 → `fcaf-engagement-haip-vp` (presentation expected). This includes the steps the reference Wallet cannot complete (DID, `verifier_attestation:`, `redirect_uri:` Client Identifiers, claimless queries): their steps now fail along with their tests.
- 52 → `fcaf-expect-request-rejected` (error, no-match or discontinuation expected).
- 4 → `fcaf-observe-request`: ProtocolMessages 145/146 (precondition the harness cannot build), 151 (FCAF profile: Wallet without `mso_mdoc`) and 028; their tests are `not_applicable` and only read the delivered request.
- Metadata 135/136 carry valid requests and would fit `fcaf-observe-request`, but it leaves consent unanswered and the next step of the same scenario starts with `fcaf-engagement-haip-vp`, which has no `launchApp`; they use `fcaf-engagement-haip-vp`.
- 154-157 stayed on the generic action here; superseded by the 20/11 run review fixes above.

No wallet action file changed, so no `wallet_actions` re-import is needed. PID injection is unchanged (265 `fcaf-issue-pid` entries). Not run on the reference Wallet yet.

## Run review fixes, 13/11/2026

A review of the 12/11/2026 relying-party run (`fcaf_assessment_0a83f5cgx2`) found these wrong verdicts, now fixed:

- `WS_RP_MS_ProtocolMessages__091`, `__093`: false failures. Capture recorded five of the seven encrypted `invalid_request` responses without `raw.presentation_response_decrypted`, so `oid4vp.no_presentation_returned` read `presentation_valid=false` as a presentation. `findWalletError` now also reads the Wallet's error from Credo's `The wallet returned an openid4vp authorization error response.` message in `checks.errors`; replayed against the run's seven 093 sessions, all pass with `invalid_request`.
- `WS_RP_IA_MainInteraction__046`: passed on the ordinary baseline presentation; now `fcaf.skipped` until Capture has a credential whose presentation exceeds the user-agent URL limit.
- `WS_RP_IA_MainInteraction__003`: `credentials_match` only checked that a `vp_token` existed; now `trusted_authorities_match`, as the inventory row already said.
- `WS_RP_SM_RpIntegrity__010`: was `fcaf.skipped` for a Capture `500` that `verifier_attestation` no longer returns (22/10/2026). It now runs on the default `pipeline.rp-integrity.verifier-attestation` session (owned by that scenario, no longer by `dcql-baseline`) with 008's assertions, assuming the operator configured the Wallet to trust the fixture attestation issuer. Expected to fail on 2026.09.42, which does not support the prefix (RI-WALLET-029).
- Report evidence keying: `Report.Evidence` was keyed by evidence name, so the last test binding a shared name (`session`, `visual_evidence`, …) overwrote every other test's record. It is now keyed by the binding's `from` path, and each `executed_tests[].evidence[]` entry carries that `key`; the PDF reads records through `ExecutedTest.EvidenceRecordKeys`, presentation screenshots come from each test's own evidence, and the webapp maps assertion evidence names through `key` (falling back to names for reports stored before the change).
- Failure messages: a missing vp_token now reads "wallet returned no vp_token" instead of "not an object keyed by credential query ID"; DCQL and `oid4vp.error_response_required` failures without a presentation append the Capture session's account (`verifier session request_retrieved: the wallet retrieved the request and sent no Authorization Response`, `… answered with error "…"`, `… never retrieved the request`); the required-error modes report a shared credential as "wallet returned a vp_token, expected error …"; `evidence.screenshot_named` no longer blames the 100-character cap when no stored stem reached it.
- Scenarios that tested the wrong defect (all request bodies probed on production Capture 13/11/2026, each `201` with the intended delivered request): 086 now sets only `/dcql_query/credentials/0/claim_sets` and keeps `claims` (with an `id`); 108's `claim_sets` references the claim that has an id, so the claim without one is the only defect; 051 keeps Capture's `x509_hash` Client Identifier in the Request Object and sends another well-formed `x509_hash` value outside; 026 and 027 are `not_applicable` (their precondition is a transaction data type the Wallet supports, and 2026.09.42 supports none), keeping the delivered-defect assertions; 158 and 159 note that a pass cannot tell the credential_ids rule from the unsupported `payment` type, and 159's entry now references an optional query of the request for a credential no Wallet holds; 034's and 043's unmatched queries ask for a claim; 048 adds a `text/html` Request URI response next to `application/json`, which the Wallet lists in its `Accept` header.
- `CAPTURE_WALLET_API.md` resynced to upstream `07bd5f0`: Credential Error Responses are never encrypted, and Wallet Authorization Error Responses are acknowledged with `200 {}`.

## Wallet action cleanup, 12/11/2026

Removed 18 wallet flow files; the manifest went from 41 to 31 actions, and every file under `wallet/` is now registered.

- Dead, no references: `getcredential-pid-formeu-issuer-eudiw-dev`, `verifycredential-pid-formeu-issuer-eudiw-dev`, `choose-eudi-wallet`, and the unregistered `obtain-pid-mdoc`, `obtain-pid-sdjwt`, `onboarding`, `pipeline-pid-presentation-mdoc-all-claims-elements`, `pipeline-pid-presentation-sdjwt-all-claims` (their `runFlow.file` targets did not exist).
- `fcaf-reject-invalid-dcql` → `fcaf-expect-request-rejected` (`dcql-credential-id-duplicate`, `dcql-credential-sets-empty`; tests 066 and 058 unchanged).
- Identical flows merged: `fcaf-callback-redirect` + `fcaf-exercise-unknown-response-parameter` + `fcaf-exercise-unknown-request-and-response-parameter` → `fcaf-exercise-wallet-redirect`; `fcaf-exercise-non-json-response` + `fcaf-exercise-http-error-response` + `fcaf-exercise-no-redirect-response` → `fcaf-exercise-wallet-error` (screenshot `wallet-error`; `MainInteraction__066`, `ProtocolMessages__125`, `__126` assert that name); `fcaf-observe-wallet-after-denial` + `fcaf-observe-wallet-after-par-response` → `fcaf-observe-wallet`.
- `fcaf-exercise-trusted-authorities-values-empty-string` drove both deeplinks in one flow; `dcql-trusted-authorities-values-empty-string` now runs one `fcaf-expect-request-rejected` step per variant, and `ProtocolMessages__094` checks `evidence.non_empty` per variant instead of `minimum_items: 2`.
- Kept, pending a reference Wallet run: the five positive presentation variants (`fcaf-present-all-credentials`, `-allowed-claim-path-components`, `-claims-union`, `-two-credentials`, `-same-credential-multiple-queries`) look replaceable by `fcaf-exercise-wallet-generic`, but their card taps must first be shown unnecessary for Share.
- credimi.io still holds `wallet_actions` records for the removed names; `fcaf sync` creates the three new ones.

## Status-reference probes share on consent, 12/11/2026

The `status-reference-rejection` and `mdoc-status-reference-rejection` probes (Metadata `084`, `086`, `087`, `089`, `090`, `092`, `096`, `097`, `099`, `100`; 20 probes) moved from `fcaf-expect-credential-absent` to `fcaf-expect-request-rejected`. A Wallet that kept the malformed credential now shares it on the consent screen, so the Verifier records the presentation and `claims_values_no_match` fails on protocol evidence. Before, the probe failed without sharing, the session stayed `request_retrieved` and only `evidence.screenshot_named` `no-match-notice` failed the test, which also failed a compliant Wallet that refuses silently or returns Home.

- Tests replace `evidence.screenshot_named` with `evidence.non_empty` on the probe screenshots. `claims_values_no_match` is engagement guarded, so a Wallet that never retrieved the request blocks instead of passing.
- `cmd/fcaf-pipeline-gen` counts a `fcaf-expect-credential-rejected` offer as an issuance (`issuesCredential`): the probe's Share spends that credential, so no PID is injected before it (`TestRefusedOfferAnswersItsOwnProbe`). Aggregate step count unchanged; only the 20 probe action ids differ.
- `fcaf-expect-credential-absent` stays for `MainInteraction__032` (sharing would spend the under-18 PID its matching presentation needs), the `ProtocolFlow__002e_UF` and `ProtocolMessages__043` engagement controls, and the attestation-provider `031b_UF` probe.
- Not run on the reference Wallet yet.

## Attestation-provider 031b_UF probes with the strict absence action, 11/11/2026

`credential-request-denied` probed for the denied `pid_person_b` (`family_name` Bianchi) with `fcaf-expect-no-matching-document`, after an injected `pid_default` (Rossi) that could never match the probe. The probe now uses `fcaf-expect-credential-absent` (tagged `ws_ap`), so no PID is injected (AP aggregate 48 → 47 steps), and `WS_AP_IA_MainInteraction_031b_UF` also asserts `evidence.screenshot_named` `no-match-notice` on the probe's screenshots, because the probe no longer shares on a Wallet that kept the credential.

- Reference Wallet 2026.09.42 on `emulator-5554`, production Capture: PAR 201, authorize and redirect 302, token and nonce 200, `/credential` 400; `fcaf-expect-credential-rejected` passed and the Bianchi probe showed the no-match notice, session `request_retrieved`, nothing shared. A first attempt stopped on `Issuance request` with no request recorded (the Accept tap did not register); the retry went through.

## Credential type in the generator's instance accounting, 11/11/2026

`cmd/fcaf-pipeline-gen` counted instances by format only, so the degree SD-JWT VC of `interaction-degree-sdjwt` (034c–034g, one degree issued for five presentations) counted as an SD-JWT PID: after the first presentation it injected a `pid_default` before each of the other four, which no `vct urn:credimi:degree:1` query can match.

- SD-JWT instances are now keyed by `vct` (`sdJWTFormat`; Capture configurations name it before `.sd-jwt`, the EU PID maps to `urn:eudi:pid:1`). mdoc stays keyed by format, because the domestic and EU PID mdoc share the doctype `eu.europa.ec.eudi.pid.1`. A type the scenario never issued resolves to the PID (`resolveFormat`), so the near-miss scenarios (`not-the-wallet-pid`, `urn:missing`, …) generate as before. A presentation of a type the scenario issued with none unspent fails generation, since the generator issues only PIDs (`TestPresentationsSpendTheirOwnCredentialType`).
- The degree scenario issues one degree before each presentation. Aggregate 1445 → 1449 steps; no other scenario's steps changed.
- Reference Wallet 2026.09.42 on `emulator-5554`: a degree presented twice without a new issuance was accepted both times, and after three presentations both held degrees still showed `1/1`, while a presented PID showed `0/1`. The Wallet's reuse policy spends PIDs once but reuses this attestation, so the old pipeline would not have failed 034d–034g on this Wallet; one issuance per presentation keeps them independent of a Wallet's reuse policy at the cost of four issuances.

## Engagement controls for request_uri_not_retrieved, 11/11/2026

`WS_RP_IA_ProtocolFlow__002e_UF` and `WS_RP_MS_ProtocolMessages__043` decided their verdict with `oid4vp.request_uri_not_retrieved`, which passes whenever Capture recorded no retrieval and is outside the wallet-engagement guard. With `fcaf-expect-request-rejected` (never fails, unconditional `request-refused` screenshot for `evidence.non_empty`), a Wallet that never handled the link passed both.

- Each scenario now opens an engagement control on the same invocation path with valid parameters (`openid4vp://` by-reference POST for 002e, Capture's HTTPS `request_uri` for 043), pinned to `document_number` `CREDIMI-ENGAGEMENT-CONTROL`, which no credential carries, through `fcaf-expect-credential-absent` (no share, no injected PID). Both tests now also assert `oid4vp.request_uri_retrieval` `method: POST` on the control. 002e still accepts a silent refusal, as its source allows. Aggregate 1439 → 1445 steps.
- Reference Wallet 2026.09.42 on `emulator-5554`: the DELETE request and the HTTP `request_uri` target stayed `created` (the Wallet showed `Oups! Something went wrong` for the DELETE one); both controls reached `request_retrieved` with a POST retrieval and the no-match notice.

## MainInteraction 032 probes before spending the under-18 PID, 11/11/2026

`pid-under-18-constraint` presented the single-use `pid_under_18` instance (`present-under-18-match`) before the `age_over_18: true` probe, so the probe met a Wallet with no usable under-18 PID and showed the no-match notice whether or not the Wallet enforces the constraint: the same vacuous pass as `033` (15/10/2026). The generator also injected a `pid_default` before the probe that its pinned `birthdate: 2012-03-04` could never match.

- The probe now runs first and uses `fcaf-expect-credential-absent` (never shares, no injected PID), so the under-18 PID is unspent for the matching presentation after it. `wallet_withholds_the_pid_from_the_over_18_constraint` now pins `age_over_18 = true`. The action's documentation covers this second use: a request pinned to a value only a credential of the scenario carries. Aggregate 1440 → 1439 steps.
- Reference Wallet 2026.09.42 on `emulator-5554`, production Capture: issuance `credential_issued` with `credential-added`; probe showed the no-match notice with the PID held (`no-match-notice` stored, session `request_retrieved`, nothing shared); the matching presentation then reached `presentation_validated`.

## Status-reference probes are strict absence probes, 11/11/2026

The SD-JWT (`084`, `086`, `087`, `089`, `090`) and mdoc (`092`, `094`, `096`, `097`, `099`, `100`) status-reference scenarios issued each malformed token on a claim-set fixture, two of which were reused (`CREDIMI-DEMO-CASE`, `CREDIMI-DEMO-UMLAUT`), and probed with `fcaf-expect-no-matching-document`, which shares on a consent screen. The generator also injected a `pid_default` PID before every probe (20 issuances); its `CREDIMI-DEMO-001` could never match a pinned probe, so it added runtime and no evidence.

- Capture `d000c7b` (deployed) accepts `document_number` on `POST /sessions` and records it at the top level of the issuance capture, for SD-JWT and mdoc, with a malformed `status_reference` too. Each sub-case now issues the baseline PID with its own `CREDIMI-SDJWT-<SHAPE>` / `CREDIMI-MDOC-<SHAPE>` number and no `fixture_id`; probes pin that number without `multiple`.
- New action `fcaf-expect-credential-absent`: passes only on the no-match notice (screenshot `no-match-notice`), otherwise screenshots `absence-probe` and fails without sharing. `cmd/fcaf-pipeline-gen` injects no PID before it (`probesAbsence`); `TestAggregateHoldsACredentialForEveryPresentation` asserts that. Aggregate 1460 → 1440 steps.
- Tests assert `json.field_equals` on `document_number`, `dcql.response_satisfies_constraints` `claims_values_no_match` pinned to it (wallet engagement guarded), and `evidence.screenshot_named` `no-match-notice`. The screenshot assertion is what fails a Wallet that kept the token, since nothing reaches the verifier. `oid4vp.malformed_status_credential_absent` had no other user and was removed; its RFC 3986 helpers moved to `oid4vci_ws_ap.go` for `rfc3986URIProblem`.
- Engine smoke on synthetic evidence: rejection passes; kept-and-not-shared, kept-and-shared and a probe pinned to another number fail; a never-fetched request blocks the DCQL assertion and fails the test on the missing notice.
- Reference Wallet 2026.09.42 on `emulator-5554` (Pixel 7, Android 17, existing wallet state, no reset), Maestro CLI, production Capture: the `__084` offer (`CREDIMI-SDJWT-STATUS-WITHOUT-STATUS-LIST`) reached `View details`, so `fcaf-expect-credential-rejected` failed and Capture recorded `credential_issued` (RI-WALLET-009 still holds). The pinned probe showed the consent screen listing the Credimi Demo PID; `fcaf-expect-credential-absent` stored `absence-probe`, failed on its final assertion and never shared: the verifier session stayed `request_retrieved` with no wallet response. Fed to the engine, those real sessions give `__084` fail on `wallet_showed_the_no_match_notice` only. Control probe for `CREDIMI-SDJWT-NEVER-ISSUED`: no-match notice, both screenshots, flow passed.

Still open: the `wallet_actions` record on credimi.io must be created from the import file before the aggregate runs. The emulator wallet now holds the malformed `CREDIMI-SDJWT-STATUS-WITHOUT-STATUS-LIST` PID; the aggregate resets the wallet per scenario, a manual probe without reset does not.

## Relying-party stored wallet actions, 30/10/2026

Extracted 26 inline `action_code` occurrences across 22 relying-party scenarios into 25 reusable actions under `config_templates/fcaf/imports/forkbomb-bv-andrea/wallet/`; the two identical invalid-DCQL flows share `fcaf-reject-invalid-dcql`. Replaced every inline occurrence with a stored `action_id`, registered the new actions in `wallet-actions.yaml`, and added `ws_rp` to all 37 actions referenced by the regenerated relying-party pipelines, in both the manifest and Maestro headers.

Validation: `make fcaf-generate`; `go test ./cmd/fcaf-pipeline-gen ./pkg/fcaf/... ./pkg/internal/pipeline`; `pre-commit run check-yaml`; comparison of every extracted flow body with its original inline block confirmed no Maestro command changes beyond the intentional `DEEPLINK`/`DEEPLINK_*` to `deeplink`/`deeplink_*` normalization and quoting two ID selectors for standalone YAML validity; generated-pipeline checks found no inline or embedded Maestro code, no uppercase deeplink parameters, and no missing registrations or tags. `git diff --check` passed. No emulator run was needed because each parameter and its Maestro references were renamed in lockstep with no command changes. No next test candidate is associated with this refactor.

## Attestation-provider stored wallet actions, 30/10/2026

Extracted the two observation-only inline flows into `fcaf-observe-wallet-after-denial` and `fcaf-observe-wallet-after-par-response`, replacing their scenario `action_code` blocks with stored IDs and registering both actions. Neither flow consumes a deeplink; every attestation-provider step that opens one already used the lowercase `deeplink` parameter. Added `ws_ap` to all nine actions referenced by the generated attestation-provider pipeline, in both the manifest and Maestro headers.

Validation: `make fcaf-generate`; `go test ./cmd/fcaf-pipeline-gen ./pkg/fcaf/... ./pkg/internal/pipeline`; `pre-commit run check-yaml` on the changed attestation-provider files; generated-pipeline checks found 20 stored-action references, no inline or embedded Maestro code, no uppercase deeplink parameters, and no missing registrations or `ws_ap` tags. `git diff --check` passed. No emulator run was needed because the observation commands were preserved exactly. No next test candidate is associated with this refactor.

## Reference wallet 2026.09.42-Demo (verified 25/09/2026)

The Maestro actions were re-verified on `eu.europa.ec.euidi` 2026.09.42 build 42
(AVD `credimi`, `emulator-5580`) against `https://beta-capture-wallet.credimi.io`.
The reference wallet the actions were written for was 2026.06.38.

UI contract changes fixed in `config_templates/fcaf/imports/forkbomb-bv-andrea/wallet/`
and in every inline `action_code` under `scenarios/`:

- Consent screen title is `Data sharing request`, no longer `DATA SHARING REQUEST`.
  Maestro matches an element's full text, so the old uppercase selector never matches.
- Credential-offer screen is `Issuance request` with `Accept` / `Cancel`; the `Add`
  button is gone.
- Claim labels are `Given Name`, `Family Name`, `Nationalities` and a lowercase
  `address` group, not `Given Name(s)`, `Nationality`, `Address`.
- The error screen headline is exactly `Oups! Something went wrong`; the bare
  alternative `Something went wrong` never matched and only passed while the wallet
  discontinued silently to Home. 2026.09.42 shows the error screen instead.
- After a successful share the wallet stays on `Authentication successful` /
  `You successfully shared the following information with` with `Close`; it does not
  return to Home, so terminal waits must accept that screen.
- The wallet is reachable through the Digital Credentials API now: Chrome asks
  `Do you trust this site with your data?` (`Continue`), then the platform picker
  (`Agree and continue`), then the wallet unlock and the normal consent screen.
- A PIN keyboard left open covers the bottom action bar and hides `Share` / `Accept`
  from the hierarchy. Every PIN entry needs `hideKeyboard`.
- Stable ids that still hold: `request_screen_requested_document_N`,
  `document_success_screen_document_N`, `request_screen_button`,
  `biometric_screen_pin_text`, and the new `pin_text_field_0..5`.

Verified green on 2026.09.42: `onboarding-1`, `unlock-wallet`,
`getcredential-generic-credential-without-authentication`,
`fcaf-exercise-wallet-generic`, `fcaf-expect-request-rejected`,
`fcaf-expect-no-matching-document`, `fcaf-engagement-haip-vp`,
`fcaf-submit-request-object-by-value`, `fcaf-dc-api-present`.

### Latent Maestro flow defects found while re-verifying

All three made the affected flows unrunnable long before 2026.09.42; they only
surfaced now because nothing had executed them.

- 30 of the 58 inline `action_code` blocks were not valid YAML. Two causes: one
  list item indented under the previous mapping, and `${env.X}` written inside a
  YAML flow mapping, where the braces parse as a nested mapping. Maestro reports
  `Parsing Failed at <file>:<line>`. Quote the reference (`"${X}"`) when it sits
  inside `{ }`.
- `${env.DEEPLINK}` does not resolve: Maestro evaluates `${...}` as JavaScript and
  has no `env` object, so it raises `Cannot read property 'DEEPLINK' of undefined`.
  The parameter is injected as a bare name, so the reference is `${DEEPLINK}`,
  which is what the flows that had actually been run already used. All 34
  occurrences were normalised.
- PIN entries that did not call `hideKeyboard` left the numeric keyboard over the
  bottom action bar, which removes `Share` and `Accept` from the hierarchy. 83
  insertions across scenarios and actions.

### Protocol-level regressions, resolved 25/09/2026

1. Unencrypted response modes are refused. Every presentation answers
   `HAIP profile requires an encrypted response mode (direct_post.jwt or dc_api.jwt)`
   and shows the error screen. This is independent of `scheme`; `openid4vp://` behaves
   the same as `haip-vp://`. All 177 `response_mode: direct_post` steps were migrated
   to `direct_post.jwt`. No test mandates the unencrypted mode: no assertion carries
   `value: direct_post`, the `response-encryption-*` and `dcql-session-encryption`
   scenarios that do test response modes already used `direct_post.jwt` or `dc_api*`,
   and `WS_RP_IA_Supportive__001` tests the Section 8.3 redirect-URI mechanism, which
   `direct_post.jwt` supports. All 193 distinct session bodies were replayed against
   the live Capture verifier and returned `201`.
1a. A second delivery shape carried `response_mode=direct_post` as a URL query
   parameter in hand-built `eudi-openid4vp://` deep links assembled by `evalScript`,
   unsigned and pointing at a fictitious `example.com` response URI: 54 request
   variants across 10 scenarios owning 15 tests. A control run proved the evidence
   had become worthless — a request carrying a perfectly valid DCQL was refused
   identically, so the rejection no longer attributed to the malformed member. All 54
   are now Capture sessions that carry the malformed query through
   `request_mutation.request_object.set["/dcql_query"]`, and each test's evidence is
   bound to `raw.authorization_request_delivered` rather than to a `json-parse`
   literal. Every one was replayed against Capture: `201`, with the delivered query
   byte-identical to the declared malformed query. All ten flows run green on the
   emulator.
2. Credential instances are single-use. Capture Wallet advertises no
   `batch_credential_issuance`, the wallet issues one instance and the Documents list
   shows `0/1` after the first presentation, after which every request answers
   `The requested document is not available in your EUDI Wallet`. Reuse policy landed
   upstream in 2026.07.39 (PR #621). `cmd/fcaf-pipeline-gen` now emits an issuance
   session plus `getcredential-generic-credential-without-authentication` per `Share`
   a flow performs, reusing a scenario's own issuance when it has one. A presentation
   the wallet refuses before consent does not spend an instance and gets no injected
   issuance, so the wallet does not accumulate unused documents.
   `TestAggregateHoldsACredentialForEveryConsumingPresentation` guards the invariant;
   it reports 119 starved presentations on the pre-change pipeline.
3. `wallet-actions.yaml` still declares `version: 2026-06-38-demo` and `onboarding-1`
   is tagged `2026.06.38`. Not bumped because that identifier may bind to a
   `wallet_versions` record on credimi.io.
4. `client_id_scheme: x509_san_dns` returns `500` from the beta Capture deployment
   (`domain of the OpenID4VCI issuer does not match a SAN DNS name in the x5c
   certificate`), independent of response mode. It affects
   `response-uri-controls.create-invalid-response-uri` and is a Capture-side
   certificate issue, not a pipeline one.
5. `client_metadata` nested inside `presentation_request` is discarded by Capture,
   which documents it as top-level only. CORRECTED 14/10/2026:
   `dcql-protocol-messages-145` and `-146` now pass it at the session-body top
   level (a live probe confirms the member is delivered in the signed Request
   Object), so the source's "request includes client_metadata" precondition
   holds. Both tests are `fcaf.skipped` because the harness cannot put their
   precondition in place: it has no way to store trusted client metadata in the
   Wallet before a request arrives (145), and no trusted-registry entry that
   pre-registers a Capture verifier (146). CORRECTED 14/10/2026: the earlier
   reason ("every Capture session is a new `x509_hash` client") was false. The
   `x509_hash` Client Identifier is a stable SHA-256 of the deployed verifier
   certificate; `GET /openid4vp/client-identifiers` returns the same value on
   every call, so the Wallet could in principle hold metadata for it.
6. Malformed-request tests now assert the normative outcome. A test states what the
   Wallet must do; if the reference Wallet does not do it, the test fails and the
   defect is reported upstream. It is never softened to keep a run green.
   `oid4vp.no_presentation_returned` (`pkg/fcaf/validators/generic.go`) fails a
   Verifier session that reached `presentation_validated` or `presentation_invalid`,
   that carries `decoded_presentations`, or whose `checks.presentation_valid` was
   recorded at all: any Authorization Response means the Wallet did not reject.
   48 assertions were added across the ten migrated scenarios' owning tests, each
   bound to `<key>_session` -> `${{ fetch-*.outputs.body }}`.
   The flows had to change to match: on a consent screen that lists `Requested data`
   they now tap `Share` and complete the PIN instead of cancelling, so a tolerant
   Wallet produces a real Authorization Response the Verifier records. A consent
   screen without `Requested data` is the no-match screen, whose `Share` button does
   nothing, so it is dismissed with `Cancel`.

### Reference wallet 2026.09.42 non-conformance, ready to report upstream

Observed with a credential available in the Wallet, each variant isolated against
`beta-capture-wallet.credimi.io`. Rejection means the session stopped at
`request_retrieved`; an answer means it advanced to `presentation_*`.

| Malformed member | Wallet |
| --- | --- |
| `claims: null` | rejects |
| `claims` = `true`, `false`, `0`, `73`, `"not-an-array"`, object | answers |
| `claim_sets` non-array, same six values | answers |
| `trusted_authorities[].type` non-string, all seven values | answers |
| `trusted_authorities[].values` non-array, all seven values | answers |
| `trusted_authorities[].values` items non-string, all seven | answers |
| `trusted_authorities[].values` containing an empty string | rejects |
| `trusted_authorities[]` without `values` | answers |
| `require_cryptographic_holder_binding` = `"true"` (string) | answers, and the Verifier validated the presentation |
| `require_cryptographic_holder_binding` numeric and other string forms | answers |

The string `require_cryptographic_holder_binding` case is the cleanest report: a
single isolated run produced `presentation_validated` with `dcql_query_matched:
true`, so the Wallet both accepted a non-boolean and satisfied the query from it.

### `WS_RP_SH_Cryptography_CryptographicHash_010`, implemented 25/09/2026

The source requires that a Wallet which supports only SHA-256 does not present a
credential digested with another hash function. Capture's `digest_algorithm`
issuance option creates that credential while Credential Issuer Metadata keeps
advertising SHA-256 only, which is the source's precondition exactly.

`fcaf-wallet-solution-relying-party-credential-digest-algorithm` issues a
SHA-384 `pid_person_b` and then queries `family_name` restricted to `Bianchi`.
The fixture choice is the isolation: no other fixture carries that family name,
so a SHA-256 credential the Wallet holds from an earlier scenario cannot satisfy
the query and mask the result. The verdict reads the digest algorithm of what
came back, not the screen the Wallet showed.

`sdjwt.presentation_digest_algorithm_unsupported` distinguishes the two outcomes
the source separates. Withholding the credential is `pass`. Presenting it is
`not_applicable`, not `fail`: the source scopes itself to a Wallet that does not
support other hash functions, and a Wallet that presents has demonstrated it
does. Reporting that as a defect would be a false bug report.

Observed on 2026.09.42: the Wallet stored the SHA-384 credential and presented
it, `presentation_validated`, `decoded_presentations[pid_sha384][0]
.digest_algorithm = "sha-384"`. The test therefore reports `not_applicable`,
with both issuance assertions passing. Ownership moved off
`fcaf-wallet-solution-relying-party-dcql-cryptography`, whose
`jwt.payload_field_presence` on a `hash` field decided nothing about this test.

### `WS_RP_IA_MainInteraction__033` numeric data-type axis, added 25/09/2026

The source's B2 trap is a credential of the same type holding a float where the
query constrains an integer. Two facts make that unbuildable as a PID:

- No PID or degree fixture carries a numeric claim. Capture's numeric test
  credential is a separate type, `urn:credimi:numeric-claims:1`, holding only
  `kg: 70.5`; upstream states it is not a PID claim or a PID schema version.
- OpenID4VP 6.4 restricts DCQL `values` to strings, integers and booleans, so a
  float constraint cannot appear in the PID query at all. Credo refuses it at
  session creation with `Invalid integer: Received 70.5`, which also rules out
  a float-valued positive control.

The axis therefore runs as its own pair of requests inside
`fcaf-wallet-solution-relying-party-dcql-combined-value-constraints`. An
unconstrained `multiple: true` query on the numeric type proves possession and
discloses `kg: 70.5`; a second query constraining `kg` to the integer `70` must
then be withheld. The seven-fixture PID query is untouched, so the deviation is
contained to the one axis the PID fixtures cannot express.

Observed on 2026.09.42: possession probe `presentation_validated` disclosing
`70.5`, trap `request_retrieved` with no response. Both new assertions pass, so
the reference Wallet matches numeric values by type as the source requires.

## Git state at handoff

- Repository: `/home/puria/src/github.com/ForkbombEu/credimi/PR/1295`
- Detached HEAD: `54373c673c4d2e65118df2f77d32642dfba16e97`
- Shared push target: `origin HEAD:feat/fcaf-test`
- Worktree was clean before adding this memory and skill.
- Catalog count: 182 tests after the uncommitted case 094 implementation.

Recent commits:

- `54373c67` case 089, missing trusted-authority type, plus `request_rejected` validator mode
- `016077d6` case 088, unsupported trusted-authority type
- `b9978313` case 087, repeated queries matching the same PID
- `49822612` case 086
- `031de948` case 085
- `6c9d1fb9` case 084
- `5e80ac16` case 083
- `5821662d` case 082
- `12c466dc` case 081
- `d5c029ac` case 080

## Current scope

Implement mandatory wallet-solution/relying-party tests one at a time. Skip TSL/MTSL, W3C Digital Credentials API, and CAW tests. Keep reusable YAML in the repository, not SQLite.

Scope change, 22/09/2026: the OpenID4VP Digital Credentials API (`dc_api` and
`dc_api.jwt` response modes) is now **in scope**. The user authorised it after
the Capture Wallet refresh showed the service already supports those response
modes. This only covers the OpenID4VP DC API; the separate W3C Digital
Credentials API tests stay out of scope.

## Aggregate validation architecture

On 27/08/2026, maintainer removed legacy FCAF orchestration. `/api/fcaf/run`, assessment/precondition workflows, catalog precondition definitions, and `fcaf run --tests-file` must stay removed. Validators consume exact named aggregate pipeline outputs directly.

Maintain 112 evidence-producing source definitions under `config_templates/fcaf/wallet_solution/relying_party/scenarios/`. `make fcaf-generate` combines them into one deployable pipeline, prefixes scenario step IDs, continues after scenario failures, merges 115 exact evidence sources, and runs one final `fcaf-validation` over all 559 tests. `pipelines/` contains only this generated complete-validation pipeline, so sync/run creates one top-level FCAF execution.

## Happy flow aggregate pipeline

On 31/08/2026 `cmd/fcaf-pipeline-gen` gained a third generated pipeline,
`fcaf-wallet-solution-relying-party-happy-flow-validation.yaml`: the
shared-evidence positive batch of the FCAF catalog, deliberately NOT the
complete assessment. `happyFlowScenarioNames` selects the 14 scenarios that
own every positive test batch (>= 5 positive tests each): 423 test IDs, 17
evidence sources, 53 steps, 21 mobile-automation actions. Excluded: all
negative tests and the fragmented one-test-per-interaction DCQL tail that
only the complete validation aggregate covers. Reuses only existing wallet
actions (`onboarding-1`, `getcredential-generic-credential-without-authentication`,
`fcaf-engagement-haip-vp`); no new Maestro actions are needed. The
maintainer rejected both a positives-only aggregate of all 75 positive
scenarios (500 tests, ~86 wallet actions, "full assessment minus negatives")
and a strict single-presentation flow (72 tests, below the 200+ check
expectation). Deployment to the fcaf-1 org on credimi.io: apply the CLI org
rewrite (`forkbomb-bv-andrea/` -> `fcaf-1/`), drop `runtime.global_device_id`,
and upload the record; the webapp queue flow injects the UI-selected device
as `global_device_id` at queue time. `installed_from_external_source` is a
platform sentinel (use the wallet pre-installed on the device host), not a
wallet_versions lookup, and needs no org rewrite.

## Happy flow fcaf-1 deployment incident

The first credimi.io/fcaf-1 run of the happy flow pipeline (31/08/2026,
17:21) failed during workflow setup: `markExternalInstallSteps` resolved
`workflowengine.AsString(nil)` — the literal string `"<nil>"` — as an
action identifier for the eleven `installed_from_external_source` steps
that carry inline `action_code` and no `action_id`, so the canonify
validate endpoint returned CRE310 `invalid path "<nil>"`. Two-part remedy:

1. Repo fix (uncommitted in the fcaf-happy-flow worktree):
   `markExternalInstallSteps` now skips sentinel steps without a string
   `action_id`; regression test
   `TestMarkExternalInstallStepsSkipsInlineActionCodeSteps` fails on the
   unfixed code. Deploy with the next server release.
2. Instance-side pipeline shim (record `7j70w1pf7pqpl23`, patched 17:27):
   those eleven steps now declare
   `action_id: fcaf-1/eudiw-beta-wallet/fcaf-engagement-haip-vp`
   (category `verify-credential`, never `install-app`). Execution is
   unchanged because the mobile-automation child workflow runs
   `payload.ActionCode`, not the stored action; the shim only feeds the
   category lookup. Replace the shim with the repo fix once deployed.

The complete-validation pipeline hits the same setup bug on any current
server build; it is not fcaf-1-specific.

Every test has exactly one scenario owner. Do not restore sole-output fallback: one wallet interaction must never stand in for incompatible scenarios. A complete run may still contain many sequential wallet interactions. Mock-verifier-blocked tests must report blocked/failed from missing real evidence, never synthetic conformance passes.

## Case 087

The request uses two IDs, `pid-query-one` and `pid-query-two`, both matching PID SD-JWT VC `urn:eudi:pid:1` and requesting `given_name`.

Verified evidence:

- Two PID cards appeared in one consent screen.
- Both request accordions exposed `Given Name(s)`.
- Manual sharing succeeded to `EUDI Remote Verifier`.
- Both result accordions exposed the same expected given-name value.
- A fresh verifier transaction returned VP-token entries for both query IDs.

Follow-up: inventory row 087 still describes an earlier `Credential not found` failure. Reconcile it with the later successful evidence and run the final committed Maestro flow completely green after clearing Chrome.

## Cases 088 and 089

- 088: `trusted_authorities` contains `type: unsupported`.
- 089: `trusted_authorities` omits `type`.
- Both now use `mode: request_rejected`; do not revert to `no_match`.
- Emulator 089 returned Home after the malformed request, which is the allowed discontinuation outcome.

Follow-ups:

- Synchronize the emulator-tested 089 leaf flow with the pipeline's inline `action_code`; verify unlock before and after `openLink`.
- Rerun 088 on the emulator after the validator change.
- Review synthetic `json-parse` evidence containing `error: invalid_request`. The observed 089 behavior was discontinuation, not a displayed or captured `invalid_request` response.

## Case 090

OID4VP 6.1.1 defines the required property as plural `values`; the FCAF prose uses singular “value” descriptively. The implemented request keeps valid `type: aki` and omits `values`.

Assertions independently prove that `type` is present, `values` is absent, the request is rejected/discontinued, and visual evidence exists. A clean Maestro run after clearing Chrome returned the wallet to Home without consent or success, satisfying the allowed discontinuation outcome.

## Case 091

`WS_RP_MS_ProtocolMessages__091` rejects `trusted_authorities.type` when it is not a JSON string. The implemented matrix covers `null`, `true`, `false`, `0`, a non-zero number, array, and object. Every request keeps `values` as a valid non-empty string array.

The dedicated `trusted_authority_property_type` validator proves the nested property is present and has the wrong JSON type, rejects evidence for a missing `type`, requires valid `values` while testing `type`, and fails if the wallet returns a credential. A clean Maestro run after clearing Chrome completed all seven variants. The final UI hierarchy showed Home, so the observed wallet behavior is allowed interaction discontinuation, not a captured `invalid_request` response.

## Case 092

`WS_RP_MS_ProtocolMessages__092` rejects `trusted_authorities.values` when it is not a JSON array. The implementation uses the normative plural property despite the FCAF source's singular `value` wording; that discrepancy is already documented in `TEST-AUTHOR-FEEDBACK.md`.

The matrix covers `null`, `true`, `false`, `0`, a non-zero number, string, and object while preserving `type: aki`. The nested validator requires `values` to be present, verifies its JSON type, requires `type` to remain a non-empty string, and fails if a malformed request returns a credential. A clean Maestro run after clearing Chrome completed all seven variants and produced seven screenshots.

## Case 093

`WS_RP_MS_ProtocolMessages__093` rejects an array-valued `trusted_authorities.values` property when any array item is not a JSON string. The dedicated `trusted_authority_array_item_type` validator requires a non-empty outer array, a valid non-empty string `type`, and at least one item with the invalid type; an all-string array fails the malformed-item assertion. Unit coverage also includes a mixed string plus non-string array.

The matrix covers null, booleans, zero, a non-zero number, nested array, and object items. A clean Maestro run after clearing Chrome completed all seven variants and produced seven screenshots.

## Case 094

`WS_RP_MS_ProtocolMessages__094` rejects a normative `trusted_authorities.values` array containing an empty string. The dedicated `trusted_authority_empty_string_item` validator requires a valid non-empty string `type`, a non-empty array containing only strings, and at least one empty item; non-string items remain case 093 evidence.

The implementation covers a single empty string and a mixed valid-plus-empty array. A clean Maestro run after clearing Chrome completed both variants and produced two screenshots.

## Next candidate

## TextualEncoding 004

`WS_RP_SH_Encoding_TextualEncoding_004` uses a dedicated Capture Wallet DCQL
scenario with the syntactically valid but reversed path
`["street_address", "address"]`. Capture's PID contains the contrasting valid
`address.street_address` claim, so the no-match and `access_denied` assertions
test left-to-right processing rather than merely a missing claim. The scenario
reuses the established no-match Wallet UI flow and retains exact session and
visual evidence.

## TextualEncoding 005

`WS_RP_SH_Encoding_TextualEncoding_005` reuses the existing Capture Wallet
DCQL request for the top-level `given_name` path. The claims-subset validator
requires that exact requested path to be disclosed and `family_name` to remain
absent, proving selective disclosure of a named top-level attribute.

## TextualEncoding 006

`WS_RP_SH_Encoding_TextualEncoding_006` uses a dedicated Capture Wallet query
for top-level `street_address`. Capture's PID has `address.street_address`,
but no root `street_address`, so the test distinguishes a non-matching
top-level claim pointer from a missing fixture. The source accepts a captured
error or interaction discontinuation; the validator rejects any presentation.

## TextualEncoding 007

`WS_RP_SH_Encoding_TextualEncoding_007` uses the dedicated Capture Wallet path
`["given_name", "firstname"]`. Capture's standard PID exposes `given_name` as a
scalar, so applying the second member distinguishes a traversal-type error from
an absent claim. The `wallet_error_required` validator rejects both a
presentation and a silent discontinuation, requiring the protocol error stated
by the source.

## TextualEncoding 009

`WS_RP_SH_Encoding_TextualEncoding_009` uses the dedicated Capture Wallet path
`["address", null, "street_address"]`. Capture's standard PID exposes
`address` as an object with `street_address`, so the null selector exercises
the required non-array failure rather than a missing claim. It reuses the
strict `wallet_error_required` validator to reject both a presentation and a
silent discontinuation.

## TextualEncoding 010

`WS_RP_SH_Encoding_TextualEncoding_010` uses the dedicated Capture Wallet path
`["address", "street_address", 0]`. Capture's standard PID exposes
`address.street_address` as a scalar, so the final integer selector exercises
the required non-array failure. The source example uses a conflicting null
component, but its objective and expected result require a non-negative integer
component; the scenario follows those normative statements and requires an
error without a presentation.

## TextualEncoding 012

`WS_RP_SH_Encoding_TextualEncoding_012` uses the dedicated Capture Wallet path
`["address", "street_address", false]`. The Boolean is an unsupported DCQL
claim-path component, so the Wallet must reject the request before it can
produce a presentation. The scenario asserts the exact component type and
requires an error without a presentation.

## TextualEncoding 013

`WS_RP_SH_Encoding_TextualEncoding_013` uses the dedicated Capture Wallet path
`["address", "unavailable_address_member"]`. It first selects the known PID
address object and then produces an empty selection because the second member
does not exist. The scenario asserts that exact path and requires an error
without a presentation.

## TextualEncoding 014

`WS_RP_SH_Encoding_TextualEncoding_014` reuses the established PID mdoc
presentation flow. Its Capture request includes the valid two-element claim
path `["eu.europa.ec.eudi.pid.1", "given_name"]`; the dedicated DCQL validator
requires that exact path and a returned mdoc containing the element. The mdoc
UTF-8 validator independently proves the selected element is CBOR text.

## TextualEncoding 015

`WS_RP_SH_Encoding_TextualEncoding_015` reuses the same PID mdoc exchange as
case 014. The DCQL assertion proves the first component of the exact path
`["eu.europa.ec.eudi.pid.1", "given_name"]` resolves as the namespace in the
returned mdoc; the mdoc validator separately confirms CBOR UTF-8 encoding.

## TextualEncoding 016

`WS_RP_SH_Encoding_TextualEncoding_016` uses a dedicated PID mdoc flow. Capture
accepted and preserved its absent namespace path
`["org.iso.18013.5.1", "first_name"]` in session
`13aa1df4-e5b8-432f-b208-5454d71bbea0`. The test requires that exact mdoc
query plus a Wallet error and no `vp_token`; it does not accept silent
discontinuation.

## Next candidate

## Pending assertion review (15/09/2026)

`WS_RP_SH_Encoding_TextualEncoding_018` through `020` now have isolated mdoc
Capture scenarios. Their `mdoc_claim_path_error` assertion proves the exact
one-component, non-string-component, or absent-element path; it also requires
a captured Wallet error and rejects any `vp_token`. The paths use the actual
Capture PID namespace `eu.europa.ec.eudi.pid.1`, so 020 isolates a missing data
element instead of accidentally testing a missing namespace.

`008`, `011`, `017`, `021`, and `IssuerIntegrity__014` were moved to Blocked:
the public beta service cannot provision the source `degrees` fixture or the
positive `org.iso.18013.5.1.first_name` mdoc fixture, and exposes no
independently identified trust-anchor certificate needed to prove its absence
from `x5c`. The signed-request probe `c12f2511-84cf-40db-8212-d6e0b1284fae`
did confirm that Capture preserves the relevant request paths; it does not
create the missing Wallet fixture or response evidence.

`WS_RP_SM_DeviceBinding__008` is the next runnable mandatory candidate. Case
119 duplicates case 114; cases 124-146 and 153-159 are intentionally skipped
where the required raw request, transaction-data fixture, or configurable
verifier response cannot be produced by the public service.

## Case 123

Capture Wallet accepts the source-defined `path: [true]` malformed
claim-path member and preserves it unchanged in its signed Authorization
Request. The dedicated scenario therefore exercises the Wallet directly.
Its strict `invalid_request_required` validator requires a captured
`invalid_request` and rejects both a presentation and a silent discontinuation.
The generated aggregate pipeline was refreshed; an emulator run remains needed
to establish the reference Wallet's conformance result.

## Case 122

Capture Wallet accepts the source-defined non-array `path: "given_name"` and
preserves it in the signed Authorization Request. The scenario therefore reuses
the strict `invalid_request_required` validator from case 123, requiring a
captured error and no presentation. An emulator run remains needed to establish
the reference Wallet's conformance result.

## Case 121

Capture Wallet accepts the source-defined `path: [-1]` and preserves it in the
signed Authorization Request. The scenario reuses the strict
`invalid_request_required` validator, requiring a captured error and no
presentation. An emulator run remains needed to establish the reference
Wallet's conformance result.

## Case 120

Case 120 uses the same source-defined `path: [true]` value as case 123. Its
dedicated scenario reuses the verified Capture Wallet delivery path and strict
`invalid_request_required` validator, requiring a captured error and no
presentation. An emulator run remains needed to establish the reference
Wallet's conformance result.

## Case 115

The dedicated non-array claim-path scenario sends `path: "given_name"`, which
Capture Wallet preserves in its signed Authorization Request. Its
`claim_path_non_array` validator verifies the malformed structure and requires
the captured `invalid_request`; a presentation or a silent discontinuation
fails. An emulator run remains needed to establish the reference Wallet's
conformance result.

## Case 114

The dedicated empty claim-path scenario sends the source-defined `path: []`,
which Capture Wallet preserves in the signed Authorization Request. Its
`claim_path_empty` validator verifies the malformed structure and requires the
captured `invalid_request`; a presentation or a silent discontinuation fails.
An emulator run remains needed to establish the reference Wallet's conformance
result.

## Case 113

The dedicated missing claim-path scenario sends the source-defined claim object
without `path`, which Capture Wallet preserves in the signed Authorization
Request. Its `claim_path_missing` validator verifies the malformed structure
and requires the captured `invalid_request`; a presentation or a silent
discontinuation fails. An emulator run remains needed to establish the
reference Wallet's conformance result.

## Case 112

The dedicated invalid-claim-ID scenario sends `claim with spaces!`, which
Capture Wallet preserves in the signed Authorization Request. Its
`invalid_claim_id_characters` validator verifies the malformed ID and requires
the captured `invalid_request`; a presentation or a silent discontinuation
fails. An emulator run remains needed to establish the reference Wallet's
conformance result.

## Case 111

The dedicated empty-claim-ID scenario sends `id: ""`, which Capture Wallet
preserves in the signed Authorization Request. Its `empty_claim_id` validator
verifies the malformed ID and requires the captured `invalid_request`; a
presentation or a silent discontinuation fails. An emulator run remains needed
to establish the reference Wallet's conformance result.

## Mock-verifier skip queue

Do not implement the following negative cases with the public reference
verifier. Keep their inventory status at `missing` until a mock service can
deliver the required request and capture the Wallet's actual protocol result:

- 124: the public endpoint accepts an unknown field in its presentation-create
  JSON but strips it from the signed Authorization Request. A live probe on
  15/07/2026 confirmed `fcaf_unknown_parameter` was absent from the JWT.
- 125-126: the verifier response endpoint must deliberately return either HTTP
  200 with a non-JSON body or HTTP 400 with JSON after receiving the Wallet's
  response.
- 127-128: the response endpoint must return JSON containing an unknown
  parameter, and case 128 also needs an unknown signed request parameter.
- 129-132: the public result API returns only the decrypted Wallet response and
  does not expose the compact JWE. Therefore `kid`, explicit/default `enc`, and
  the original JWT payload structure cannot be asserted.
- 133-134: SUPERSEDED. `raw.presentation_response_http` now exposes the
  Wallet-facing method, headers, and exact body, and both cases are implemented
  on that evidence (see "Case 134" and "Response-transport assertion scope").
- 135: the source does not define a transaction-data type/fixture the Wallet is
  expected to support. Wallet core 0.28.1 explicitly rejects every non-empty
  `transaction_data`, so inventing a type would test case 136 instead.
- 136: the verifier must issue unsupported `transaction_data` and capture the
  Wallet error without opening credential selection.
- 137-140: SUPERSEDED. `presentation_request.scope` reaches the signed request
  and `observed.wallet_response.value.error` captures the Wallet error code, so
  all four are implemented (see "Cases 137, 138, 139, 140, 142, 150").
- 141-145: conflicting query/scope, missing query instructions, unsupported or
  insecure client identifiers, and conflicting stored client metadata all need
  custom signed requests plus exact Wallet error capture.
- 146: the trusted-registry and locally stored verifier metadata state needed
  to trigger `invalid_client` requires a stateful mock verifier/registry.
- 150: SUPERSEDED. Re-probed live on 16/09/2026: Capture accepts and preserves
  `format: vc+sd-jwt` in the signed request, so 150 is implemented and awaits a
  reference-Wallet run, not a mock verifier.
- 153-159: all require signed requests containing unsupported or malformed
  `transaction_data` and exact Wallet error capture. Cases 154-157 also require
  a supported transaction-data schema that the suite does not define.
  CORRECTED 14/10/2026: Capture delivers every required malformed
  `transaction_data` shape (probed live), so no Capture gap blocks these; 024,
  025, 026, 027, 158 and 159 are implemented with
  `transaction_data_error_required`, and 028, 135 and 154-157 are `fcaf.skipped`
  because the wallet under test declares no transaction-data type and the suite
  defines no supported fixture. 136 and 153 now place `transaction_data` beside
  `dcql_query` too, with `credential_ids: [pid]` so the unknown type is the only defect.
- DeviceBinding 002-006: the public verifier request object contains no
  `verifier_info` attestation. These cases require a generator for valid,
  malformed, invalid-proof, and unknown-type Verifier Info attestations.

These are implementation skips, not conformance passes or accepted
discontinuations. See `TEST-AUTHOR-FEEDBACK.md` Issues 13 and 19.

## Case 147

147 reuses `pipeline.dcql.no-matching-credentials`, which requests the
deliberately unavailable VCT `urn:credimi:fcaf:no-matching-test-credential`.
The tightened mobile flow clears Chrome, unlocks before opening the request,
requires the Wallet's unavailable-document screen, proves no requested-document
row exists, captures visual evidence, and only then selects `Go Back`. The protocol
assertions require no returned credential and an error value exactly equal to
`access_denied`; Home or a screenshot alone cannot pass the case.

The 15/07/2026 emulator run passed the UI portion: the reference Wallet showed
`The requested document is not available in your EUDI Wallet`, rendered no
credential row, left the Share control disabled, and allowed `Go Back`. It did
not submit an error response. The public
verifier poll returned HTTP 400 with an empty body because the transaction was
not in Submitted state. The reference Wallet therefore fails case 147; do not
weaken the exact `access_denied` assertion or treat the local error screen as a
protocol response.

## Case 148

148 uses a dedicated valid PID request and requires the Wallet to reach the
consent screen before the user explicitly denies consent. In wallet version
2026.06.38, the denial control has accessibility label `Go Back`; there is no
visible `Cancel` label and no confirmation dialog. Visual evidence is captured
both before and after denial. Protocol evidence must omit `vp_token` and contain
`error` exactly equal to `access_denied`; returning Home without a submitted
verifier response cannot pass.

The 15/07/2026 Maestro run passed the UI portion on `emulator-5554`: a valid PID
request reached `DATA SHARING REQUEST`, the first PID accordion exposed `Given
Name(s)`, and `Go Back` returned the Wallet to Home. The Wallet sent no error
response. Polling that exact verifier transaction returned HTTP 400 with an
empty body. The reference Wallet therefore fails case 148; keep the strict
protocol assertions.

## Case 149

149 uses a dedicated valid PID request, selects `Share`, and submits one known
invalid PIN (`111111`) at the transaction-authentication screen. The flow
requires the wallet's explicit `Invalid pin` state and captures it before any
cleanup. It then returns through the request screen to Home so later pipelines
start deterministically. Protocol evidence must omit `vp_token` and contain
`error` exactly equal to `access_denied`.

The 15/07/2026 reusable Maestro flow passed the UI portion on `emulator-5554`: the
Wallet displayed the requested PID and `Given Name(s)`, reached the PIN screen
after `Share`, and displayed `Invalid pin` after one failed attempt. It sent no
error response; polling the same verifier transaction returned HTTP 400 with
an empty body. This is partial evidence, not a conclusive case 149 execution:
one invalid PIN is a failed attempt while the authentication interaction still
allows retries. Completion needs a verifier web-form/manual flow that reaches a
defined terminal authentication failure and exposes the submitted authorization
error. The upstream scenario does not define whether one invalid attempt, terminal lockout,
biometric failure, or cancellation constitutes failed authentication; this is
tracked in `TEST-AUTHOR-FEEDBACK.md` Issue 21.

## Cases 150 and 151

150 is implemented, not mock-verifier blocked. The 15/07/2026 probe that
rejected `format: vc+sd-jwt` with HTTP 400 `{"error":"UnsupportedFormat"}`
described an older verifier. A 16/09/2026 beta probe accepted the format and
preserved it in the signed Request Object, so the Wallet does receive the
request; whether it answers `vp_formats_not_supported` for the pre-final
`vc+sd-jwt` alias is a live reference-Wallet question.

151 is not executable against the reference Wallet because its prerequisite
requires a Wallet that supports `vc+sd-jwt` but does not support `mso_mdoc`.
The reference Wallet supports `mso_mdoc`, so changing the requested document
type would test credential availability rather than format support.

## Case 152

152 starts from a valid public-verifier request URI and adds the deliberately
invalid `request_uri_method=DELETE` authorization parameter. The Maestro flow
requires the Wallet's generic error page, proves that neither `DATA SHARING
REQUEST` nor a requested-document row appears, captures visual evidence, and
returns to Home. Protocol assertions require no `vp_token` and error exactly
equal to `invalid_request_uri_method`.

The 15/07/2026 reusable Maestro flow passed and reached the generic `Oups!
Something went wrong` page, but the Wallet sent no error response. Polling the same verifier
transaction returned HTTP 400 with an empty body. The reference Wallet fails
case 152; do not treat the local generic error page as protocol evidence.

## Cases 153-159

CORRECTED 14/10/2026: these cases are runnable with the public verifier. A live
probe of production Capture shows it delivers a supplied `transaction_data`
entry to the signed Request Object as the base64url-encoded JSON string OID4VP
Section 5.1 requires; the earlier "mock verifier" blocker was a misreading of
the service. 024, 025, 026, 027, 158 and 159 are implemented with
`transaction_data_error_required`, and the four
`oid4vp.transaction_data_*` validators now decode those Section 5.1 entries
instead of reporting the property they were asked to prove. 135 and 154-157 are
`fcaf.skipped`: they need a supported transaction-data type, schema and fixture,
and the wallet under test (2026-09-42-demo, wallet-core 0.30.2) declares no
transaction-data type and rejects every non-empty entry with
`invalid_transaction_data`. 136 and 153 nested `transaction_data` inside
`dcql_query` as well, which delivers no top-level parameter at all (the scenario
nesting defect of the 4t9hxzgxlf run); they now place it beside `dcql_query`
inside `presentation_request`, and 135, 136 and 153 add `credential_ids: [pid]`
so the unrecognized type is the only defect in the entry.

## DeviceBinding cases 002-006

A live public-verifier request-object probe on 15/07/2026 contained the normal
x5c-signed authorization request but no `verifier_info` attestation. Cases
002-006 need a controllable Verifier Info attestation generator and cannot be
adapted from that request without changing the signed object. They are tracked
as mock-verifier skips and in `TEST-AUTHOR-FEEDBACK.md` Issue 23.

## DeviceBinding case 007

007 reuses the successful PID SD-JWT all-claims presentation and validates the
issuer-signed `cnf` claim with `sdjwt.cnf_conforms`. The structural validator requires a
non-empty object in the issuer payload, exactly one RFC 7800 proof-of-possession
key representation, valid public EC/RSA/OKP JWK members without private key
material, unpadded base64url key values with curve-specific lengths, a compact
JWE, a non-empty key identifier, or an HTTPS JWK Set URL. Unknown members are
ignored only when a supported confirmation method remains present.

The mandatory `sdjwt.key_binding_matches_cnf` assertion preserves the exact
SD-JWT and compact KB-JWT bytes, verifies the KB-JWT signature with `cnf.jwk`,
enforces `typ: kb+jwt`, rejects unsecured or key-incompatible algorithms,
requires valid `iat`, `aud`, `nonce`, and `sd_hash` claims, and recomputes the
RFC 9901 `sd_hash` over the presented SD-JWT and selected disclosures. Wrong
keys, altered signatures, malformed mandatory claims, algorithm confusion, and
mismatched presentation hashes are covered by focused negative tests.

The shared precondition exposes both the existing singular `pid_sdjwt` output
for older tests and a `pid_sdjwt_presentations` collection for 007. Both 007
validators iterate the full collection and pass only when every returned
credential presentation passes; a failure or unresolved confirmation method is
reported with its presentation index. This prevents the first `query_0` member
from hiding a bad later credential.

Resolver note: `kid`, `jku`, and `jwe` remain valid structural RFC 7800
confirmation methods, but their cryptographic verification needs trusted
external key-resolution or decryption evidence. The cryptographic validator
returns `blocked`, never `pass`, when `cnf.jwk` is absent. A future resolver must
provide the resolved Holder key as evidence; network access must not be hidden
inside the pure validator.

Visual presentation evidence is exposed from the shared PID precondition. A
live reference-wallet run on 15/07/2026 left both stored PID credentials selected
(Filippo and the FCAF test user), displayed their requested claims, and sent two
SD-JWT presentations. Maestro completed the consent and success flow. The exact
verifier response was decoded as a two-member collection; each presentation
contained a distinct EC P-256 `cnf.jwk`, and both passed the structural check,
KB-JWT signature verification, and RFC 9901 `sd_hash` recomputation.

## DeviceBinding case 008

008 reuses the live `pipeline.dcql.holder-binding-type-boundary` valid-true
execution. Its test asserts the requested credential property
`require_cryptographic_holder_binding` equals the boolean `true` exactly, not
merely that it has boolean JSON type. The generic DCQL validator gained
`property_equals` with positive and false-value regression cases for this
purpose. The precondition decodes every returned SD-JWT from
`vp_token.pididentity01`, and 008 applies `sdjwt.cnf_conforms` to all of them.

On 15/07/2026 the public-verifier request with that exact property completed
through Maestro consent and success on `emulator-5554`. The verifier returned
two PID presentations under `pididentity01`; each had a valid `cnf.jwk`, and
the existing cryptographic checker also passed both KB-JWT signatures and
RFC 9901 `sd_hash` values. The reusable pipeline currently stores its visual
evidence as the holder-binding variant screenshot collection; 008 requires it
to be non-empty.

## Case 118

118 uses `claim_path_allowed_components` over one PID credential query with
three intended resolvable paths: `["given_name"]`,
`["nationality", null]`, and `["nationality", 0]`. The validator requires
non-empty path arrays, allows only strings, nulls, and non-negative integers,
requires evidence of all three categories, parses every returned SD-JWT, and
resolves every requested path against its disclosed claims. Unit evidence
rejects empty arrays, booleans, negative integers, fractional numbers, missing
component categories, missing presentations, and presentations that omit one
of the requested paths.

The public verifier accepted the combined request shape. A dedicated
`fcaf-test` Keycloak user was issued a fresh PID after its realm profile was
verified with `nationality: ["IT"]`, birth date, and structured birthplace.
On `emulator-5554`, the reference Wallet offered both the old Filippo PID and
the new FCAF PID. Expanding both consent rows showed only `Given Name(s)`;
`Nationality` was absent. Sharing completed and the verifier returned HTTP 200
with two presentations, but their only disclosures were respectively
`[salt, "given_name", "Filippo"]` and `[salt, "given_name", "FCAF"]`.
The strict Maestro flow therefore fails at the pre-share `Nationality`
assertion, and the protocol validator fails because neither nationality path
resolves. Keep both assertions strict; the observed Wallet behavior does not
satisfy case 118.

## Case 117

117 uses two distinct credential query IDs and omits `credential_sets`. The
existing `without_credential_sets` validator checks that the property is absent
and that the Wallet returns a non-empty presentation for every query ID; focused
unit cases prove that omitting either response entry fails. Maestro requires two
requested-document entries in one consent screen, expands both before sharing,
and expands both result entries after one Share/PIN interaction.

The request uses two distinct query IDs with the same PID `given_name` claim
constraint, and both may be satisfied by the same stored PID. Whether the upstream scenario instead
requires two distinct stored Credentials is ambiguous and is tracked in
`TEST-AUTHOR-FEEDBACK.md` Issue 16.

The reference-wallet Maestro run passed end to end on `emulator-5554`. The
post-link PIN must be entered digit by digit with zero settle time on the sixth
digit; otherwise Maestro waits through the short-lived request-screen
transition and observes Home. The Wallet displayed two PID request rows. One
tap on the first document expands both rows because their accordion state is
shared; both exposed `Given Name(s)` with value `Filippo`. After one Share/PIN
interaction, the success screen contained two document rows, both expanded by
one tap and both exposing `Given Name(s)`. The verifier returned HTTP 200 with
non-empty `pid-given-name` and `pid-given-name-copy` entries in `vp_token`.

The Wallet contains multiple matching PID instances and returned multiple
presentations under each query ID. Case 117 establishes the missing
`credential_sets` all-query requirement; cardinality when `multiple` is omitted
remains covered separately by case 071.

## Case 116

116 uses `claims_without_values` to require every claim to omit `values`, retain a valid non-empty string path, and produce a matching `vp_token` under the credential query ID. A parsed request or absence of an error cannot pass. The public verifier accepted the request shape and issued a request URI; the Maestro flow requires consent, PIN confirmation, and visible successful sharing.

The exact reusable Maestro flow failed because the reference Wallet did not show `DATA SHARING REQUEST`; the verifier transaction then returned HTTP 400 with an empty body. This is a failed case 116 result, not acceptance. Keep the strict presentation and successful-sharing assertions. The missing transaction diagnostics are tracked in `TEST-AUTHOR-FEEDBACK.md` Issue 14.

## Case 115

115 uses `claim_path_non_array` with unit evidence for `null`, booleans, zero, a non-zero number, string, and object values. Missing paths, empty arrays, and valid non-empty arrays are explicitly excluded from this mode. Passing evidence requires no `vp_token` and a real `error: invalid_request`.

The public verifier rejected the representative string request with HTTP 400 because `ClaimPath` decoding expected an array, before the request could reach the Wallet. Device-level execution requires the raw mock-verifier service tracked in `TEST-AUTHOR-FEEDBACK.md` Issue 13.

## Case 114

114 uses `claim_path_empty` to prove the `path` property is present as an empty array. It distinguishes this from a missing path, `null`, non-array values, and a valid non-empty path. Passing evidence requires no `vp_token` and a real `error: invalid_request`.

The public verifier rejected request creation with HTTP 400 while deserializing `ClaimPath` (`ClaimPath must not be empty`), before the request could reach the Wallet. Device-level execution requires the raw mock-verifier service tracked in `TEST-AUTHOR-FEEDBACK.md` Issue 13. The source expected result contains the typo `invalid request_error`; Issue 15 records the upstream correction to `invalid_request`.

## Case 113

113 uses `claim_path_missing` to prove a claim object omits the `path` property. It explicitly distinguishes absence from present `null`, empty-array, and valid path values. Passing evidence requires no `vp_token` and a real `error: invalid_request`.

The public verifier rejected request creation with HTTP 400 while decoding `ClaimsQuery` because `path` is required, before the request could reach the Wallet. Device-level execution requires the raw mock-verifier service tracked in `TEST-AUTHOR-FEEDBACK.md` Issue 13.

## Case 112

112 uses `invalid_claim_id_characters` to require a present non-empty claim `id` containing at least one character outside ASCII alphanumeric, underscore, and hyphen. Unit evidence covers dot, space, colon, slash, and non-ASCII input, plus the valid boundary `Name_01-test`. Passing evidence requires no `vp_token` and a real `error: invalid_request`.

The public verifier rejected request creation with HTTP 400 in `DCQLId.ensureValid`, before the request could reach the Wallet. Device-level execution requires the raw mock-verifier service tracked in `TEST-AUTHOR-FEEDBACK.md` Issue 13.

## Case 111

111 uses `empty_claim_id` to prove the claim `id` property is present and exactly the empty string, distinguishing it from a missing ID and from non-empty IDs. Passing evidence requires no `vp_token` and an actual `error: invalid_request`; returning Home is not sufficient.

The public verifier rejected request creation with HTTP 400 in `ClaimId` validation (`Value cannot be be empty`), before the request could reach the Wallet. Device-level execution requires the raw mock-verifier service tracked in `TEST-AUTHOR-FEEDBACK.md` Issue 13.

## Case 110

The dedicated scenario sends two claims in the same credential query with the same non-empty `duplicated_name` ID. Capture Wallet accepts the request and preserves both IDs in its signed Authorization Request. The `duplicate_claim_ids` validator proves the duplicate, requires no `vp_token`, and requires a captured `invalid_request`; a duplicated ID across separate credential queries is explicitly not treated as this malformed case. An emulator run remains needed to establish the reference Wallet's conformance result.

## Case 109

The dedicated Capture Wallet scenario sends a credential query whose claim omits `id` and whose credential query omits `claim_sets`. Capture Wallet accepts and preserves that shape in its signed Authorization Request. The `claims_without_id_without_claim_sets` validator proves both omissions, validates the claim path, and requires a `vp_token` entry for the credential query ID; visual evidence is separately required. An emulator run remains needed to establish the reference Wallet's conformance result.

## Case 105

105 now has a dedicated `claims_present` validator requiring every credential query to contain a non-empty `claims` array, valid non-empty string paths, and a matching `vp_token`. The verifier accepted a fresh claims-bearing request and Maestro drove the wallet through PIN entry, but the wallet returned Home without showing the consent/share screen. Restarting the wallet process and retrying produced the same result.

TODO: finish 105 emulator diagnosis with runner-accessible wallet logcat and verifier transaction evidence. Direct ADB logcat is currently blocked because the sandbox cannot start the ADB smartsocket daemon; Maestro MCP can still inspect and drive the emulator. The verifier transaction endpoint returned HTTP 400 with an empty body after the wallet interaction.

## Case 106

106 uses a dedicated PID claim path, `claim_that_does_not_exist`, and the `claims_path_no_match` validator proves that the request contains a non-empty claim path and returns no `vp_token`.

Emulator evidence is incomplete: the verifier accepted the request, the Wallet accepted PIN `123456`, and then returned Home without consent or presentation. The verifier transaction endpoint returned HTTP 400 with an empty body. The source expects an observable `access_denied` response describing that no credentials match; current evidence proves only absence of a credential response. Keep this residual gap explicit until verifier diagnostics or protocol evidence are available.

## Case 107

107 uses the valid `given_name` path with a deliberately mismatched `values` constraint. The dedicated `claims_values_no_match` validator requires non-empty `path` and `values` arrays and proves that no `vp_token` is returned. A separate strict assertion requires the source-mandated `access_denied`; a silent discontinuation does not pass.

The emulator accepted the request and PIN, then returned Home without consent or presentation. The verifier transaction endpoint returned HTTP 400 with an empty body. As with 106, this proves no credential was returned but does not prove the source-required `access_denied` response or description.

## Case 108

The dedicated Capture Wallet scenario sends a credential query whose claim omits `id` while credential-level `claim_sets` is present. Capture Wallet accepts and preserves the malformed shape in its signed Authorization Request. The `claim_id_missing_with_claim_sets` validator proves the shape, rejects any presentation, and requires a captured `invalid_request`; visual evidence is separately required. An emulator run remains needed to establish the reference Wallet's conformance result.

## Case 100

The dedicated Capture Wallet scenario sends a `credential_sets.options` entry that references an unknown credential query ID. Capture Wallet accepts and preserves that malformed shape in its signed Authorization Request. The `credential_sets_options_invalid_references` validator proves the invalid reference, rejects any presentation, and requires a privacy-preserving error. An emulator run remains needed to establish the reference Wallet's conformance result.

## Case 098

The dedicated Capture Wallet scenario sends `credential_sets.options` as a string rather than an array. Capture Wallet accepts and preserves the malformed shape in its signed Authorization Request. The `credential_sets_options_non_array` validator proves the type error, rejects any presentation, and requires a captured `invalid_request`. An emulator run remains needed to establish the reference Wallet's conformance result.

## Case 097

The dedicated Capture Wallet scenario sends an empty `credential_sets.options` array. Capture Wallet accepts and preserves the malformed shape in its signed Authorization Request. The `credential_sets_options_empty` validator proves the empty array, rejects any presentation, and requires a captured `invalid_request`. An emulator run remains needed to establish the reference Wallet's conformance result.

## Case 096

The dedicated Capture Wallet scenario omits `credential_sets.options`. Capture Wallet accepts and preserves the malformed shape in its signed Authorization Request. The `credential_sets_options_missing` validator proves the omission, rejects any presentation, and requires a captured `invalid_request`. An emulator run remains needed to establish the reference Wallet's conformance result.

## CryptographicHash 001

The existing Capture Wallet DCQL scenario obtains a successful PID SD-JWT VP and now exposes its raw `vp_token` as `pid_sdjwt`. The `sdjwt.disclosure_digests_sha_256` validator requires disclosed claims, accepts the explicit or RFC default SHA-256 algorithm, and relies on the SD-JWT parser to recompute every disclosure digest and verify its `_sd` reference. An emulator run remains needed to establish the reference Wallet's conformance result.

## TextualEncoding 001

The existing Capture Wallet Encoding scenario sends a DCQL string path, `["given_name"]`, for the standard PID SD-JWT VC. The `claims_subset` assertion verifies that the string path resolves to a disclosed value and that the known unrequested sibling `family_name` is absent, proving selective claim resolution without requiring the source's unavailable Arthur Dent fixture. An emulator run remains needed to establish the reference Wallet's conformance result.

## Parallel ownership

Reserve one test ID per agent. Avoid simultaneous edits to:

- `maestro-preconditions/all-preconditions.yaml`
- `maestro-preconditions/README.md`
- `pkg/fcaf/catalog/loader_test.go`
- `pkg/fcaf/implementation-inventory.csv`

Validate with `go test ./pkg/fcaf/...` and `git diff --check`. Run Maestro on `emulator-5580` with Chrome cleared before claiming conformance behavior.

Active worktrees prepared from `54373c67`:

- 090: `/tmp/credimi-fcaf-090`, branch `test/fcaf-090-missing-authority-value`
- 091: `/tmp/credimi-fcaf-091`, branch `test/fcaf-091-authority-type-format`
- 092: `/tmp/credimi-fcaf-092`, branch `test/fcaf-092-authority-value-format`
- 093: `/tmp/credimi-fcaf-093`, branch `test/fcaf-093-authority-value-items`

Each worktree contains an untracked `AGENT_TASK.md`. Agents own only test-specific artifacts. Shared integration files remain owned by the main worktree and must be updated after the four branches are reviewed/cherry-picked. Code work can run concurrently; emulator/Maestro runs cannot because all agents share `emulator-5580`.

## Wallet step editor compatibility (2026-09-01)

The pipeline editor could not display inline `action_code` mobile-automation
steps ("Invalid pipeline step data"): `walletActionStepConfig.deserialize`
requires `action_id`. The 11 happy-flow scenarios that used inline code now
reference two stored wallet actions synced from
`config_templates/fcaf/imports/forkbomb-bv-andrea/wallet/`:
`fcaf-exercise-wallet-generic` (generic capture-session exercise, `deeplink`
parameter, fixed `exercise-wallet` screenshot label) and
`fcaf-submit-request-object-by-value` (`CLIENT_ID`/`REQUEST_OBJECT`
parameters). Both keep `version_id: installed_from_external_source`, which the
editor resolves as the external version. The editor now also round-trips
arbitrary step `parameters` on edit instead of only `deeplink`.

The ~90 fragmented one-test DCQL scenarios in the complete-validation
aggregate still use inline `action_code` and remain flagged in the editor;
converting them needs their distinct mock-deeplink flow templates extracted
first (see scenario sources under `scenarios/fcaf-wallet-solution-relying-party-dcql-*`).

## Response transport evidence definitions

`WS_RP_MS_ProtocolMessages__047`, `129`–`131`, `133`, `134`, and
`WS_RP_IA_MainInteraction__049`, `052`, `054` now use raw Capture session
evidence. The definitions remain verifier-blocked in the implementation
inventory pending a live reference-Wallet run: this environment has no
`INSTANCE`, `API_KEY`, or `FCAF_DEVICE_ID`, so no session or JWE evidence was
observed. Do not substitute screenshots or decrypted results. The next live
run must inspect `raw.request_uri_http` for 047 and
`raw.presentation_response_http.body` for all direct_post.jwt cases; 129–131
must validate the original compact JWE against delivered client metadata.

## Case 038

`WS_RP_MS_ProtocolMessages__038` uses the dedicated Capture Wallet plain
redirect-URI scenario. It creates an unsigned `request_delivery: plain`
Authorization Request with `client_id_scheme: redirect_uri`, preserves the
returned Authorization Request, and captures the session response and Maestro
screenshots. Assertions require the `redirect_uri:` client identifier prefix, a
returned `vp_token`, and non-empty visual evidence. The source and Capture
Wallet contract establish all three evidence boundaries; a live reference
Wallet run remains required before claiming a conformance result.

## Case 111

`WS_RP_MS_Metadata__111` now owns a dedicated Capture Wallet scenario using
`client_id_scheme: x509_hash` with signed, by-reference delivery. It binds the
exact session Request Object to JWS-signature and leaf-certificate hash
assertions, and requires visual evidence that the Wallet proceeds. A direct
Capture probe created the session and retrieved a compact signed Request Object
with `x509_hash:` client ID and `x5c` leaf certificate. An emulator is not
connected, so a live reference-Wallet run remains required before claiming a
conformance result.

## Case 129

`WS_RP_MS_Metadata__129` now owns a distinct Capture Wallet scenario that
uses Capture's default `x509_hash` client identifier. The validator recomputes
the base64url SHA-256 hash of the Request Object's `x5c` leaf and requires the
Wallet-flow screenshot evidence. A direct probe created the default session
and confirmed the returned client ID matches the leaf hash. An emulator is not
connected, so a live reference-Wallet run remains required before claiming a
conformance result.

## Case 131

`WS_RP_MS_Metadata__131` shares the exact default-`x509_hash` scenario owned
by case 129: the same Request Object must carry the leaf certificate whose
public key verifies its JWS signature. Its dedicated assertion uses
`jose.jws_signed_request`, which parses the `x5c` leaf and verifies the compact
JWS with that certificate's public key; visual evidence proves the Wallet flow
proceeded. An emulator is not connected, so a live reference-Wallet run remains
required before claiming a conformance result.

## Case 015

`WS_RP_IA_Metadata__015` owns the existing decentralized-identifier Capture
scenario. It explicitly requests `client_id_scheme: decentralized_identifier`,
serves the corresponding `did.json`, and supplies `vp_formats_supported` only
through `client_metadata`. The assertions verify the Request Object against the
DID-published key, verify that verifier metadata is exclusive to
`client_metadata`, and require Wallet-flow visual evidence. A direct Capture
probe returned the decentralized client ID, signed Request Object, resolvable
DID document, and expected client metadata. An emulator is not connected, so a
live reference-Wallet run remains required before claiming a conformance result.

## Case 016

`WS_RP_IA_Metadata__016` owns the empty-client-metadata decentralized-
identifier Capture scenario. It captures the signed Request Object, its DID
document, the complete session response, and Wallet-flow screenshots. The
assertions verify the DID key before requiring `client_metadata: {}` and an
`invalid_request` response, preventing a signature failure from being treated
as the required metadata rejection. A direct Capture probe returned the
decentralized client ID, DID-key `kid`, and exactly empty client metadata. An
emulator is not connected, so a live reference-Wallet run remains required
before claiming a conformance result.

## Case 047

`WS_RP_MS_ProtocolMessages__047` now keeps the Wallet session free of manual
request-URI retrievals: its session capture proves the Wallet's `POST` and
Host header, while a separate same-shape Capture probe proves the endpoint's
`application/oauth-authz-req+jwt` response and compact signed Request Object.
The separate probe avoids falsely attributing an agent-issued `POST` to the
Wallet. A direct Capture probe confirmed the media type and a three-part JWS.
An emulator is not connected, so a live reference-Wallet run remains required
before claiming a conformance result.

## Case 129 (Protocol messages)

`WS_RP_MS_ProtocolMessages__129` uses the direct-post.jwt response-transport
scenario. It requires captured `POST` form evidence with exactly a `response`
parameter, then parses the original compact JWE's protected header and requires
its `kid` to occur in the Request Object's client-metadata JWK set. Screenshot
evidence proves the Wallet flow proceeded. An emulator is not connected, so a
live reference-Wallet run remains required before claiming a conformance result.

## Case 130

`WS_RP_MS_ProtocolMessages__130` owns the replacement-metadata response-
encryption scenario. CORRECTED 14/10/2026: the body no longer probes a foreign
key. It advertises `client_metadata.encrypted_response_enc_values_supported:
[A256GCM]` beside Capture's generated JWK, which is kept, because
`authorization_encrypted_response_enc` is not an OID4VP 1.0 section 8.3.1
member and older scenario text relied on it; the previous body published a
foreign `jwks` for `direct_post.jwt` without `allow_undecryptable_response`,
which Capture refuses with HTTP 400 `invalid_client_metadata`, so no session
ever existed. The assertions require a captured `direct_post.jwt` response
(`oid4vp.presentation_response_http`), that A256GCM is the only advertised
value (`metadata_enc_values_supported` + `metadata_enc_values_exclusive`) and
the Wallet's protected JWE header `enc`, plus visual evidence. An emulator is
not connected, so a live reference-Wallet run remains required before claiming
a conformance result.

## Case 131 (Protocol messages)

`WS_RP_MS_ProtocolMessages__131` shares the default direct-post.jwt scenario.
It requires a captured `POST` response containing only `response`, confirms
that signed request metadata omits the encryption override, and checks the
original compact JWE protected header defaults `enc` to `A128GCM`. An emulator
is not connected, so a live reference-Wallet run remains required before
claiming a conformance result.

## Case 133

`WS_RP_MS_ProtocolMessages__133` shares the default direct-post.jwt scenario
and requires raw Capture HTTP evidence: the response must use `POST` and contain
only a non-empty `response` form parameter. Screenshot evidence proves the
Wallet flow proceeded. An emulator is not connected, so a live reference-Wallet
run remains required before claiming a conformance result.

## Case 134

`WS_RP_MS_ProtocolMessages__134` shares the default direct-post.jwt scenario.
It requires raw HTTP `POST`, `application/x-www-form-urlencoded`, valid UTF-8,
and a body containing only `response`; the value must be an original compact
JWE with default `A128GCM` encryption. An emulator is not connected, so a live
reference-Wallet run remains required before claiming a conformance result.

## Case 049

`WS_RP_IA_MainInteraction__049` shares the default direct-post.jwt scenario and
requires the captured Wallet exchange to be a `POST` carrying
`application/x-www-form-urlencoded` with exactly one non-empty `response`
parameter. `WS_RP_IA_MainInteraction__052` additionally requires every body
name and value to be valid UTF-8, and `WS_RP_IA_MainInteraction__054` requires
the Authorization Response to be delivered by `POST` at all. An emulator is not
connected, so a live reference-Wallet run remains required before claiming a
conformance result.

## Response-transport assertion scope

OID4VP 1.0 section 8.3.1 says the Wallet "adds the `response` parameter
containing the JWT" to a UTF-8 `application/x-www-form-urlencoded` POST body,
and section 8.3 puts the section 8.1 response parameters inside the JWE
payload. The spec never says the body carries `response` *exclusively*, and
section 13.3 shows `state` as a separate direct-post response parameter.
Therefore `response_only: true` stays only on
`WS_RP_MS_ProtocolMessages__134`, whose source test explicitly demands a body
containing only the response parameter; the sibling rows
`WS_RP_MS_ProtocolMessages__129`/`130`/`131`/`133` and
`WS_RP_IA_MainInteraction__049`/`052`/`054` keep
`require_response_parameter: true`, which removes the vacuous pass on an empty
body without importing another row's criterion. `WS_RP_MS_ProtocolMessages__134`
is the only row that carried `response_only` before this work; do not copy it
to rows whose own source test does not require exclusivity.

## Case 057

`WS_RP_IA_MainInteraction__057` now owns a dedicated scenario,
`scenarios/fcaf-wallet-solution-relying-party-callback-redirect.yaml`, that
creates a `direct_post.jwt` session with a configured `redirect_uri`. The
scenario exposes the verifier's reply to the Wallet
(`raw.presentation_response_verifier_http`) together with the `redirect_uri`
echoed by session creation, and the new `oid4vp.response_endpoint_callback`
validator requires HTTP 200, `application/json`, `Cache-Control: no-store`, and
a callback `redirect_uri` targeting the configured URI.

Capture appends its own fresh `response_code` to the configured redirect URI, so
the validator compares scheme, host, and path only. Direct probes confirmed the
verifier-callback record shape, the `no-store` JSON error response, and the
session-creation `redirect_uri` echo; the successful callback body itself still
requires a live reference-Wallet run.

`WS_RP_IA_MainInteraction__061` and `067` share that scenario: 061 requires the
JSON redirect response the Wallet must open unchanged, and 067 requires the
callback to supply the configured redirect URI that the Wallet follows.

## Redirect-visit capture rework, 16/09/2026

The earlier limit recorded here - "Capture records no evidence of the Wallet's
navigation: `GET /openid4vp/redirect` returns 404, and opening a session's
configured redirect creates no session event or raw record" - is SUPERSEDED. It
was true only because those scenarios configured `redirect_uri:
https://verifier.eudiw.dev/`, an external URL, and because a bare
`/openid4vp/redirect` without a valid `response_code` still 404s.

Beta hosts a redirect capture page at
`https://beta-capture-wallet.credimi.io/openid4vp/redirect`. Probed live with
both that concrete URL and the upstream `{{base_url}}/openid4vp/redirect`
template: session creation returns the URI with a fresh `response_code`, and a
`GET` of that exact URI returns the
`Presentation complete` page and records `redirect_uri_visited_at`,
`redirect_uri_visit_count`, a `vp_redirect_uri_visited` event, and a
`raw.redirect_uri_visits` envelope. An unknown, empty, or missing
`response_code` returns 404 and records nothing, so a recorded visit identifies
the exact URI that was opened. Guardrails and the full probe are in
`CAPTURE_WALLET_API.md`.

Consequently:

- `scenarios/fcaf-wallet-solution-relying-party-callback-redirect.yaml` and
  `scenarios/fcaf-wallet-solution-relying-party-supportive-redirect-uri.yaml`
  now configure the concrete beta redirect page through
  `${fixture.verifier_url}/openid4vp/redirect` and expose `capture_session`.
  Scenarios must not use the `{{base_url}}` template: the generated pipeline has
  to show the real target rather than rely on deployment-side resolution. The
  supportive Maestro flow waits for `Presentation complete` instead of the
  `verifier.eudiw.dev` landing page, and its `openLink` indentation, which made
  the flow unparseable, is fixed.
- New validator `oid4vp.redirect_uri_visited` requires the visit counter, the
  timestamp, the retained envelope, and the capture event to agree, with
  `min_visits` and `after_presentation_response` for ordering against
  `vp_presentation_response_received`. Verified against two live sessions: a
  response-then-visit session passes the ordering check, a visit-only session
  fails it and passes without it.
- `057`, `061`, `067` each gained that assertion, so the navigation half no
  longer rests on `evidence.non_empty` screenshots. `061` additionally requires
  `require_response_code` on the callback body.
- `WS_RP_IA_Supportive__001` asserted only that a `vp_token` was posted, while
  its subject is following the redirect. It now asserts the visit too.
- `WS_RP_IA_MainInteraction__054`'s assertion id claimed the response URI was
  proven; capture records no request target, so it is now
  `authorization_response_is_delivered_by_post`.

Remaining honest limits:

- `raw.redirect_uri_visits` records method and redacted headers only, with no
  request target or query, so the "does not append the Authorization Response to
  the redirect_uri" half of 061 still rests on screenshots.
- The callback body's `response_code` is required to be present, not equal to
  the session-creation value: OID4VP 8.2 lets the Verifier generate the code
  when it receives the response, and no live Wallet submission has been observed
  to settle whether Capture reuses the creation-time code.
- Any client can create a visit. No pipeline step may fetch a session's
  configured redirect URI, or the evidence is fabricated.
- 061 still does not assert `Cache-Control: no-store`. The service always sends
  it, so the check cannot fail and would only pad the assertion set; the suite
  certifies the Wallet, not the verifier's caching.

## Cases 137, 138, 139, 140, 142, 150

These six request-shape/error cases now use two new validators.
`oid4vp.error_response_required` requires the Wallet's exact error code and no
`vp_token`, which is what "does not proceed to credential selection" means;
`oid4vp.session_event_count` requires an exact capture event count. The existing
`dcql.response_satisfies_constraints` could not serve them: it hard-fails unless
the evidence contains a `dcql_query`, and `dcql_query: null` sessions contain
none anywhere.

Four defects were found and fixed while reviewing the sources:

- Capture substitutes its default DCQL query when `presentation_request.dcql_query`
  is omitted. `142` omitted the key and therefore delivered a fully valid request
  while claiming "no data requirements". It now sends `dcql_query: null`, which
  verifiably removes the query from the signed request.
- `138` sent the same empty scope as `139`. It now sends `bad\scope`, a backslash
  being illegal in an RFC 6749 scope-token.
- `142` asserted `invalid_scope`; its source requires `invalid_request`.
- `137`/`138`/`139`/`140` sent a valid `dcql_query` alongside the scope, which
  risks the ambiguous "both dcql_query and a scope" case from OID4VP 8.5. They
  now send `dcql_query: null` plus the scope only.

`scope` placement matters: it must sit inside `presentation_request` to reach the
signed request. A top-level `scopes` field is accepted but ignored, so it never
reaches the Wallet. Verified by decoding the signed Request Object.

`140` genuinely proves termination: every Wallet delivery records a
`vp_presentation_response_received` event, so exactly one such event means the
Wallet sent its error and then stopped. A second delivery adds a second event and
fails the test.

`150` still asks for `format: vc+sd-jwt`, which Capture accepts and preserves. The
source precondition says the Wallet supports `mso_mdoc` but not `vc+sd-jwt`; the
reference Wallet supports the current `dc+sd-jwt` name, so whether it treats the
pre-final alias as unsupported is a live-run question, not a definition defect.

An emulator is not connected, so none of these six has a live reference-Wallet
result yet.

## Case 006, RpIntegrity decentralized identifier

`WS_RP_SM_RpIntegrity__006` now uses the DID metadata scenario rather than the
generic RP-integrity scenario. It fetches the compact signed Request Object from
the Capture `request_uri` and the verifier DID document, then verifies that the
`kid` selects a P-256 DID key that validates the JWS. The validator also
requires `client_id` to begin `decentralized_identifier:did:`. The test requires
one `vp_presentation_response_received` event and visual evidence.

A live beta probe confirmed that a decentralized-identifier request exposes the
signed Request Object through `request_uri`; the session JSON only exposes a
decoded Authorization Request. No mobile runner was available to execute the
Wallet interaction.

## Case 013, RpIntegrity X.509

`WS_RP_SM_RpIntegrity__013` uses the `x509_hash` signed-request scenario. It
retrieves the compact JWS from the Capture `request_uri`, verifies the JWS with
the leaf key in its `x5c` chain, and checks the `x509_hash` client ID against
that same leaf certificate. The case also requires a single presentation
response event and visual evidence. A live beta probe confirmed an ES256
`oauth-authz-req+jwt` with one `x5c` certificate and an `x509_hash` client ID.
No mobile runner was available for the Wallet interaction.

## Cases 016, 018, 020, and 023, RpIntegrity X.509

The Capture `x5c` header deliberately contains the signing leaf only. Its AIA
issuer, `PID Issuer CA 02`, is a self-issued CA certificate, so the missing
root is expected: OpenID4VP trust anchors belong in the Wallet trust store, not
in `x5c`. Cases 016, 018, and 023 verify the leaf-key JWS signature, the
`x509_hash` client-identifier binding, and the Wallet presentation-response
event; 023 covers acceptance of the `x509_hash` Client Identifier Prefix, where
the response event plus screenshots evidence consent and a successful
presentation. Case 020 additionally requires `vp_formats_supported` exclusively
in `client_metadata`.

## Case 028, RpIntegrity unsigned request

`WS_RP_SM_RpIntegrity__028` uses the plain `redirect_uri` scenario, which is
the only source that delivers request parameters without a Request Object. A
live beta Capture probe of `request_delivery: plain` returned an
`authorization_request` with neither `request` nor `request_uri`, and the
deeplink carried the parameters inline, so both absence assertions fail if the
verifier ever switches that source back to signed or by-reference delivery.
Successful handling is proven by exactly one `vp_presentation_response_received`
capture event. The session body keeps a bookkeeping top-level `request_uri`
even for plain delivery, so absence must be asserted on `authorization_request`
only.

## Case 029, RpIntegrity signed request

`WS_RP_SM_RpIntegrity__029` uses the default `x509_hash` scenario, which signs
with the verifier default rather than an explicitly requested prefix, keeping it
distinct from case 023. The scenario now also exports `capture_session`, so the
Wallet-answers half is proven by one `vp_presentation_response_received` event
instead of screenshots alone. A live beta probe of `request_delivery:
by_reference` returned an ES256 `oauth-authz-req+jwt` at
`raw.authorization_request_jwt`; engine runs confirmed the definition passes on
that JWS, fails when the signature is tampered, and fails when no response
event was captured.

## Case 031, RpIntegrity ES256 signed request

`WS_RP_SM_RpIntegrity__031` reuses the case 029 evidence and adds the HAIP §7
algorithm requirement: `jwt.header_field_equals` pins header `alg` to `ES256`
before `jose.jws_signed_request` verifies the signature, so a P-384 or RS256
verifier switch fails loudly instead of passing on a valid-but-wrong signature.
A live beta probe confirmed the default Capture header is
`{alg: ES256, typ: oauth-authz-req+jwt}`. Engine runs confirmed the definition
passes on that JWS, fails when the header is rewritten to `ES384`, and fails
when no response event was captured.

## Case 001, SessionEncryption unsigned encrypted response

`WS_RP_SM_SessionEncryption__001` keeps the session-encryption scenario and now
asserts the source requirement instead of a valueless `alg` header check: the
session ran with `response_mode: direct_post.jwt`, the Wallet response is a
compact JWE, its protected header carries `enc`, and it carries no `cty`. The
`cty` check is the RFC 7519 section 5.2 signal for nested signing, which is the
only observable way to reject a signed-then-encrypted response without the
verifier decryption key. Do not assert `typ` absence: RFC 7519 allows `typ:
JWT` on a compliant encrypted JWT.

A live beta probe confirmed the session exposes top-level `direct_post.jwt` and
publishes one `use: enc` ECDH-ES P-256 JWK; `raw.presentation_response` only
appears once a Wallet has answered, so engine runs used a wallet-shaped compact
JWE built against that published JWK. The validators never decrypt, so the
structural fixture exercises the same code path a live response would.

## Cases 002 and 003, SessionEncryption verifier encryption JWK

Both require a `direct_post.jwt` request whose `client_metadata` publishes a
deliberately unusable verifier encryption JWK, after which the Wallet must
return an error instead of a presentation. OID4VP section 8.3 states "The alg
parameter MUST be present in the JWKs" and "The JWE alg algorithm used MUST be
equal to the alg value of the chosen jwk", so each request is malformed and
`invalid_request` is the expected code, matching
`WS_RP_MS_ProtocolMessages__142`.

The capability that unblocked them is `allow_undecryptable_response: true`,
which waives the verifier-encryption-key check and publishes the supplied
`jwks` verbatim. Each case owns a scenario with a static, on-curve P-256
`use: enc` key:

- `002`: `fcaf-wallet-solution-relying-party-response-encryption-jwk-without-alg`
  omits `alg` entirely.
- `003`: `fcaf-wallet-solution-relying-party-response-encryption-jwk-alg-mismatch`
  sets `alg: ECDH-ES+A256KW`. HAIP pins the JWE `alg` to bare `ECDH-ES`, so the
  published value cannot be the `alg` the Wallet would use, and it must refuse
  rather than silently substituting `ECDH-ES`.

Observed on beta 17/09/2026: both bodies returned `201`, published the key
exactly as supplied, and recorded a `vp_undecryptable_response_allowed` event.
Use a genuine curve point: an earlier placeholder was off-curve, which would
have let a Wallet refuse for the wrong reason.

`oid4vp.request_encryption_jwk` asserts the published key: `{field: alg,
present: false}` for `002` and `{field: alg, value: ECDH-ES+A256KW}` for `003`.
It selects the first `use: enc` key, falling back to the only published key.
The refusal half reuses `oid4vp.session_event_count` with `count: 0` plus
`oid4vp.error_response_required`. Engine runs confirmed each case passes only on
its own scenario evidence, fails on the other's, and fails when the session
recorded a presentation response.

The captured shape of a real Wallet error is still unverified: no mobile runner
was available, so the refusal fixtures used the established
`oid4vp.error_response_required` contract rather than an observed error capture.

Related finding, not fixed here:
`fcaf-wallet-solution-relying-party-response-encryption-metadata.yaml` still
replaces `jwks` at the body top level without the new flag, so it returns HTTP
400. `WS_RP_MS_ProtocolMessages__130` depends on that scenario.

## Case 005, SessionEncryption ECDH-ES on P-256

`WS_RP_SM_SessionEncryption__005` asserts the RFC 7516 section 4.1.1 header
`alg` is exactly `ECDH-ES` and the RFC 7518 section 6.2.1.1 ephemeral key uses
`epk.crv: P-256`, plus the `direct_post.jwt` response mode and exactly one
`vp_presentation_response_received` event so the encrypted response was really
delivered. Pinning `alg` to bare `ECDH-ES` rejects the wrapped variants such as
`ECDH-ES+A128KW`, which the source does not allow.

A live beta probe confirmed the verifier publishes an `ECDH-ES` P-256 `use: enc`
JWK for this scenario. Engine runs confirmed the definition passes on a
wallet-shaped `ECDH-ES` P-256 JWE, and that each half fails alone:
`ECDH-ES+A128KW` fails only the algorithm assertion, a P-384 `epk` fails only
the curve assertion, and a session without the response event fails only the
delivery assertion.

## Case 012, SessionEncryption redirect-flow encrypted response

`WS_RP_SM_SessionEncryption__012` moved from the session-encryption scenario to
`pipeline.direct-post-jwt.response-transport`, because only that source exports
`default_encryption_evidence` (`request_object` plus
`presentation_response_http`), which is what the two distinguishing halves of
the case need: the response is encrypted "using parameters provided in
client_metadata" (`oid4vp.response_encryption` with `match_metadata_kid`), and
the Verifier "is able to decrypt" it (`dcql.response_satisfies_constraints` in
`credentials_match` mode, which only passes when the session exposes a
decrypted `vp_token` keyed by the credential query ID).

A live beta probe confirmed the `request_uri` POST returns a Request Object
whose `client_metadata.jwks` kid equals the kid in the session metadata, so the
kid match is a real cross-check rather than a tautology. Engine runs confirmed
the definition passes on a metadata-keyed response, that a foreign `kid` fails
only the client-metadata assertion, and that a session without a decrypted
`vp_token` fails only the decryption assertion.

## Case 022, TextualEncoding direct-post body UTF-8

`WS_RP_SH_Encoding_TextualEncoding_022` requires a `direct_post.jwt` POST whose
body names and values are UTF-8, so it moved from the `direct_post` encoding
scenario to `pipeline.direct-post-jwt.response-transport`, the only source with
both the required response mode and `raw.presentation_response_http`. The old
`sdjwt.claim_utf8_string` assertion tested credential claims, not the POST body
the source asks about.

`form_utf8` is a real discriminator even though a `direct_post.jwt` body is
base64url ASCII: `oid4vp.presentation_response_http` percent-decodes the form
first, so a Latin-1 escape such as `state=Ana%20Mar%EDa` fails while the UTF-8
form `%C3%AD` passes. Engine runs confirmed both, plus a JSON body failing the
form media type. The source precondition asks for a non-ASCII credential, but
with an encrypted response the credential bytes never reach the body, so the
observable requirement is the form encoding itself.

## Cases 007, 008, and 009, SessionEncryption content encryption

All three check the RFC 7516 section 4.1.2 `enc` header of the Wallet response,
so they use `pipeline.direct-post-jwt.response-transport`, whose
`default_encryption_evidence` carries both the request object (for the
advertised algorithms) and the raw response form (for the chosen algorithm).
Each case must pair its own advertisement with the selection, because the
profile differs per case:

- `007`: only A128GCM offered, response `enc` is A128GCM.
- `008`: only A256GCM offered, response `enc` is A256GCM.
- `009`: both offered, response `enc` must be A256GCM.

`oid4vp.response_encryption` gained two parameters for this:
`metadata_enc_values_supported` requires
`client_metadata.encrypted_response_enc_values_supported` to contain each listed
value, and `metadata_enc_values_exclusive` requires the advertised set to hold
nothing else. The pre-existing `metadata_enc` parameter only reads the old draft
scalar `authorization_encrypted_response_enc`, which beta Capture no longer
emits, so it could not express any of these cases.

Each case now owns a scenario that advertises exactly what its profile
describes, because the previous shared source made the advertisement half
vacuous: Capture's generated `[A128GCM, A256GCM, A128CBC-HS256]` contains every
value, so containment passed for all three and each case degraded to a bare
`enc` equality check.

- `007`: `fcaf-wallet-solution-relying-party-response-encryption-a128gcm`
- `008`: `fcaf-wallet-solution-relying-party-response-encryption-a256gcm`
- `009`: `fcaf-wallet-solution-relying-party-response-encryption-both-gcm`

They rely on the one-level-deep `client_metadata` merge: supplying only
`encrypted_response_enc_values_supported` narrows the advertisement while the
generated `jwks` and `vp_formats_supported` survive, so the service still
decrypts. Observed on beta 17/09/2026: `[A128GCM]`, `[A256GCM]`, and
`[A128GCM, A256GCM]` were each emitted verbatim with the generated key intact,
and every delivered Request Object carried the intended list. The production
deployment still returned the full three-value list on that date, so these
scenarios run on beta only.

All three use `metadata_enc_values_exclusive: true`, so a source whose
advertisement drifts fails loudly instead of passing on containment. Engine runs
confirmed each case passes on its own scenario evidence with the matching
response `enc`, fails when the response uses the other GCM length, and fails
when given another scenario's request object.

## Case 011, SessionEncryption per-request ephemeral key

`WS_RP_SM_SessionEncryption__011` needs two Authorization Requests carrying
different verifier ephemeral encryption keys, and each response must be
encrypted to its own request's key. It owns
`fcaf-wallet-solution-relying-party-response-encryption-per-request-keys`, which
creates two `direct_post.jwt` sessions, exercises the Wallet once per deeplink,
and exports both request objects plus a per-session encryption evidence object.

Capture mints a fresh encryption key per session, so no metadata override is
needed: a probe on beta 17/09/2026 returned distinct `kid` and distinct key
material for two consecutive sessions.

The pairing is asserted with `oid4vp.response_encryption`
(`match_metadata_kid`) once per session. That is only meaningful while the two
published keys really differ, so the new
`oid4vp.distinct_request_encryption_keys` validator asserts distinctness first.
It compares the public key members (`kty`, `crv`, `x`, `y`, `n`, `e`) rather
than `kid`, so a reused key relabelled with a new `kid` is still caught, and
`minimum_keys` guards against a scenario that silently degrades to one request.

Engine runs confirmed: both responses keyed to their own request pass; a second
response reusing the first key fails only the second pairing assertion; and two
identical request objects fail the distinctness assertion, so a verifier that
stopped rotating keys cannot yield a false pass.

## Blocked-test Capture Wallet review, 17/09/2026

The blocked backlog was compared again with the current Capture Wallet contract
and direct beta probes. Five formerly blocked tests have a complete service-side
precondition and evidence path: `WS_RP_SM_SessionBinding__003`,
`WS_RP_SM_SessionEncryption__006`, `WS_RP_SM_SessionEncryption__010`,
`WS_RP_MS_ProtocolMessages__042`, and `WS_RP_MS_ProtocolMessages__044`.
They are listed as ready to implement in the assertion-review backlog; each
still requires its own reference-Wallet execution.

The beta probes established that a supplied nonce is preserved, `jwks: null`
with `allow_undecryptable_response` removes verifier encryption keys, and the
same static encryption JWK can be published across sessions. CORRECTED
14/10/2026: `presentation_request.nonce: null` does not omit the member —
Capture renders any supplied nonce (`credo-openid4vp.ts`), so the served
Request Object carries `"nonce": null`, as the 4t9hxzgxlf run showed. Omitting
it requires `request_mutation.request_object.unset: [/nonce]`; a production
probe on 14/10/2026 confirmed `201`, no `nonce` in
`raw.authorization_request_jwt`, the verifier's own copy keeping its nonce, and
`vp_request_mutation_applied` recorded. The
`raw.request_uri_http` record preserves the request method, redacted headers,
and exact percent-encoded POST body. The synthetic HTTP probe proves Capture's
recording capability, not the reference Wallet's behavior.

`WS_RP_SM_SessionBinding__002` now owns
`fcaf-wallet-solution-relying-party-session-binding-missing-nonce`. Its signed
request must omit `nonce`; `oid4vp.error_response_required` requires the
Wallet's `invalid_request` without a presentation, and visual evidence remains
mandatory. The previous generic session-binding scenario no longer claims this
case. No mobile runner was available for a reference-Wallet execution.

Every other entry remains blocked: its stated certificate, trust-list,
credential-fixture, Request Object signing, transport, client-identifier,
Digital Credentials API, or Wallet-profile prerequisite is not exposed by the
published contract or the beta probes.

## Case 003, SessionBinding non-URL-safe nonce

`WS_RP_SM_SessionBinding__003` owns
`fcaf-wallet-solution-relying-party-session-binding-invalid-nonce`. It sends
the exact nonce `fcaf nonce/!`, which beta Capture preserved verbatim in the
signed Request Object (session `9b24ae01-8c79-4283-9cef-d38a93a7ddbf`).
`jwt.payload_field_equals` proves that precondition, while
`oid4vp.error_response_required` requires `invalid_request` with no
presentation and the scenario retains visual evidence.

The old shared `dcql-session-binding` scenario is deleted because it no longer
owns a source-specific assertion. No mobile runner was available to establish
the reference Wallet's actual refusal response; the scenario will fail rather
than fabricate that evidence.

## Case 006, SessionEncryption no bare ECDH-ES verifier JWK

`WS_RP_SM_SessionEncryption__006` owns
`fcaf-wallet-solution-relying-party-response-encryption-no-ecdh-es-jwk`. The
source asks specifically for no `client_metadata` JWK whose `alg` value is bare
`ECDH-ES`; it does not ask for the `jwks` member to be absent. The scenario
therefore publishes exactly one valid P-256 `use: enc` JWK with
`alg: ECDH-ES+A256KW` and `allow_undecryptable_response: true`.

`oid4vp.request_encryption_jwk` proves that one required static JWK, while the
new `oid4vp.request_jwk_value_absent` validator scans every published JWK and
fails if any has `alg: ECDH-ES`. The source only requires an error, not a
particular OAuth error code, so `dcql.response_satisfies_constraints` uses
`wallet_error_required`: it requires a Wallet error and no presentation without
inventing `invalid_request`.

Capture beta accepted and preserved this exact static key on 17/09/2026. No
mobile runner was available to establish the reference Wallet's response; the
scenario remains evidence-strict and fails without that error.

## Case 010, SessionEncryption reused verifier JWK

`WS_RP_SM_SessionEncryption__010` owns
`fcaf-wallet-solution-relying-party-response-encryption-reused-jwk`. It creates
two sequential Capture Wallet authorization requests, invokes the Wallet for
each, and publishes the same valid static P-256 `use: enc` JWK with
`alg: ECDH-ES` in both signed Request Objects. The `x`, `y`, and `alg`
assertions prove the public key is reused while retaining a directly usable
ECDH-ES encryption algorithm, so the precondition is not conflated with case
006's non-bare-`ECDH-ES` error.

The source permits `invalid_client_metadata`, an unspecified error, or
discontinuation. `dcql.response_satisfies_constraints` therefore uses
`request_rejected`; it permits a rejection or no presentation, rather than
requiring a specific error code. Capture beta had already shown that
`allow_undecryptable_response` preserves the same static encryption JWK across
sessions. No mobile runner was available to establish the reference Wallet
outcome, so the scenario fails without the required response or discontinuation
evidence.

## Cases 042 and 044, ProtocolMessages request URI POST

`WS_RP_MS_ProtocolMessages__042` and `WS_RP_MS_ProtocolMessages__044` share
`fcaf-wallet-solution-relying-party-request-uri-post`. It creates a
by-reference Authorization Request with `request_uri_method: post`, drives the
Wallet interaction, and binds the exact resulting session to both tests.

`oid4vp.request_uri_retrieval` now verifies the session-bound
`raw.request_uri_http` evidence beyond its method and host: it validates the
HTTPS request URI, POST method, form Content-Type, and exact
`application/oauth-authz-req+jwt` Accept header for case 042. For case 044 it
decodes the captured percent-encoded request body and requires every form name
and value to be valid UTF-8. Unit tests cover valid evidence, a wrong Accept
header, and an invalid UTF-8 percent-encoded value.

Capture beta recorded the necessary raw POST method, headers, and body on
17/09/2026. No mobile runner was available for the reference Wallet exchange,
so the scenarios require actual capture and visual evidence rather than
fabricating the outcome.

## Cases TextualEncoding 008 and 011, degree claims-path selectors

Both cases previously bound the shared `pipeline.dcql.encoding` PID
`given_name` interaction, were owned by no scenario, and asserted
`sdjwt.claim_utf8_string` without a `claim` param. That combination could never
prove claims-path element removal.

The beta Capture issuer publishes `urn:credimi:degree:1` (configuration
`urn:credimi:degree:1.sd-jwt.key-attestation-required`, confirmed on
17/09/2026 through `GET /issuers` and the issuer metadata). Its
`degrees` array holds two entries with `type` plus one entry with only
`university`, and `academic_programmes` holds `["Bachelor of Science"]` plus
`["Master of Science", "Doctor of Philosophy"]`. Those are exactly the two
source preconditions.

Two scenarios issue that credential and then request one selector each:

- `dcql-degree-array-selector`: `path: [degrees, null, type]` for case 008.
- `dcql-degree-index-selector`: `path: [academic_programmes, null, 1]` for
  case 011.

`oid4vp.dcql_array_selector_filter` is parameterised by `vct`, `path`,
`required_values`, and `forbidden_values`. It requires the session-bound query
to carry that exact single-claim path, then requires the presented SD-JWT to
disclose every retained value and none of the values that belong only to the
removed element. For 008 the discriminator is the absent
`University of Betelgeuse`; for 011 it is the absent `Bachelor of Science`
array plus the unselected `Master of Science` index. Claims-path indices are
compared numerically because YAML yields `int` and captured JSON yields
`float64`.

Issuer prerequisite, resolved 17/09/2026: `degreeSdJwtCredentialSignOptions`
previously used `disclosureFrame: { _sd: Object.keys(...) }`, so each array was
one atomic disclosure and per-element removal left no trace in the response.
`credimi-capture-wallet` master now signs `DEGREE_DISCLOSURE_FRAME`, which
makes every `degrees` entry an array-element disclosure with separate `type`
and `university` object disclosures, and every `academic_programmes` string an
array-element disclosure. The indices in that frame must stay numeric:
`@sd-jwt/core` matches array elements with `sd.includes(i)`, so the string
indices Credo's `IDisclosureFrame` type suggests are silently ignored and
collapse each array back into one disclosure.

`oid4vp_dcql_array_selector_nested_disclosure_test.go` pins our reader against
that exact frame: it builds presentations from real nested disclosures and
requires a pass when only the retained values are revealed and a fail when the
whole arrays are revealed. Keep it in step with the issuer frame.

No mobile runner was available, so neither scenario was executed against the
reference Wallet; a run still needs real captured protocol and visual evidence.

## Cases TextualEncoding 017 and 021, mdoc data element identifier

Both cases ask only that the second component of an mdoc claims path pointer
resolves a data element identifier inside the namespace named by the first
component, and that the selected value comes back CBOR-encoded. The source
`org.iso.18013.5.1` / `first_name` / `"Alice"` precondition is illustrative,
exactly as in cases 014 and 015, which this repository already implements with
`eu.europa.ec.eudi.pid.1` / `given_name`. The earlier backlog claim that the
substitution was impossible treated the namespace literal as normative and was
inconsistent with those two implemented rows; it has been removed.

Both now bind `pipeline.pid.presentation.mdoc.all-claims-elements`, the same
PID mdoc presentation that owns 014 and 015, and the scenario
`pid-mdoc-data-model` owns all four test IDs. The assertions differ by the
requirement each case states:

- 017 requires the identifier to resolve (`mdoc.namespace_element_present`,
  so an ErrorItem fails) and its value to carry CBOR major type 3
  (`mdoc.element_cbor_type`).
- 021 requires the selected value itself (`mdoc.element_utf8_string`) plus the
  absence of an ErrorItem.

No new wallet interaction, Maestro action, or evidence source was needed. Do
not request a namespace the Capture PID mdoc does not carry: that would turn
these positive selection cases into rejection cases.

## Case IssuerIntegrity 014, trust anchor excluded from x5c

HAIP 6.1.1 requires the presented SD-JWT VC to carry the issuer signing
certificate and its trust chain in `x5c` while omitting the trust anchor. The
previous definition asserted a bare `dcql.response_satisfies_constraints` with
no mode against the issuer-integrity scenario, and no scenario owned it.

The observable form of an excluded anchor is structural, so no trust list is
needed: `sdjwt.issuer_trust_anchor_excluded` requires that no certificate in
`x5c` is self-signed and that each certificate is issued and signed by its
successor, leaving the top-most certificate signed by a key the chain does not
carry. Self-signing is detected by verifying a certificate against its own key
rather than through `CheckSignatureFrom`, which also demands the CA basic
constraint and would miss a self-signed end-entity certificate. Documented
scope limit: an anchor that a trust list designates below a root cannot be
distinguished from a regular intermediate by inspecting the presentation.

Case 014 now binds `pipeline.pid.presentation.sdjwt.all-claims`, the PID
SD-JWT presentation that already feeds case 013, and `engagement-haip-vp` owns
it. No new wallet interaction was needed.

Issuer material, probed 17/09/2026: `writeCertificate` in
`credimi-capture-wallet` generates a self-signed certificate, but that path is
only the local bootstrap fallback. The deployments mount externally issued
certificates, so reading `src/config.ts` alone gives the wrong picture.
`GET https://beta-capture-wallet.credimi.io/issuers/eu-pid-device-bound/credential-jwks.json`
returns one `x5c` certificate with subject
`CN = Beta Fake Issuer EU PID Device Bound` and issuer
`CN = PID Issuer CA 02, O = EUDI Wallet Reference Implementation, C = EU`. It
is not self-signed and its CA is absent from `x5c`, which is exactly what this
case requires, so the case is ready. Production exposes no
`credential-jwks.json` route yet and was not probed; the scenarios target beta.

Note the SUT boundary: `x5c` content is chosen by the issuer and the Wallet
only forwards the credential as issued, so a run of this case confirms that
the Wallet forwarded the issued chain unchanged rather than appending an
anchor. Always probe the deployed issuer material before declaring a
certificate-shaped case blocked.

## MainInteraction 012c, 012d, and 034a–i

`default_credential_A` is an illustrative source fixture name, not a required
credential identifier. The implementation binds the compatible Capture Wallet
fixtures directly:

- PID SD-JWT VC: 012c, 034a, and 034h.
- PID mdoc: 012d, 034b, and 034i.
- Degree SD-JWT VC: 034c, 034d, 034e, 034f, and 034g.

The PID SD-JWT flow issues a fresh PID and exercises unavailable top-level
claims as `unavailable_claim`; the mdoc flow issues a fresh PID mdoc and uses
`[eu.europa.ec.eudi.pid.1, unavailable_element]`. The degree flow issues
`urn:credimi:degree:1` and uses its independently disclosable `degrees` array:
indices 0, 1, and 2, plus the `null` selector.

Case 034b adds `mdoc.exact_namespace_elements`, which requires exactly the
requested namespace and element identifiers and rejects extra namespaces or
elements. This is necessary because presence-only assertions cannot establish
the source requirement that no other mdoc data element was disclosed.

Case 034d is implemented against the Capture Wallet degree credential. The
`DEGREE_DISCLOSURE_FRAME` in `credimi-capture-wallet` commit `dc24580` added
`address: { _sd: ["street_address", "locality", "postal_code"] }`, so the
top-level `address` disclosure now carries one nested object disclosure per
property and a Wallet can reveal `street_address` alone. The PID SD-JWT
`address` stays atomic, so 034d must bind the degree credential, not the PID.

Case 034d adds `oid4vp.dcql_object_property_filter`: it requires the
session-bound query to carry the exact two-component object path, then requires
the presented object claim to disclose every requested property and none of its
siblings. `oid4vp.dcql_array_selector_filter` cannot express this because it
compares string leaves rather than object membership, and a missing sibling
value is indistinguishable from a sibling whose value repeats elsewhere.

Assertion review of 012c, 012d and 034a–i, 18/09/2026, two defects found and
fixed:

- The degree selector cases (034c, 034e, 034f, 034g) forbade top-level values
  such as `Arthur Dent` and `42 Market Street`. `oid4vp.dcql_array_selector_filter`
  matches `forbidden_values` against the string leaves of the selected claim
  only, so those entries could never fail; 034e had no working negative check
  at all. Verified: the previous 034e params return `pass` for a presentation
  that also discloses `name` and `nationalities`. Both selector validators now
  take `forbidden_claims`, a list of sibling top-level claims that must stay
  undisclosed, and require at least one negative check. Never forbid a value
  that cannot appear inside the selected claim: it reads as a check and asserts
  nothing.
- 012c/034h and 012d/034i had structurally identical assertion sets, so the
  mixed available-plus-unavailable request was never distinguished from the
  single unavailable request. `oid4vp.dcql_requested_claim_paths` now pins the
  exact requested claims-path set (and optional format) per case, and 034b pins
  its two-element request the same way. Each case's assertions now fail against
  the neighbouring case's evidence.

Reviewed and left unchanged: 034a's `claims_subset` forbidden_paths cover every
other selectively disclosable PID claim; `mdoc_claim_path_no_match` inspects
the query only, so pairing it with `request_rejected` is not redundant, while
for SD-JWT `claims_path_no_match` already requires an empty response and
`request_rejected` only widens the accepted outcome to `invalid_request`.
Section numbers in `normative_references` were not re-checked against the
source. Read the repo's own mirror at
`config_templates/fcaf_sources/wallet_solution/relying_party/`: the upstream
repository's `site` branch carries no `docs/fcaf/suts/**` and pinned blob URLs
404.

The generated complete aggregate contains 699 steps, 595 test IDs, and 195
pipeline outputs. All eleven new scenarios need a reference-Wallet execution to
advance from implemented/verifier-blocked to ready; no mobile runner was
available while the definitions were added.

## CredentialFormats 029a–029g and 033a–033h, status pass-through

These fifteen cases were listed as blocked on the grounds that beta exposes no
reusable status-bearing Capture artifact. That reasoning was wrong: the source
tests assert what the Wallet presents, not what the issuer stores, so the
evidence is an ordinary presentation of a credential issued with
`status_list_enabled: true`. The backlog entry is removed.

Scenario `fcaf-wallet-solution-relying-party-credential-status-list.yaml` issues
both PID formats through `POST /sessions` with `status_list_enabled: true`
(`urn:eu.europa.ec.eudi:pid:1.sd-jwt.key-attestation-required` and
`urn:eu.europa.ec.eudi:pid:1.mdoc.key-attestation-required`, both accepted on
beta 18/09/2026), presents each one, and exposes
`pipeline.credential-status.sdjwt.outputs.pid_sdjwt` and
`pipeline.credential-status.mdoc.outputs.pid_mdoc`. The mdoc flow does not need
the `credential-offer` record the other mdoc scenarios use, because the status
toggle exists only on the Capture session.

The 029 family reads the SD-JWT payload: Capture keeps `status` outside the
disclosure frame, so it is always present. New validators
`sdjwt.claim_non_negative_integer` and `sdjwt.claim_uri` cover the `idx` and
`uri` shapes; `sdjwt.claim_present` and `sdjwt.claim_object` cover the rest
through dotted paths such as `status.status_list.idx`.

The 033 family needs the Mobile Security Object, which the evidence layer used
to discard: `parseMDocDigestAlgorithm` read only `digestAlgorithm`. It is now
`parseMDocSecurityObject`, and `MDocDocument.MSOStatus` holds the `status`
value as an `MDocCBORValue`, a recursive decode that keeps every member's CBOR
major type and tag. That fidelity is the point: 033b, 033d, 033f and 033g are
assertions about the encoding, so a Go-value check would not catch a Wallet
that re-encoded `idx` as a text string. Validators
`mdoc.mso_status_member_present`, `mdoc.mso_status_cbor_type` and
`mdoc.mso_status_uri` address members by path, `[]` meaning `status` itself.

Verified 18/09/2026 by running the shipped definitions through the FCAF engine
against synthetic evidence: all fifteen pass with a status-bearing SD-JWT and
mdoc; all fifteen fail when the status is stripped; only 029f and 033f fail
when `idx` is re-encoded as text; only 029g and 033h fail for a relative `uri`.
No reference-Wallet run: a completed issuance against the beta status-list
service is still unverified, so a live run may fail before the presentation.

The generated complete aggregate now contains 709 steps, 610 test IDs, and 197
pipeline outputs.

## SessionEncryption 001f, and two defects it exposed

001f asks for the Shared_JSON cases to be run on the decrypted Authorization
Response. The backlog called it blocked because beta "exposes the encrypted JWE
and verification outcome but not that plaintext JWT artifact". Wrong:
`captureVpResponse` in `credimi-capture-wallet/src/server.ts` sets
`raw.presentation_response_decrypted` from the validated authorization response,
independently of the verification outcome, so the decrypted Authorization
Response is available. The scenario now exposes it as
`pipeline.dcql.session-encryption.outputs.decrypted_response`.

The upstream `Shared_JSON` family does not exist as source files; only 001f and
`WS_RP_MS_CredentialFormats__045c` reference it. 045c set the precedent of
reducing it to a concrete structural assertion, so 001f asserts that the
decrypted response is a JSON object carrying `vp_token`. It also keeps a
`cty`-absent assertion on the JWE header, which is required rather than
decorative: `normalizeAuthorizationResponse` decodes a three-part plaintext
with `decodeJwt`, so the decrypted member alone cannot distinguish a JSON
plaintext from a nested signed JWT. Byte-level Shared_JSON checks (duplicate
member names, exact encoding) stay out of reach: Capture exposes the parsed
object, not the plaintext bytes.

Verifying 001f through the engine exposed two pre-existing defects in the same
family, both fixed here:

- The scenario bound `encrypted_response` to `raw.presentation_response`, which
  is the parsed form body `{ "response": "<compact JWE>" }`. `jose.*` validators
  need the compact string, so 001, 001a, 001b, 001c and 001d would all have
  failed on evidence shape in a live run. The binding is now
  `observed.wallet_response.value.response`, matching the
  metadata-direct-post-jwt scenario. Confirmed by engine run: the whole family
  fails with the old object shape and passes with the string.
- 001b asserted `enc == A128CBC-HS256`, while its source requires `A256GCM` or
  `A128GCM` — it would have failed a conformant Wallet and passed a
  non-conformant one. `jose.jwe_protected_header` gained an `allowed` list
  param and 001b now accepts either GCM length.

001f is verified against the shipped definition: pass for an unsigned JWE with
a JSON authorization response, fail for a nested signed JWT (`cty: JWT`), fail
for a non-object or `vp_token`-less decrypted response, blocked when Capture
recorded no decrypted response. No reference-Wallet run.

Inventory note: the `SessionEncryption` lettered sub-cases (001a–001f) have no
`implementation-inventory.csv` rows; only the numeric parents do. That gap is
pre-existing and was left as is rather than adding a lone 001f row.

The generated complete aggregate now contains 709 steps, 611 test IDs, and 197
pipeline outputs.

## Request Object control cases

`WS_RP_MS_ProtocolMessages__003_UF`, `006`, `007`, `009`, `010`, `016`,
`033`, `034`, `049`, `051`, and `WS_RP_SM_RpIntegrity__027` now have concrete
definitions. The four source scenarios are `request-object-header-controls`,
`request-object-payload-controls`, `request-object-outer-controls`, and
`rp-integrity-invalid-signature`.

Their evidence comes from Capture Wallet's delivered JAR
`raw.authorization_request_jwt`, delivered outer request where required,
request-URI POST observations, final session outcome, and Maestro screenshots.
The controls use `request_mutation` for JAR headers, JAR payloads, and outer
parameters, and `request_behavior.signature: corrupt` for the signed-JAR
integrity case. New validators distinguish missing JWT header fields, different
JWT payload fields, and a well-formed JWS whose signature fails verification.

`make fcaf-generate` and
`go test ./cmd/fcaf-pipeline-gen ./pkg/fcaf/... ./pkg/internal/pipeline` pass.
The complete aggregate now contains 742 steps, 612 test IDs, and 201 pipeline
outputs. `adb devices` on 21/09/2026 listed no attached emulator, so none of
these controls has reference-Wallet evidence yet; keep their inventory status
as `implemented verifier-blocked`.

## Request URI POST controls

`WS_RP_MS_ProtocolMessages__046`, `048`, `WS_RP_MS_Metadata__139`, `140`, and
`WS_RP_IA_Supportive__002` now use dedicated scenarios. The wallet-nonce
controls return a signed Request Object whose nonce differs from, or is omitted
after, the Wallet's POST Request URI retrieval. The Request URI response
controls return `application/json` or HTTP 500. All flows require
`request_uri_method: post`, capture the actual request or response plus the
session and screenshot, and require the Wallet to discontinue without a
presentation. `oid4vp.wallet_nonce_mismatches_request_object` proves the
returned signed Request Object contains the selected mismatch or omission.

`make fcaf-generate` produces 757 aggregate steps, 612 test IDs, and 203
pipeline outputs. Reference-Wallet execution remains required.

## Response URI, verifier response, and unknown-parameter controls

`WS_RP_IA_MainInteraction__053`, `055`, `056`, `WS_RP_IA_Metadata__010`, and
`WS_RP_MS_ProtocolMessages__124`–`128`, `132` now have concrete definitions in
three new scenarios plus the existing session-encryption exchange:

- `response-uri-controls`: `request_mutation.request_object` unsets
  `response_uri` (053), adds `redirect_uri` beside it (055 and 010), and points
  `response_uri` at a foreign host under an `x509_san_dns` Client Identifier
  (056). 053 and 056 accept rejection or discontinuation, 055 requires an
  error without a presentation, and 010 requires exactly `invalid_request`.
  The new `oid4vp.response_uri_client_id_mismatch` validator encodes the strict
  matching rule from OID4VP 5.9.3: the FQDN of `response_uri` must equal the
  Client Identifier without its prefix.
- `unknown-parameter-controls`: an unrecognized signed-request parameter (124),
  an unrecognized member merged into the verifier's HTTP 200 JSON reply through
  `response_scenario.extra_parameters` (127), and both together (128). All
  three require a matching presentation; 127 and 128 additionally require the
  returned `redirect_uri` and a recorded redirect visit.
- `verifier-response-controls`: `response_scenario` delivers HTTP 200 with a
  `text/plain` body (125) and HTTP 400 with a JSON error body (126).
  `oid4vp.response_endpoint_callback` gained `body_format` (`json`/`not_json`)
  and `required_body_members`, so the delivered bytes are asserted rather than
  the requested scenario.
- 132 joins `dcql.session-encryption` instead of duplicating a direct_post.jwt
  interaction. The new `oid4vp.response_parameters_top_level` validator
  requires `vp_token` at the root of the decrypted payload and fails when any
  response parameter is reachable inside a sibling sub-object.

Deleting the six placeholder `dcql-protocol-messages-12x` scenarios orphaned
`WS_RP_MS_ProtocolMessages__127a`, `127b`, and `127c`, whose preconditions
require a successfully decrypted Authorization Response. They now bind
`pipeline.dcql.session-encryption` and assert their own requirement
(`vp_token_json_object`, `vp_token_presentation_arrays`, and
`vp_token_signed_presentation`) instead of a shared `credentials_match`.

Known evidence limit: 125 and 126 describe a Wallet error raised after the
Authorization Response has already been submitted, so no protocol channel back
to the verifier exists. Their definitions prove the submission and the exact
delivered verifier reply and keep the screenshot as the only evidence of the
Wallet's own error. Do not add a synthetic `invalid_request` assertion there.

Verified 22/09/2026 by running the shipped definitions through the FCAF engine
against synthetic evidence: all thirteen pass on conformant evidence, and each
fails on its own defect only (presentation returned to a rejected request,
unspecified error where `invalid_request` is required, undelivered mutation,
missing unrecognized member, normal verifier reply, wrapped or partially
nested decrypted payload, and a nested signed JWT).

`make fcaf-generate` produces 763 aggregate steps, 612 test IDs, and 200
pipeline outputs. `adb devices` listed no attached emulator on 22/09/2026, so
reference-Wallet execution remains required and the inventory rows stay
`implemented verifier-blocked`.

## Named credential fixture cases

`WS_RP_IA_MainInteraction__032`, `040`, `041`,
`WS_RP_MS_CredentialFormats__033`, `044`, and
`WS_RP_SH_Encoding_TextualEncoding_002`, `003` now issue the named Capture
fixture each one needs and prove it reached the Wallet before asserting
behaviour.

- `pid-under-18-constraint` owns 032. It issues `fixture_id: pid_under_18`,
  then runs two requests against it. The first constrains
  `age_over_18: false` plus `birthdate: 2012-03-04` and must return the PID,
  which is what proves the fixture is in the Wallet. The second keeps the
  birthdate and flips the constraint to `age_over_18: true`, a combination no
  fixture can satisfy, and must return nothing. The contradictory pair is
  deliberate: the aggregate shares one device, so a plain `age_over_18: true`
  request would legitimately match a `pid_default` left by an earlier
  scenario and the no-match assertion would be meaningless.
- `pid-multiple-credentials` owns 040 and 041. It issues `pid_default` and
  `pid_person_b`, then probes each through its own `family_name` value
  constraint. `oid4vp.distinct_presentations` requires the two probes to
  disclose different `document_number` values, which is the simultaneous
  possession evidence the backlog demanded; counting presentations alone
  cannot distinguish two credentials from one credential presented twice. The
  probes use the ordinary single-credential consent flow, so no multi-select
  Maestro behaviour has to be assumed. 040 then asserts
  `multiple_default_false` and 041 the new `multiple_false` mode, which
  requires `multiple` to be present and `false` rather than absent.
- 033 and 044 join `credential-status-list`, whose mdoc and SD-JWT issuances
  already set `status_list_enabled: true`. 033 requires the stored Referenced
  Token to carry an MSO `status` element with a `status_list` member and the
  PID doctype; 044 requires the presented SD-JWT `status` claim to contain a
  `status_list` with a URI.
- 002 joins `degree-array-selector`: the source path `[degrees, null, type]`
  must disclose both entry types, with `name`, `nationalities` and `address`
  left undisclosed. 003 owns the new `degree-array-index` scenario with
  `[academic_programmes, 1]`. `nationalities` cannot serve the source's
  `["nationalities", 1]` example because `DEGREE_DISCLOSURE_FRAME` makes it one
  atomic disclosure, so per-index selection would leave no trace;
  `academic_programmes` is disclosable per element.

Defect found and fixed while verifying 033 and 044: `sdjwtPresentation` and
`mdocPresentation` accepted only a compact token or a JSON *string* vp_token,
while `credential-status-list` binds the decoded vp_token object the pipeline
produces. Every `sdjwt.*` and `mdoc.*` assertion in the 029a-g and 033a-h
families would therefore have failed on evidence shape in a live run, exactly
like the SessionEncryption 001 binding defect. Both helpers now also accept
`map[string]any` and delegate to the existing vp_token JSON parsers, and
`sdjwtClaim` falls through to that path instead of stopping at a failed
claims-map lookup. `TestSDJWTClaimResolvesDecodedVPToken` pins the shape.

Verified 22/09/2026 by running the shipped definitions through the FCAF engine
against synthetic evidence: all sixteen expectations met. Each case passes on
conformant evidence and fails on its own defect only, including a presentation
returned despite the failed constraint, the wrong `fixture_id`, the same
credential probed twice, two presentations where one is required, an absent
`multiple: false` flag, a missing status claim or MSO status element, a
partially selected array, and a disclosed sibling or unaddressed element.

`make fcaf-generate` produces 793 aggregate steps, 612 test IDs, and 203
pipeline outputs; the happy flow drops to 366 tests because the five cases it
used to carry now live in dedicated fixture scenarios. `adb devices` listed no
attached emulator, so reference-Wallet execution remains required.

## Status-reference fixture cases

`WS_RP_MS_Metadata__081`-`090` and `WS_RP_MS_CredentialFormats__030`, `031` now
read real issuance evidence instead of a shared DCQL exchange.

- 081, 083, 085, 088, 030 and 031 bind `pipeline.credential-status.sdjwt`,
  whose issuance already sets `status_list_enabled: true`. Each asserts the
  exact property its source states rather than a common shape: 081 the
  `status_list` object, 083 both members, 085 the non-negative `idx`, 088 the
  absolute `uri`, 030 the compact SD-JWT+KB serialization, 031 the SD-JWT VC
  profile plus a valid status-list URI.
- 082 binds `pipeline.pid.presentation.sdjwt.all-claims`, which issues without
  `status_list_enabled` and therefore carries no `status` claim. The new
  `sdjwt.claim_presence` validator states that absence directly; a presented
  PID is what shows the Wallet stored it, which is the "local policy" outcome
  the source allows.
- 084, 086, 087, 089 and 090 own
  `fcaf-wallet-solution-relying-party-status-reference-rejection`. Each issues
  one malformed `status_reference` (`status_without_status_list`,
  `negative_index`, `missing_index`, `malformed_uri`, `missing_uri`) on its own
  claim-set fixture, then probes with a DCQL query constrained to that
  fixture's exact `document_number`. A Wallet that rejected the token holds no
  credential with that number, so the probe returns nothing; a Wallet that
  stored it answers and the case fails. The probe is the rejection evidence,
  because every PID shares one `vct` and a plain presentation could not tell
  the fixtures apart.

`claims_values_no_match` gained optional `expected_claim_path` and
`expected_value` params. Without them a no-match result only proves the query
was unsatisfiable; with them it proves the query asked for that one fixture.
Existing 023, 027 and 107 keep the unpinned form.

Fixture-to-case coupling to respect: the rejection scenario consumes
`pid_family_name_uppercase`, `pid_family_name_trailing_space`,
`pid_locality_diacritics`, `pid_locality_no_diacritics` and
`pid_multiple_nationalities`, which `FCAF_FIXTURES.md` also earmarks for the
`WS_RP_IA_MainInteraction__033` axes. If 033 is implemented later it must not
issue those fixtures with a valid status on the same device run, or the
rejection probes will find a legitimately stored credential and fail
spuriously. `pid_expiry_2032` is still free.

Known gap: source 089 lists five malformed-URI shapes and Capture expresses
only the unparseable one. Recorded in `ASSERTION_REVIEW_BACKLOG.md`.

Verified 22/09/2026 by running the shipped definitions through the FCAF engine
against synthetic evidence: all 46 expectations met. The positives were
re-run against a status claim without `status_list`, a negative `idx` and a
relative `uri`, and only the cases whose source asserts that property fail.
Each rejection case was re-run with the credential stored, with a probe
targeting a different `document_number`, and with the wrong
`status_reference`, and fails in each.

`make fcaf-generate` produces 823 aggregate steps, 612 test IDs, and 204
pipeline outputs; the happy flow drops to 355 tests because the twelve cases
moved off the shared metadata and credential-format exchanges. `adb devices`
listed no attached emulator, so reference-Wallet execution remains required,
and the malformed variants additionally need beta to enable
`FCAF_SCENARIOS_ENABLED`.

## MainInteraction 033 assertion defect

While reviewing the fixture coupling above, 033 turned out to be a false pass
rather than a missing input. Its definition asserts only
`dcql.response_satisfies_constraints` in `credentials_match` mode, which checks
that some `vp_token` entry exists for the query id and never opens the returned
presentation. The source requires the Wallet to release the one credential
satisfying every value constraint and to exclude seven near-miss traps, so a
Wallet that ignored value matching and released a trap passes today.

The discriminator is the disclosed value, not the disclosed claim set: all eight
fixtures are complete PIDs and disclose the same claims for the same query. No
validator compares an SD-JWT claim against an expected value, so completing 033
needs a new `oid4vp.dcql_value_constraints_satisfied` mode or an
`sdjwt.claim_equals` validator. Full reasoning, the fixture-to-role table, and
the `status`-outside-the-disclosure-frame caveat are in
`config_templates/fcaf/wallet_solution/relying_party/ASSERTION_REVIEW_BACKLOG.md`
under "Known assertion defects in shipped definitions". Resolve the probe
fixture coupling before implementing 033.

## MainInteraction 033 implemented, and the probe coupling closed with it

033 now owns
`fcaf-wallet-solution-relying-party-dcql-combined-value-constraints`. It issues
all eight claim-set fixtures, proves the Wallet holds them through an
unconstrained `multiple: true` inventory query
(`oid4vp.distinct_presentations`, minimum 8), and then sends one query
restricting five independent axes at once:

| Restriction | Excludes |
| --- | --- |
| `family_name = Rossi` | `pid_family_name_uppercase`, `pid_family_name_trailing_space` |
| `age_over_18 = true` | `pid_under_18` |
| `address.locality = Roma` | `pid_locality_diacritics`, `pid_locality_no_diacritics` |
| `nationalities[0] = IT` | `pid_multiple_nationalities` |
| `date_of_expiry = 2031-01-01` | `pid_expiry_2032` |

Only `pid_default` satisfies all five and each trap fails exactly one, so no
single constraint can carry the verdict. Do not move the full match to
`pid_locality_diacritics` and constrain locality to `München`: every other
fixture would then fail the locality axis as well, and a Wallet checking only
that one axis would pass.

The new `oid4vp.dcql_value_constraints_satisfied` validator reads the
restrictions from the delivered query rather than from the test YAML, so the
assertion cannot drift from the request, and requires every released
presentation to disclose each restricted claim with a value from that claim's
list. `multiple: true` is required through `require_multiple`, because with
`multiple` omitted the Wallet returns one credential and a released trap could
hide behind the matching one.

Issuing those fixtures is exactly what would have broken the status-reference
probes, so they were reworked in the same change. Each probe now sets
`multiple: true` and uses `oid4vp.malformed_status_credential_absent`, which
requires the query to pin the fixture's `document_number`, then inspects the
`status` claim of every returned credential and fails only on the malformed
shape the issuer was asked to emit (`missing_status_list`, `negative_index`,
`missing_index`, `malformed_uri`, `missing_uri`). A validly issued duplicate of
the same fixture now passes instead of being mistaken for a retained rejected
token. The earlier `claims_values_no_match` pinning stays in the codebase and
remains the right tool where no legitimate duplicate can exist.

Residual dependency: both 033 and the reworked probes rely on the reference
Wallet returning every match for a `multiple: true` query. That behaviour has
not been observed on the emulator; if it selects only one credential, 033 fails
on its inventory assertion rather than silently degrading, which is the
intended failure mode.

Verified 22/09/2026 by running the shipped definitions through the FCAF engine
against synthetic evidence: 44 of 44 expectations met. 033 passes when only the
matching credential is released and fails for each trap released alongside it,
for a trap released instead of it, for an empty response, and for a missing
trap fixture. Each probe passes when the Wallet kept nothing and when only a
validly issued duplicate is present, and fails when the malformed token is
retained, when it is retained beside a valid duplicate, when the probe omits
`multiple: true`, when it pins another credential, and when the issuer used the
wrong `status_reference`.

`make fcaf-generate` produces 845 aggregate steps, 612 test IDs, and 205
pipeline outputs; the happy flow drops to 354 tests.

## Capture Wallet API resync, 22/09/2026

`pkg/fcaf/CAPTURE_WALLET_API.md` was resynced from upstream master `6b94fa4`.
The Credimi wrapper and the deployment-notes appendix were preserved; the body
is upstream verbatim. Four capabilities are new:

1. `request_behavior.signing_key: "unrelated"` — sign the Request Object with a
   key that is not the one bound to the advertised client identifier.
2. `request_behavior.certificate_chain:
   "unrelated_self_signed" | "untrusted_root" | "incomplete_chain"` — replace
   `x5c` with a generated chain. It recomputes the `x509_hash` Client
   Identifier from the new leaf, so a presentation that does arrive fails
   audience verification: bind these cases to rejection evidence only.
3. `transaction_data` array entries that are JSON objects are base64url-encoded
   per Section 5.1, and `checks.transaction_data_verified` records the Section
   8.4 `transaction_data_hashes` binding.
4. `dcql_query: null` with `scopes` delivers a scope-only request; the Verifier
   keeps a query internally so a returned presentation still verifies.

Six backlog entries were reclassified as constructible: `WS_RP_SM_RpIntegrity__015`
and `WS_RP_MS_Metadata__132` on the signing-key behaviour, `WS_RP_SM_RpIntegrity__017`,
`019` and `026` on the certificate-chain behaviour, and
`WS_RP_MS_ProtocolMessages__030` on the scope-only request. None is implemented
and none of the four capabilities has been probed on beta.

Explicitly still blocked, with the reason now recorded: `WS_RP_MS_Metadata__130`
(the recomputed `x509_hash` keeps matching, so no leaf-hash mismatch is
possible), `WS_RP_SM_RpIntegrity__025` (the generated chains break trust rather
than adding an anchor), the positive scope cases `WS_RP_MS_ProtocolMessages__020`,
`141` and `WS_RP_UC_Presentation__003` (the service defines no scope values),
and the transaction-data family, which gained evidence but still needs a
transaction type the reference Wallet supports.

## RpIntegrity 015 and Metadata 132, unrelated signing key

Both own
`fcaf-wallet-solution-relying-party-rp-integrity-unrelated-signing-key`, the
first scenario built on the capabilities the 22/09/2026 contract resync added.
`request_behavior.signing_key: unrelated` signs the Request Object with a key
that is not the one bound to the advertised client identifier while leaving
`x5c` and `client_id` untouched, so the delivered JAR still carries a leaf
certificate whose SHA-256 equals the `x509_hash` Client Identifier and the
signature is the only defect.

No new validator was needed: `jose.jws_invalid_signature` already verifies a
compact JWS against its own `x5c` leaf and requires the failure to be a
signature failure rather than any other parse error, and
`oid4vp.x509_hash_client_id` already recomputes the leaf hash.

The two sources state the same defect at different scopes, so the assertions
differ deliberately. 015 takes the RFC 7515 angle: the delivered JAR carries an
`x5c` chain and its signature fails against that leaf. 132 takes the Section
5.9.3 angle and additionally pins `client_id` to the SHA-256 of the delivered
leaf. That pin is also what separates 132 from `WS_RP_MS_Metadata__130`, which
stays blocked because `request_behavior.certificate_chain` recomputes the
Client Identifier and can never produce a leaf-hash mismatch. Both require
`invalid_request` without a presentation, which their sources state explicitly;
neither accepts silent discontinuation.

Note that the audience caveat recorded for `certificate_chain` does not apply
here: `signing_key` leaves the client identifier alone, so the verifier still
expects the audience it advertised.

Verified 22/09/2026 by running the shipped definitions through the FCAF engine
against real ECDSA keys and X.509 certificates: 16 of 16 expectations met. Both
pass on conformant evidence and fail when the JAR was signed by the bound key
after all, when the Wallet released a credential, returned another error code,
or only discontinued, and when the JAR carries no `x5c`. The two cases separate
in both directions: a client identifier hashing a different certificate fails
only 132, and an unapplied `signing_key` behaviour fails only 015.

`make fcaf-generate` produces 848 aggregate steps, 612 test IDs, and 206
pipeline outputs; the happy flow drops to 352 tests. No emulator was attached,
and `request_behavior` additionally needs beta to enable
`FCAF_SCENARIOS_ENABLED`.

## Shared Maestro action for rejected requests

`fcaf-expect-request-rejected` is a new wallet action in
`config_templates/fcaf/imports/forkbomb-bv-andrea/wallet/`, registered in
`wallet-actions.yaml` and referenced as
`forkbomb-bv-andrea/eudiw-beta-wallet/fcaf-expect-request-rejected`.

`fcaf-exercise-wallet-generic` cannot serve negative cases. Its post-`openLink`
wait is `Welcome back|Error|invalid request|Something went wrong|DATA SHARING
REQUEST`, which a Wallet that silently returns to Home never satisfies, so a
correct discontinuation times out at 100s and the step fails. Do not add
`Home|Documents` to that wait: the Wallet is still showing Home the instant
after `openLink`, so positive flows would match immediately, skip the
`DATA SHARING REQUEST` consent block, and report success with no `vp_token`.
That is why the two actions stay separate.

The shared action is the union of the three inline shapes it replaces: unlock
before `openLink`, browser-chooser handling, the discontinuation-tolerant wait,
unlock after `openLink`, and a settle wait. Its unlock gesture is the one from
`fcaf-exercise-wallet-generic` (`11%,40%`, inputText, hideKeyboard, `50%,10%`),
not the shorter `50%,10%`-then-inputText sequence some inline blocks used,
because the generic sequence is the one that has actually run green on the
emulator. That is a behaviour change for the scenarios being migrated; all of
them are currently `reference Wallet run pending`, so none had a green run to
regress, but the first emulator run should confirm the unlock path.

Deployment note: a shared action is not self-contained. The target instance
must hold a `wallet_actions` record for it before the aggregate can run, per
`config_templates/fcaf/imports/forkbomb-bv-andrea/README.md`. Inline
`action_code` needs no import, which is why bespoke one-off flows stay inline.

## Shared rejection actions rolled out across the scenarios

`fcaf-expect-no-matching-document` was added alongside
`fcaf-expect-request-rejected`, and the three duplicated inline shapes were
migrated to them:

- 32 steps in 23 scenarios now use `fcaf-expect-request-rejected`. They came
  from three inline variants of the same flow: the 17-use one with a
  post-`openLink` unlock, a 9-use one with neither unlock nor settle wait, and
  a 6-use one that unlocked before `openLink` and handled the browser chooser.
  The shared action is their union, so every migrated step gains the handling
  it was missing.
- 6 steps in 2 scenarios now use `fcaf-expect-no-matching-document`.

Inline `action_code` steps dropped from 95 to 58. The generated aggregate is
unchanged at 848 steps, 612 test IDs and 206 pipeline outputs, with identical
test-ID and pipeline-output sets, so this is a pure refactor.

Deliberately left inline: `dcql-claims-path-no-match`,
`dcql-claims-values-no-match`, `dcql-no-matching-credentials` and
`dcql-trusted-authorities-no-match` also end on the "requested document is not
available" screen, but their flows are 40-60 lines and do more before that
point. Folding them into the shared action would change what they exercise, not
just where the code lives.

Residual risk: the migrated steps that previously used the shorter
`50%,10%`-then-inputText unlock now use the generic action's sequence. All of
them are `reference Wallet run pending`, so no green run regressed, but the
first emulator run should confirm the unlock path before these are trusted.

## RpIntegrity 017, 019 and 026, certificate chain defects

All three own
`fcaf-wallet-solution-relying-party-rp-integrity-certificate-chain`, one
session per `request_behavior.certificate_chain` value. The new
`oid4vp.request_certificate_chain` validator decodes the delivered `x5c` and
requires the exact defect, so the three cases are not interchangeable:

| Shape | Requires |
| --- | --- |
| `incomplete` | every certificate signed by its successor, and the top-most one NOT self-signed, so its issuer is absent |
| `untrusted_root` | at least two certificates, the chain links, the top-most IS self-signed, and the leaf is not |
| `self_signed_leaf` | exactly one certificate, signing itself |

Each case also asserts `jose.jws_signed_request`: the capture verifier signs
with the replaced chain's own leaf key, so the signature verifies and the chain
is provably the only defect. That is what separates these from
`WS_RP_SM_RpIntegrity__015` and `WS_RP_MS_Metadata__132`, where the signature
is the defect and the chain is untouched. 019 additionally pins the recomputed
`x509_hash` Client Identifier to the delivered leaf.

Outcome assertions follow each source rather than a house style: 017 and 019
require `invalid_request` without a presentation, while 026 uses
`request_rejected`, because its source accepts `invalid_client`, an
unspecified error, or discontinuation. The documented caveat that the delivered
Client Identifier moves with the leaf is satisfied, because no assertion reads
a captured presentation.

Verified 22/09/2026 by running the shipped definitions through the FCAF engine
against real generated chains: 15 of 15 expectations met. All three pass on
conformant evidence and fail when the chain shapes are swapped between cases,
when the Wallet releases a credential, and when the Client Identifier still
hashes the original verifier certificate (only 019 fails that one, which is the
assertion 130 would need and cannot have). A silent discontinuation passes 026
and fails 017 and 019, exactly as their sources require.

`make fcaf-generate` produces 857 aggregate steps, 612 test IDs, and 207
pipeline outputs; the happy flow drops to 349 tests. The mobile steps use the
shared `fcaf-expect-request-rejected` action. No emulator was attached, and
`request_behavior` needs beta to enable `FCAF_SCENARIOS_ENABLED`.

## ProtocolMessages 030, scope-only request with an unknown scope

030 owns `fcaf-wallet-solution-relying-party-unknown-scope`, the last of the
six cases the 22/09/2026 contract resync reclassified.

`dcql_query: null` plus `scopes` is the Section 5.1 scope-based request. Read
the capture source before binding evidence here, because two copies of the
request exist and only one was delivered:

- `omitDcqlFromDelivery` removes `dcql_query` from `deliveredRequest` only.
  `authorization_request` keeps the generated query, because Credo matches the
  Authorization Response against the request object the service signs.
- That same flag puts the session on the separately-signed path, so
  `raw.authorization_request_jwt` is the delivered JWT, with no `dcql_query`
  and a `scope` claim. `scopes` is joined with spaces into `scope`.
- `raw.authorization_request_delivered` is populated only when a
  `request_mutation` is present, so it must not be bound here. The delivered
  JWT is the right evidence anyway: it is what the Wallet received and
  verified.

The assertions pin the absent query, the exact delivered scope, the Wallet's
GET retrieval, and `invalid_scope` without a presentation. Nothing asserts on
the query the Verifier retained; that would describe a message the Wallet never
saw.

Verified 22/09/2026 through the FCAF engine: 8 of 8 expectations met. The case
passes on conformant evidence and fails when the delivered request still
carried a query, when the scope was a recognised value, when no scope was
delivered, when the Wallet never retrieved the request, when it answered with
another error code or a credential, and when it only discontinued.

CORRECTED 14/10/2026: that verification replayed Capture records, not what the
deployed service delivered for this session. `dcql_query: null` and `scopes`
reach the Wallet only when they sit inside `presentation_request`: Capture
composes the request as `presentation_request ?? vpRequestBody(body)`, so a
top-level `dcql_query`/`scopes` is discarded whenever `presentation_request` is
present. The 4t9hxzgxlf run delivered the default query and no scope (`JWT
payload field "dcql_query" is not absent; JWT payload field "scope" is
missing`, then no error). The scenario now nests both keys, and its comment
records the rule.

Still blocked and unchanged: `WS_RP_MS_ProtocolMessages__020`, `141` and
`WS_RP_UC_Presentation__003` need a scope the Wallet resolves to a DCQL query,
and the service defines no scope values. The transaction-data family keeps its
blocker too; `checks.transaction_data_verified` closed the evidence gap but the
reference Wallet still supports no transaction-data type.

`make fcaf-generate` produces 860 aggregate steps, 612 test IDs, and 208
pipeline outputs; the happy flow drops to 348 tests. This closes every case the
contract resync reclassified.

## Digital Credentials API batch, eight tests across four scenarios

22/09/2026, after the user authorised the scope change. The eight cases the
backlog listed as "available but deferred by selected scope" are implemented:
`WS_RP_IA_Engagement__002`, `WS_RP_IA_ProtocolFlow__003a`, `003b_UF`, and
`WS_RP_SM_RpIntegrity__002`–`005`, `022`.

Four scenarios, split by the request the Verifier offers, because a single
scenario cannot both deliver a valid signature and a broken one:

- `dc-api-signed-encrypted`: `openid4vp-v1-signed` with `dc_api.jwt`. Owns
  `IA_Engagement__002`, `IA_ProtocolFlow__003a`, `SM_RpIntegrity__004`, `022`.
- `dc-api-unencrypted`: `openid4vp-v1-signed` with the plain `dc_api` response
  mode, an unhappy flow. Owns `IA_ProtocolFlow__003b_UF`.
- `dc-api-unsigned`: `openid4vp-v1-unsigned`. Owns `SM_RpIntegrity__003`.
- `dc-api-invalid-signature`: signed request with a corrupted signature. Owns
  `SM_RpIntegrity__002` and `005`.

`002` and `005` share a scenario but not an assertion set: `002` pins that the
delivered signature does not verify and that the Wallet refused, `005` pins
that no presentation flow started at all.

Five DC API facts decided the definitions, all read from the capture source at
`6b94fa4`, not assumed:

- The DC API has no URL to open. The wallet is invoked from the presentation
  page by the button labelled "Present credential" (`id="dc-api-present"`),
  which is why the batch adds the shared action `fcaf-dc-api-present` instead
  of reusing `fcaf-exercise-wallet-generic`.
- The page reports the outcome server-side to
  `POST /openid4vp/sessions/{id}/dc_api_invocation`, so a refusal is real
  evidence rather than a timeout. Outcomes are `api_unavailable`, `rejected`,
  `no_vp_token` and `failed`, alongside `response_returned` and
  `vp_token_present`.
- `api_unavailable` means the browser never exposed the API. It is an
  environment failure and must never read as a Wallet verdict. The harness
  caught exactly this: the first cut of `oid4vp.dc_api_invocation` passed
  `invoked: true` on `api_unavailable`, so `IA_Engagement__002` and
  `IA_ProtocolFlow__003a` would have reported green on a browser with no
  wallet at all. The validator now fails that outcome explicitly.
- A DC API request carries no `response_uri`, `redirect_uri`, `state` or
  `aud`. `IA_Engagement__002` asserts their absence and the presence of
  `expected_origins`, which is what distinguishes DC API engagement from the
  redirect engagement the other scenarios exercise.
- The Key Binding JWT audience is `origin:<browser origin>`, not the Client
  Identifier. `evidence.SDJWTPresentation.KeyBinding` sits beside `Claims`, so
  every existing `sdjwt.claim_*` validator is blind to it; hence the new
  `sdjwt.kb_jwt_claim_string_prefix`.

`IA_ProtocolFlow__003a` needed one more distinction: `dc_api.jwt` must produce
a plain JWE, not a signed-then-encrypted nested JWT, so it asserts the absence
of `cty` in the JWE protected header.

Verified 22/09/2026 through the FCAF engine: 32 of 32 expectations met across
fourteen evidence shapes, including the nested-JWT response, a Client
Identifier audience, a request object whose signature does not verify, an
`api_unavailable` browser, a Wallet that answered an unencrypted request
anyway, a signed request delivered where the unsigned one was expected, a
non-DC-API session, and a session with no expected origin.

All eight stay `implemented verifier-blocked`: no emulator is attached, so
none has reference-Wallet evidence. Deploying them also needs the
`fcaf-dc-api-present` action record on the target instance, like the other
shared actions.

`make fcaf-generate` produces 872 aggregate steps, 614 test IDs, and 212
pipeline outputs. The catalog grows to 614 because `IA_ProtocolFlow__003a` and
`003b_UF` had no test YAML before this batch.

## Client Identifier Prefix controls, Metadata 110 and 133, ProtocolMessages 143 and 144

28/09/2026. The four cases were placeholders: 110 and 133 were bound to the
positive `pipeline.dcql.metadata` exchange with `credentials_match`, and the
dedicated 143/144 scenarios sent `client_id` and `unsigned` inside
`presentation_request`, where the capture service ignores them. They now share
`scenarios/fcaf-wallet-solution-relying-party-client-id-prefix-controls.yaml`
(`pipeline.protocol.client-id-prefix-controls`); the two dedicated scenarios
are deleted and 110/133 are removed from the metadata scenario.

- `110`: `client_id_scheme: redirect_uri` with `by_reference` or `by_value` is
  refused on beta with `redirect_uri_client_id_requires_plain_delivery`. The
  scenario therefore keeps the x509_hash-signed Request Object and uses
  `request_mutation` to set `client_id` (outer and Request Object) to
  `redirect_uri:${fixture.verifier_url}/openid4vp/response`, so the redirect_uri
  prefix is internally consistent and the signature is the only defect.
  CORRECTED 14/10/2026: the scenario no longer pins `response_uri` to that
  static route. `/openid4vp/response` resolves the session only by the form
  `state` (`store.getVpSession(body.state)`), and the Authorization Request's
  `state` is Credo's generated value, not the Capture session id, so a
  conformant Wallet's `invalid_request` could never be attributed there; the
  delivered `response_uri` is the session's own path endpoint.
- `133`: `origin:` Client Identifier in a `request_uri` / `direct_post.jwt`
  request, i.e. outside the DC API.
- `143`: `fcaf_unsupported_prefix:` Client Identifier.
- `144`: `request_delivery: plain` with the outer `client_id` replaced by the
  bare `https://` verifier URL. OpenID4VP 1.0 no longer defines an `https`
  prefix, but Section 8.5 still names "an unsigned request was sent with
  Client Identifier Prefix https" as an `invalid_request` case, and the source
  test asks for exactly that shape.

All four require `invalid_request_required`: the sources demand an error
response whose `error` is exactly `invalid_request`, so a UI error or a return
to Home must not pass.

Reference wallet 2026.09.42 (AVD `credimi`, `emulator-5580`) against beta on
28/09/2026, `fcaf-expect-request-rejected` green for all four: the wallet
retrieved the Request Object by POST (110/133/143), logged
`Invalid resolution: UnsupportedClientIdPrefix` (110/143/144) or
`InvalidClientIdPrefix(... 'ORIGIN' cannot be used as a Client ID prefix)`
(133), and showed `Oups! Something went wrong`, but posted nothing to the
verifier. Its posted wallet metadata advertises
`client_id_prefixes_supported: ["x509_san_dns", "x509_hash"]`. Recorded as
`REFERENCE-WALLET-ISSUES.md` RI-WALLET-002. Evaluated through the FCAF engine
on those captures: every request-shape assertion passes and every
`wallet_returns_invalid_request` assertion fails.

Found while verifying 110: `jose.jws_signed_request` validated the Request
Object's registered time claims, and beta issues Request Objects with a 300 s
`exp`. The aggregate validation step runs long after capture, so the assertion
failed with `token is expired` on otherwise valid evidence for all 21 tests
that use it. Fixed on 28/09/2026 at the user's request: `verifyJWSRequest`
(shared with `jose.jws_invalid_signature`) now parses with
`jwt.WithoutClaimsValidation()` and checks only the signature against the
`x5c` leaf. The expired beta capture of 110 now passes. `oid4vp.did_signed_request`
had the same time-claim check and now skips it too.

`make fcaf-generate` produces 1290 aggregate steps, 614 test IDs, and 212
pipeline outputs; the happy flow drops to 340 test IDs because 110 and 133 no
longer borrow the positive metadata exchange.

## Capture Wallet API resync, 28/09/2026

`CAPTURE_WALLET_API.md` now mirrors upstream master `1c8162c`. Contract changes
since `5b03750`: a supplied `redirect_uri`, with its fresh `response_code`, is
signed into the wallet-facing request (this settles the open question above
about whether the callback `response_code` equals the creation-time one); the
per-credential `require_cryptographic_holder_binding` is documented; a
**Confirmed FCAF protocol variants** section covers client metadata, Client
Identifier prefixes and the default direct-post reply; `request_uri_response`
applies to POST retrieval too.

Upstream `FCAF_FIXTURES.md` and `REMAINING_WORK.md` at the same commit assign
every remaining blocked test to a capability. Read against the local sources and
probed on beta the same day, 39 tests are now listed under **Constructible from
the current contract, definition pending** in `ASSERTION_REVIEW_BACKLOG.md`: 36
moved out of **Blocked**, and `WS_RP_MS_Metadata__091`–`093` were added because
they only had a placeholder assertion. The 38 with inventory rows carry a dated
note there (`WS_RP_SM_RpIntegrity__013b_UF` has no row). Beyond the upstream
assignment, the source reading adds `WS_RP_MS_ProtocolMessages__039`, `041`,
`043`, `WS_RP_IA_MainInteraction__064`, and `WS_RP_SM_RpIntegrity__013b_UF`.

Where the harness disagrees with upstream: `WS_RP_MS_Metadata__134` stays
blocked, because its source requires the Wallet to decrypt an encrypted Request
Object, not only the captured `wallet_metadata`; `WS_RP_MS_ProtocolMessages__040`
stays blocked because it needs a non-`direct_post` response mode.

Every Metadata test from `091` to `137` that is still in the metadata scenario
binds the positive `pipeline.dcql.metadata` exchange with a placeholder
`credentials_match` assertion. Those rows report on the wrong evidence until
each gets its own scenario.

Beta still refuses `verifier_attestation` and `x509_san_dns` sessions
(`there are no SAN-DNS names`), so that group stays certificate-blocked.

## Request and metadata controls, first constructible group

28/09/2026. Nine tests from the constructible list are implemented and have
reference-Wallet verdicts (wallet 2026.09.42, `emulator-5580`, beta):

| Test | Evidence source | Verdict |
| --- | --- | --- |
| `WS_RP_MS_Metadata__105` | `metadata-request-controls`, unrecognised member set inside `client_metadata` | pass |
| `WS_RP_MS_Metadata__106` | same scenario, string `client_metadata` | fail: rejected without posting `invalid_request` (RI-WALLET-003) |
| `WS_RP_MS_Metadata__107` | same scenario, default POST retrieval | pass |
| `WS_RP_MS_Metadata__109`, `WS_RP_SM_RpIntegrity__021` | same scenario, `client_name` outside `client_metadata` | pass |
| `WS_RP_MS_Metadata__135` | default POST retrieval | `not_applicable`: no `jwks` in `wallet_metadata` |
| `WS_RP_MS_Metadata__136` | default POST retrieval | pass |
| `WS_RP_MS_Metadata__137` | `client-id-prefix-controls`, signed `redirect_uri:` session | pass |
| `WS_RP_MS_ProtocolMessages__002` | `plain-redirect-uri` | fail: `UnsupportedClientIdPrefix` |

New validators: `oid4vp.wallet_metadata` reads the `wallet_metadata` the Wallet
POSTed to the Request URI (string or object) and checks `present` or `absent`
members; `oid4vp.unencrypted_request_object_rejected` returns `not_applicable`
unless that metadata publishes `jwks`, and otherwise requires an unencrypted
compact JWS answered by `invalid_request` without a presentation.

Two findings shaped the definitions:

- Upstream builds 107 with `client_metadata: null`, which Capture limits to
  unencrypted `direct_post`. The reference Wallet logs `HAIP profile requires an
  encrypted response mode` and stops after retrieval, so that construction fails
  for a reason the source does not test. 107 instead binds the default
  by-reference session: its outer Authorization Request carries
  `request_uri_method=post` and no `client_metadata`, which is the source's
  precondition, and the Wallet then presents.
- `WS_RP_MS_ProtocolMessages__002` and the existing `038` and
  `WS_RP_SM_RpIntegrity__028` share the plain `redirect_uri:` scenario. Wallet
  2026.09.42 advertises `client_id_prefixes_supported: ["x509_san_dns",
  "x509_hash"]` and rejects every plain request, so all three fail on this
  HAIP-profile Wallet.

`105` and `109` use `request_mutation` rather than a `client_metadata`
override, so `raw.authorization_request_delivered` records exactly what was
signed. `make fcaf-generate` produces 1308 aggregate steps, 614 test IDs, and
213 pipeline outputs; the happy flow drops to 331 test IDs because nine tests
left the positive placeholder scenarios.

## Client Identifier binding controls, second constructible group

28/09/2026. Eight tests implemented with reference-Wallet verdicts (wallet
2026.09.42, `emulator-5580`, beta):

| Test | Evidence source | Verdict |
| --- | --- | --- |
| `WS_RP_MS_Metadata__126` | `client-id-binding-controls`, `x509_san_dns:` name absent from the leaf | fail: no `invalid_request` (RI-WALLET-002) |
| `WS_RP_MS_Metadata__130` | same, `x509_hash:` value that is not the leaf hash | fail: no `invalid_request` (RI-WALLET-002) |
| `WS_RP_SM_RpIntegrity__007` | same, `decentralized_identifier` with `signing_key: unrelated` | fail: prefix unsupported, no `invalid_request` |
| `WS_RP_SM_RpIntegrity__014` | same, `x5c` removed from the JOSE header | fail: no `invalid_request` (RI-WALLET-002) |
| `WS_RP_MS_ProtocolMessages__039` | same, plain `redirect_uri:http://` | fail: no `invalid_request` (RI-WALLET-002) |
| `WS_RP_MS_ProtocolMessages__041` | same, plain `redirect_uri:` without `response_uri` | fail: `UnsupportedClientIdPrefix` |
| `WS_RP_MS_ProtocolMessages__043` | same, `http://` Request URI pointing at a prior session | pass: `URL must use HTTPS` |
| `WS_RP_SM_RpIntegrity__013b_UF` | `rp-integrity-invalid-signature`, shared with `027` | pass: `InvalidJarJwt ... Invalid signature` |

`013b_UF` is the first definition for that source file, so the catalog grows to
615 tests. Its source signs with a WRPAC key; beta uses its normal X.509
verifier certificate, which the definition records in a comment.

New validators: `oid4vp.x509_client_id_leaf_mismatch` (`prefix: x509_hash` or
`x509_san_dns`) proves the Client Identifier does not bind the delivered `x5c`
leaf, and `oid4vp.did_signing_key_unlisted` proves no P-256 verification method
of the fetched DID document verifies an ES256 Request Object. The DID key
parsing moved into `didMethodP256Key`, shared with `oid4vp.did_signed_request`.

Beta finding, MOCK-VERIFIER-002: a normal `decentralized_identifier` session is
signed with the X.509 verifier key, not the DID key, so
`WS_RP_IA_Metadata__015`, `016` and `WS_RP_SM_RpIntegrity__006` cannot pass on
beta. Beta also answers `http://` with a `308` to `https://`, which is why 043
points its Request URI at a separately created session: a Wallet that followed
the redirect would be captured there.

`043` hardcodes the beta host in its `http://` URIs because an expression cannot
rewrite the scheme of `${fixture.verifier_url}`; `039` does the same for its
Client Identifier. `make fcaf-generate` produces 1334 aggregate steps, 615 test
IDs, and 214 pipeline outputs; the happy flow drops to 324 test IDs.

## Verifier response controls, MainInteraction 064 and 066

30/09/2026. Both tests left the `dcql.main-interaction` placeholder
(`credentials_match` proved nothing about either source). They now join
`verifier-response-controls` beside 125 and 126 and use the shared
`fcaf-exercise-wallet-generic` action.

| Test | Construction | Verdict (wallet 2026.09.42, `emulator-5554`, beta) |
| --- | --- | --- |
| `WS_RP_IA_MainInteraction__064` | configured `redirect_uri`, `request_mutation` unsets `/redirect_uri`, `response_scenario.status: 400` | fail: beta delivered `400` with `{ "redirect_uri": "...?response_code=..." }`, the Wallet showed `Verifier rejected the response` and recorded no redirect visit |
| `WS_RP_IA_MainInteraction__066` | default session, no `redirect_uri` | not run: stopped at the user's request |

Findings:

- MOCK-VERIFIER-003 (`REFERENCE-WALLET-ISSUES.md`): beta signs a configured
  `redirect_uri` into a `direct_post.jwt` Request Object. The Wallet correctly
  answers `invalid_request` `RedirectUriMustNotBeProvided` (OpenID4VP 1.0
  Section 8.2). Unsetting it through `request_mutation` keeps the session's
  `response_code` and the Response Endpoint's `redirect_uri`. 057, 061, 067,
  Supportive 001, and ProtocolMessages 127 and 128 still send it unmutated.
- With `response_scenario.status` alone, beta keeps the normal success body,
  so a valid presentation yields a `400` carrying only `redirect_uri`. An
  invalid presentation still gets the normal `invalid_presentation` body.
- A foreign PID in the wallet ("Digital Credentials Issuer") is rejected by
  beta on the certificate SAN (MOCK-VERIFIER-001) and masks every response
  scenario. The emulator must hold only beta-issued PIDs. The beta PID is
  single-use: a second presentation reports the document as unavailable, so
  the generator's per-step issuance is required.
- Beta issuance failed with `invalid_client` `jwt 'nbf' is in the future`
  while the emulator clock ran about 1 s ahead of beta. `adb shell cmd alarm
  set-time` with a clock 20 s behind unblocked it.
- `hideKeyboard` left the Wallet or failed on this emulator. The shared
  `fcaf-exercise-wallet-generic` and
  `getcredential-generic-credential-without-authentication` actions now wait
  for the keypad (`1` visible), enter `12345`, and tap `6`, without tapping
  outside the keypad. Both ran green on 30/09/2026. The other shared actions
  still use `hideKeyboard`.
- `fcaf-exercise-wallet-generic` now also accepts `Oups! Something went wrong`
  after the share PIN. Without that, a verifier HTTP error (125, 126, 064)
  timed out the step before its screenshot.

`oid4vp.response_endpoint_callback` gained `forbidden_body_members` for 066.
`make fcaf-generate` produces 1344 aggregate steps, 615 test IDs, and 214
pipeline outputs; the happy flow drops to 322 test IDs.

### MOCK-VERIFIER-003 fixed, 064 workaround removed

Later on 30/09/2026 beta stopped signing a configured `redirect_uri` into the
Request Object. A probe session with `redirect_uri` and `response_scenario`
`400` delivered `response_uri` without `redirect_uri`, while session creation
still returned the URI with its `response_code`. The 064 session no longer
carries the `request_mutation`; `delivered_request_omits_redirect_uri` stays as
the regression guard. The fail verdict above came from the mutated session, and
the unmutated one has not been rerun on the emulator. The step count is
unchanged, because the mutation was part of an existing step.

## Credential fixture group: mdoc status, CWT, multiple mdocs, candidate selection

30/09/2026. Seventeen tests left the placeholder `dcql.metadata`,
`dcql.credential-formats` and `dcql.same-credential-multiple-queries`
exchanges. Each asserted `credentials_match`, which proved nothing about its
source.

| Tests | Evidence source | Status |
| --- | --- | --- |
| `WS_RP_MS_Metadata__091`, `093`, `095`, `098`, `103`, `WS_RP_MS_CredentialFormats__029` | `credential-status-list` (mdoc and SD-JWT presentations) | reference Wallet run pending |
| `WS_RP_MS_Metadata__092`, `094`, `096`, `097`, `099`, `100` | new `mdoc-status-reference-rejection` | reference Wallet run pending; needs `FCAF_SCENARIOS_ENABLED` |
| `WS_RP_MS_Metadata__101`, `102`, `WS_RP_MS_CredentialFormats__032` | `credential-status-list` mdoc | blocked: no CWT Referenced Token fixture |
| `WS_RP_MS_CredentialFormats__041` | new `mdoc-multiple-device-responses` | reference Wallet run pending |
| `WS_RP_MS_ProtocolMessages__013` | new `pid-candidate-selection` | selection checked on the emulator; full run pending |

Decisions:

- 101, 102 and 032 name a CWT Referenced Token, with the Status claim at CBOR
  label 65535. The mdoc MSO keys its status by the text `"status"` and is not
  a CWT claims set, so the user chose to mark them blocked rather than map
  them onto the MSO, even though upstream `FCAF_FIXTURES.md` maps them to the
  configurations. `cose.cwt_status_claim` returned `blocked` on mdoc
  evidence and `fail` on anything else; it was later deleted, together with
  the mdoc mapping 032/101/102 briefly carried (14/10/2026, see the
  self-review section at the end). Unblocking needs a Capture issuer fixture
  that emits a CWT Referenced Token, with and without label 65535.
- 029 names a JWT Referenced Token. The issuer-signed JWT of the SD-JWT VC is
  one, and Capture keeps `status` in that JWT's claims set, so it reads the
  existing SD-JWT presentation.
- The mdoc rejection reuses the five SD-JWT rejection fixtures. Its probes are
  `mso_mdoc` queries, so SD-JWT copies cannot answer them.
  `oid4vp.malformed_status_credential_absent` gained `doctype` and `namespace`
  and checks the MSO status with CBOR types, so a negative index is major
  type 1. 092 and 094 share the empty map from `status_without_status_list`;
  094 asserts only that the probe captured the outcome, because its source
  allows either.
- Fixture document numbers, from upstream `pid-fixtures.ts`: `pid_default`
  `CREDIMI-DEMO-001`, `pid_person_b` `CREDIMI-DEMO-002`, `pid_under_18`
  `CREDIMI-DEMO-U18`, `pid_expiry_2032` `CREDIMI-DEMO-EXPIRY`. They are the
  same in both formats.
- UI discovery on wallet 2026.09.42 (`emulator-5554`): several PIDs matching one
  query appear as radio cards `Option N of M`. Only the selected card's text is
  in the accessibility tree, so the 013 flow reads `Option 1 of M` (M >= 2),
  taps `15%,53%`, and requires `Option 2 of M`. That sequence ran green. Three
  mdoc queries render one card per query and share with the single `Share`.

New validators: `mdoc.mso_status_list_structure` (103: header pair count 2 or
3, `idx` uint, `uri` tstr, optional `certificate` bstr, no other text key) and
`oid4vp.mdoc_device_response_per_query` (041: one single-document
DeviceResponse per value-pinned query). `cose.cwt_status_claim`, also added
then, is deleted (see the self-review section at the end).

Verified by running the shipped definitions through the FCAF engine on
synthetic evidence. With a valid status, the positive cases and 029 pass and
101, 102 and 032 are blocked. Removing `status_list` fails all five positive
cases. A text `idx` fails 093, 095 and 103, a relative `uri` fails 093 and 098,
and an extra key fails 103 only. Every rejection case passes on an empty probe,
and each fails on its own shape once the malformed mdoc is retained, except
094 (local policy). 041 fails when one credential answers all three queries.
013 fails when both PIDs are returned or when a PID outside the query is
returned.

`make fcaf-generate` produces 1376 aggregate steps, 615 test IDs, and 217
pipeline outputs; the happy flow drops to 306 test IDs.

## Target switched to production Capture, 30/09/2026

Every scenario, the two Capture credential imports, and the default verifier
switched from `https://beta-capture-wallet.credimi.io` to production
(now `https://test-issuer-verifier.credimi.io`). That includes the
hard-coded `http://` and `x509_san_dns:` values in `client-id-binding-controls`
and the foreign `redirect_uri` in `response-uri-controls`. The
`eudiw-beta-wallet` wallet-action namespace names the Wallet, not the
verifier, and is unchanged.

A same-day production probe (`CAPTURE_WALLET_API.md`) showed the gated
controls enabled, the redirect_uri fix deployed, and certificates chaining to
`PID Issuer CA 02`. The consent screen will name `Fake Verifier` rather than
`Beta Fake Verifier`. Every verdict recorded above ran against beta; none has
been repeated on production.

`126` (`x509_san_dns:` with a name absent from the leaf) met its
precondition: the production leaf listed the origin only as a URI SAN,
not as a `dNSName`.

## Wallet-profile cryptography: CryptographicHash 006, 007, Encryption 002

30/09/2026. All three left the `dcql.cryptography` placeholder, which asserted
a non-existent `hash` field of the DCQL exchange.

- HAIP Section 8 says only that entities using hash algorithms beyond SHA-256
  SHOULD state them in their metadata. OpenID4VP 1.0 defines no metadata
  member for this; `vp_formats_supported` lists signature algorithms (`ES384`
  and so on), which are not hashes. The new `hashAlgorithmNames` helper
  therefore recognises only IANA Named Information hash names, as values or
  member names.
- 006 binds the SHA-384 presentation session of `CryptographicHash_010`,
  which already retrieves by POST. A presented SHA-384 PID proves the profile
  applicability; the validator is `not_applicable` without one. Wallet
  2026.09.42 POSTs `wallet_metadata` naming no hash algorithm and, per the 010
  verdict, presents SHA-384, so 006 is expected to fail.
- 007 issues `pid_expiry_2032` twice in `credential-digest-algorithm`
  (SHA-384, then SHA-256; Capture accepts `digest_algorithm: sha-256`) and
  pins the query to `CREDIMI-DEMO-EXPIRY`. The generated client metadata was
  probed on production: it names no hash algorithm, only JWS
  `sd-jwt_alg_values` and `kb-jwt_alg_values`. The generic action shares the
  default consent option, so a Wallet that offers the SHA-384 copy first fails.
  `pid_expiry_2032` is also the 033 expiry trap; extra copies cannot satisfy
  033's date-bounded query.
- Encryption_002 joins `response-encryption-a128gcm`. Applicability comes from
  the POSTed `authorization_encryption_enc_values_supported`: wallet 2026.09.42
  lists nine values, so it is `not_applicable`.

New validators: `oid4vp.wallet_metadata_hash_algorithms`,
`oid4vp.presented_digest_algorithms`, `oid4vp.client_metadata_hash_algorithms`
and `oid4vp.response_enc_unsupported_error_required`. Verified on synthetic
evidence through the engine. Reference-like evidence gives 006 fail, 007 pass
and 010 `not_applicable`. Declared SHA-384 with SHA-384 presented in 007
gives 006 pass and 007 fail. A withheld SHA-384 credential gives 006
`not_applicable`. Encryption_002 is `not_applicable` for the reference
metadata; an A256GCM-only Wallet passes with `access_denied` and fails when it
presents.

`make fcaf-generate` produces 1383 aggregate steps, 615 test IDs, and 217
pipeline outputs; the happy flow drops to 303 test IDs.

## Issuance success and expected-rejection flows, 06/10/2026

`getcredential-generic-credential-without-authentication` used to pass on an
issuance failure: its only check after `Accept` was `assertNotVisible:
"Accept"`, which an error screen satisfies too, and `View details` was
optional. It now waits up to 100 s for `View details` and taps it without
`optional`, so an issuance passes only on the success screen.

The ten offers in `status-reference-rejection` and
`mdoc-status-reference-rejection` (084, 086, 087, 089, 090, 092, 094, 096,
097, 099, 100) expect the Wallet to refuse the credential, so they moved to the
new `fcaf-expect-credential-rejected` action. It accepts the offer, then waits
for `View details|Error|invalid request|Oups! Something went wrong|Home|Documents`
and fails if `View details` is visible. The steps keep `continue_on_error`,
because the verdict still comes from the issuer session and the DCQL probe; a
Wallet that stores the token fails the step and the probe.

Side effect in the generator: `issuesCredential` counts only the generic
issuance action, so the rejected offers no longer count as PIDs that later
Shares can spend. Before this change, ten later presentations depended on
credentials a conformant Wallet refuses. The generator now inserts ten more
issuance pairs. `make fcaf-generate` produces 1419 aggregate steps.

Not yet run on the emulator: the `View details` success screen for PID mdoc,
degree and the status-list mdoc variant, and the reference Wallet's actual
screen when it refuses a malformed status reference. PID SD-JWT, with and
without `status_list_enabled`, passed on `emulator-5554` (2026.09.42).

## Wallet reset between scenarios, 06/10/2026

The generator used to count unspent PIDs per format across the whole
aggregate. A presentation could therefore spend a leftover from an earlier
scenario: a fixture trap, a malformed-status token a non-conformant Wallet
kept, or the PID of a presentation that failed before `Share`. With several
matching PIDs the Wallet shows `Option 1 of M` and the flows share the default
card, so content-dependent tests such as the status-list cases could present
the wrong credential.

`cmd/fcaf-pipeline-gen` now emits `<scenario>-reset-wallet`
(`fcaf-reset-wallet`: `clearState: true`, PIN `123456` twice, `GO TO HOME`)
before every scenario that has a `mobile-automation` step, and restarts the
count there. A presentation can only select credentials its own scenario
issued.

A reset also removes the leftovers that negative presentations used to
depend on by accident. `fcaf-expect-request-rejected`,
`fcaf-expect-no-matching-document`, `dcql-user-denied-consent` and the other
non-sharing flows need the Wallet to hold a PID of the requested format, or the
refusal only reflects an empty Wallet. A non-sharing step that opens a Capture
`/openid4vp/sessions` request therefore gets one injected `pid_default`
issuance per requested format when its scenario holds none, and that PID stays
unspent until the next reset. Every no-match query was checked against
`pid_default` and still cannot match it.
`TestAggregateHoldsACredentialForEveryPresentation` checks that every wallet
step runs after its own scenario's reset, that every `Share` has an unspent
PID, and that every refused presentation finds a held PID.

Emulator measurements on `emulator-5554` (2026.09.42), Maestro CLI wall time
including its start-up: SD-JWT issuance right after a reset 31 s, with issuer
session `credential_issued`. Clearing the app state does not break
`key-attestation-required` issuance. Reset cost depends on `launchApp`
permissions: `camera` + `notifications` + `all: unset` 25 s, no `permissions`
block (Maestro then allows every permission) 24-25 s, `camera` + `notifications`
alone 20 s. The shipped reset uses the last form and runs in 19 s.

`make fcaf-generate` produces 1722 aggregate steps (189 resets), 171 happy-flow
steps (15 resets) and 8 demo steps.

Probe on the same emulator: a DCQL `claims` path `["status"]` makes the Wallet
offer only a PID that carries `status`, and answer `not available` when it holds
none. This was not adopted, because mdoc status sits in the MSO and DCQL cannot
address it. The share then failed on the Capture verifier with `Status List JWT
verification failed: The status list certificate chain could not be validated
against the trusted status certificates`. Capture stores no
`raw.presentation_response_decrypted` in that case, so the SD-JWT status tests
bound to `pipeline.credential-status.sdjwt` get no evidence until Capture trusts
its own status-list signer.

## `all: unset` removed from every FCAF flow, 06/10/2026

`launchApp` with `permissions: { ..., all: unset }` resets every permission of
the app on each launch. Measured on `emulator-5554`: Wallet launch 15 s with it,
9.5 s with only `camera` + `notifications`; Chrome launch 12 s with
`all: unset`, 9.7 s with `notifications: allow`. Omitting `permissions` is no
faster, because Maestro then allows every permission. The line is gone from the
shared actions, the `obtain-pid-*` helpers and the inline flows of four
scenarios; `fcaf-dc-api-present` now names `notifications: allow` for Chrome.

Re-run on the emulator after the change, each checked on the Capture session:
issuance `credential_issued`, `fcaf-expect-no-matching-document` and
`fcaf-expect-request-rejected` `request_retrieved`, `fcaf-exercise-wallet-generic`
`presentation_validated`.

`fcaf-dc-api-present` failed with and without that change. A timed trace showed
the screen order is right (Chrome `Continue`, picker `Agree and continue`, then
the Wallet's `Welcome back`); the cause was `hideKeyboard` after the PIN, which
leaves the Wallet inside the credential-manager window and drops back to the
picker.

## DC API flows split by expected outcome, 06/10/2026

`fcaf-dc-api-present` used to pass on every terminal state, so a case that must
succeed was green on a refusal and the other way round. It now serves only the
cases that must succeed (`dc-api-signed-encrypted`, `dc-api-unsigned`), and the
new `fcaf-dc-api-expect-rejected` serves `dc-api-invalid-signature` and
`dc-api-unencrypted`. Both type the PIN on the keypad.

Observed on `emulator-5554` (2026.09.42):

- The Wallet returns the response to Chrome only when its result screen closes.
  With the flow ending on `View details`, the session stayed `created`; after
  `Close` it reached `presentation_validated`. The success flow taps `Close` and
  requires the page's `Presentation accepted`.
- On a refused request the Wallet shows `Oups! Something went wrong`.
  `TRY AGAIN` repeats the same request. Back returns to the platform picker,
  and closing the picker makes the page report `outcome: rejected`
  (`NotAllowedError`, `Request is cancelled.`). That outcome comes from closing
  the picker, so the refusal itself is proven by the flow failing on a consent
  screen and by the `dc-api-wallet-outcome` screenshot.
- Results: invalid-signature and unencrypted pass the refusal flow
  (`dc_api_invocation_reported`, `rejected`, no `vp_token`); signed-encrypted
  passes the success flow (`presentation_validated`). Unsigned fails it: with a
  freshly issued PID in the Wallet, the platform picker answers `Your info
  wasn't found`, so the Wallet does not offer itself for an
  `openid4vp-v1-unsigned` request. RpIntegrity 003 expects a presentation, so it
  now fails instead of passing on any outcome.

## MainInteraction 031 and 043 moved off the share flow, 06/10/2026

`fcaf-engagement-haip-vp` passes only on a completed share and now requires
`View details`. Of its 33 uses, two expected no share: `main-interaction-031`
(`credential_sets_combined_option_no_match`, passes on no presentation) and
`main-interaction-043` (`credential_sets_optional_no_match`, requires a response
with an empty `vp_token`). On `emulator-5554` (2026.09.42), holding a PID, both
requests open the no-match consent (`The requested document is not available in
your EUDI Wallet`, no `Requested data`) and the session stays `request_retrieved`.
Both steps now use `fcaf-expect-no-matching-document`. 031 matches its
expectation. 043 is a stopgap: the reference Wallet never answers, so the
validator fails the test on the missing empty `vp_token`; a flow that expects an
empty answer needs the UI of a Wallet that sends one.

## Eight inline flows replaced by shared actions, 06/10/2026

Bare `Error` was removed from the final waits of `fcaf-exercise-wallet-generic`,
`fcaf-expect-request-rejected` and `fcaf-expect-credential-rejected`: the
no-match screen carries an icon whose accessibility text is `Error`, so those
waits passed on it. `The requested document is not available` needs the
trailing `.*`, because Maestro matches the whole text.

Inline `action_code` replaced, step IDs unchanged:

| Step | Now | Emulator, 2026.09.42 |
| --- | --- | --- |
| `dcql-credential-sets-options-empty` (097) | `fcaf-expect-request-rejected` | passed, `request_retrieved` |
| `dcql-credential-sets-options-missing` (096) | `fcaf-expect-request-rejected` | passed, `presentation_invalid` |
| `invalid-request-uri-method` (152, 002e) | `fcaf-expect-request-rejected` | passed, `created` (request not retrieved) |
| `dcql-required-credentials-no-partial-presentation` (034) | `fcaf-expect-no-matching-document` | passed, `request_retrieved`. The no-match screen is the right outcome for an unsatisfiable required set; the test also requires an error, and the Wallet sends none, not even when `Cancel` dismisses the screen, so the validator fails 034 |
| `supportive-signed-request-without-request-uri` (Supportive 007) | `fcaf-expect-request-rejected` | fails: with an mdoc PID held, the Wallet opens the consent screen (`Requested data`, the mdoc PID) for the signed Request Object delivered by value, the same screen as for the by-reference control. HAIP requires a rejection. The session stays `created` because nothing is shared, so `request_rejected` passes the test anyway: a false pass until the refusal flow shares on an unexpected consent |
| `main-interaction-026` | `fcaf-expect-no-matching-document` | passed, `request_retrieved` |
| `main-interaction-027` | `fcaf-expect-no-matching-document` | passed, `request_retrieved` |
| `main-interaction-025` | `fcaf-engagement-haip-vp` | passed, `presentation_validated` (the inline flow tapped `Share` and never entered the PIN) |

The inline flow of 034 accepted bare `Error`, so it passed on the no-match
screen. Still inline: the two-document consent checks (039,
same-credential-multiple-queries, all-credentials-without-credential-sets,
claims-union), the malformed-request exercise loops, and the one-off flows
(user-denied-consent, user-authentication-failed, pid-candidate-selection,
supportive-redirect-uri, unchecked-claim, allowed-claim-path-components).

## One reset-and-onboard action, 06/10/2026

`fcaf-reset-wallet` is renamed `fcaf-reset-and-onboard`, and `onboarding-1` is
removed: after `all: unset` and the `Welcome back` branch were dropped, the two
flows ran the same steps. The pipeline's first step `onboard-reference-wallet`
now runs `fcaf-reset-and-onboard` with `version_id`
`forkbomb-bv-andrea/eudiw-beta-wallet/2026-09-42-demo`; that version is what
makes the runner install a fresh Wallet (`installer-action` is skipped only for
`installed_from_external_source`). It stays the only Wallet step without
`continue_on_error`. The per-scenario steps keep their `<scenario>-reset-wallet`
IDs.

The nine scenario-level `onboard-reference-wallet` steps (four `mdoc-*`
claim-path scenarios, `interaction-pid-mdoc`, `pid-mdoc-data-model`,
`dcql-credential-sets-required-true-match`, `dcql-credentials-match`,
`dcql-standard-all`) are removed, since each ran right after that scenario's
reset. `engagement-haip-vp` still outputs `onboard-reference-wallet`, which is
the pipeline's first step. The first scenario that drives the Wallet gets no
`<scenario>-reset-wallet` of its own, because it runs right after that first
step; `TestAggregateHoldsACredentialForEveryPresentation` fails on two resets
with no Wallet step between them. `make fcaf-generate` produces 1710 aggregate
steps (189 `fcaf-reset-and-onboard` runs including the first step), 166
happy-flow steps and 7 demo steps.
`launchApp clearState: true` costs about 0.7 s more than `false` on
`emulator-5554`.
## Domestic PID: Credentialmetadata_Domestic SD-JWT VC and mdoc 001, 002

08/10/2026. Capture `575d071` added a domestic PID on both issuers:
`urn:eudi:pid:xx:1.sd-jwt.*` (`vct: urn:eudi:pid:xx:1`, top-level
`credimi_domestic_claim`) and `urn:eudi:pid:xx:1.mdoc.*` (PID doctype plus
namespace `eu.europa.ec.eudi.pid.xx.1`). The four tests had bound the generic
all-claims PID presentations, which carry no domestic data.

- New scenario `pid-domestic` issues both `key-attestation-required`
  configurations and presents each with the source-mandated claims plus the
  domestic claim. It owns the four tests and is in the happy flow; the
  engagement-haip-vp and pid-mdoc-data-model scenarios no longer list them.
- `mdoc.domestic_namespace` now accepts the country or subdivision code in
  any case. ARF Annex 2 PID_06's own example is `eu.europa.ec.eudi.pid.de.1`;
  the earlier uppercase-only rule rejected it and Capture's `xx`.
- `sdjwt.domestic_namespace` now checks the PID Rulebook §4.2 model: `vct` is
  a domestic type `urn:eudi:pid:<cc>[-<sub>]:<n>` with an accepted code. The
  former check for a claim named like an mdoc namespace matched neither the
  Rulebook nor Capture. The 001 tests add `sdjwt.claim_present` /
  `mdoc.namespace_element_present` for `credimi_domestic_claim`, and all four
  require visual evidence.

Verified on synthetic Capture-shaped evidence through the engine: an SD-JWT
VC and a CBOR DeviceResponse built to the documented shapes pass all four.
Not yet run on the reference Wallet. Residual risk: the Wallet must accept a
`vct` with no published Type Metadata, and must pick the domestic mdoc over
the plain PID mdoc, which shares its doctype; the DCQL query asks for the
domestic element, so only the domestic mdoc satisfies it.

`make fcaf-generate` produces 1723 aggregate steps (each wallet scenario now
starts with a reset step), 615 test IDs and 219 pipeline outputs; the happy
flow has 179 steps, 303 test IDs and 36 outputs.

## Request aud: IA Metadata 011, 012, 013; 014 blocked

08/10/2026. All four were placeholders asserting a top-level `vp_token` on the
whole session record, so they failed with `required field "vp_token" is
missing`; a binding fix alone would have passed 011 and 013, which require
rejection.

- The interaction-metadata default session serves `aud:
  https://self-issued.me/v2` (012). A second session sets `/aud` to
  `https://test-issuer-verifier.credimi.io/fcaf-not-the-wallet-audience` through
  `request_mutation` and runs `fcaf-expect-request-rejected` (011, 013).
- New `oid4vp.request_audience` reads the discovery mode from the POSTed
  `wallet_metadata`: `issuer` present means dynamic (aud must equal it),
  otherwise static (aud must be the self-issued identifier). A test for the
  other mode is `not_applicable`; an aud that does not set up the case is
  `inconclusive`. 013 requires `invalid_request`; 011 accepts any error, as
  its source says "e.g. invalid_request".
- New `fcaf.blocked` returns `blocked` with a stated reason; 014 uses it
  because Capture has no OpenID Federation entity.

Probed on production: both sessions accepted POST retrieval, the served JWS
carried the mutated aud with a valid signature, and a posted `invalid_request`
error was recorded. With those sessions the engine gives 011
`not_applicable`, 012 pass (synthetic presentation added), 013 pass and 014
`blocked`. Reference Wallet run pending.

`make fcaf-generate` produces 1728 aggregate steps; the happy flow has 184.
The generator issues a PID before the rejection step as well, so the aud
mismatch session adds five steps: its own three plus the PID issuance.

## RpIntegrity placeholders: six implemented, nine blocked

08/10/2026. Fifteen RpIntegrity tests ran `jwt.payload_field_presence` with no
`present` param on the whole session record, so they all errored with
`present param is required`. That assertion had nothing to do with the sources.

- 033, 034, `CryptographicSignature_003`, `004`: the rp-integrity default
  session; signature, `alg: ES256`, POST retrieval, and a presentation in
  `raw.presentation_response_decrypted`. The `-9` sources name JOSE `ES256` in
  their expected results, and production refuses `ESP256`.
- 024: a `decentralized_identifier` session (DID key, no `x5c`) checked with
  `oid4vp.did_signed_request` against `/openid4vp/did.json`, then
  `request_rejected`, since the source accepts an error or a discontinuation.
- 030: new `dc-api-multisigned` scenario; production deployed `multisigned`
  delivery since the 30/09 probe. Asserts the protocol, two signatures, and a
  presentation. `vp_token_present` of `oid4vp.dc_api_invocation` describes a
  reported failure outcome, so a successful invocation omits it.
- 001, 002, 008–012, 025, 032: `fcaf.blocked` with the missing prerequisite
  from `ASSERTION_REVIEW_BACKLOG.md`; verifier attestation was re-probed and
  still answers 500.

Verified through the engine on production sessions (presentations synthetic):
the six pass and the nine report `blocked`. Reference Wallet run pending.

`make fcaf-generate` produces 1740 aggregate steps and 220 pipeline outputs;
the happy flow has 190 steps and 302 test IDs, since 030 moved to a DC API
scenario, which the happy flow excludes.

## CryptographicHash 008, SHA-256-only Wallet error

08/10/2026. The last test running `jwt.payload_field_presence` without
`present`: it asserted a nonexistent `hash` field of the session record.

- It now reuses the `CryptographicHash_010` exchange in the
  credential-digest-algorithm scenario, which also exposes that session's
  request object. Assertions: the SHA-384 issuance reached the Wallet, the
  verifier client metadata names no hash algorithm besides SHA-256, and
  `sdjwt.presentation_digest_algorithm_unsupported` with the new
  `require_error` param. It reports `not_applicable` when the SHA-384 credential
  is presented, and otherwise requires an error and no `vp_token`.
  Without the param, 010 behaves as before.
- Capture records decoded presentations both at the top level and under
  `raw` (`captureVpResponse` sets both), so the validator's top-level read is
  correct.

Verified through the engine on a production session that was retrieved by
POST and answered with a posted `invalid_request`: pass. With a synthetic
SHA-384 presentation it is `not_applicable`; with no response it fails.
Wallet 2026.09.42 presented the SHA-384 PID for 010, so 008 is expected to be
`not_applicable` there.

The happy flow drops to 301 test IDs; the credential-digest-algorithm scenario
is not in it.

## TrustMechanisms: five aki tests implemented, nine blocked

08/10/2026. All 14 asserted `trusted_authorities_match` on a session whose
query had no `trusted_authorities`, so they failed with `credentials[0] does
not contain trusted_authorities`.

- The backlog had filed all of them as needing controlled issuer chains, but
  002, 003, 004, 008 and 021 need no control. The Capture issuer leaf
  (`Credimi Test Issuer`) has AuthorityKeyIdentifier
  `QlBQvhC4EPCdRFyNv6sQCO4n3Ek`, the key of PID Issuer CA 02, which also
  issues the onboarding PID. The trust-mechanisms query now carries that `aki`.
  002, 003 and 021 keep `trusted_authorities_match`, which checks the AKI of
  each returned SD-JWT's `x5c` leaf. A second session with `aki`
  `AAAAAAAAAAAAAAAAAAAAAAAAAAA` and `fcaf-expect-no-matching-document` serves
  004 and 008 (`trusted_authorities_no_match`).
- 005–007 need a chain of depth 3 or more; the Capture chain has two
  certificates. 009–013 and 015 need a mock ETSI Trusted List. All use
  `fcaf.blocked`.

Verified through the engine: production sessions delivered both `aki` queries
unchanged. A presentation carrying the real Capture issuer certificate passes
002, 003 and 021, an empty no-match session passes 004 and 008, and the other
nine report `blocked`. Reference Wallet run pending.

`make fcaf-generate` produces 1745 aggregate steps; the happy flow has 195. The
no-match session adds its three steps and a PID issuance.

## SessionEncryption 001b: reference wallet chooses A128CBC-HS256

08/10/2026. 001b failed with `enc` `A128CBC-HS256`, expected `A256GCM` or
`A128GCM`. The harness is correct: Capture advertises `[A128GCM, A256GCM,
A128CBC-HS256]` (probed on production), and the wallet picked the CBC value. The
source requires GCM, and HAIP 1.0 Section 5 says a Wallet supporting both GCM
lengths SHOULD use `A256GCM`. Narrowing the advertised list was considered and
rejected: it would test obedience to a HAIP verifier's list, which 007–009
already cover, rather than the wallet's default choice. Recorded as
`RI-WALLET-004`; no harness change.

## CredentialFormats 046 and 048 reported blocked

13/10/2026. Both ran `dcql.response_satisfies_constraints` with the
nonexistent mode `format_mso_mdoc` on the generic credential-formats session,
so they always errored; `knownUnsupportedDCQLModeTests` had exempted them from
the mode check. Neither source can be built against Capture: 046 needs an
unbound SD-JWT VC (credo-ts#2936 still open; Capture's
`require_cryptographic_holder_binding` is request-side only), and 048 needs
SD-JWT JSON serialization. Both now use `fcaf.blocked`; their exemptions were
removed. Still exempted with unsupported modes: `WS_RP_IA_ProtocolFlow__002`,
`WS_RP_SM_IssuerIntegrity__012`, `WS_RP_UC_Presentation__003`, `004`.

## Report o5weo19bwp follow-up: skipped prerequisites and harness fixes

13/10/2026, from the failures of report `fcaf_assessment_o5weo19bwp.json`.

- `fcaf.blocked` became `fcaf.skipped`: a prerequisite Capture or the
  infrastructure cannot build now reports `skipped` with its reason, both in
  the summary and in each test's outcome. `AggregateVerdict` ranks `skipped`
  below error, fail and blocked. `blocked` remains for missing evidence.
- CredentialFormats 039, 040: the wallet answered with an encrypted
  `invalid_request`, which the validator read as "no error". It now reads
  Capture's `raw.presentation_response_decrypted` (capture-wallet `0083657b`).
- MainInteraction 025: `claim_sets_preferred_option` takes an explicit
  `claim_set_count`; 019 and 020 pin 3 as their sources say, 025 pins 2.
- MainInteraction 027: `given_name` carries `values: [Mario]`, the held PID's
  value, so both claims are value-constrained as the source requires.
- MainInteraction 029, 030: the available PID query requests `given_name`;
  the sources never asked for a claimless query. 028 stays claimless, as its
  source requires, but its precondition (a credential without selective
  disclosure) cannot be met with Capture's SD-JWT VC or mdoc PID.
- ProtocolMessages 131: the response-transport session sends
  `encrypted_response_enc_values_supported: null`, and `metadata_enc_absent`
  now rejects that key as well as the legacy
  `authorization_encrypted_response_enc`.
- ProtocolMessages 134: the source checks a form-encoded body holding the JWT,
  not an `enc` value; the assertion became `require_compact_jwe`.
- ProtocolMessages 032: the by-value session sets
  `presentation_request.state: null` (capture-wallet `239b479d`). Production
  already omits `state` for the nested form; the top-level form is not yet
  deployed.

Step counts are unchanged.

## Claimless DCQL queries the sources do not require

13/10/2026. The reference wallet answers a credential query without `claims`
with "The requested document is not available", even when it holds the
credential. Only MainInteraction 016, 017, 028 and ProtocolMessages 082 require
an absent `claims`; every other wallet-held PID query now requests
`given_name`: ProtocolMessages 058, 061–063, 065, 066, 068, 069, 097–101,
MainInteraction 029–031, 034. Queries for credentials the wallet cannot hold
(029, 030, 043, ProtocolMessages 102, 104) keep no claims; nothing matches them
either way.

Emulator run, production Capture, a fresh PID before each presentation (each
presentation consumes one):

- pass: ProtocolMessages 058, 061–063, 065, 066, 068, 069, 098, 099, 101;
  MainInteraction 031.
- fail, RI-WALLET-001 (error shown, nothing posted): ProtocolMessages 097,
  100; MainInteraction 034.

098 and 100 ran the share flow on a request the wallet must refuse, so the
wallet step always failed and their visual evidence was empty; both now run
`fcaf-expect-request-rejected`.

The run also exposed a validator bug: the wallet error lookup searched the
whole session, including Capture's own reply to the wallet
(`raw.presentation_response_verifier_http.body`, `invalid_presentation`), and
Go map order decided which `error` it found. `findWalletError` now skips the
verifier's HTTP replies; it serves `dcql.response_satisfies_constraints`,
`oid4vp.error_response_required`, `oid4vp.request_audience` and the digest
check in `generic.go`.

## MainInteraction 039: inline wallet flow

13/10/2026. On the USB runner the step failed with `Assert that "Data sharing
request" is visible... FAILED`, so the wallet never sent a `vp_token` and the
failed step stored no screenshot. The wallet, Capture and the validator are
fine: on the emulator the request lists both PIDs and the session validates
with `pid_sdjwt` and `pid_mdoc`, and the engine passes 039.

The inline flow unlocked the wallet before `openLink` by tapping the PIN field
by coordinates and then ran `hideKeyboard`, and it never handled a `Welcome
back` screen after the link. On Android `hideKeyboard` can act as Back, and Back
with the keyboard open closes this wallet [INFERENCE: probable cause on the
runner]. The flow now follows `fcaf-submit-request-object-by-value`: stop the
app, open the link, unlock on `Welcome back` by typing `12345` and tapping `6`,
then share and enter the PIN the same way. It keeps the two
`request_screen_requested_document_*` assertions and adds a screenshot after
sharing.

## Inline wallet flows converted to the shared pattern

13/10/2026.

- 083, 085, 090 (`dcql-claims-empty`, `dcql-claim-sets-empty`,
  `dcql-trusted-authorities-missing-values`) now call the shared
  `fcaf-exercise-wallet-generic` with `deeplink`; their inline flows did the
  same thing.
- The other 15 inline flows stay inline (test-specific UI checks, or several
  deeplinks in one step whose screenshots the tests read as one list). Unlock
  and PIN entry follow the shared flows (wait for `1`, type `12345`, tap `6`);
  every `hideKeyboard`, `50%,10%` tap and app-chooser tap is gone; a settle wait
  precedes each `Welcome back` check; `EUDI Remote Verifier` assertions (117,
  118) are dropped because Capture shows `Fake Verifier`; 087 gained the shared
  launch-and-unlock prelude. `pid-candidate-selection` keeps its `15%,53%` tap:
  the candidate cards expose no text or id. String values are double-quoted so
  the generator's Share-tap regex still counts them.
- Ten bindings read `<step>.outputs.screenshot_urls`, which mobile steps never
  produce (the cleanup hook writes it to the run output); they now read
  `flow_output.maestro_screenshot_urls` (ProtocolMessages 090–094).

### Emulator run

Every converted flow ran through Maestro against production Capture, with the
scenario's own requests and fresh PIDs. Maestro ignores `ADB_SERVER_SOCKET`; it
reaches the Windows emulator through a TCP relay from `127.0.0.1:5037` to the
Windows adb server (free the port with `adb -H localhost -P 5037 kill-server`,
run Maestro with `ADB_SERVER_SOCKET` unset). If Gboard collapses to its
floating handle, enable "Show on-screen keyboard": the shared flows tap the `6`
key.

Pass: ProtocolMessages 013, 083–086, 090–094, 117, 118; MainInteraction 005,
007, 008, 013, 039; DeviceBinding 008, 009.

Wallet findings: 014 and 087 (RI-WALLET-005), 148 and 149 (RI-WALLET-006), 081
(RI-WALLET-007), Supportive 001 (RI-WALLET-008).

Harness fixes found by the run:

- 083, 085, 086, 090 asserted `credentials_match`, which requires a well-formed
  query and a presentation, on requests the wallet must reject. They now check
  the delivered defect: 083 `empty_claims`, 085 `empty_array` on `claim_sets`,
  090 the new `trusted_authority_property_absent` mode on `values`, and 086
  mirrors 084 with `property_type` on `claim_sets` for all seven variants (it
  previously evidenced only `null`).
- `oid4vp.no_presentation_returned` failed on any posted response. The sources
  accept an error response, so it now passes when the wallet's own error is
  posted without a `vp_token`; 090 and the 081 number/string variants are
  `invalid_request` responses.
- The claims path pointer check accepted strings only; OpenID4VP Section 7 also
  allows `null` and non-negative integers, so 118's valid query was reported
  invalid.
- 118 requested `nationality`, the mdoc element; the SD-JWT VC PID claim is
  `nationalities`, so the wallet found no match.
- 117 asked for two queries on the same PID, which hits RI-WALLET-005 and is not
  what its source tests (two credentials); it now requests the SD-JWT VC and
  the mdoc PID, and the generator adds the mdoc issuance (1747 steps). Both 014
  and 117 flows now expand the second consent card before checking its claim.
- The holder-binding scenario read `vp_token` at the session top level;
  Capture stores it under `raw.presentation_response_decrypted`.
- Supportive 001 now sends `response_mode: direct_post`, as its source says,
  and reads the wallet's form body from `raw.presentation_response`. The
  reference wallet refuses plain `direct_post` under every scheme ("HAIP profile
  requires an encrypted response mode"), so 001 fails for that wallet.

### Rule: encode the source, not what the reference wallet can pass

Confirmed by the maintainer on 13/10/2026. A test implements its FCAF source as
written. When the reference wallet cannot do what the source asks (a response
mode, an error response, a request shape), the test fails for that wallet and
the gap is recorded in `REFERENCE-WALLET-ISSUES.md`. Never change a request,
response mode or assertion so the reference wallet passes.

Capture note: before upstream `2422e58` (14/10/2026), a presentation that
failed Credo verification left Capture's own error in
`raw.presentation_response_decrypted` instead of the Wallet's payload, for
plain `direct_post` and for `direct_post.jwt` alike, so `findWalletError` read a
verifier rejection as a Wallet refusal. Fixed upstream
([credimi-capture-wallet#10](https://github.com/ForkbombEu/credimi-capture-wallet/issues/10));
see the emulator note at the end of this file.

## Report 4t9hxzgxlf follow-up: test fixes

14/10/2026. The online run `fcaf_assessment_4t9hxzgxlf.json` failed 150 of the
615 selected tests: 72 `wallet`, 68 `test_problem`, 6 `skip`, 3
`applicability`, 1 `unclear`. This pass fixed the test-side ones across 81
definitions (no code/test/scenario was loosened to make the reference Wallet
pass). The wallet defects are in `REFERENCE-WALLET-ISSUES.md`; the clusters
below overlap, because several tests carry more than one cause.

**Evidence read from paths Capture never populates** (12): IA Metadata 008/017,
IA ProtocolFlow 001, MS ProtocolMessages 005/022/023/031/148/152, SM
SessionBinding 001/002, IA Supportive 007. The assertions read a top-level
`vp_token`/`error`/`state`, a create-response `request`/`state`, or a
session-root `request_uri_payload`, none of which Capture records. Bindings now
point at `raw.presentation_response_decrypted` (Authorization Response),
`raw.authorization_request_jwt` (the served Request Object),
`raw.outer_request_delivered.request` (by-value delivery) and
`observed.request_uri_payload.value`, and the Wallet's own retrieval method is
asserted with `oid4vp.request_uri_retrieval` instead of the verifier's echo.
New validator `oid4vp.state_echoed` (`pkg/fcaf/validators/oid4vp_state_echo.go`)
compares the served Request Object's `state` with the decrypted response for
031; the edited scenarios also expose `state_echo` (request-uri post),
`capture_session` (metadata direct-post.jwt), `session_checks` (session-binding
valid nonce) and `outer_request` (supportive 007) outputs. 148 and 152 use
`oid4vp.error_response_required` and still fail on the Wallet's missing error
response (RI-WALLET-006 and the "local error screen, nothing posted" family);
SessionBinding 002's absence half now passes and its `invalid_request` half is
the Wallet's to prove.

**DCQL mode mismatches and validator preconditions** (18): DM CredentialMetadata
CredentialStructure 009, IA MainInteraction 004/014/017, IA ProtocolFlow 002,
MS ProtocolMessages 015/073/074/075/076/102/104/119/123/141/147/151, SM
TrustMechanisms 008. The mode either demanded the opposite of its source or was
absent. Now: 009 `no_match`; 004 `trusted_authorities_no_match` with
`fcaf-expect-request-rejected` (the source allows discontinuation); 014
`claims_union` with `forbidden_paths` for the age claims (the mode existed and
was used by no test); 017 its own mdoc claimless session
(`pipeline.dcql.claims-omitted-mdoc`) and the new mode
`mdoc_without_claim_disclosures`; 102 `credential_sets_required_true_no_match`;
104 `credential_sets_required_false_with_match`; 015/141
`invalid_request_required`; 123 `wallet_error_required`; 147
`access_denied_required`; 002 `credentials_match`; 073 gained the missing
positive `pipeline.dcql.meta-vct-match` session (both halves had read one
mismatching session); TrustMechanisms 008 keeps the protocol assertion only.
`dcql.go` fixes: `credential_sets_required_false_with_match` required every set
to be `required: false`, impossible for 104's query, and now requires at least
one; a present-but-empty `meta` is accepted for `dc+sd-jwt` (076); and
`request_rejected` no longer re-validates the DCQL credentials array
(074/075/119) — the well-formedness precondition now belongs to `no_match`
alone. CORRECTED 14/10/2026 (self-review): the three
`credential_sets_required_{true_match,omitted,false_with_match}` modes now
require the vp_token to answer a credential query named by an option of a set
whose `required` is not false (103/104 kept only a non-empty-vp_token check
before), and they consult the Verifier's recorded judgement like the rest of the
family; `require_response` on any mode other than `property_equals` returns
`StatusError` instead of being silently ignored; and the loose error-code
helpers (`validateErrorCode`, `validateWalletErrorExpected`,
`validateClaimPathMemberTypeError`) fail when an error carries a non-empty
`vp_token`, as `request_rejected`/`no_match` do.

**transaction_data nested inside dcql_query** (12: 024, 025, 026, 027, 135,
154–159; plus the scenarios of 136 and 153). Nine scenarios put `transaction_data`
inside the `dcql_query` object; Capture copies the stray member into the signed
query and delivers no top-level `transaction_data` Authorization Request
parameter at all (probed live, 14/10/2026), so the run's verdicts for
024/136/153/158/159 rested on a request the Wallet never saw. The entries are
now siblings of `dcql_query` inside `presentation_request`, the four
`oid4vp.transaction_data_*` validators base64url-decode the Section 5.1 entry
strings and fail a non-decodable entry instead of reporting the property they
were asked to prove, and 024/025/026/027/158/159 require exactly
`invalid_transaction_data`. 028/135/154–157 are `fcaf.skipped`: the wallet
under test declares no transaction-data type and rejects every non-empty
entry.

**Redirect-following flows** (6): IA MainInteraction 057/061/064/067, MS
ProtocolMessages 127/128. Their steps drove `fcaf-exercise-wallet-generic`,
which screenshots the Wallet's terminal screen and never dismisses it, so
Capture recorded no redirect visit; the reference Wallet opens the returned
`redirect_uri` only after that screen is dismissed (RI-WALLET-008's `Close`
tap). Four steps now carry an inline `action_code` — shared launch/unlock/PIN
prelude, terminal-screen wait with screenshot, dismissal, then a Capture
`Presentation complete` wait before the step's own screenshot. 064 remains
unproven: it needs the Wallet to parse `redirect_uri` out of the verifier's
HTTP 400 reply.

**Holder-binding scenario split** (6): IA MainInteraction 005/007/008, MS
ProtocolMessages 081, SM DeviceBinding 008/009. The single 16-variant inline
Maestro step aborted at variant 1, so 14 sessions never reached
`request_retrieved`, no `fcaf-081-*` screenshot existed, and every assertion
that read those outputs failed. Each variant is now its own mobile step
(shared `fcaf-exercise-wallet-generic` for valid-true/valid-false,
`fcaf-expect-request-rejected` for the 14 malformed ones) and each test binds
its own variant's screenshots; the generator injects three PID issuances for
the scenario. 008 is `fcaf.skipped` (no credential without cryptographic holder
binding is issuable; credo-ts#2936), and 081 now fails only through the four
boolean-like strings RI-WALLET-007 documents.

**mdoc status claims** (3): MS CredentialFormats 032, MS Metadata 101/102.
`cose.cwt_status_claim` misread Token Status List §6.3: on mdoc the Status
CBOR structure sits under the MSO's text label `status`, while CBOR label
65535 is the CWT claims set, so the validator never addressed the CWT
Referenced Token the three sources name, and it is deleted. CORRECTED
14/10/2026 (self-review): the intermediate mapping is reverted, so 032/101/102
are `fcaf.skipped` again with a reason that names the unbuilt precondition (a
CWT/COSE Referenced Token whose status claim sits at CBOR label 65535),
re-aligning with the 30/09/2026 decision above. The mdoc status assertions,
102's statusless-mdoc probe (shape `status_absent`, `status_list_enabled:
false`, fixture `pid_family_name_uppercase`) and 102's dead visual binding are
gone; 102 and 032 now bind the nearest Referenced Token
(`pipeline.credential-status.mdoc.outputs.pid_mdoc`), whose mdoc form is
WS_RP_MS_CredentialFormats__033's subject, not theirs. The `status_absent`
shape keeps no catalog user (the primitive and its unit test stay). The mdoc
MSO status family (092-100) is unaffected. 032 still declares
`applicability.credential_format: iso_mdoc` although its source names a CWT
Referenced Token - pre-existing, left unchanged so run-time selection does not
move.

**Date-like values re-resolved by the platform** (2): IA MainInteraction
032/033. The webapp Run action re-serializes the stored pipeline YAML with the
`yaml` npm `core` schema, which emits date-like strings unquoted;
`pkg/internal/pipeline/parser.go` then resolved the plain scalar as
`!!timestamp`, and the http-request activity marshalled it back as RFC3339, so
the Wallet received `2012-03-04T00:00:00Z` where the credential holds
`2012-03-04` and no conformant Wallet could match. `StepInputs.UnmarshalYAML`
retags `!!timestamp` scalars as strings and `serializeYaml`
(`webapp/src/lib/pipeline/utils.ts`) writes with `schema: 'yaml-1.1'`.
Regression tests: `TestParseWorkflow_KeepsDateLikeBodyValuesVerbatim` and the
webapp `utils.test.ts`. Neither test is a Wallet defect and no scenario value
changed. UPDATED 14/10/2026 (self-review): `serializeYaml` now writes with
`schema: 'yaml-1.1'` plus a custom implicit `!!int` tag that also quotes the
numeric shapes only gopkg.in/yaml.v3 resolves (`0o17`/`0O17`, `0X1F`/`0B101`,
`1_000`/`1e1_0`/`0_x_1f`), so the plain `yaml-1.1` schema no longer lets
`0o17` reach the parser as the integer 15; and `StepInputs.UnmarshalYAML`
retags the timestamp scalars in a deep copy of the `with` node
(`copyNode`), so an anchored node aliased elsewhere in the document is no
longer mutated - a literal or alias-reached date-like scalar outside `with`
now always decodes as `time.Time` (yaml.v3's default).

**Skips and applicability** (9). `fcaf.not_applicable` is new
(`pkg/fcaf/validators/generic.go`, in `DefaultRegistry`): it mirrors
`fcaf.skipped`, requires a reason and returns `StatusNotApplicable`. Two
grounds are sanctioned (also named in `FCAFNotApplicableValidator`'s doc
comment and in the 2026-10-14 HITL entry): the source's own relevancy is
`EUDI_forbidden`, so its "the Wallet accepts the forbidden feature"
expectation is not reported as a breach while its request-shape assertions
stay; and the SUT's own capabilities refute the source's precondition, so the
property cannot be put to this Wallet at all. Applied for the first ground to
MS Metadata 112, MS ProtocolMessages 020/038/040, IA MainInteraction 060, SM
RpIntegrity 003 and UC Presentation 003; for the second to MS ProtocolMessages
011/018/028/151, MS Metadata 134/135 and the transaction-data family 154-157.
Both grounds require a reason; `fcaf.skipped` stays for preconditions the
harness cannot build, and its reason must name the unbuilt precondition, never
the Wallet's behaviour. The engine folds `pass + not_applicable` into
`not_applicable` while any `fail`/`error`/`blocked`/`inconclusive` dominates,
and reports count it apart from `skipped`. `fcaf.skipped` covers preconditions
the harness cannot build: IA MainInteraction 028 (no non-selectively-disclosable
credential), 056 (no `dNSName` SAN), IA Supportive 006 (no resource-exhausted
device), SM IssuerIntegrity 012 (no revoked-mdoc fixture), UC Presentation 004
(no second device). 145/146 are skipped because the harness cannot store trusted
client metadata in the Wallet before a request arrives, nor pre-register a
Capture verifier in a trusted registry; their `client_metadata`
now reaches the served request. 151 sends an mso_mdoc-only request and reports
`not_applicable` through `oid4vp.error_response_required
{not_applicable_when_wallet_supports_format: mso_mdoc}`, because the reference
Wallet does support `mso_mdoc` and the source's premise is false for this SUT.
SM RpIntegrity 028 was rebound from the plain `redirect_uri:` scenario to the
unsigned DC API construction (`pipeline.dc-api.unsigned`, protocol
`openid4vp-v1-unsigned`) and still fails: the Wallet never answers an unsigned
request. UPDATED 14/10/2026 (self-review): the engine's derived views now carry
the status through - `ExecutedTest.Status`, `TestOutcome.Status` and every
assertion status become `not_applicable` (they were `skipped`, so the PDF's
`statusLabel`/`statusColor` `Not applicable` branch was unreachable), and
`Presentation.SummaryFilters` gained the `not_applicable` key (label
`Not applicable`) so the webapp filter pills do not drop the tests the status
moved out of `Skipped`. The report-level `Status` still comes out `failed` when
the only non-passing tests are `not_applicable` or `skipped` (pre-existing,
unchanged).

**Other fixes**: MS ProtocolMessages 009 and 016 passed `DEEPLINK` instead of
`deeplink` to `fcaf-exercise-wallet-generic`, so the deeplink was never opened;
MS ProtocolMessages 110 no longer points `response_uri` at the static
`/openid4vp/response`; MS ProtocolMessages 130 advertises
`client_metadata.encrypted_response_enc_values_supported: [A256GCM]` beside
Capture's generated JWK instead of probing a foreign key (the old body was
refused `400 invalid_client_metadata`, so no session existed); IA Metadata 016
delivers an empty `client_metadata` through `request_mutation` and requires
`invalid_request_required`; SM SessionEncryption 002/003 expect one
`vp_presentation_response_received` event (the count included the Wallet's own
error response) and 007/008/009 carry `request_object` in their
`encryption_evidence` bundle. `knownUnsupportedDCQLModeTests` was removed from
`pkg/fcaf/catalog/loader_test.go`; all four entries are fixed.

**Corrections applied in place to older entries**: item 5 above (145/146 now
deliver their `client_metadata`); Case 110 (the static `/openid4vp/response`
route resolves the session only by the form `state`, which is Credo's generated
value, not the Capture session id, so pinning `response_uri` there made the
test unsatisfiable); Case 130 (no probe JWK; `encrypted_response_enc_values_supported`
instead of `authorization_encrypted_response_enc`); Case 030 (the 22/09/2026
replay was against Capture records, not against what the deployed service
delivered — `dcql_query` and `scopes` must sit inside `presentation_request`);
the Case 002 note (`presentation_request.nonce: null` does not omit the member,
it is served as `"nonce": null`; omission needs
`request_mutation.request_object.unset`); and `CAPTURE_WALLET_API.md`'s
"honoured in both positions" and `/openid4vp/response` claims (Capture composes
`presentation_request ?? vpRequestBody(body)`).

No emulator or runner was available for this pass: every outcome above comes
from the run's own Capture records, live production probes, engine replays with
the updated definitions, or the tests' own parser/webapp regression tests. A
fresh reference-Wallet run is still required to confirm the projections. The
committed aggregate (f10dbd95) had 1751 steps, 615 test ids and 222 pipeline
outputs.

## Vacuous-pass guard

14/10/2026, after f10dbd95. Negative assertions passed in run 4t9hxzgxlf
without any Wallet behaviour behind them: 081's 14 malformed variants passed
`oid4vp.no_presentation_returned` on sessions still at `created`, and the
no-match probes (MS Metadata 084–102, TrustMechanisms 004/008, MainInteraction
004) passed because the flow failed on its exact-text wait before any Share, so
nothing was ever posted.

- Validators (`pkg/fcaf/validators/wallet_engagement.go`): a pass whose
  evidence is a Capture verifier session record that proves the Wallet never
  engaged becomes `blocked` ("wallet never retrieved the request, so its
  rejection is not evidenced"). By-reference sessions engage on
  `vp_request_retrieved` / a captured retrieval or response; DC API sessions on
  a reported invocation. Guarded: `oid4vp.no_presentation_returned`,
  `sdjwt.presentation_digest_algorithm_unsupported`,
  `oid4vp.malformed_status_credential_absent`,
  `oid4vp.unsupported_response_type_handled`, the wallet-outcome paths of
  `oid4vp.dc_api_invocation` (request-shape-only use stays unguarded), and the
  19 `dcql.response_satisfies_constraints` modes that can pass on an absent
  response. Not guardable from Capture: by-value and plain deeplink delivery
  (Capture records no retrieval) and `oid4vp.request_uri_not_retrieved`, whose
  pass is by definition a Wallet that never contacted the verifier. Assertions
  bound to `raw.authorization_request_delivered` see no session; their tests
  also bind the per-variant session, which carries the guard.
- Flows: `fcaf-expect-request-rejected` and `fcaf-expect-no-matching-document`
  (and the inline negative flows of the six trusted-authorities / claims /
  claim-sets type scenarios) wait, in optional windows, for a decisive Wallet
  screen before accepting Home/Documents as discontinuation; a consent screen
  listing `Requested data` is shared with the PIN, so a tolerant Wallet's
  presentation reaches Capture and the negative validators fail on real
  evidence; the terminal screenshot is always stored. UPDATED 14/10/2026
  (self-review): the wait is now three phases - 30 s probe, then a
  decisive-only window of 100 s (no `Home|Documents` in it, so a slow Wallet
  gets the whole window instead of the instant phase 1 timed out), then a
  30 s non-fatal window that also accepts `Home|Documents`. Worst case per
  silent discontinuation is 3 s settle + 30 s + 100 s ~= 133 s, which is the
  runtime cost of no longer calling a tolerant Wallet's delay a
  discontinuation. The no-match flow also stores `no-match-notice` when the
  notice is on screen, and the new `evidence.screenshot_named` validator
  requires it for the sources that require the Wallet to inform the user
  (TrustMechanisms 004, MainInteraction 032, ProtocolMessages 014). Keep
  screenshot names short: PocketBase cuts the snake-cased
  `<step id>_<name>` stem at 100 characters, so `fcaf-expect-no-matching-document`
  (longest bound step id 78) allows 21 characters - `no-match-notice` (15) and
  the renamed terminal `no-match-document` (17) fit - and
  `fcaf-expect-request-rejected` (longest bound step id 84) allows 15 - the
  renamed terminal `request-refused` (15) has a stem of exactly 100, still
  untruncated.
- Generator: a conditional Share counts as a consumed PID, so every use of the
  two negative actions gets a fresh matching-format PID. The aggregate grows to
  1852 steps, the happy flow to 210 steps / 298 test IDs.
- Expected verdict changes on the reference Wallet: the 081 variants and the
  status-reference probes now resolve on real evidence (RI-WALLET-007 and
  RI-WALLET-009 surface as failures instead of passes); a Wallet that never
  receives a by-reference request reports `blocked`, not `pass`.

### Emulator smoke of the guard flows, 14/10/2026

Wallet 2026.09.42 on the Windows emulator `emulator-5554`, production Capture,
one run per flow. Maestro reaches the Windows adb server through a TCP relay
from `127.0.0.1:5037` to `172.22.16.1:5037` (run Maestro with
`ADB_SERVER_SOCKET` unset). Gboard had collapsed to its floating handle; select
`Show on-screen keyboard` from it, otherwise the PIN flows cannot tap `6`.

- Callback redirect (057/061/067): share, `Close`, Capture recorded
  `redirect_uri_visit_count: 1`.
- HTTP 400 redirect (064): the Wallet never opens the `redirect_uri`
  (RI-WALLET-023).
- `fcaf-expect-request-rejected` (081): the `"true"` variant is shared and
  recorded (`presentation_validated`, RI-WALLET-007); the `"yes"` variant is
  answered with `invalid_request` and nothing is shared.
- Status reference (084): the offer reaches `View details` and the probe
  shares the `status: {}` credential; `oid4vp.malformed_status_credential_absent`
  now fails (RI-WALLET-009).
- aki no-match (TrustMechanisms 004/008, MainInteraction 004): the Wallet
  shares a non-matching PID (RI-WALLET-022). Before upstream `2422e58` Capture
  stored its own `invalid_request` instead of the Wallet's `vp_token`, so every
  no-match validator passed; after the redeploy the session keeps the
  `vp_token` (`vp_token_observed: true`) and `trusted_authorities_no_match`,
  `no_match` and `oid4vp.no_presentation_returned` fail.

## Passed-test audit of run 4t9hxzgxlf, 14/10/2026

The 439 tests that passed in `fcaf_assessment_4t9hxzgxlf.json` were re-audited
against their sources in 12 slices: 354 genuine passes, 80 false positives, 3
`skip` (`WS_RP_SM_RpIntegrity__016`/`018`/`020`, unbuildable trust-chain
preconditions), 2 `unclear` (`WS_RP_MS_ProtocolMessages__006`/`007`). Every
false positive and the two unclear are fixed; the audit judged the CURRENT
definitions and used the run only as evidence.

**False-positive classes** (with test ids).

1. The DCQL template mode `credentials_match` on a generic positive session
   stood in for an unrelated property: `WS_RP_IA_MainInteraction__006`/`010`/`024`
   (unbound / mixed-binding / encrypted credential),
   `WS_RP_MS_Metadata__111`-`128` and `134` (verifier_attestation /
   openid_federation / x509_san_dns), and
   `WS_RP_MS_ProtocolMessages__011`/`017`/`018`/`020`/`040`/`095`; also
   `WS_RP_DM_CredentialMetadata_CredentialStructure_007`/`010`,
   `WS_RP_IA_MainInteraction__012`, `WS_RP_IA_Metadata__015`,
   `WS_RP_MS_Metadata__094`,
   `WS_RP_MS_ProtocolMessages__058`/`066`/`070`/`071`/`086`/`103`/`106`/`118`
   and `WS_RP_SH_Encoding_TextualEncoding_004`.
2. Loose modes that also accept an absent response or silence:
   `request_rejected` and `invalid_request_generic` pass on an empty response,
   so `WS_RP_MS_ProtocolMessages__006`/`007`/`010`/`014`/`021`/`033`/`034`/`053`/`062`/`068`/`079`
   moved to `invalid_request_required` or the engagement-guarded
   `request_rejected`; `WS_RP_MS_ProtocolMessages__086`/`103`/`118` moved from a
   mode that passed on an absent response to `property_type`/
   `credential_sets_required_omitted`/`claim_path_allowed_components`.
   CORRECTED 14/10/2026 (self-review): the pass on an empty response stays, but
   `request_rejected`/`no_match` and every loose error-code mode now fail when
   an error carries a non-empty `vp_token` (OpenID4VP 8.5 defines no error
   response that also presents), and 053 - which could never pass because
   `request_rejected` demanded a well-formed `credentials` array - passes on
   the malformed-credentials session it owns. 103's
   `credential_sets_required_omitted` is no longer a bare non-empty-vp_token
   check: it requires the presentation to answer the option's credential query
   and consults the Verifier's judgement.
3. `evidence.non_empty` over screenshots standing in for Wallet behaviour:
   `WS_RP_IA_Engagement__001`/`001a`, `WS_RP_MS_CredentialFormats__044`,
   `WS_RP_MS_Metadata__129`/`131`,
   `WS_RP_MS_ProtocolMessages__058`/`066`/`125`/`126`,
   `WS_RP_SM_RpIntegrity__026`/`029`/`031`,
   `WS_RP_SH_Encoding_TextualEncoding_004`.
4. Preconditions not delivered: `WS_RP_MS_ProtocolMessages__034` (holder
   binding sat on the Request Object top level, not the DCQL entry),
   `070`/`071` (only one matching credential in the Wallet),
   `WS_RP_IA_MainInteraction__013` (nothing was deselected) and `018` (3 of the
   25 requested claim paths was asserted).
5. Unbuildable preconditions now `fcaf.skipped`: verifier_attestation
   (`WS_RP_MS_Metadata__116`-`124`), openid_federation (`113`/`114`/`115`),
   x509_san_dns (`125`/`127`/`128`), unbound credential
   (`WS_RP_IA_MainInteraction__006`/`008`/`010`), encrypted data
   (`WS_RP_IA_MainInteraction__024`), ETSI trust list
   (`WS_RP_MS_ProtocolMessages__095`), trust chain
   (`WS_RP_SM_RpIntegrity__016`/`018`/`020`; the wallet-side rationale - it
   accepts a chain ending in an untrusted root, so even a complete chain would
   not evidence validation - is REFERENCE-WALLET-ISSUES.md RI-WALLET-019) and
   `WS_RP_SM_DeviceBinding__002`-`006`.
6. Sources that could not be exercised now `fcaf.not_applicable`, on two
   grounds. Relevancy `EUDI_forbidden` (the source expects the Wallet to accept
   the feature its own relevancy forbids): `WS_RP_IA_MainInteraction__060`,
   `WS_RP_MS_Metadata__112`, `WS_RP_MS_ProtocolMessages__020`/`040`. SUT
   capability refutes the source's precondition:
   `WS_RP_MS_ProtocolMessages__011`/`018`/`028`, `WS_RP_MS_Metadata__134`, and
   (14/10/2026 self-review) `WS_RP_MS_ProtocolMessages__135`/`154`-`157`.
   CORRECTED 14/10/2026: 011, 018 and 134 read `EUDI_generic | EUDI_required`
   in their sources, so they were never EUDI_forbidden cases; listing them here
   weakened the "only a literal EUDI_forbidden relevancy" lock.

**Validators** (`pkg/fcaf/validators/`).
`dcqlModesAwaitingWalletResponse` (`dcql.go`) now also guards the error-code
modes (`invalid_request_generic`, `invalid_scope`, `access_denied`,
`invalid_client`, `transaction_data_error`), because `validateErrorCode`'s
absent-response branch passed with neither an error nor a `vp_token`;
`wallet_error_expected`, `vp_formats_not_supported` and the pre-existing
`claim_path_member_type_error` are listed defensively (dispatched but absent
from the mode allow-list, so unreachable until it is fixed).
`verifierRejectedPresentation` (`dcql.go`) makes the whole
`credentials_match`/`without_*`/`multiple_*` family (51 tests, 53 assertions)
fail when the Capture session records `presentation_valid` or
`dcql_query_matched` not `true`. CORRECTED 14/10/2026 (self-review): it now
decides on `checks.dcql_query_matched` alone, because `presentation_valid`
bundles the vp_token format, nonce and holder-binding checks those sources
assert separately. A judged `dcql_query_matched=false` beside a boolean
`presentation_valid` fails; Capture's initial values with a recorded response
block ("the verifier never judged the presented credential"); an absent or
non-bool `dcql_query_matched` records no judgement and leaves the mode to its
own checks; the `credential_sets_required_{true_match,omitted,false_with_match}`
modes consult it too. `vp_token_json_object` now requires every
entry to be an array; `vp_token_presentation_arrays` requires every element to
be a string or a JSON object. `dcql.response_satisfies_constraints` mode
`property_equals` gained an optional `require_response` boolean (default
`true`), and setting it on any other mode is now `StatusError` rather than
silently ignored. `value.go` embeds the ITU-T E.164 assigned country calling
codes and requires them in `sdjwt.claim_international_phone` /
`mdoc.element_international_phone`; it also derives the ISO 3166-2:2020 6.1
subdivision list (new `iso3166_2.go`, LGPL-2.1-or-later - licensing is an open
HITL item) so `sdjwt.claim_country_subdivision` /
`mdoc.element_country_subdivision` reject an unlisted subdivision.
`mdoc.element_date_encoding` requires the preferred RFC 8949 4.2 tag encoding.
`sdjwt.kb_jwt_algorithm_allowed` replaces `sdjwt.kb_jwt_algorithm_equals`
(012a uses `allowed: [ES256]`, the HITL-approved beta set).

**Scenarios.** `request-object-payload-controls` sets
`require_cryptographic_holder_binding` inside `dcql_query.credentials[0]`
(OpenID4VP 6.1) and 034 reads it there; `verifier-response-controls`'s three
negative steps (066/125/126) inline the 064 prelude and store a named error
screenshot (`no-redirect-wallet-error` / `non-json-wallet-error` /
`http-error-wallet-error`) instead of `fcaf-exercise-wallet-generic`;
`request-uri-method-default` exposes `outer_request_delivered` for 002c;
`pid-multiple-credentials` now owns 070 (two PIDs); 018 moved from
`dcql-main-interaction` to `engagement-haip-vp` (its evidence);
`standard-all` runs credential_sets/claim_sets queries for CredentialStructure
007/010; `unchecked-claim` exposes `wallet_response` for MainInteraction 013.
The regenerated aggregate is 1852 steps / 615 tests / 222 outputs; the happy
flow is 210 steps / 298 test IDs (070 left it at 300; the 14/10/2026
self-review then moved 040 to the plain-redirect-uri scenario, like its sibling
038, so it left the happy flow too).

**Emulator, 14/10/2026** (wallet 2026.09.42, production Capture). The new
inline verifier-response-controls flow for `WS_RP_IA_MainInteraction__066` runs;
on a 200 reply without `redirect_uri` the reference Wallet shows its success
screen and no error, so 066 fails (source: "raises an invalid_request error or
terminates transaction" - a success screen is neither; see
REFERENCE-WALLET-ISSUES RI-WALLET-025). `WS_RP_IA_MainInteraction__013`: the
Wallet offers no per-claim deselection for DCQL requests
(`WalletCorePresentationController.kt` returns
`requestAllowsClaimSelection = false` for `ProcessedDcqlRequest`), so the
source's "user unselects a claim" step is not deliverable
(RI-WALLET-024). 125 is projected to fail and 126 to pass from the run's own
screenshots (the run stored the success screen for 066/125 and the
`Oups! ... Verifier rejected the response` screen for 126); both need a fresh
run to confirm.

**Residual / unclear.** 006/007 keep `unclear` until a fresh run (their pass now
needs a real `invalid_request`). `WS_RP_MS_CredentialFormats__034` still infers
its `values` filter (needs a second mdoc plus a new `mdoc.element_equals`
validator). `WS_RP_IA_MainInteraction__026` is expected to FAIL (needs
`access_denied`; RI-WALLET-001/010 family). Mixed3's VR-3 is truncated in the
report: `vp_token_json_object`'s array clause was reconstructed from 127a's
source. `oid4vp.request_uri_retrieval` cannot check the requested path (Capture
records only `{body, headers, method}`). `mdoc_without_claim_disclosures` was
left out of the `credentials_match` checks change. Three optional validators
(`oid4vp.transaction_data_support`, `oid4vp.request_uri_method_fallback`,
`mdoc.mso_status_member_absent`) were deliberately not added.

## Self-review fixes, 14/10/2026

A self-review of the passed-test-audit fixes (`f10dbd95..6be01551`) found the
regressions below plus smaller tightenings; every item is applied in this
working tree. The aggregate is regenerated (1852 steps / 615 tests / 222
outputs; happy flow 210 steps / 298 test IDs) and the generator's count pins
match it.

- `request_rejected` judges only the Wallet's outcome again: the
  well-formed-query precondition now lives in `no_match` alone, so
  ProtocolMessages 053 - bound to the deliberately malformed `credentials`
  fixture - can pass. In exchange `request_rejected`/`no_match` and the loose
  error-code helpers fail when an error carries a non-empty `vp_token`
  (OpenID4VP 8.5 has no error response that also presents).
- `verifierRejectedPresentation` decides on `checks.dcql_query_matched` alone
  (the property the sources behind it ask for); a judged false beside a boolean
  `presentation_valid` fails, Capture's initial values with a recorded response
  block as unjudged, and an absent/non-bool value leaves the mode to its own
  checks. `credential_sets_required_omitted` and
  `credential_sets_required_false_with_match` (103/104) now require the
  presentation to answer a `required`-not-false set's option and consult that
  verdict; `require_response` outside `property_equals` is a `StatusError`.
- The engine's derived views carry `not_applicable` through
  (`ExecutedTest.Status`, `TestOutcome.Status`, assertion statuses), so the
  PDF's `Not applicable` branch is reachable, and `Presentation.SummaryFilters`
  gained the `not_applicable` key so the webapp pills keep those tests out of
  `Skipped`. Report-level `Status` still says `failed` when the only
  non-passing tests are `not_applicable`/`skipped` (pre-existing).
- `evidence.screenshot_named` returns `blocked`, not `fail`, when every
  candidate stem sits at PocketBase's 100-character cap: the evidence was lost
  by storage, not by the Wallet.
- Flows: the wallet-text waits in callback-redirect, unknown-parameter-controls
  (x2) and verifier-response-controls (064) are `optional: true` and their
  dismiss taps are conditional, so a Wallet with other wording still reaches
  the `*-visit` screenshot that `oid4vp.redirect_uri_visited` decides. The
  negative flows' second phase is decisive-only with a 100 s window (30 s probe
  + 100 s decisive + 30 s non-fatal Home/Documents wait), so a slow tolerant
  Wallet is no longer recorded as having discontinued the interaction; the
  worst case per silent discontinuation is ~133 s (3 s settle + 30 s + 100 s),
  which is the runtime cost. The shared terminal screenshots were renamed
  `expect-request-rejected` -> `request-refused` (15) and
  `expect-no-matching-document` -> `no-match-document` (17) to fit the
  100-character stem budget; `wallet-refused` is now asserted by no test (the
  two takeScreenshot blocks stay as report decoration).
- Definitions: 032/101/102 back to `fcaf.skipped` for the unbuilt CWT
  Referenced Token; 028/135/154-157 `fcaf.not_applicable` because the SUT
  declares no transaction-data type (wallet-behaviour clauses dropped); 145/146
  and the verifier_attestation family 116-124 reworded to the real mechanism
  (no way to pre-store trusted metadata / no trusted registry / no dNSName SAN,
  and the request-signing library rejects every x5c prefix but `x509_hash`);
  060 rebound to `pipeline.protocol.response-uri-controls` and 040 to
  `pipeline.wallet.protocol.plain-redirect-uri`, both now asserting their
  source's request shape before the `not_applicable` assertion; 058/066 moved
  from `invalid_request_generic` to the engagement-guarded `request_rejected`,
  which is the sources' error-with-details / error-without-details /
  discontinuation triad; CredentialStructure 007's scenario asks for
  `excluded_pid` (a claim the Wallet holds) as its second query, so a Wallet
  that ignores `credential_sets` answers a query no option references and fails.
- Platform: `serializeYaml` keeps `schema: 'yaml-1.1'` and adds a custom
  implicit `!!int` tag that quotes the numeric shapes only gopkg.in/yaml.v3
  resolves (`0o17`/`0O17`, `0X1F`/`0B101`, `1_000`/`1e1_0`/`0_x_1f`), and
  `StepInputs.UnmarshalYAML` retags timestamp scalars in a deep copy of the
  `with` node, so an anchored node aliased elsewhere in the document is no
  longer mutated.

Residual, not fixed here: the
`len(Snakecase(step id)) + 1 + len(Snakecase(name)) <= 100` screenshot-name
invariant is still not enforced in `cmd/fcaf-pipeline-gen` (the validator now
degrades such a case to `blocked`); `fcaf-expect-credential-rejected.yaml`
still stores the 18-character `credential-rejected` on a step whose stem
overflows; three other webapp sites still stringify with the default schema;
and `graft` still carries nodes for the deleted
`pkg/fcaf/validators/mdoc_mso_status.go`. No emulator run backed this pass -
the behaviour was proven by the scoped Go suites, the flows' `maestro
check-syntax`, and live Capture probes; a fresh reference-Wallet run is still
required to confirm the projections.

## Assertion-review backlog burn-down, 14/10/2026

Every remaining `Ready to work` item in
`config_templates/fcaf/wallet_solution/relying_party/ASSERTION_REVIEW_BACKLOG.md`
is implemented in this working tree, so that section is deleted and only the
blocked and maintainer-decision entries remain. The regenerated aggregate is
1869 steps / 617 tests / 224 outputs; the happy flow is 210 steps / 299 test
IDs. The generator's count pins are updated to match.

- Engagement 001b / ProtocolFlow 002d: a new one-test scenario
  `engagement-eu-eaap` (scheme `eu-eaap://`, shared action
  `fcaf-engagement-eu-eaap`, evidence source
  `pipeline.wallet.engagement.eu-eaap` with `wallet_engagement` +
  `visual_evidence`) implements `WS_RP_IA_Engagement__001b`: the deeplink-shape
  and POST-retrieval assertions pass on production (probed 14/10/2026: `201`
  with `deeplink: eu-eaap://?client_id=...`), and the engagement-screenshot
  assertion fails on the reference Wallet because it registers no `eu-eaap://`
  handler (EUDI_required; RI-WALLET-026). `WS_RP_IA_ProtocolFlow__002d` rides
  `dcql-protocol-messages` and asserts
  `oid4vp.request_uri_retrieval{method: post}` before `fcaf.not_applicable`
  with 011's reason (the suite's default `haip-vp://` scheme; ER3.3 stays
  unassertable because Capture records no requested target).
- Request-object delivery (Metadata 135/107): the new
  `metadata-request-object-delivery` scenario moves both off the shared
  `metadata-request-controls` session. 135 sets
  `request_behavior.request_object_encryption: none` (probe: `201`,
  `vp_request_object_encryption_skipped`, a plain JWS with
  `raw.authorization_request_jwe` absent) and
  `oid4vp.unencrypted_request_object_rejected` now requires that member absent
  before accepting the JWS, because Capture records the inner signed JWT in
  `raw.authorization_request_jwt` even when it served a JWE (a control session
  kept a 4-dot Nested JWT in `authorization_request_jwe`); its verdict stays
  `not_applicable` (the Wallet publishes no jwks). 107 gets its own
  `create-absent-client-metadata` session (`request_uri_method: post`,
  `client_metadata: null`, `response_mode: direct_post`); the
  `client_metadata`-absence assertion now runs on the delivered Request Object
  and `require_response_parameter` is dropped for the unencrypted form; it is
  expected to fail on the reference Wallet (RI-WALLET-008: plain `direct_post`
  refused).
- CredentialFormats 034: `mdoc.element_equals{namespace, element, value}` and a
  second same-doctype mdoc PID (`fixture_id: pid_person_b`, `given_name
  Giulia`) in `dcql-credential-formats`, so the `values: [Mario]` constraint
  selects `pid_default` instead of passing on either credential; verified by
  production issuance and verifier probes and by the generator. A conforming
  Wallet presents `pid_default` and passes; one that ignores the constraint or
  presents Giulia fails (Wallet finding, not a blocker).
- ProtocolMessages 017: `dcql.response_satisfies_constraints` gained
  `not_applicable_when_wallet_supports_transaction_data` on its
  transaction_data error modes; when the capture proves the Wallet processed
  the transaction_data it was sent (`checks.transaction_data_verified: true`,
  or `transaction_data_hashes` in the Wallet's Authorization Response) the
  assertion reports `not_applicable`, because the source's profile
  applicability is "Wallet does not support transaction_data"; otherwise the
  `invalid_transaction_data` requirement decides. The gate applies only to 017:
  158/159 carry `Profile applicability: None` and keep the plain requirement,
  018 keeps its static `not_applicable`, and the param is refused
  (`StatusError`) on every other mode.
- ProtocolMessages 145/146: `fcaf.skipped` -> `fcaf.not_applicable`. Their
  preconditions are Wallet state (trusted metadata already stored for the
  Verifier A; a trusted registry in which Verifier A is pre-registered) that
  the reference Wallet does not hold for the Capture verifier, so the
  `invalid_client` expectation has no subject; each test also asserts the
  delivered Request Object carries `client_metadata` at top level, exposed by
  its scenario as the new `request_object` output
  (`raw.authorization_request_jwt`).

No emulator run backed this pass - the constructions were proven by live
production Capture probes, the scoped Go suites and the generator; the
reference-Wallet verdicts above (001b fail, 107 fail, 135/145/146
not_applicable, 017 pass, 034 contingent) remain projections that still need a
fresh device run.

## Complete pipeline review and harness fixes, 15/10/2026

Complete run `fcaf_assessment_7emdx9outp.json` produced 419 pass, 117 fail,
57 skipped and 24 not applicable outcomes. Review of every failure found two
Credimi defects and no Capture blocker:

- `WS_RP_SH_Encoding_TextualEncoding__011` already passes its protocol assertion
  (the Wallet retained only the valid degree entry), but the shared
  `fcaf-engagement-haip-vp` action failed before its terminal screenshot after
  Share. Its second-PIN and success-state waits are now optional, View details
  is conditional, and the terminal screenshot is always attempted.
- `WS_RP_SM_RpIntegrity__003` correctly reports `fcaf.not_applicable` because
  EUDI_forbidden unsigned DC API requests must not be processed; its additional
  screenshot assertion made that result fail even though no Wallet can be
  invoked. The visual evidence binding and assertion are removed.
- `fcaf-engagement-eu-eaap` now tolerates a delayed or absent PIN control inside
  both conditional unlock paths, so `WS_RP_IA_Engagement__001b` always reaches
  its terminal screenshot. The run still proves its Wallet failure from no
  `vp_request_retrieved` event.

The remaining failures were first classified as reference-Wallet behavior;
the second review below moves 033 and 071 to test defects. RI-WALLET-027 and
028 record processing of an HTTP-500 Request-URI body and acceptance of a
signed Request Object without `request_uri`; RI-WALLET-026 is now confirmed by
the run rather than a projection.

## Single-use credentials spent by possession proofs, 15/10/2026

A second review of `fcaf_assessment_7emdx9outp.json` found that the reference
Wallet's single-use credential instances (item 2 at the top of this file) were
spent by the scenarios' own possession proofs:

- `WS_RP_IA_MainInteraction__033` failed on a test defect, not on the Wallet:
  its `multiple: true` inventory query returned and spent all eight fixtures
  (screenshot 08:43, eight PIDs shared), so the combined query one minute later
  met an empty Wallet and correctly answered "The requested document is not
  available". The numeric axis passed vacuously the same way. The withdrawn
  RI-WALLET-027 had recorded this as a Wallet finding.
- `WS_RP_MS_ProtocolMessages__071` failed because its scenario issued only
  `pid_person_b` and relied on an injected `pid_default` the generator no longer
  emits; the Wallet correctly returned its single PID.
- `WS_RP_IA_MainInteraction__040`, `__041` and `WS_RP_MS_ProtocolMessages__070`
  passed vacuously: two probe presentations spent both PIDs, so the multiple
  queries ran with one freshly injected PID.

Possession is now proven without presenting: the new `oid4vci.fixtures_stored`
validator requires, for each named `fixture_id`, an issuer session at
`credential_issued` (the Wallet fetched the credential) paired with the
issuance step's `credential-added` screenshot, which
`getcredential-generic-credential-without-authentication` takes only after
`assertVisible: "View details"` on the Wallet's document-added screen (the
Wallet stored it). A Wallet that fetches a credential and then discards it
fails the issuance step, stores no screenshot, and fails the precondition
assertion instead of passing the test vacuously.
`oid4vp.distinct_presentations` is removed with its last callers. 071 issues
both identities itself; the multiple-credentials scenario issues both
identities again before the `multiple: false` query, because the
omitted-`multiple` query spends one. `cmd/fcaf-pipeline-gen` now models a
Share of a `multiple: true` query as spending every instance of its format
(`TestMultipleTruePresentationSpendsEveryHeldInstance`); no other scenario's
injections changed. The aggregate is 1874 steps / 617 tests / 224 outputs.

Evidence gaps closed in the same change, without weakening any assertion:
`fcaf-engagement-haip-vp` still fails unless the presentation completes (Share
present and the success screen reached), so its screenshots reach a test's
visual evidence only for a completed presentation; it now stores
`fcaf-engagement-haip-vp-request` before looking for Share, so a refusal
screen is kept on the pipeline result for review. The second PIN and View
details stay optional. `fcaf-dc-api-present` likewise stores `dc-api-page` and
`dc-api-after-present` before its success-only assertions, so an unsigned or
multisigned DC API failure is no longer evidenced only by absence
(RI-WALLET-018).

## One shared baseline PID presentation, 15/10/2026

Fifteen scenarios sent the identical baseline request (haip-vp, by-reference
Request Object retrieved with POST, direct_post.jwt, SD-JWT PID `given_name`;
only the nonce label differed), each with its own wallet reset, injected PID
and `fcaf-exercise-wallet-generic` presentation. They now share
`scenarios/fcaf-wallet-solution-relying-party-dcql-baseline.yaml`, whose source
`pipeline.dcql.baseline` exposes the session and every value the 66 rebound
tests read (`session`, `visual_evidence`, `vp_token`, `wallet_response`,
`request_object`, `request_uri_payload`, `session_checks`,
`signed_request_object`, `client_id_evidence`, `wallet_nonce_evidence`, and the
pipeline's own Request URI probe as `request_uri_response` /
`probe_request_object`). No test pins a nonce label, so the evidence is the same
whichever copy produced it.

Ten scenarios were only the baseline and are deleted (cryptography,
device-binding, encoding, interaction-engagement, interaction-protocol-flow,
interaction-supportive, issuer-integrity, metadata, presentation,
request-uri-post). Five keep their other sessions and lose only the baseline
part (credential-formats, interaction-metadata, main-interaction,
protocol-messages, rp-integrity). Metadata 108 and 141, owned only by the
deleted metadata scenario but reading other evidence, move to the scenarios
that produce it (request-object-by-value, credential-formats). Response
encryption per-request keys and the invalid-nonce session keep their own
sessions: their request deliberately differs (two sessions, a malformed nonce).

The complete aggregate drops from 1874 to 1794 steps (826 to 789 wallet steps,
617 tests unchanged, 213 outputs); the happy flow is 173 steps / 308 tests / 32
outputs, having gained the baseline tests of the deleted scenarios.

## Injected PID issuances run inside their presentation, 15/10/2026

Each PID the generator injects for a presentation used to be its own
`mobile-automation` step (child workflow, Maestro run, recording) before the
presentation. The issuer session stays an `http-request` step, but the wallet
action that accepts its offer is now one of the presentation's
`with.before_actions`; the pipeline setup hook prepends it to the
presentation's flow as a `runFlow` block (see AGENTS.md, pipeline contract).

- A failed injected issuance now fails the presentation step. Before, the
  presentation still ran on a wallet without the PID it needed, and a refusal
  or no-match screen from that empty wallet could pass as evidence.
- Before actions' screenshots are dropped, so the issuance's `credential-added`
  screenshot no longer reaches the presentation's `visual_evidence`, where it
  would pad `evidence.minimum_items` / `evidence.non_empty`. Injected issuances
  were never possession evidence (`oid4vci.fixtures_stored` reads
  scenario-authored issuances only); the issuance's `assertVisible: "View
  details"` still has to pass.
- Presentations driving another app (the five DC API flows run in Chrome) keep
  their injected issuance as a separate step: a before action must drive the
  step's own `appId`.

The complete aggregate drops from 1794 to 1528 steps (789 to 523 wallet steps:
266 issuances moved into their presentations, at most 7 in one step); the happy
flow drops from 173 to 154 steps (19 moved). Tests and outputs are unchanged.

## Scenario wallet resets run inside the first wallet step, 15/10/2026

The `fcaf-reset-and-onboard` reset that isolates each scenario is no longer a
`<scenario>-reset-wallet` step: it is the first before action of the
scenario's first wallet step, ahead of that step's injected issuances. For the
five DC API scenarios, whose first wallet step runs in Chrome, it is the first
before action of the separate injected issuance instead. The pipeline's first
step, `onboard-reference-wallet`, stays a step: it installs the wallet version.

- The reset still clears the wallet and onboards it before anything in the
  scenario touches the wallet; it now runs after the scenario's first
  server-side steps (2.3 on average), which the wallet does not see.
- A failed reset fails the scenario's first wallet step. Before, the scenario
  went on with the previous scenario's credentials in the wallet, which could
  falsify its tests (the reason grouping scenarios was rejected).
- The reset's `fcaf-reset-and-onboard` screenshot is dropped with the other
  before-action screenshots; no test or validator reads it.

The complete aggregate drops from 1528 to 1345 steps (523 to 340 wallet steps,
all 183 scenario resets folded, at most 8 before actions in one step); the
happy flow drops from 154 to 141 steps (13 folded). Tests and outputs are
unchanged.

## `actions` replaces `before_actions`, 16/10/2026

`with.before_actions` (extra stored actions run before the step's own action,
their screenshots dropped) is removed. A step now either runs one action
(`action_id` / `action_code`) or lists `with.actions: [{ id | code,
parameters? }]`, all equal, run in order in one Maestro flow, every action
keeping its screenshots (contract in AGENTS.md). The generator's combined steps
list the reset, the injected issuances and the step's own action, which moves
into the last entry with its parameters; the 24 scenario-authored inline
flows become `code` entries.

Keeping every screenshot would have padded the 285 count-based checks
(`evidence.non_empty`, `evidence.minimum_items`) that read a combined step's
screenshots, so the extra actions take none:

- `fcaf-reset-and-onboard` no longer takes `fcaf-reset-and-onboard`, which
  nothing read.
- Injected PIDs use the new stored action `fcaf-issue-pid`, the issuance flow
  of `getcredential-generic-credential-without-authentication` without its
  final `credential-added` screenshot. Scenario-authored issuances keep the
  generic action: their `credential-added` screenshot is possession evidence
  (`oid4vci.fixtures_stored`, MainInteraction 033/040/041, ProtocolMessages
  070/071) and appears in the PDF report. The two flows must keep the same
  commands. `credimi fcaf sync` imports the new action from the manifest.

A combined step's screenshots are therefore its own action's only, as before.
Step and test counts are unchanged (complete 1345 steps / 340 wallet steps,
happy flow 141 / 43).

## EUDI_forbidden sources report only not_applicable, 21/10/2026

Maintainer decision (`.agents/HITL.md`, 2026-10-21), superseding the
14/10/2026 rule that kept request-shape and visual-evidence assertions and
covered only sources that expect the Wallet to accept the forbidden feature.
All eleven sources whose relevancy reads `EUDI_generic | EUDI_forbidden` now
carry one `fcaf.not_applicable` assertion and nothing else:
`WS_RP_IA_MainInteraction__060`, `WS_RP_IA_Metadata__014`,
`WS_RP_MS_Metadata__110`, `112`, `113`, `WS_RP_MS_ProtocolMessages__020`,
`038`, `040`, `WS_RP_SM_RpIntegrity__002`, `003`,
`WS_RP_UC_Presentation__003`.

- New scenario `fcaf-wallet-solution-relying-party-eudi-forbidden.yaml` owns
  them. It has only the `fcaf-validation` step, and its one evidence source,
  `pipeline.eudi-forbidden`, is the literal output `relevancy:
  EUDI_forbidden`: no Verifier session and no Wallet step serves these tests.
  The activity passes a literal leaf through unchanged, and it adds no
  `evidence_index` entry.
- They left `dcql-baseline` (014, 112, 113, 020, UC 003),
  `response-uri-controls` (060), `client-id-prefix-controls` (110),
  `plain-redirect-uri` (038, 040), `dc-api-invalid-signature` (002) and
  `dc-api-unsigned` (003). Every Wallet step of those scenarios is shared with
  other tests, so none was removed; only the outputs read by these tests alone
  were dropped (`signed_redirect_uri_request_object`,
  `signed_redirect_uri_delivered_request`, plain-redirect-uri
  `authorization_request`).
- Behaviour change: 014 and 113 were `skipped` (Capture has no
  openid_federation), and 110 and 002 asserted a rejection, which RI-WALLET-002
  recorded as failing for 110. 110, 113 and 002 expect the Wallet to reject;
  that is no longer assessed. 113 also left the openid_federation entry of
  `ASSERTION_REVIEW_BACKLOG.md`, and 110 the RI-WALLET-002 test list.

Verified through the engine on the regenerated complete pipeline with every
step output unresolved (no step ran): all eleven report `not_applicable` with
their reason, one assertion and one evidence item each.

`make fcaf-generate`: complete 1345 steps / 340 wallet steps / 617 test IDs /
214 pipeline outputs (one more, the literal source); happy flow 141 steps /
43 wallet steps / 303 test IDs (the five that `dcql-baseline` owned left it,
since the new scenario is not a happy-flow scenario); demo unchanged.
`webapp/src/lib/fcaf/tests.generated.ts` still names the old sources; it was
already stale and no repository generator writes it.

## Capture controls of 22/10/2026: twenty blocked tests implemented, IssuerIntegrity 012 still skipped

22/10/2026. Upstream Capture `faf1938` (local reference resynced) unblocked
21 tests. The production deployment was probed for every
new control before any scenario was written:

| Control | Probe result |
| --- | --- |
| `client_id_scheme: verifier_attestation` (default) | `201`; served Request Object header carries `jwt` (`typ verifier-attestation+jwt`, `iss .../openid4vp/verifier-attestation-issuer`, `sub` = the production hostname, `cnf.jwk`, no `redirect_uris`); Request Object verifies against `cnf.jwk`, attestation against `/openid4vp/verifier-attestation-issuer/jwks.json`; same with POST + `wallet_nonce` retrieval |
| `verifier_attestation.subject` / `.issuer` | `201`; only `sub` / only `iss` changed, both signatures valid |
| `verifier_attestation.redirect_uris: ["{{response_uri}}"]` / foreign URI | `201`; claim equals the session's `response_uri` / holds only the foreign URI |
| `verifier_attestation.signature: corrupt` | `201`; attestation signature fails, Request Object still valid against `cnf` |
| `request_behavior.signing_key: unrelated` (with verifier_attestation) | `201`; Request Object fails against `cnf`, attestation valid |
| `request_mutation.request_object_header.unset: ["/jwt"]` | `201`; header is `{alg, typ}` only |
| `request_mutation.request_object.set: {"/client_name": …}` | `201`; `client_name` top level, absent from `client_metadata`, both signatures valid |
| `x509_san_dns` | still `500` (no SAN-DNS names) |
| `certificate_chain: with_trust_anchor` | `201`; `x5c` = [`CN=Fake Verifier`, self-signed CA `CN=PID Issuer CA 02`], the second issuing the first, signature valid, `x509_hash` Client Identifier unchanged |
| `raw.request_uri_http.target` | recorded for GET and POST: `/openid4vp/sessions/<id>/request`, no query |
| POST retrieval with `jwks` + `authorization_encryption_*` only | Nested JWT `ECDH-ES`/`A256GCM`; `vp_request_object_encrypted` with `alg_source`/`enc_source` `authorization_encryption` |
| `status_reference` `uri_*` (SD-JWT VC and mdoc) | all five `201`; issued via `eu-pid-jwt-proof-only` pre-authorized flow: `//tsl…`, `https://tsl.cre dimi.io/…`, `…%GG`, `…<token>\|1`, `""` (`malformed_uri` is `not a uri`) |
| `POST /sessions/{id}/status` | `409` before issuance, `400 status_list_not_enabled`, `400 unsupported_status`; after an mdoc issuance `200`, list bit set at once, served `Cache-Control: max-age=43200` |

Fixture document numbers (re-checked by issuance): `pid_default` 001,
`pid_person_b` 002, `pid_under_18` U18, `pid_expiry_2032` EXPIRY,
`pid_family_name_uppercase` CASE.

Implemented:

- A. New scenario `verifier-attestation` (`pipeline.rp-integrity.verifier-attestation`):
  one session per variant, haip-vp, POST retrieval, `direct_post.jwt`, plus the
  issuer JWKS. New validator `oid4vp.verifier_attestation_request` asserts the
  delivered shape (jwt header, `sub` vs Client Identifier, `iss`, Request Object
  signature vs `cnf.jwk`, attestation signature vs issuer JWKS, `redirect_uris`
  vs `response_uri`), every binding but the tested one valid. Positives (116,
  118, 120, 122, 123, 124, RpIntegrity 008) need `credentials_match`; negatives
  need `oid4vp.error_response_required` with the source's code
  (`invalid_request` 117/119/121/009, `invalid_client` 011/012). 123 also
  asserts `client_name` outside `client_metadata`; 124 runs
  `oid4vp.verifier_metadata_exclusive`. 120/121 compare `redirect_uris` with the
  `direct_post.jwt` `response_uri` (OpenID4VP 8.2; TEST-AUTHOR-FEEDBACK Issue
  24). RpIntegrity 010 untouched.
- B. MainInteraction 056 moved from the unbuildable `x509_san_dns` session of
  `response-uri-controls` (removed) to the redirect_uris_foreign session it
  shares with 121, with `request_rejected`, as its sibling 053. The old reason
  ("strict matching exists only for x509_san_dns") was wrong: 8.2 applies the
  prefix's redirect-URI rule, here the 5.9.3 exact match, to `response_uri`.
- C. RpIntegrity 025: `with_trust_anchor` session in `rp-integrity-certificate-chain`;
  `oid4vp.request_certificate_chain` gained shape `trust_anchor_included`
  (exactly two, linked, `x5c[1]` self-signed); outcome `request_rejected`.
- D. Metadata 089/099: five `uri_*` issuances and probes per format, plus the
  kept `malformed_uri` case. `pid_default` is avoided (the generator injects
  it); `uri_illegal_characters` reuses `pid_locality_diacritics` and `uri_empty`
  `pid_family_name_uppercase`, told apart by status shape.
  `oid4vp.malformed_status_credential_absent` recognises each `uri_*` shape by
  name with one RFC 3986 analysis; `malformed_uri` is now strict (illegal
  characters or a space anywhere, bad percent-encoding, no scheme or host).
- E. `oid4vp.request_uri_retrieval` gained `require_path_target` (target equals
  the `request_uri` path, no query or fragment): new 002b assertion, and 002d's
  retrieval assertion (still `not_applicable` overall).
- F. Metadata 134: new `oid4vp.encrypted_request_object_processed`; with
  published `jwks` it requires `authorization_encryption_*` lists, the
  `vp_request_object_encrypted` event (alg/enc advertised, sources in the
  message), a 5-part JWE and a presentation; without `jwks`, `not_applicable`.
- G. Not completed: IssuerIntegrity 012 stays `fcaf.skipped`. Revocation works,
  but the pipeline has no wait step to outlast the 12-hour max-age and every
  scenario resets the Wallet (maintainer choice, 22/10/2026). The backlog entry
  moved to the harness section.

Counts after `make fcaf-generate` (rebased on the EUDI_forbidden change above):
complete 1452 steps (was 1345), 369 wallet steps (was 340), 617 tests, 215
outputs (was 214); happy flow 141 steps / 43 wallet steps / 289 test IDs (was
303: the 13 verifier_attestation tests and 025 left the baseline) / 32 outputs.

Smoke: the touched scenarios were replayed from their YAML against production,
driven by a scripted wallet (POST retrieval, SD-JWT PID issued on
`eu-pid-jwt-proof-only`, KB-JWT, `ECDH-ES` JWE response), and their resolved
outputs were evaluated through `catalog.Load` + `engine.ExecuteCatalog`. A
conforming wallet passes all twenty; a tolerant one fails every negative on the
outcome while the request-shape assertions still pass; a wallet holding the
`uri_space_in_host`/`uri_illegal_characters` tokens fails 089 on exactly those
probes; 134 passes with `jwks` and is `not_applicable` without. 002b failed
only its presentation assertion, because the scripted wallet cannot answer the
scenario's mdoc query. No reference-Wallet device run backs any verdict.

Residual risk: the positives also need the Wallet to trust the fixture
attestation issuer (only 120-122 state it); a Wallet that refuses the
`verifier_attestation` prefix itself with the right error code passes the
negatives, and 056 passes on a discontinuation, without proving the tested
check (RI-WALLET-029). 002b has no `implementation-inventory.csv` row.

## IssuerIntegrity 012 implemented after the 120 s status list window, 22/10/2026

The maintainer redeployed the Status List service with a 120 s window. A probe
of a fresh mdoc reference confirmed, for the JWT and CWT forms alike: `exp =
iat + 120`, `ttl: 120`, `Cache-Control: max-age=120`, a token re-signed on
every fetch, an `ETag` that changes with content and `exp`, and the revoked
bit visible on the first fetch after revocation.

New scenario `revoked-mdoc` (`pipeline.issuer-integrity.revoked-mdoc`) owns
`WS_RP_SM_IssuerIntegrity__012`, which leaves the baseline: issue a PID mdoc on
`eu-pid-device-bound` with `status_list_enabled: true` and `pid_person_b`,
accept it with the generic issuance action (possession: issuer session at
`credential_issued` plus `credential-added`), `POST /sessions/{id}/status
{"status": "revoked"}`, wait 240 s in an inline Maestro step (an optional
`extendedWaitUntil` on text that never appears), then request the mdoc with a
query pinning `document_number` `CREDIMI-DEMO-002` through
`fcaf-expect-no-matching-document`. The Request Object is created after the
wait, so its 300 s lifetime is not spent waiting.

Two validators with unit tests: `oid4vci.revocation_precedes_request` blocks
the test unless every reference was revoked (`ok`, `status: 1`) and the Wallet
retrieved the request at least `min_delay_seconds` (180: the 120 s window plus
60 s skew) after the revocation; `oid4vp.wallet_error_conceals_reason`
requires an error, no `vp_token`, and none of the listed terms (`revoked`,
`revocation`, `status list`, …) in `error`, `error_description` or
`error_uri`. A discontinuation fails: the source asks for an error.

Production smoke with a scripted wallet (the jwt-proof mdoc configuration in
place of the key-attestation one, a synthetic screenshot URL): after the real
245 s wait, an `access_denied` error passes, an error whose description says
"revoked" fails, and a request retrieved right after the revocation is
blocked. No reference-Wallet run.

Counts: complete 1460 steps / 372 wallet steps / 617 tests / 216 outputs;
happy flow 141 / 43 / 288 test IDs / 32 outputs.

## Wallet solution attestation provider suite, first 18 tests, 22/10/2026

Second FCAF suite, `wallet_solution/attestation_provider` (Wallet to an
OpenID4VCI Attestation Provider), sources vendored from upstream `submitted`
`0ed4ab11` under `config_templates/fcaf_sources/wallet_solution/attestation_provider/`.
Branch `feat/fcaf_ap`.

### Suite plumbing

- `cmd/fcaf-pipeline-gen` generates every suite in `generatedSuites`
  (`-suite <sut>/<role>` for one, `-root` for the templates dir). Paths, the
  pipeline name, the scenario step prefix (`fcaf-<suite slug>-` stripped) and
  the validation step `suite` derive from the suite. Demo and happy-flow
  pipelines stay relying-party only. The three relying-party pipelines
  regenerate byte-identical.
- `fcaf-validation` loads its catalog from `config_templates/fcaf/<suite>`
  (default relying party) and refuses a `suite` that is not `<sut>/<role>`.
- `credimi fcaf run|sync --suite` (Makefile `FCAF_SUITE`) picks the pipelines
  dir; `--dir` still overrides.
- Report PDF/JSON: catalog, source Markdown and FCAF source links follow the
  report's `suite`; `WS_AP_*` IDs group by area like `WS_RP_*` (Go and webapp).
- Conformance catalog: the AP pack maps to `openid4vci` / `wallet`.
- Webapp pipeline editor: the FCAF picker offers only the tests of the step's
  `suite`, and `pipeline_outputs` defaults come from that suite's aggregate
  (`FCAF.PIPELINE_OUTPUTS_BY_SUITE`).

### Scenario and tests

`scenarios/fcaf-wallet-solution-attestation-provider-authorization-code-issuance.yaml`:
an authorization-code issuance from `eu-pid-device-bound`
(`urn:eu.europa.ec.eudi:pid:1.sd-jwt.key-attestation-required`, fixture
`pid_person_b`) through the stored `getcredential-generic-credential-without-authentication`,
then GETs of the session, the global request ledger, issuer and AS metadata,
then a `direct_post.jwt` presentation querying `family_name: Bianchi` through
`fcaf-engagement-haip-vp`. One source, `pipeline.ap.authorization-code-issuance`,
exposes `issuance_exchange` ({capture_session, request_ledger,
issuer_metadata, authorization_server_metadata}), `credential_request`,
`proof_headers`, `issued_credential_presentation` and
`issuance_visual_evidence`.

New validators (`pkg/fcaf/validators/oid4vci_issuance.go`, `json_shape.go`):

- `oid4vci.wallet_request`: requests located by path suffix (never by index,
  Capture's chained `/authorization-servers/` excluded), checked for method,
  host/port/path/query of a metadata endpoint, https, no query, media type and
  required/absent parameters (redaction markers count by `present`). With
  `ledger_fallback` it attributes a request the session lacks from the global
  ledger: same issuer configuration, no other session, between the session's
  PAR and its next request, narrowed by the PAR `state`; ambiguity is
  inconclusive.
- `oid4vci.par_scope_supported`, `oid4vci.credential_configuration_scope_requested`.
- `oid4vci.proof_jwt_header`: `jwt` proof headers from `raw.proof_headers`;
  no header recorded is inconclusive (Capture writes them only after Credo
  accepted the proof), attestation proofs only is not applicable.
- `oid4vci.issued_credential_presented`: issuance `credential_issued`, Verifier
  `presentation_validated`, and a presented SD-JWT VC from the issuance issuer
  whose `cnf.jwk` is the holder key Capture verified at issuance.
- `json.field_type`, `json.object_exactly_one_member`.

The authorization-code flow opens the Authorization Request in Chrome. A
Chrome whose state was cleared (`pm clear com.android.chrome`) shows its
first-run `Make Chrome your own` screen there; the auto-approved redirect back
to the Wallet only lands once `Stay signed out` is tapped, so the unchanged
issuance action fails its `View details` assertion. The shared issuance
actions are deliberately left as they are: the device must have completed
Chrome's first run before an authorization-code issuance, and runs must not
clear Chrome state (the first production run below failed exactly this way).

### Reference wallet 2026.09.42 verdicts

Run from a reset wallet on `emulator-5554`, driving the generated aggregate
with Maestro and evaluating its validation step with the FCAF engine: twice
against `beta-capture-wallet.credimi.io` (issuance sessions `142006ab-…`,
`2c6c9d8c-…`) and once against production Capture, the
scenario's own target (issuance `45bd67f6-…`, presentation `4b95669a-…`),
after Chrome's first run was completed once on the device. Same verdicts on
all three:

- pass: Supportive 010a, MainInteraction 010a, 010b, 030a, 031a,
  ProtocolMessages 034a, 039a, 040a, 040b, 050a–050e.
- not applicable: ProtocolMessages 052a, 052b, 052c, DeviceBinding 010b. The
  wallet sends `proofs.attestation` only (`typ: key-attestation+jwt`,
  `ES256`), never a `jwt` proof, so the sources' profile applicability (a
  key attestation conveyed in a `jwt` proof) excludes it.

The wallet does run the authorization-code flow with PAR (form-encoded, PKCE
S256, `issuer_state`, `state`, DPoP), sends `OAuth-Client-Attestation` and
`-PoP` headers on PAR and token, and proves key possession with a key
attestation (`checks.key_attestation_verified: true`). Capture's
`checks.wallet_attestation_present` stays `false` despite the headers, so it is
not evidence of client attestation.

### Residual risks

- The Authorization Request is attributed from the global ledger, not tied by
  Capture: heavy concurrent traffic on the same issuer configuration within a
  few seconds can make it ambiguous, or evict the PAR's time from the
  1000-entry ledger; both are inconclusive. The stored FCAF report also copies the whole ledger,
  including other callers' redacted requests and forwarded IPs. A Capture
  change tying `/authorize` to the session by `request_uri` would remove both.
- 052a–052c and 010b cannot pass on any wallet against Capture today unless it
  chooses `jwt` proofs: `eu-pid-device-bound` advertises both proof types and
  `eu-pid-jwt-proof-only` advertises `jwt` without key attestation. An issuer
  configuration advertising only `jwt` with `key_attestations_required` would
  let the four tests exercise a wallet that supports both.
- 050a's precondition (no `credential_identifiers` in the Token Response) is
  not observed: Capture records no response bodies. It holds because Credo
  never returns them.
- Metadata is fetched as JSON; the wallet fetched signed issuer metadata
  (`application/jwt`). Same content, different representation.
- No Credimi pipeline run yet (local Maestro driver only), and
  `implementation-inventory.xlsx` is not regenerated.

### Next candidates

SUPERSEDED 26/10/2026: all 59 tests are implemented; see the next section.
The classification below is kept as the 22/10/2026 record.

- Offer-scheme engagement: IA_Engagement_007a, 007b, ProtocolMessages 033a,
  033c_UF need the offer deeplink rewritten to `eu-eaa-offer://` or
  `haip-vci://`.
- Possibly buildable now from header presence: ProtocolMessages 035a and 036a
  (one `OAuth-Client-Attestation` / `-PoP` header on the PAR). The ledger keeps
  one redacted value per header name, so a duplicated header is not observable.
- Needs unredacted client attestation evidence: ProtocolMessages 035b, 036b,
  037a–037c, 038a, DeviceBinding 001a, 001b, 002a, 002b, 003a, 003b.
- Needs unredacted proof evidence (and, for the `jwt` ones, a wallet sending
  `jwt` proofs): ProtocolMessages 051a–051c, 053a–053d, DeviceBinding 010a,
  010c, 011a, 011b, 012a, 013a; ProtocolMessages 039b and MainInteraction 010c
  need the `request_uri` value.
- Needs issuer response scenarios: Supportive 011a, 011b_UF, MainInteraction
  031b_UF.
- Needs a malformed Credential Offer by value (`credential_issuer` omitted):
  ProtocolMessages 033b_UF, alongside the 033 offer rewrite above.
- Needs JAR in PAR: ProtocolMessages 034b–034d.
- Not yet classified: MainInteraction 030b.

## Wallet solution attestation provider suite, all 59 tests, 26/10/2026

Branch `feat/fcaf_ap`, uncommitted on top of `eeec8673`. Sources unchanged
(upstream `submitted` still `0ed4ab11`); the shared families are now vendored
under `config_templates/fcaf_sources/shared/` from the same commit.

### Capture contract

- `pkg/fcaf/CAPTURE_WALLET_API.md` resynced from upstream master `759bab5`
  (FCAF ws_ap evidence, `evidence_mode`, `offer_scheme`, `offer_mutation`,
  `issuance_response_scenario`, `GET /sessions/{id}/requests`,
  `/ui/sessions/{id}/engage`). Superseded Credimi notes are marked, the
  26/10/2026 production observations and four new limitations are recorded.
- Production serves the contract, beta none of it, so every ws_ap scenario
  targets production (user decision, `.agents/HITL.md`).
- Capture now attributes the browser `/authorize` by `request_uri`, so the
  global-ledger attribution (`ledger_fallback`, `request_ledger`) is removed.

### Scenarios (each test owned once)

- A `authorization-code-issuance` (52 tests): one `full` issuance
  (`pid_person_b`), the session GET, both metadata, and a `direct_post.jwt`
  presentation for 031a.
- B `offer-scheme-engagement` (007a, 007b): `haip-vci://` and
  `eu-eaa-offer://` offers engaged from `/ui/sessions/{id}/engage` with the new
  stored action `fcaf-engage-credential-offer` (imports manifest + README).
- C `credential-offer-by-value` (033a, 033b_UF, 033c_UF): `eu-eaa-offer://`,
  valid offer and `offer_mutation` unsetting `/credential_issuer` or
  `/credential_configuration_ids`.
- D `par-response-without-request-uri` (011b_UF) and E
  `credential-request-denied` (031b_UF), each with a 20 s inline observation
  wait before the requests are read; E probes for the denied `pid_person_b`
  (family_name Bianchi) after the generator injects another PID.

### Validators

New, with unit tests (`ws_ap_validators_test.go`, synthetic keys and
certificates only): `select` resolution (`capture_select.go`, request by path
suffix ordered by `at`, `raw_headers[Name]`, `absent` status for
applicability, redaction is inconclusive), `shared.json` (bytes),
`shared.jwt_jws`, `shared.jwt_jwe`, `jose.member`, `jose.signature_algorithm`,
`jose.signature_valid` (x5c, the attestation's `cnf.jwk`, the key
attestation's `attested_keys[0]`), `http.header_count`, `json.value_shape`,
`uri.syntax`, `oid4vci.request_values_equal`, `oid4vci.issuer_response`
(scenario setup, blocked on mismatch), `oid4vci.nonce_from_nonce_endpoint`,
`oid4vci.no_request_after`, `oid4vci.offer_engagement`,
`oid4vci.credential_request_body`. The generic `json.field_presence`,
`json.field_required`, `json.field_type` and `json.object_exactly_one_member`
accept `select`. `oid4vci.proof_jwt_header` (read `raw.proof_headers`,
written only after Credo accepts) is removed. A missing request or Credential
Request after an issuer error status is blocked, naming the rejected request.
Applicability: 034b–d need a PAR `request`; 051–053 and DB_010–012 a `jwt`
proof (DB_011a/b one carrying `key_attestation`); DB_013a an `attestation`
proof; otherwise not applicable.

### Reference wallet 2026.09.42 verdicts (production, 26/10/2026)

Generated aggregate interpreted step by step on `emulator-5554` (Pixel_7),
Maestro for every Wallet step (all green), the FCAF engine on the resolved
`pipeline_outputs`: 34 pass, 20 not applicable, 4 blocked, 1 fail.

- pass: 007a; Supportive 010a, 011a, 011b_UF; MainInteraction 010a–010c,
  030a, 031a; ProtocolMessages 034a, 035a, 035b, 036a, 036b, 037a–037c, 038a,
  039a, 039b, 040a, 040b, 050a–050e; DeviceBinding 001a, 001b, 002a, 002b,
  003a, 003b, 013a.
- fail: 007b, the Wallet registers no `eu-eaa-offer` handler
  (`REFERENCE-WALLET-ISSUES.md` RI-WALLET-030).
- blocked: 033a, 033b_UF, 033c_UF (Wallet not invoked through
  `eu-eaa-offer://`, their precondition); 031b_UF (Capture encrypts the
  scenario's error response for a Wallet that asks for response encryption,
  MOCK-ISSUER-001; the Wallet otherwise stopped and stored nothing).
- not applicable: 030b (encrypted Credential Request, source TODO); 034b–034d
  (no JAR); 051a–c, 052a–c, 053a–d, DeviceBinding 010a–c, 011a, 011b, 012a
  (attestation proofs only).

The Wallet uses PAR (form-encoded, PKCE S256, `issuer_state`, `state`, DPoP),
client attestation (`OAuth-Client-Attestation` and `-PoP`, ES256, x5c-signed
WIA, PoP signed with its `cnf.jwk`) on PAR and token, no JAR, and
`proofs.attestation` (key attestation with `x5c`, nonce from the Nonce
Endpoint), never `jwt` proofs. It encrypts its Credential Request
(`application/jwt`) and asks for response encryption.

Branches the Wallet does not reach were run on real production captures from
scripted clients: a JAR PAR (034b–034d pass; every later test blocked with
Credo's `400`), and a full flow with a `jwt` proof carrying a self-signed key
attestation (051–053, DB_010a–c, 011a/b, 012a, 030b and 050a–e pass;
Credo rejects the proof, which Capture records first).

### Residual risks

- 033b_UF and 011b_UF report inconclusive when a forbidden path matches an
  unattributed request, which may be another client's (HITL entry, decision
  (b) of 27/10/2026); a Wallet that does send it is never failed there.
- "Blocked after any issuer error" can hide a Wallet-caused `4xx` behind
  blocked (HITL entry); the message names the rejected request.
- The offer-by-value tests stay blocked on any Wallet without
  `eu-eaa-offer://` (HITL entry on using a registered scheme).
- The engagement flow recognises the reference Wallet's screens and Chrome
  154's `Do you trust this site with your data?` prompt by text.
- The stored FCAF report now holds full-mode evidence: Client Attestations,
  PoPs, proofs and key attestations in clear (tokens, codes and credentials
  stay redacted), plus other callers' unattributed requests for B, C, D, E.
- No Credimi-hosted pipeline run: `fcaf-engage-credential-offer` must be
  imported as a `wallet_actions` record first; `implementation-inventory.xlsx`
  is not regenerated.
- `TestCESRValidate_Execute` (`pkg/workflowengine/activities`) fails locally on
  the downloaded latest `et-tu-cesr` error text; unrelated to FCAF.

### Next steps

1. Import `fcaf-engage-credential-offer` on credimi.io and run the aggregate
   there.
2. Report MOCK-ISSUER-001 to credimi-capture-wallet (no encryption for error
   statuses) and decide the three open HITL entries.
3. A Capture configuration advertising only `jwt` proofs with key attestation,
   and Credo support for key-attestation-only `jwt` proofs and JAR, would let
   a Wallet reach the issuance tests those branches now block.

## Attestation provider suite, first credimi.io run, 27/10/2026

`fcaf_assessment_65gn920s2j.json` (pipeline result `cvuoohne8op6122`): 35 pass,
1 fail (007b), 3 blocked (033a, 033b_UF, 033c_UF), 20 not applicable, the
verdicts of the 26/10/2026 emulator run except 031b_UF, which now passes:
Capture delivers the scenario's `400` as `application/json` to a Wallet that
asks for response encryption (MOCK-ISSUER-001 resolved).

Defects found and fixed:

- Report: `buildTestOutcome` turned blocked and inconclusive tests into
  `failed` in `executed_tests` and `outcome`, so the presentation filters,
  webapp and PDF showed 4 failed against a summary of 1 fail and 3 blocked.
  They now keep `blocked` / `inconclusive`; error stays `failed`.
- No step failed although the Wallet was never invoked through
  `eu-eaa-offer://`. `fcaf-engage-credential-offer` now fails after its
  `wallet-not-invoked` screenshot. To keep that evidence, the mobile workflow
  returns a failed flow's screenshots as `flow_output.maestro_screenshot_urls`
  in the failure's `Details.output` (no longer `Details.maestro_screenshot_urls`),
  and a failed task-workflow step stores its failure's `Details.output` as its
  outputs (`failedTaskWorkflowOutput`; `pipelinehistory` mirrors it),
  so `${{ <step>.outputs.flow_output.maestro_screenshot_urls | optional }}`
  still resolves for the failed step. The stored `wallet_actions` record on
  credimi.io must be updated from the import file.

Still open:

- The report's flat `evidence` map is keyed by name; three AP sources expose
  `issuance_exchange` and `issuance_visual_evidence`, so it keeps only one of
  each (031b_UF and 011b_UF evidence values are not in it; their per-test
  `executed_tests[].evidence` and the `evidence_index` hashes are correct).
- `presentation.deeplink` is the first deeplink of that map, the
  `eu-eaa-offer://` offer of the failed engagement, not the main issuance.
- 033a passes its step when the Wallet is invoked but fails the issuance; the
  action asserts only invocation.
- `WS_AP_IA_MainInteraction_030b` still needs an issuer without
  `credential_request_encryption`. The submitted baseline withdrew 034b–034d;
  JAR support is no longer a prerequisite for this suite.
- Capture now has `eu-pid-jwt-key-attestation`, which offers only `jwt` proofs
  with `key_attestations_required`. The dedicated
  `jwt-key-attestation-issuance` scenario owns 051–053 and DeviceBinding
  010–012 (16 tests); it awaits a real Wallet run.

## Wallet role contract, 24/11/2026

`config_templates/fcaf/fcaf-roles.yaml` is the wallet role contract: what each
wallet action of the scenarios must do for any wallet. The action author agent
writes other wallets' FCAF actions from it, and `cmd/fcaf-pipeline-gen` reads
credential use, issuance, absence probes and apps from it. The skill section
"Keep the wallet role contract in step" names when to update it;
`go test ./pkg/fcaf/walletroles/ ./cmd/fcaf-pipeline-gen/` checks it against the
reference flows, the generated pipelines and the tests.

## Submitted wallet suites (`f06b8dd`)

The active inventory is `implementation-inventory.csv`: 588 relying-party and
56 attestation-provider tests. The spreadsheet is the original import. The
33 previous definitions under each suite's `archive/` (30 RP, 3 AP) are for
reports only. `WS_RP_SM_IssuerIntegrity_002` checks the same SD-JWT disclosure
digests as the former `WS_RP_SM_SessionEncryption__013`.

Phase 3 aligned retained assertions with the submitted wording:

- `oid4vp.request_rejected` (new) judges a Capture verifier session: no
  `vp_token`, an optional allow-list of error codes, and optional
  `no_response` (not even an error) or `no_encrypted_response`. Silence after
  retrieval passes; a session the Wallet never engaged with is blocked.
  `ProtocolMessages__046`, `__051` and `RpIntegrity__013b_UF` now require no
  response at all. `__138`–`__149`, `__151`, `__158`, `__159` and
  `SessionEncryption__002/006/010` accept the listed error, an error without
  details, or discontinuation. `__136` and `__154`–`__157` still require the
  exact error, as the source does.
- `ProtocolMessages__151` requests `ldp_vc` (the submitted request) instead of
  mDoc. `__004` is bound to the by-reference scenario. `oid4vp.request_uri_retrieval`
  compares the retrieval target with the request_uri's path and query.
- SD-JWT checks: `sdjwt.kb_jwt_algorithm_not_none`, `sdjwt.key_binding_sd_hash`,
  `sdjwt.disclosure_json_arrays`, `sdjwt.disclosure_integrity` (honour `_sd_alg`).
- Removed the role `fcaf-exercise-http-error-redirect-response`: `MainInteraction__064`
  now denies consent, so it reads a second Capture session and belongs to no role fixture.
  The roles `fcaf-user-denied-consent` (budget 39) and `fcaf-exercise-wallet-redirect`
  (budget 28) changed hash, so wallets' saved actions for them show as out of date.

Known gaps after phase 3: `MainInteraction__046` stays skipped (no oversized
`default_credential_C` fixture); `066`/`125`/`126` are stricter than the source
because `fcaf-exercise-wallet-error` cannot record a silent discontinuation;
`SessionEncryption__007`/`008` cannot isolate a Wallet that supports one GCM length;
`AP MainInteraction_030b` blocks while Capture advertises `credential_request_encryption`;
`CredentialFormats__045a/b/d` still bind the single-claim scenario; the shared JSON
check of `045c` reads SHA-256 only.

Phase 4 added the 57 new mandatory (`EUDI_required`) cases of the submitted baseline
(32 attestation-provider, 25 relying-party; `WS_RP_SM_IssuerIntegrity_002` came with
phase 2), taking the suites to 88 and 613 definitions.

- Implemented with real assertions (21): AP `MainInteraction_030c` (blocks until an issuer
  sets `credential_request_encryption.encryption_required: true`; Capture advertises
  false), `_030d`, `DeviceBinding_010d`, `IssuerIntegrity_003a` and `_012`,
  `UC_Provisioning_001`, `MS_Metadata_009`; RP `ProtocolMessages_168`, `_172`, `_173`,
  `_176`, `_178` (DC API), `_185`, `_196`, `_197`, `_198`, `_220`, `_221`,
  `CredentialFormats_061`, `MS_Metadata_001`, `SM_IssuerIntegrity_001`.
  New validators: `oid4vci.credential_request_encryption`, `oid4vci.proof_alg_in_metadata`,
  `oid4vp.dc_api_expected_origins`, `oid4vp.request_object_member`,
  `sdjwt.issuer_header_value`, `sdjwt.issuer_signature_x5c`.
- Defined as `fcaf.skipped` (36), each naming what Capture would have to provide:
  - Issuing a defective SD-JWT VC (a mutation of the issued credential): AP
    `CredentialFormats_002a`-`002d`, `MS_Metadata_012`-`019` and `017a`,
    `IssuerIntegrity_001`, `002a`, `004`, `005`, `009`, `011` (an explicit `_sd_alg: sha-256`),
    `013`. `issuance_response_scenario` only replaces a response with a static body, which
    cannot carry a credential Capture signed.
  - Custom claims or claim sets in an issued credential: AP `MS_Metadata_086`, `108`,
    `UC_Provisioning_002`, `005`; RP `CredentialFormats_004`, `006`, `007`, `MS_Metadata_067`,
    `UC_Presentation_006`, `SM_PrivacyMechanisms_002` (also needs an `x5u` listener).
  - Issuer metadata without jwt/attestation proof types: AP `ProtocolFlow_010g_UF`.
  - Editing the signature headers of a multisigned DC API request (`signature_behavior_unsupported_for_multisigned`):
    RP `ProtocolMessages_179`, `180`, `182`.
  - An mdoc with `KeyAuthorizations` and a Wallet-supported transaction data type: RP `ProtocolMessages_183`.
  - A verdict on consent-screen text, not readable from screenshots: RP `SM_PrivacyMechanisms_001`.
- `ProtocolMessages_173` checks the refusal, not the error code: over the Digital Credentials
  API the page sees only a DOMException.

Regenerate saved pipelines before running them: old selections include retired
IDs. The unsigned DC API success flow is no longer a valid check. Its successor
`WS_RP_MS_ProtocolMessages_178` requires **no** presentation, and
`WS_RP_MS_ProtocolMessages_220` requires two mdocs, not the three of the old
CredentialFormats 041 flow; phase 4 implemented both.

## Phase 5: optional and undefined cases of the submitted baseline

Phase 5 added the 100 new `EUDI_optional` (87) and `EUDI_undefined` (13) cases: 98
attestation-provider and 2 relying-party, taking the suites to 186 and 615 definitions.
Only five of them can be evidenced with Capture today; the other 95 are `fcaf.skipped`
(`verifier-blocked` in the inventory), each reason naming the Capture capability missing
and quoting the first step of the source case.

- Implemented (5): AP `ProtocolFlow_010a`/`010b` (device-bound configuration advertises
  both proof types; `oid4vci.proof_type_used` passes the proof type the source expects and
  reports `not_applicable` for a Wallet that uses the other, as the source's profile
  applicability states), `ProtocolFlow_010c` (`eu-pid-jwt-key-attestation` advertises `jwt`
  only), `ProtocolFlow_010d` (blocks: every Capture configuration also advertises `jwt`, so
  the attestation-only metadata does not exist) and `MS_Metadata_089` (Capture's PID has the
  URN `vct` `urn:eudi:pid:1`; the source's `vct#integrity` is not added, since a URN cannot be
  dereferenced).
- Skipped, by what Capture would have to provide:
  - Issuer-hosted SD-JWT VC Type Metadata at the credential's `vct` URL with tester-chosen
    content, `vct#integrity` and claims (57 AP cases: `MetadataExchange_004`-`010`, `037`,
    `038`, `CredentialFormats_005`-`019`, `CredentialMetadata_TypeMetadata_001`-`007`, and
    `MS_Metadata` `026`-`029`, `033`-`037`, `046`, `048`, `049`, `072`-`074`, `081`, `085`,
    `093`-`098`, `100`-`107`). Capture issues URN `vct` values and serves no Type Metadata.
  - The same, plus a judgement of what the Wallet draws on screen (22 AP cases: display,
    SVG templates, locales, colours, `extends` display; `MS_Metadata_044a`, `044b`,
    `050`-`054`, `058`-`070`, `076`, `080`, `087`, `099`). Screenshots are stored as evidence
    and nothing reads their content.
  - An SD-JWT VC whose `iss` is an HTTPS URL with a tester-controlled
    `/.well-known/jwt-vc-issuer` document (12 AP cases: `MetadataExchange_001`, `003`,
    `SM_IssuerIntegrity_002`, `006`, `006c`, `010`, `MS_Metadata_020`-`022`, `082`-`084`;
    the last three also need an `iss` that resolves to an internal address). Capture signs
    with an x5c chain and serves no such document.
  - Issuer metadata that lacks the proof type the Wallet uses (`ProtocolFlow_010e_UF`,
    `010f_UF`).
  - RP `CredentialFormats_054` (needs a W3C `ldp_vc` credential in the Wallet; Capture issues
    only SD-JWT VC and mdoc) and RP `RpIntegrity_CryptographicSignature_007` (Request Object
    signed with PS384; Capture signs with ES256 and has no algorithm option).
- Capture capabilities that would unlock most of them: a session option to host Type
  Metadata and JWT VC Issuer Metadata for a credential (set `vct`, `vct#integrity`, `iss`
  and the document), a way to issue credentials with chosen claims, an attestation-only
  credential configuration, and a request signing algorithm option.

## Phase 6: regenerated aggregates and validation (15/12/2026)

Validated without a device. No Android device, runner or Credimi stack was available, so
nothing below ran a wallet: **the reference wallet (`fcaf-1/eudiw-beta-wallet`) has not been
run against the 801 definitions of the submitted baseline.** Before the next release run
`fcaf sync` on `fcaf-1`, then `fcaf run --wallet fcaf-1/eudiw-beta-wallet/<version>
--device-id <device>`, and review the report for the cases added in phases 3 to 5.

Checked offline:

- `make fcaf-generate` leaves the three committed pipelines unchanged. The complete pipelines
  select each of the 615 RP and 186 AP tests once, and every test belongs to one scenario
  (a few RP tests are shared on purpose).
- `TestCommittedPipelinesReferenceOnlyReferenceOrganizationRecords` parses every committed
  pipeline with the server's parser and fails when an action or credential it names is not in
  `imports/fcaf-1` (the set `fcaf sync` uploads). A pipeline that names an unsynced record
  would otherwise fail only at run time.
- Every self-contained session creation of every scenario (401 POSTs, all expecting 201)
  was replayed against the live Capture, `test-issuer-verifier.credimi.io`: 400 accepted.
  That covers the request mutations, DC API controls and issuer options added in phases 3 to 5.
  Capture sits behind Cloudflare, which refuses Python's default User-Agent with error 1010;
  a probe needs its own.
- `GET /fcaf` answers 200 with both issuer families (`eu-pid-device-bound`,
  `eu-pid-jwt-proof-only`), which `fcaf sync` and the jwt-proof builds read.

Found:

- `rp-integrity-certificate-chain / create-trust-anchor-in-chain` is refused by the live Capture
  with `400 verifier_ca_certificate_not_configured`: `certificate_chain: with_trust_anchor` needs
  the CA certificate at `verifier/verifier-ca-certificate.pem` in the deployment's data
  directory. The former `capture-wallet.credimi.io` served it, so this is a configuration gap
  of the new host, not a definition fault. Until the operator provisions it, `WS_RP_SM_RpIntegrity__025`
  cannot run (its step fails and its dependents report a failed dependency).

Not checked: that no test can pass without the wallet's behaviour, which needs the pipeline
engine over recorded sessions, and every verdict that depends on what the wallet does.
