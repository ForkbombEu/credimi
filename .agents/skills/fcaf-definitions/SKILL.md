---
name: fcaf-definitions
description: Implement, review, run, and maintain Credimi FCAF wallet-solution test definitions (relying_party and attestation_provider suites), aggregate pipeline scenarios, Maestro flows, validators, and implementation-inventory entries. Use when selecting the next FCAF test, translating an FCAF Markdown scenario into Credimi artifacts, verifying assertions against the reference Android wallet, or coordinating parallel FCAF test work.
---

# FCAF definitions

Implement one FCAF test number end to end. Treat protocol evidence and visual evidence as separate proof obligations.

## Establish context

1. Read repository `AGENTS.md`.
2. Read `config_templates/fcaf/wallet_solution/<suite>/ASSERTION_REVIEW_BACKLOG.md` for open work and `pkg/fcaf/implementation-inventory.csv` for implemented tests.
3. When the test uses capture-wallet as issuer or verifier, read
   `pkg/fcaf/CAPTURE_WALLET_API.md` and classify the required session input,
   Wallet delivery, and evidence capture before writing a scenario.
4. Check `git status --short`; preserve unrelated work.
5. Read the exact source test under `config_templates/fcaf_sources/`. Do not infer the objective from neighboring IDs or the generated inventory.
6. Inspect neighboring implemented tests and validators, but do not copy a pattern until its semantics match.

Source requirements are vendored under `config_templates/fcaf_sources/<sut>/<role>/`
(`wallet_solution/relying_party`, `wallet_solution/attestation_provider`), and
upstream under `docs/fcaf/suts/<sut>/<role>/` of the FCAF repository.

## Select work

- Prefer the next unimplemented `EUDI_required` row of the suite the user names
  (wallet-solution relying-party by default; every attestation-provider case,
  optional and undefined ones included, is defined, and those that need a credential
  or metadata Capture cannot produce are `fcaf.skipped` with the missing capability
  named).
- Shared test cases (`docs/fcaf/suts/shared`: Shared_JSON, Shared_JWT_JWS,
  Shared_JWT_JWE) are not tests of their own; run them with the `shared.json`,
  `shared.jwt_jws` and `shared.jwt_jwe` validators on the received bytes or compact
  string, never on re-serialized JSON.
- Attestation-provider scenarios create Capture issuance sessions with
  `evidence_mode: "full"` and read only that session's captures; locate requests
  with a `select` by path suffix, never by array index.
- Skip TSL/MTSL, CAW, and W3C Digital Credentials API tests that do not use
  OpenID4VP, unless the user changes scope. The OpenID4VP Digital Credentials
  API (`dc_api` and `dc_api.jwt` response modes) is in scope.
- Detect duplicate inventory rows before implementing. An older `adapt manual` row may coexist with a newer ready row.
- Announce the test ID before editing. For parallel work, reserve one test number per agent.
- Serialize edits to shared integration files: `config_templates/fcaf/imports/fcaf-1/README.md`,
  `pkg/fcaf/catalog/loader_test.go`, and `pkg/fcaf/implementation-inventory.csv`.

## Build the artifact set

Create or update applicable source artifacts under the suite directory
`config_templates/fcaf/<sut>/<role>/` (`wallet_solution/relying_party` or
`wallet_solution/attestation_provider`).

The usual set is:

1. `scenarios/fcaf-<sut>-<role>-<flow>.yaml` (underscores as hyphens), whose
   `fcaf-validation` step names the `suite`
2. `tests/<FCAF-ID>.yaml`
3. `pkg/fcaf/implementation-inventory.csv`

Scenario pipeline must end in `fcaf-validation`, own each selected test exactly once, and expose every test evidence binding under its exact `pipeline.<source>.outputs.<name>` key. Validators consume these aggregate outputs directly. Do not add catalog precondition YAML, assessment workflows, or unrelated-output fallback behavior.

Bind a mobile step's screenshots as
`<step>.outputs.flow_output.maestro_screenshot_urls`; mobile steps never
produce `outputs.screenshot_urls`.

After changing scenarios or tests, run `make fcaf-generate`. This regenerates each suite's complete pipeline (and the relying-party demo and happy-flow pipelines):

`pipelines/fcaf-<sut>-<role>-complete-validation.yaml`

## Keep the wallet role contract in step

`config_templates/fcaf/fcaf-roles.yaml` says, for any wallet, what each wallet
action of the scenarios must do. The action author agent reads it to write those
actions for other wallets, and `cmd/fcaf-pipeline-gen` reads credential use,
issuance, absence probes and apps from it. Update it in the same change when:

- a scenario uses a new wallet action: add its role and a reference flow under
  `config_templates/fcaf/imports/fcaf-1/wallet/`, listed in
  `wallet-actions.yaml` (`fcaf-1` is the FCAF reference organization; sync a
  changed reference flow on it with `fcaf sync`);
- a test reads a screenshot by name (`evidence.screenshot_named`): add the
  role's verdict screenshot and its condition (`gated`, `while-screen`,
  `unconditional`);
- a reference flow's screenshots, Share taps, parameters, apps or wait change;
- a role's meaning changes: `summary`, `fails_when` and `outcome` are the
  agent's instructions, and no test checks them.

Write a flow's Share tap double-quoted (`tapOn: "Share"`): the
`pkg/fcaf/walletroles` tests count a flow's Share taps with a regex that
matches only the quoted form and check them against the role's credential use.

