# Runners, devices, auth, API and webapp surface

Verified against source. Where `AGENTS.md` or the manual pages disagree with the code, the disagreement is stated explicitly — trust the code.

## Runner and device model

- Collections `mobile_runners` and `mobile_devices`.
- `mobile_runners`: `owner`, `name`, `description`, `type`, `ip` (required), `port`, `serial`, `published`, `canonified_name`, `online`, `last_heartbeat_at`, `admin_managed`, `disabled`. The runner URL is `ip` plus `:port` when set.
- `mobile_devices`: `owner`, `runner`, `name`, `canonified_name`, `description`, `type` (select), `serial`, `online`, `live_stream`.
- Device types: `android_emulator`, `ios_simulator`, `android_phone`, `redroid` (plus `ios_phone` in pipeline normalization).
- Per-runner limits: **at most one `android_emulator` and one `ios_simulator` per runner**; `android_phone`/`redroid` need unique serials per runner. There is no enforced global "one runner per device" rule — that phrasing is product guidance only.
- Device identity `(owner, runner, name)` is immutable; renaming/moving is rejected with `device_identity_immutable`, and a device's owner must equal its runner's owner.

Flags:

- `disabled` — administratively hidden from every catalog surface; its runner namespace's workers are stopped (its Nexus endpoint is kept until the record is deleted).
- `online` — durable liveness, driven by heartbeats (runner posts every 30s) and a background monitor.
- `published` — visible to and usable by every other organization: callers see `owner = me OR published`. Only superusers, the internal admin key and owners of the runner's organization may set it through `POST /api/mobile-runner`; a member's value is ignored.
- `admin_managed` — set when a superuser or the internal admin key registers the runner; admin-managed runners are operator infrastructure used by every organization (exempt from the tenant destination policy). Every runner's device work runs only in its own Temporal namespace `runner-<record id>`.

Liveness env vars: `MOBILE_RUNNER_SELECTOR_HEARTBEAT_TTL` (default `60s`, governs whether a runner counts as recently alive for selectors), `MOBILE_RUNNER_LIFECYCLE_HEARTBEAT_TIMEOUT` (default `1h`, marks stale runners offline and pauses their device semaphores), plus `MOBILE_RUNNER_LIFECYCLE_MONITOR_INTERVAL` (30s) and `MOBILE_RUNNER_LIFECYCLE_SHUTDOWN_AFTER` (7d).

Registration (runner agent → Credimi, usually not the browser):

1. `POST /api/mobile-runner/preview-id` → next canonical runner id.
2. `POST /api/mobile-runner` → create/update the runner.
3. `POST /api/mobile-device/preview-id`, then `POST /api/mobile-device` per device.
4. `POST /api/mobile-device/reconcile` → declares the full inventory; absent devices are deleted.
5. `DELETE /api/mobile-device` → remove one device.

At run time every chosen device's runner must answer `GET {runner_url}/health` with 200, or the run is rejected with `503 device runner is offline`. Catalog surfaces use heartbeat freshness instead of probing; `/api/mobile-runners` does probe (2s timeout, concurrency 8) and reports `offline`/`misconfigured` instead of failing the list.

### Device addressing

Canonical `<org>/<runner>/<device>`: `mobile_runners` path length 2 under `organizations/owner`, `mobile_devices` path length 3 under `mobile_runners/runner`. Validate with `POST /api/canonify/identifier/validate`, resolve with `GET /api/canonify/identifier/get`. Non-superusers can only create devices under runners in their own organization.

## Credimi → runner HTTP contract

All of it goes through the `mobile-runner-http-request` activity, except the `/health` probes and live view, which use the same `mobilerunner.HTTPClient(record)`. The activity takes `runner_id` + `path` (never a URL), builds the address from the runner record's `ip`/`port`, sends the runner's own credential as `Credimi-Api-Key` (`mobilerunner.Credential`; never the internal admin key), and resolves `*.trycloudflare.com` via Cloudflare DNS. Tenant runners are reached only over https at public addresses, checked at dial time; admin-managed runners are exempt.

