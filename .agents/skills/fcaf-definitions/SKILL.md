---
name: fcaf-definitions
description: Implement, review, run, and maintain Credimi FCAF wallet-solution test definitions (relying_party and attestation_provider suites), aggregate pipeline scenarios, Maestro flows, validators, and implementation-inventory entries. Use when selecting the next FCAF test, translating an FCAF Markdown scenario into Credimi artifacts, verifying assertions against the reference Android wallet, or coordinating parallel FCAF test work.
---

# FCAF definitions

Implement one FCAF test number end to end. Treat protocol evidence and visual evidence as separate proof obligations.

## Establish context

1. Read repository `AGENTS.md`.
2. Read `config_templates/fcaf/wallet_solution/relying_party/ASSERTION_REVIEW_BACKLOG.md` for open work and `pkg/fcaf/implementation-inventory.csv` for implemented tests.
3. When the test uses capture-wallet as issuer or verifier, read
   `pkg/fcaf/CAPTURE_WALLET_API.md` and classify the required session input,
   Wallet delivery, and evidence capture before writing a scenario.
4. Check `git status --short`; preserve unrelated work.
5. Read the exact source test under the sibling FCAF repository. Do not infer the objective from neighboring IDs or the generated inventory.
6. Inspect neighboring implemented tests and validators, but do not copy a pattern until its semantics match.

Source requirements are vendored under `config_templates/fcaf_sources/<sut>/<role>/`
(`wallet_solution/relying_party`, `wallet_solution/attestation_provider`), and
upstream under `docs/fcaf/suts/<sut>/<role>/` of the FCAF repository.

## Select work

- Prefer the next unimplemented `EUDI_required` row of the suite the user names
  (wallet-solution relying-party by default; all 59 attestation-provider tests are
  implemented).
- Shared test cases (`docs/fcaf/suts/shared`: Shared_JSON, Shared_JWT_JWS,
  Shared_JWT_JWE) are not tests of their own; run them with the `shared.json`,
  `shared.jwt_jws` and `shared.jwt_jwe` validators on the received bytes or compact
  string, never on re-serialized JSON.
- Attestation-provider scenarios create Capture issuance sessions with
  `evidence_mode: "full"` and read only that session's captures; locate requests
  with a `select` by path suffix, never by array index.
- Skip TSL/MTSL, Digital Credentials API, W3C Digital Credentials API, and CAW tests unless the user changes scope.
- Detect duplicate inventory rows before implementing. An older `adapt manual` row may coexist with a newer ready row.
- Announce the test ID before editing. For parallel work, reserve one test number per agent.
- Serialize edits to shared integration files: `README.md`, `loader_test.go`, and `implementation-inventory.csv`.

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