`go test ./pkg/fcaf/walletroles/ ./cmd/fcaf-pipeline-gen/` fails until the
contract, the reference flows, the generated pipelines and the tests agree. Fix
the contract, never the test.

Changing a role changes its hash: every wallet's saved action of that role then
shows as out of date on the wallet's FCAF coverage and needs an FCAF authoring
session.

## Preserve assertion integrity

- Encode the exact malformed or valid property from the source scenario.
- Do not use `no_match` for malformed-request rejection. Use `request_rejected` when the accepted outcomes are `invalid_request`, an unspecified error, or interaction discontinuation.
- Do not manufacture `error: invalid_request` evidence when the wallet only returned Home. Record the observed discontinuation and seek real verifier/runner evidence where possible.
- A UI screenshot alone does not prove a protocol response. A parsed request alone does not prove wallet behavior.
- A rejection proves a malformed member only when a control request that differs from it only in that member is accepted: a hand-built request a Wallet refuses for another reason (a valid DCQL was refused identically) is worthless evidence. Deliver the malformed member through Capture's `request_mutation` (for example `request_mutation.request_object.set["/dcql_query"]`), not through an override of the session body such as `client_metadata`, so `raw.authorization_request_delivered` records exactly what was signed, and bind the evidence to it.
- A static key a scenario supplies (for example a response-encryption JWK) must be a genuine point on its curve: an off-curve placeholder lets a Wallet refuse it for the wrong reason.
- Never require an `error_description` or a particular wording of it to pass a test: it is optional (OpenID4VP 8.5). Assert the `error` code. A test may still search it for forbidden content, as `WS_RP_SM_IssuerIntegrity__012` does with `oid4vp.wallet_error_conceals_reason`.
- Use `response_only` on a response-transport assertion only when the test's own source demands a body carrying nothing but the `response` parameter; every other row uses `require_response_parameter: true` (the OpenID4VP reasoning is in `WS_RP_MS_ProtocolMessages__134`).
- `forbidden_values` of `oid4vp.dcql_array_selector_filter` and `forbidden_properties` of `oid4vp.dcql_object_property_filter` match only inside the selected claim: never forbid a value or property that cannot occur there, since such an entry asserts nothing. Use `forbidden_claims` for sibling top-level claims.
- Assert visual evidence of a named verdict screenshot with `evidence.screenshot_named`, except in gated (`not_applicable`/`skipped`) tests and where the step id leaves no room for the name in the 100-character screenshot stem: those keep `evidence.non_empty`.
- For multiplicity, verify both query IDs in the verifier response and both credential entries in the UI.
- For typed properties, cover valid boundaries and representative invalid JSON types. Use duplicated cases when they produce independently useful evidence.
- Encode the source, not what the reference wallet can pass: a test implements its FCAF source as written. When the reference wallet cannot do what the source asks (a response mode, an error response, a request shape), the test fails for that wallet and the gap is recorded in `pkg/fcaf/REFERENCE-WALLET-ISSUES.md`. Never change a request, response mode or assertion so the reference wallet passes.
- Match the inventory's required evidence column. If visual evidence is required, add and validate it.

## Run on the reference wallet

Read [emulator.md](references/emulator.md) before the first emulator run in a session.

Use this loop:

1. Clear stale Chrome state while preserving wallet data.
2. Ensure the wallet contains the required PID.
3. Start from a deterministic wallet state with `clearState: false`.
4. Unlock before the request when necessary.
5. Open the authorization deep link.
6. Handle a second `Welcome back` PIN screen after `openLink`.
7. Inspect the native hierarchy when selectors fail.
8. Capture screenshots at the exact consent, rejection, and success states required by the test.
9. Query the verifier transaction when a verifier is used.
10. Rerun from scratch after fixing state handling.

Treat returning to `Home` without consent or success as discontinuation only when the source test explicitly allows it.

## Validate

Run the narrow checks while iterating:

```sh
gofmt -w pkg/fcaf/validators/dcql.go  # only when this Go file changed
make fcaf-generate
go test ./cmd/fcaf-pipeline-gen ./pkg/fcaf/... ./pkg/internal/pipeline
git diff --check
```

Before claiming emulator success, require a green Maestro run or explicitly report the exact remaining failed command. Before committing, let repository hooks validate YAML and REUSE metadata.

## Publish only on request

Do not commit or push without explicit user authorization. Follow the exact commit body contract in `AGENTS.md`.

After completion, remove the entries it resolves from `ASSERTION_REVIEW_BACKLOG.md`.

## Keep facts in their homes

When a fact about a test, scenario, Capture or the reference wallet changes,
update its home in the same PR; never keep a progress log in the repo. Each
fact has one home:

- why a test asserts what it does: comments in its `tests/<FCAF-ID>.yaml`;
- why a scenario is built a certain way: comments in its `scenarios/` YAML;
- a test's status and its result on the reference wallet:
  `pkg/fcaf/implementation-inventory.csv` (`Credimi ready`, `Notes`);
- Capture behaviour, quirks and fixtures: `pkg/fcaf/CAPTURE_WALLET_API.md`;
- reference wallet behaviour and bugs: `pkg/fcaf/REFERENCE-WALLET-ISSUES.md`;
- problems in upstream FCAF test texts: `pkg/fcaf/TEST-AUTHOR-FEEDBACK.md`;
- open work and pending decisions about tests: the suite's
  `ASSERTION_REVIEW_BACKLOG.md`;
- how to write tests, Maestro and emulator tips: this skill and
  [emulator.md](references/emulator.md);
- maintainer decisions with a tradeoff: `.agents/HITL.md`.