| Method | Path                                         | Body                                                                                    | Notes                                                                                                                |
| ------ | -------------------------------------------- | --------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------- |
| GET    | `{runner_url}/health`                        | —                                                                                       | liveness probe (called directly by the list/run-path helpers)                                                        |
| POST   | `{runner_url}/credimi/installer-action`      | `{version_identifier, platform, device_identifier}`                                     | expected 200, 300s timeout; returns `installer_path`, `version_id`; skipped for `installed_from_external_source`     |
| POST   | `{runner_url}/credimi/pipeline-result`       | `{video_path, last_frame_path, run_identifier, device_identifier, platform, log_path?}` | expected 200, 300s; returns `result_urls` / `screenshot_urls`                                                  |
| POST   | `{runner_url}/credimi/execution-screenshots` | `{run_identifier, device_identifier, step_id, screenshot_paths[]}`                      | expected 200, 300s; returns `screenshot_urls[]`                                                                      |
| POST   | `{runner_url}/credimi/live-view`             | `{device_identifier, serial, namespace, workflow_id, run_id, run_identifier}`           | **called directly**, not via the activity; header `Credimi-Api-Key`; expected `{path: "/live/<token>"}`, 15s timeout |

Pipeline device work runs in the runner's namespace `runner-<record id>` through the Temporal Nexus service `mobile-device` (operations `Prepare a mobile device`, `Run a mobile automation step`, `Clean up a mobile device`) served there by Credimi's own worker on `PipelineTaskQueue`; Credimi never asks a runner to start workers. Device/emulator activities (`ListInstalledApps`, `StartRecording`, `StopRecording`) live in the closed `credimi-extra` module, so their concrete runner paths are not visible here.

## Live view

`POST /api/pipeline/live-view` `{workflow_id, run_id, device_id?}` (user auth):

- Only for a **running** dynamic-pipeline execution, and only after the mobile setup has populated its device map, else a not-ready error; `ios_simulator` is rejected with `422 live view is not supported for ios_simulator devices`.
- Response `{streams: [{device_id, device_name, url}]}` where `url` is `{runner_url}/live/<token>`.
- Error mapping: transport failure → `503 device runner is offline`; runner `503` → `503 live view is unavailable on the device runner`; runner `400` → `422 runner refused live view`; runner `401`/`403` → `502 runner refused live view` (runner credential mismatch: the runner must re-register with this Credimi instance); other non-2xx → `502` forwarding the runner's `message`; a missing or malformed `/live/` path → `502 invalid live view address`.
- Credimi authenticates to the runner with the runner's own credential (`mobilerunner.Credential`, derived from `CREDIMI_RUNNER_CREDENTIAL_SECRET`), never with an internal admin key.
- The runner receives the pipeline run in its organization namespace (`namespace`, `workflow_id`, `run_id`), or an action author session in the runner namespace, and asks Credimi whether it still runs: `GET /api/mobile-runner/lifecycle/live-view?runner_id=&namespace=&workflow_id=&run_id=` (internal-or-auth; runner managers only, as `/temporal-token`: `403 runner_owner_role_required`, `admin_managed_runner` or `runner_disabled`) → `{running: bool}`, true only for a running action author session in the runner's own namespace or a running `Dynamic Pipeline Workflow` whose `pipeline_results` row lists a device of that runner; `503 temporal_unavailable` on Temporal failure.

## Auth

- The API-key header is **`Credimi-Api-Key`**.
- Keys are bcrypt hashes in the `api_keys` collection with `key_type` = `user` or `internal_admin`, plus `revoked` / `expires_at`.
- Generate: `POST /api/apikey/generate` `{name}` (logged-in users on the `users` or `_superusers` collection); the key is shown once. UI: `/my/profile/api-keys`.
- Authenticate: `GET /api/apikey/authenticate` (user key → PocketBase auth token marked `api_key: true` and `refreshable: false`, refused where a browser session is required, e.g. `/api/mobile-runner/dashboard-code`, and by PocketBase's `auth-with-oauth2`, which would link an OAuth2 account and return an unmarked token); `GET /api/apikey/authenticate-internal-admin` (internal key).
- Middlewares: `RequireAuthOrAPIKey` (Bearer token **or** user API key — applied to every route group with `AuthenticationRequired: true`), `RequireInternalAdminAPIKey` (internal-admin scope), `RequireInternalAdminOrAuth` (internal key first, else user auth), `OptionalAuthOrAPIKey` (never blocks).
- The internal admin key is an `internal_admin` record in `api_keys`; the Credimi server reads no env var for it. Admin-managed runners and operators hold its plaintext (conventionally `CREDIMI_INTERNAL_ADMIN_KEY`) to call Credimi. Credimi never sends it to runners: every Credimi→runner call carries the per-runner credential.
- A user-scoped key hitting an internal-admin route gets `403 insufficient_api_key_scope`.

## Endpoint catalog

`U` = user auth or user API key, `P` = public, `I` = internal admin key.

**Custom integrations.** `POST /api/custom-integrations/run` (U).

**API keys.** `POST /api/apikey/generate` (needs `e.Auth`), `GET /api/apikey/authenticate` (reads the key header), `GET /api/apikey/authenticate-internal-admin` (I).

**Canonify.** `POST /api/canonify/identifier/validate`, `GET /api/canonify/identifier/get` (P; return only records the caller's view rules allow, 404 otherwise, with enrich-based field hiding such as credential `secrets`). Temporal workers do not call Credimi over HTTP: they use typed activities with direct database access (`activities.CredimiActivities(app)` in `pkg/workflowengine/activities/credimi_activities.go`). `Resolve a Credimi record` (`credimi_records.go`; `{canonified_name, collection, owner_namespace}`, `collection` one of `pipelines`/`custom_checks`/`wallet_actions`) returns a published record of any org or an unpublished record of the owner org — scoped because outputs land in the org-readable run history.

**Templates / organizations.** `POST /api/clone-record` (P), `POST /api/template/placeholders` (U), `GET /api/organizations/my`.

**Catalog.** `POST /api/conformance-catalog/rebuild` (I); `GET /api/collections/conformance_checks/records[/{id}]` and `GET /api/collections/conformance_suites/records[/{id}]` (P, writes rejected).

**Conformance runs.** `GET /api/conformance-check/deeplink` (P); `POST /api/compliance/{protocol}/{version}/save-variables-and-start`, `POST /api/compliance/send-temporal-signal`, `GET /api/compliance/deeplink/{workflowId}/{runId}` (U). Live logs are pushed by the `Send realtime logs` activity.

**Deeplinks.** `POST /api/get-deeplink`, `GET /api/credential/deeplink`, `GET /api/verification/deeplink` (P).

**Issuers / credentials.** `POST /api/credentials_issuers/start-check`, `POST /api/credentials_issuers/import-fides` (U). Workers use the activities `Store a credential issuer`, `Store an issuer credential` (`credential_issuer_store.go`), `Get a credential offer` (`credimi_records.go`) and `Delete a temporary record` (`temp_records.go`).

**Verifiers.** No verifier routes; workers use the activities `Get a use case verification deeplink` (`credimi_records.go`) and `Delete a temporary record` (`temp_records.go`).

**Wallets.** `POST /api/wallet/start-check` (U); `POST /api/wallet/get-installer-md5-or-etag` (I); `POST /api/wallet/store-pipeline-result` (internal-or-auth). Temporary wallet versions are deleted by the `Delete a temporary record` activity.

**Pipelines (user).** `POST /api/pipeline/queue`, `POST /api/pipeline/run-wallet-apk`, `/run-issuer`, `/run-verifier`, `GET|DELETE /api/pipeline/queue/{ticket}`, `GET /api/pipeline/list-executions[/{id}]`, `GET /api/pipeline/executions/{id}/{workflow_id}/{run_id}`, `POST /api/pipeline/live-view` (U); `POST /api/pipeline/execute` (group auth excluded; effectively public, `http-request` steps only).

**Pipelines (internal).** `/api/pipeline/store-step-screenshots`, `/mobile-flow`, `/scoreboard/aggregate/start`, `DELETE /scoreboard/aggregate/schedule/{schedule_id}`, `POST|DELETE /retention/schedule` — internal-admin, except `store-step-screenshots` (internal-or-auth) and `mobile-flow`, which has **no auth middleware** but requires `mobile_flow_token`, signed by the `Sign a mobile flow token` activity for exactly that pipeline run (missing: `400`; not signed for that `organization_id`/`workflow_id`/`run_id`: `403 invalid mobile flow token`, checked before any lookup), then binds the call to the pipeline's organization: `organization_id` must name an organization (`404 organization not found`), the action must be owned by it or published (`404 wallet action not found`), and the step workflow starts in the device's runner namespace (`409 device is not prepared` without one). Pipeline results, evidence, reports, scoreboard and retention file deletion are written in-process by activities (see the conformance reference).

**Workflows.** `GET /api/my/workflows/{workflowId}/runs/{runId}`, `POST /api/my/workflows/{workflowId}/runs/{runId}/cancel`, `GET /api/list-workflows` (U; non-pipeline trees only).

**Schedules.** `POST /api/my/schedules/start`, `GET /api/my/schedules`, `POST /api/my/schedules/{scheduleId}/{cancel,pause,resume}` (U).

**Runners / devices.** `GET /api/mobile-runners`, `GET /api/mobile-devices` (internal-or-auth); runner items carry `url` and device details, and device items `serial`, only for the caller's own runners and devices (everything for superusers), and the `mobile_runners`/`mobile_devices` collection API shows records only to their organization. Registration and lifecycle routes (`/api/mobile-runner[...]`, `POST|DELETE /api/mobile-device`, `/api/mobile-device/{preview-id,reconcile}`, `…/lifecycle/{resume,heartbeat,pause}`, `GET …/lifecycle/{work,live-view}`) are internal-or-auth. Workers look devices up with the `Get a mobile device` and `Validate mobile device access` activities (`credimi_mobile_devices.go`).

**Web push.** `GET /api/web-push/vapid-public-key` (P). Pipeline completion pushes are sent by the `Send pipeline completion notification` activity.

**UI proxy.** Any other path is reverse-proxied by PocketBase to `ADDRESS_UI` (default `http://localhost:5100`), preserving `Origin`/`Referer`.

Not registered despite being declared: the scoreboard HTTP routes `/api/my/results` and `/api/all-results` (commented out in `RoutesRegistry.go`); the UI reads the `pipeline_scoreboard_cache` collection instead.

## Webapp surface

**Public.** `/` (landing), `/hub`, `/hub/[...path]`, `/hub/conformance-checks/[...path]`, `/scoreboard`, `/news`, `/organizations`, `/pages/[...slug]`, `/pipeline-report`, `/tests/wallet/{eudiw,ewc,openidnet}`. `/marketplace*` only redirects to `/hub*`.

**Auth.** `/login`, `/login/webauthn`, `/register`, `/forgot-password`, `/reset-password-[token]`, `/verify-email-[token]`, `/logout`, `/organization-invite-…`, `/keypairoom[/regenerate]`.

**Dashboard — `/my/*`.** `/my` (dashboard home), `/my/wallets`, `/my/credential-issuers-and-credentials`, `/my/verifiers-and-use-case-verifications`, `/my/custom-integrations` (+ `new`, `[...path]/edit`, `[...path]/run`), `/my/action-author/[session_id]`, `/my/runners/dashboard-sign-in`, `/my/pipelines` (+ `new`, `[...path]/edit`, `[...pipeline_path]`, `schedule`), `/my/tests/new`, `/my/tests/runs` (+ `[workflow_id]`, `/[run_id]`), `/my/did`, `/my/organizations` (+ `create`, `join`, `[id]`, `/[id]/members`, `/[id]/settings`), `/my/organization`, `/my/profile` (+ `api-keys`, `public-keys`, `webauthn`), `/my/notifications` (link present but disabled).

There is no top-level `/dashboard`, `/executions` or `/workflows` route: "dashboard" is `/my`, "executions" is `/my/tests/runs`, "scoreboard" is `/scoreboard`, "settings" is `/my/organizations/[id]/settings` plus `/my/profile`. `/ui-tests/*` are dev-only pages.

Feature flags can hide sidebar sections (`ORGANIZATIONS`, `DID`).

## Doc drift to ignore

1. The two legacy scoreboard routes are not registered.
