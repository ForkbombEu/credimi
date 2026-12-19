<!--
SPDX-FileCopyrightText: 2026 Forkbomb BV

SPDX-License-Identifier: AGPL-3.0-or-later
-->

# Capture Wallet API capability reference

This Credimi reference tracks the published Capture Wallet API and records the
additional deployment facts required to decide whether an FCAF test is
implementable. The upstream API and the applicable OpenID specifications remain
the wire-contract authorities.
Synced from the upstream [Capture Wallet API reference](https://github.com/ForkbombEu/credimi-capture-wallet/blob/f3530d9d3e/CAPTURE_WALLET_API.md)
at `f3530d9d3e` on 18/12/2026 (the upstream text, below, followed by the Credimi
deployment notes).

## Published service contract

This section is the upstream reference at the commit above, unchanged except for the production base URL.


The Capture Wallet service is a stateful [OpenID4VCI 1.0](https://openid.net/specs/openid-4-verifiable-credential-issuance-1_0.html) credential issuer and [OpenID4VP 1.0](https://openid.net/specs/openid-4-verifiable-presentations-1_0.html) verifier. It issues deterministic PID, domestic PID, degree, and numeric test credentials and captures wallet protocol evidence per session.

This is a companion to the machine-readable [OpenAPI document](/openapi.json). The OpenAPI document and the applicable OpenID specifications are authoritative for wire-level details. Use the issuer metadata rather than hard-coding credential configuration IDs, endpoints, or keys.

## Base URL and conventions

The base URL is configured by `--issuer-base-url`; production uses `https://test-issuer-verifier.credimi.io`. Paths below are relative to that URL.

- Issuer configuration IDs are `eu-pid-device-bound`, `eu-pid-jwt-key-attestation`, `eu-pid-jwt-proof-only`, `eu-pid-device-bound-batch`, `eu-pid-jwt-proof-only-batch`, `eu-pid-attestation-only`, `eu-pid-di-vp-only`, `eu-pid-request-encryption-required`, and `eu-pid-no-request-encryption`, plus `attestbook-experimental` when the opt-in Attestbook integration is enabled (`ATTESTBOOK_ENABLED`).
- `sessionId` is a UUID returned by a session-creation response.
- JSON is the default representation unless a route states another media type.
- Unknown session IDs return `404` with an error object. Invalid protocol input normally returns `400`.
- Session and event responses are evidence records: their `observed`, `checks`, `raw`, and event `detail` members can grow as the service captures more protocol information. Do not rely on undocumented members.
- Never store access tokens, refresh tokens, authorization codes, pre-authorized codes, `tx_code`, `code_verifier`, DPoP proofs, issued credentials, credential offers containing pre-authorized codes, or raw presentation payloads in logs or fixtures. Two captures hold raw Wallet input on purpose and must be treated as sensitive evidence: an issuance session created with `evidence_mode: "full"` keeps the OpenID4VCI material listed under [FCAF ws_ap evidence](#fcaf-ws_ap-evidence) in clear in its own capture, while still redacting tokens, codes, `tx_code`, `code_verifier`, issued credentials, and the `Authorization`, `DPoP`, and cookie headers; and a presentation capture preserves raw Wallet form payloads. The global `/oid4vci/requests` ledger is always redacted.

## Service and discovery

| Method | Path | Purpose |
| --- | --- | --- |
| `GET` | `/healthz` | Readiness response: `{ "status": "ok" }`. |
| `GET` | `/openapi.json` | OpenAPI 3.1 contract for the public REST and protocol surface. |
| `GET` | `/docs` | Interactive API documentation. |
| `GET` | `/issuers` | Lists the served issuer configurations, metadata URLs, warnings, and credential configuration IDs. For `attestbook-experimental` the IDs include those of the active imported rulebook version. |
| `GET` | `/fcaf` | Available only with `FCAF_SCENARIOS_ENABLED=true`; otherwise not served (`404`). Lists the issuer configurations usable for FCAF conformance runs, currently `eu-pid-device-bound` and `eu-pid-jwt-proof-only`, as `{ "issuer_configuration_id", "credential_configuration_ids" }` objects. Every entry lists its credential configuration IDs in the same order (PID SD-JWT VC, PID mdoc, degree, numeric claims, domestic PID SD-JWT VC, domestic PID mdoc), so one position names the same credential across entries. |
| `GET` | `/integrations/attestbook/status` | Non-sensitive Attestbook integration status; `{ "enabled": false }` when the integration is off. See [Attestbook-defined credentials](#attestbook-defined-credentials). |
| `GET` | `/oid4vci/requests` | Bounded chronological ledger of OpenID4VCI requests and of every request no route handled (`unmatched: true`). Sensitive fields are redacted to presence/length metadata, whatever a session's `evidence_mode`. |

For each `{issuerConfigurationId}`:

| Method | Path | Purpose |
| --- | --- | --- |
| `GET` | `/.well-known/openid-credential-issuer/issuers/{issuerConfigurationId}` | OpenID4VCI credential issuer metadata. Send `Accept: application/jwt` for signed metadata; JSON is the default. |
| `GET` | `/.well-known/oauth-authorization-server/issuers/{issuerConfigurationId}` | OAuth authorization-server metadata for the issuer. |
| `GET` | `/.well-known/jwt-vc-issuer/issuers/{issuerConfigurationId}` | JWT VC issuer metadata. |
| `GET` | `/issuers/{issuerConfigurationId}/jwks.json` | Authorization-server signing JWKS. |
| `GET` | `/issuers/{issuerConfigurationId}/credential-jwks.json` | Credential-signing JWKS. |
| `GET` | `/issuers/{issuerConfigurationId}/.well-known/openid-federation` | OpenID Federation 1.0 self-signed Entity Configuration. Available only with `FEDERATION_ENABLED=true` for an enabled issuer; returns `application/entity-statement+jwt`. Its top-level `jwks` holds the federation signing key; `metadata.openid_credential_issuer` is the Credential Issuer metadata plus `jwks`, the issuer's public credential signing keys (OpenID Federation for Wallet Architectures 1.0 draft 06, §6.3.1), which the ordinary OpenID4VCI metadata does not carry; `metadata.oauth_authorization_server` is the Authorization Server metadata with `jwks`, the access-token signing keys served at `/issuers/{issuerConfigurationId}/jwks.json`, in place of `jwks_uri` (OpenID Federation 1.0 §5.2.1 and §5.2.1.1). |

When enabled, the Entity Configuration's `metadata` includes live
`openid_credential_issuer` and `oauth_authorization_server` objects for the same issuer Entity
Identifier. The internal chained OAuth server is not independently federated.

## OpenID4VCI issuance capture

### Create and inspect a session

`POST /sessions` creates an issuance session. Its optional JSON body is:

| Field | Values | Default |
| --- | --- | --- |
| `issuer_configuration_id` | `eu-pid-device-bound`, `eu-pid-jwt-key-attestation`, `eu-pid-jwt-proof-only`, `eu-pid-device-bound-batch`, `eu-pid-jwt-proof-only-batch`, `eu-pid-attestation-only`, `eu-pid-di-vp-only`, `eu-pid-request-encryption-required`, `eu-pid-no-request-encryption` | `eu-pid-device-bound` |
| `flow` | `pre_authorized_code`, `authorization_code` | `authorization_code` |
| `credential_offer_mode` | `credential_offer`, `credential_offer_uri` | `credential_offer` |
| `credential_configuration_id` | A configuration advertised by the selected issuer metadata | First configuration for the issuer |
| `status_list_enabled` | Boolean; allocate and embed a Token Status List reference in each issued credential | `false` |
| `fixture_id` | Predefined PID claim set the issued credential carries; refused for an imported Attestbook credential | `pid_default` |
| `document_number` | Any nonempty string; overrides the selected fixture's document number without changing its other claims | Selected fixture's document number |
| `status_reference` | Shape of the `status` structure in an issued SD-JWT VC or mdoc; anything but `valid` is test-only | `valid` |
| `digest_algorithm` | Hash function the issued SD-JWT VC digests its disclosures with: `sha-256`, `sha-384`, `sha-512`. The credential always declares it in `_sd_alg`, `sha-256` included (`WS_AP_SM_IssuerIntegrity_011`) | `sha-256` |
| `evidence_mode` | `redacted`, `full`; `full` is test-only | `redacted` |
| `issuance_response_scenario` | HTTP responses the PAR and Credential endpoints deliver; test-only | — |
| `offer_scheme` | URL scheme of the offer deeplink: `openid-credential-offer://`, `eu-eaa-offer://`, `haip-vci://` | `openid-credential-offer://` |
| `offer_mutation` | JSON Pointer `set`/`unset` edits to the by-value Credential Offer; test-only | — |
| `claim_edits` | Edits to the top-level claims of an SD-JWT VC before it is signed; test-only | — |
| `credential_mutation` | A named defect applied to the SD-JWT VC after it is signed; test-only | — |
| `type_metadata` | Serves SD-JWT VC Type Metadata at the credential's `vct`; test-only | — |
| `mdoc_key_authorizations` | `{namespaces?, data_elements?}` written into the mdoc's Mobile Security Object as `keyAuthorizations`; mdoc only, test-only | — |
| `jwt_vc_issuer_metadata` | Signs the SD-JWT VC under an `iss` whose JWT VC Issuer Metadata this service serves, without `x5c`; test-only | — |
| `signing_chain` | Signs the SD-JWT VC under a generated certificate chain: `valid`, `three_level`, `leaf_not_signed_by_ca`, `intermediate_not_signed_by_anchor`, `self_signed`; test-only | — |

It returns `201` with `session_id`, issuer and authorization-server identifiers, the selected flow and configuration, `fixture_id` (PID credentials), `document_number` when supplied, `credential_definition` and `generated_claims` for an imported Attestbook credential, `offer_url`, `deeplink`, and `status: "created"`. A configuration belonging to another issuer is rejected. Select `eu-pid-jwt-key-attestation` to offer only the SD-JWT VC or mdoc PID with `proof_types_supported` restricted to `jwt` and `key_attestations_required: {}`, as needed for the FCAF JWT-with-key-attestation cases.

`fixture_id` names a predefined PID claim set; an unknown value is rejected with `unsupported_fixture_id` and the supported list. Every fixture is a fully valid, normally signed PID and differs from the baseline along one value axis, which is what the DCQL value-matching tests need: `pid_default`, `pid_person_b` (a second complete identity), `pid_under_18` (`age_over_18: false`), `pid_family_name_uppercase`, `pid_family_name_trailing_space`, `pid_locality_diacritics`, `pid_locality_no_diacritics`, `pid_multiple_nationalities`, and `pid_expiry_2032`. Each carries a distinct `document_number`. `document_number` is the only caller-supplied PID claim override: provide it without `fixture_id` to issue the baseline PID with the supplied number. The selected fixture and supplied number are recorded in the issuance capture.

`status_reference` shapes the `status` structure of an issued SD-JWT VC or mdoc. `valid` embeds
the allocated Token Status List reference and is the default. The other values are the deliberately
malformed structures the revocation-metadata tests require, and are refused with
`status_reference_not_enabled` unless the deployment sets `FCAF_SCENARIOS_ENABLED`:

| `status_reference` | Issued status structure |
| --- | --- |
| `valid` | `{"status_list":{"uri":"…","idx":42}}` or the equivalent valid COSE status |
| `status_without_status_list` | `{}` — the status structure is present without a `status_list` member |
| `negative_index` | `idx` is `-1` |
| `missing_index` | `status_list` carries only `uri` |
| `malformed_uri` | `uri` is not a parseable URI |
| `missing_uri` | `status_list` carries only `idx` |
| `uri_missing_scheme` | `uri` is the allocated URI without its `scheme:` component, for example `//status.example.test/1` |
| `uri_space_in_host` | `uri` is the allocated URI with a space inserted in the middle of the host, for example `https://status.ex ample.test/1` |
| `uri_invalid_percent_encoding` | `uri` is the allocated URI followed by `%GG` |
| `uri_illegal_characters` | `uri` is the allocated URI followed by `<token>\|1` |
| `uri_empty` | `uri` is the empty string |

The `uri_*` values keep `idx` and change only `uri`, which is derived from the URI actually
allocated, so each breaks exactly one RFC 3986 rule.

A malformed fixture requires `status_list_enabled: true`, otherwise it is refused with
`status_reference_requires_status_list`: the reference is always allocated from the configured
Status List service first, and the fixture only reshapes that real allocation. For mdoc
credentials, the service reconstructs and signs only the Mobile Security Object status structure;
the issuer key remains in Credo's KMS. The selected value is recorded as `status_reference` in the
issuance capture.

An issued credential with no `status` claim at all is `status_list_enabled: false`, which is the default and needs no fixture.

`digest_algorithm` sets the `_sd_alg` of an issued SD-JWT VC. `sha-256` is the Section 4.1.1 default and is omitted from the response and the capture; `sha-384` and `sha-512` are recorded as `digest_algorithm` in both. Credential Issuer Metadata keeps advertising SHA-256 only, so a credential digested with anything else is one a Wallet can present only if it supports that hash function, which is what `WS_RP_SH_Cryptography_CryptographicHash_010` asks for. An unsupported value is refused with `unsupported_digest_algorithm` and the supported list; `sha-1` is not offered, because SD-JWT requires a hash function that is secure at issuance. An mdoc configuration is refused with `digest_algorithm_unsupported_for_mdoc`: those digests belong to the Mobile Security Object, not to `_sd_alg`.

`evidence_mode: "full"` keeps the session's own OpenID4VCI evidence unredacted, as described under [FCAF ws_ap evidence](#fcaf-ws_ap-evidence). It is refused with `evidence_mode_not_enabled` unless the deployment sets `FCAF_SCENARIOS_ENABLED`, and an unknown value with `unsupported_evidence_mode` and the supported list. `full` is returned and recorded as `evidence_mode`; the default `redacted` is omitted from both and keeps every existing captured value redacted as before.

`offer_scheme` is the URL scheme of `deeplink`, passed to Credo-TS as the offer `baseUri`; a by-value offer keeps it. An unknown value is refused with `unsupported_offer_scheme` and the supported list. A scheme other than the default is returned and recorded as `offer_scheme`, and in the `credential_offer_generated` event.

`offer_mutation` edits the Credential Offer carried by value in `deeplink`, for the FCAF tests that need an offer with a member missing or wrong. It takes `set` and `unset` with the rules of a [`request_mutation`](#deliberate-request-mutations) target, for example `{"unset":["/credential_issuer"]}` or `{"unset":["/credential_configuration_ids"]}`. It is refused with `offer_mutation_not_enabled` unless the deployment sets `FCAF_SCENARIOS_ENABLED`, with `invalid_offer_mutation` when the shape or a pointer is not valid, and with `offer_mutation_requires_by_value_offer` for `credential_offer_mode: "credential_offer_uri"`, whose offer Credo-TS serves itself. Credo keeps the generated offer: `GET /sessions/{sessionId}/offer`, `credential_offer` in `GET /sessions/{sessionId}/deeplink`, and the Credential Offer endpoint still return it, and the capture records `offer_mutation`, `raw.credential_offer` (generated), `raw.credential_offer_delivered` (in the deeplink), and a `credential_offer_mutation_applied` event with the pointers touched.

[FCAF_FIXTURES.md](FCAF_FIXTURES.md) catalogues every credential, claim-set fixture, and status-list fixture together with the conformance tests each serves.

| Method | Path | Purpose |
| --- | --- | --- |
| `GET` | `/sessions/{sessionId}` | Full current issuance capture, including status, observed information, checks, events, and, once a `notification_id` was delivered, `notifications`. |
| `GET` | `/sessions/{sessionId}/offer` | Credential Offer object. Returns `409` while no offer is available. |
| `GET` | `/sessions/{sessionId}/deeplink` | `{ deeplink, credential_offer }`; records a deeplink-generation event. |
| `GET` | `/sessions/{sessionId}/jwks` | Verified wallet holder-binding JWKS. Returns `409` until a holder key has been observed. |
| `GET` | `/sessions/{sessionId}/events` | Chronological issuance events (`at`, `type`, `detail`). |
| `GET` | `/sessions/{sessionId}/requests` | The session's attributed requests and every unattributed ledger request since it was created; see [FCAF ws_ap evidence](#fcaf-ws_ap-evidence). |
| `POST` | `/sessions/{sessionId}/status` | `{"status":"revoked"}`: revoke every reference allocated to the session through the Status List service. Test-only; see below. |

### Revoking issued credentials

Each reference allocated from the Status List service is recorded in the issuance capture as
`status_list_references`: one `{"allocation_id","uri","idx"}` per issued credential, at that
credential's index. It is the real allocation even when `status_reference` reshaped what the
credential carries.

`POST /sessions/{sessionId}/status` with `{"status":"revoked"}` calls the configured Status List
service's `POST /token_status_list/set` with form `uri`, `idx`, `status=1` and the `X-Api-Key`
management key — the reference-compatible API of ForkbombEu/capture-status-list — once for every
entry of `status_list_references`. It is a separate call, so a test can revoke after the Wallet has
stored the credential, as `WS_RP_SM_IssuerIntegrity__012` (revoked mdoc) requires.

| Outcome | Response |
| --- | --- |
| Every reference revoked | `200` with `session_id`, `at`, `requested_status: "revoked"`, and `results` |
| A reference refused, or no answer | `502` with `error: "status_list_update_failed"` and the same members |
| `FCAF_SCENARIOS_ENABLED` off | `400 status_update_not_enabled` |
| `status` other than `"revoked"` | `400 unsupported_status` with `supported_statuses` |
| Session issued without `status_list_enabled` | `400 status_list_not_enabled` |
| No credential issued yet | `409 status_list_references_not_allocated` |
| Unknown session | `404 session_not_found` |

Each entry of `results` carries `uri`, `idx`, `status: 1`, `ok`, `http_status` (`null` when no
response arrived), and either the service's `response_body` as received or a transport `error`.
The call is appended to `status_list_updates` and logged as a `status_list_status_updated` event;
the API key is never recorded.

The Status List service controls when a revocation becomes visible. ForkbombEu/capture-status-list
serves every Status List Token with `Cache-Control: max-age=43200` (12 hours) and a weak `ETag`,
and its CWT tokens carry `exp` set to `iat` plus that max-age. A Wallet or Verifier that fetched the
list before the revocation may rely on its cached copy until the max-age elapses, unless it
revalidates with `If-None-Match`.

### Issuer protocol endpoints

| Method | Path | Required input | Result |
| --- | --- | --- | --- |
| `GET` | `/issuers/{issuerConfigurationId}/offers/{credentialOfferId}` | Credential-offer ID from an offer-by-reference deeplink | Credential Offer object. |
| `POST` | `/issuers/{issuerConfigurationId}/par` | Form `response_type=code`, `client_id`, `redirect_uri`, `scope` and/or `authorization_details`, `code_challenge`, `code_challenge_method=S256`; optional `issuer_state`, `state`, and DPoP header (validated when sent; it binds the authorization code to its key) | `201` with `request_uri` and `expires_in`. Without `issuer_state`, starts wallet-initiated issuance. |
| `GET` | `/issuers/{issuerConfigurationId}/authorize` | Query `client_id` and `request_uri` | Starts the auto-approved authorization-code flow with redirects. |
| `GET` | `/issuers/{issuerConfigurationId}/redirect` | Chained OAuth callback parameters | Redirects back to the wallet with the issuer authorization code. |
| `POST` | `/issuers/{issuerConfigurationId}/token` | DPoP header plus either pre-authorized-code or authorization-code form grant, optionally with `authorization_details` | DPoP-bound access token and its expiry, plus `authorization_details` with `credential_identifiers` when they were requested. No `c_nonce` (OpenID4VCI 1.0): use the Nonce Endpoint. |
| `POST` | `/issuers/{issuerConfigurationId}/nonce` | No body | Fresh `c_nonce`. |
| `POST` | `/issuers/{issuerConfigurationId}/credential` | `Authorization: DPoP …`, DPoP header, and a Credential Request | Credential response containing `credentials[].credential`, plus `notification_id` when notifications are enabled. |
| `POST` | `/issuers/{issuerConfigurationId}/notification` | Only with `OID4VCI_NOTIFICATIONS_ENABLED=true`. `Authorization: DPoP …`, DPoP header, and an `application/json` Notification Request | `204`; see [Notification Endpoint](#notification-endpoint). |

The token endpoint accepts either:

- `grant_type=urn:ietf:params:oauth:grant-type:pre-authorized_code` and `pre-authorized_code`, with optional `tx_code`; or
- `grant_type=authorization_code`, `code`, `code_verifier`, and `redirect_uri`, with optional `client_id`.

The credential request normally uses `application/json` with `credential_configuration_id` and one `proofs.jwt` or `proofs.attestation` entry. For encrypted credential requests, send an `application/jwt` compact JWE; a successful response is then also a compact JWE. A Credential Error Response (any non-2xx status) is never encrypted, as OpenID4VCI 1.0 Section 8.3.1 requires, and keeps its JSON body. The selected issuer's metadata determines supported proof and encryption capabilities.

The `-batch` issuers advertise `batch_credential_issuance: {"batch_size": 10}` (OpenID4VCI 1.0 Section 12.2.4) and return one credential per key proof in `credentials`, in proof order. A Credential Request with more key proofs than the issuer's `batch_size`, or more than one for an issuer without `batch_credential_issuance`, gets `400 invalid_credential_request` before Credo-TS handles it; its proofs are still captured.

Credo enforces the wallet's PKCE: a PAR request without `code_challenge` gets `400 invalid_request`, and a token request whose `code_verifier` does not match gets `400 invalid_grant`. A Credential Request without a valid DPoP-bound access token gets `401`. Time claims of Wallet Attestations, Client Attestation PoPs, and DPoP proofs are checked with a 60-second clock skew.

#### Authorization Details

A Wallet may request issuance with `authorization_details` (OpenID4VCI 1.0 Section 5.1.1, RFC 9396) at PAR or at the token endpoint, as a JSON array of `{"type":"openid_credential","credential_configuration_id":"…"}` objects; the authorization server metadata advertises `authorization_details_types_supported: ["openid_credential"]`. Credo-TS authorizes by `scope` only and has no Authorization Details support yet ([identity-common-ts#242](https://github.com/openwallet-foundation-labs/identity-common-ts/issues/242)), so this service handles them in front of it:

- Each entry must have type `openid_credential` and name a Credential Configuration this issuer serves, and, when the session is already known (an offer's `issuer_state`, or the pre-authorized code at the token endpoint), that session's Credential Configuration. A PAR `scope` must include the scope of every requested configuration; without a `scope`, those scopes are used. Anything else gets `400 invalid_authorization_details` before Credo-TS sees the request, and no session is created. `claims` is accepted but not applied: the grant covers the whole Credential Configuration.
- The successful PAR decides the session's grant, which a later successful PAR replaces. The Token Response then carries `authorization_details`, each entry with `type`, `credential_configuration_id`, and `credential_identifiers` holding one opaque identifier (Section 6.2). Authorization Details sent at the token endpoint replace the grant from then on.
- A Credential Request must then name `credential_identifier` (Section 8.2). A granted identifier is issued as its Credential Configuration; `credential_configuration_id` gets `400 invalid_credential_request`; an identifier that was not granted gets Credo-TS's `400 unknown_credential_identifier`. The captured Credential Request keeps the Wallet's `credential_identifier`.
- Sessions authorized by `scope` alone are unchanged: no `authorization_details` in the Token Response, and `credential_configuration_id` in the Credential Request.

A PAR without `issuer_state` starts wallet-initiated issuance (OpenID4VCI 1.0 Sections 3.4 and 5.1.2), through Credo-TS's `getDynamicIssuanceSession` callback. Its `scope`, or the scopes of its `authorization_details`, must match exactly one Credential Configuration the issuer currently serves: none gets `400 invalid_scope`, several, through several scopes or a shared scope, get `400 access_denied`. An accepted request creates an `authorization_code` capture session with `initiated_by: "wallet"`, the default claim values, and no Credential Offer, so its `/offer` and `/deeplink` endpoints answer `409 credential_offer_not_ready` and `credential_offer_mode` carries the default. The session is announced by a `wallet_initiated_issuance_requested` event with `requested_scopes` and `credential_configuration_id`, and its id is the `session_id` of the PAR in `GET /oid4vci/requests`. Authorization then continues through the same chained authorization server, PKCE, DPoP, token, and Credential endpoints as an offered session. If Credo-TS refuses the PAR after the callback accepted it, such as for a missing `code_challenge`, the capture session is discarded and the PAR stays in the ledger with `session_id: null`.

### Notification Endpoint

With `OID4VCI_NOTIFICATIONS_ENABLED=true` (default `false`), every enabled issuer implements the
OpenID4VCI 1.0 Notification Endpoint (Section 11). Its Credential Issuer metadata, unsigned,
signed, and in its OpenID Federation Entity Configuration, carries
`"notification_endpoint": "{issuer identifier}/notification"`; the Authorization Server metadata
does not. Every successful Credential Response carries one `notification_id`, a random 256-bit
base64url string covering all of its `credentials`, before any response encryption; error
responses never do. The id is registered once that response was sent with a `2xx` status, so a
response that failed in encryption or was turned into an error by an `issuance_response_scenario`
leaves no usable id. A scenario editing a successful response may remove the delivered id; the
generated one stays registered and appears in the scenario's `original` evidence.

Request body (`application/json`; anything else is `invalid_notification_request`):

| Parameter | Rule |
| --- | --- |
| `notification_id` | Required non-empty string from a Credential Response. |
| `event` | Required, exactly `credential_accepted`, `credential_failure`, or `credential_deleted`. |
| `event_description` | Optional string of `%x20-21 / %x23-5B / %x5D-7E` characters only. |
| anything else | Ignored. |

The access token and DPoP proof are verified by Credo-TS's resource server as at the Credential
endpoint (signature, issuer, audience, expiry; proof key binding, `htm`, `htu` against the public
Notification Endpoint URL, `ath`), and a DPoP proof is required. The id must have been delivered by
the same issuer to the issuance session the access token is bound to (the Credo-TS session
`authorization.subject` equals the token `sub`, and the token's pre-authorized code or
`issuer_state`, when present, is that session's).

| Outcome | Response |
| --- | --- |
| Processed, including an identical repeat | `204`, no body, `Cache-Control: no-store` |
| No, invalid, or expired access token; missing or invalid DPoP proof | `401`, no body, RFC 6750 `WWW-Authenticate` challenge such as `DPoP error="invalid_dpop_proof", error_description="…"` |
| Malformed request | `400 {"error":"invalid_notification_request"}` |
| Unknown id, or another issuer's or issuance session's id | `400 {"error":"invalid_notification_id"}` |
| Unknown or disabled issuer | `404 {"error":"issuer_not_found"}` |

Authentication is checked first, so an unauthenticated malformed request gets `401`.

Evidence: `notifications[]` in the issuance capture lists each delivered id with `notification_id`,
`issued_at`, `credential_configuration_id`, `credential_count`, and `received[]` entries
`{event, event_description?, first_received_at, last_received_at, received_count}`. An identical
repeat (same `event` and `event_description`) only updates `last_received_at` and
`received_count`; a different report is appended. The events `notification_issued`
(`notification_id`, `credential_configuration_id`, `credential_count`) and `notification_received`
(`notification_id`, `event`, optional `event_description`) are in `/sessions/{sessionId}/events`,
and the Notification Requests in `raw.oid4vci_requests`, redacted as other requests. The
`notification_id` is recorded in both evidence modes: it authenticates nothing without the access
token and DPoP key. Ids live as long as their in-memory session; a token stops verifying when it
expires. A report is the Wallet's statement, not proof a Credential is stored, a missing report is
not a failure, and no report changes issuance or credential status.

### FCAF ws_ap evidence

The EUDI FCAF Wallet Solution → Attestation Provider (`ws_ap`) tests evaluate what a Wallet sends
to, and how it reacts to, this issuer. The service never decides them: Credo-TS keeps verifying
every request as usual, and the capture records what arrived and what was returned so that Credimi
can evaluate it. Decoded values are decoded only; whether a signature verifies, an algorithm is
acceptable, or a claim conforms is for the consumer to establish from the raw values.

Each request is attributed to its issuance session when it arrives, before Credo-TS handles it, so
a request Credo rejects is still in the session's `raw.oid4vci_requests`. Attribution uses the same
Credo issuance-session lookups Credo's endpoints use: `issuer_state` at PAR, the PAR `request_uri`
at `/authorize`, the chained `state` at `/redirect`, the `pre-authorized_code` or `code` at
`/token`, and the grant the access token names at `/credential` (the token is decoded for this,
not verified). A request that identifies no session, or one Credo cannot match, stays in the
ledger with `session_id: null`.

A request that finds no configured issuer resource or other route, such as
`/.well-known/openid-credential-issuer` with no or an unconfigured path suffix,
`/.well-known/oauth-authorization-server`, or any other unknown path, is still recorded in the
ledger, with `unmatched: true`, the same redaction, and the `404`
it received. It is attributed only when its path names an existing session, as in
`/sessions/{sessionId}/…` or `/ui/sessions/{sessionId}/…`.

`GET /sessions/{sessionId}/requests` returns `{session_id, window, requests,
unattributed_requests}`: `requests` is the session's `raw.oid4vci_requests` ordered by `at`, in
the session's evidence mode, and `unattributed_requests` every ledger entry with `session_id: null`
recorded inside `window`, which runs from the session's creation to the response time. A metadata
fetch, a nonce request no Credential Request used, and an unmatched request carry no session
context, so they appear there, redacted, for every session open at the time; the consumer decides
which belong to the Wallet under test. The ledger keeps only its latest 1,000 entries.

`GET /ui/sessions/{sessionId}/engage`, available while `GUI_ENABLED` is on, is a minimal page with
only the session's delivered `deeplink`, as an "Open in wallet" button and a QR code, and logs a
`credential_offer_engagement_page_served` event. An End-User engaging from it gives a Wallet that
derives a metadata URL from the engaging page's origin or referrer this service's own host, so
that request, if made, is recorded as above.

Every capture, in both modes, records `header_counts`: the occurrences of each header field by
lower-case name, counted from the raw header list. Node joins repeated header fields into one
value, so `headers` alone cannot show that a field was sent exactly once.

A session created with `evidence_mode: "full"` exposes, in its own `raw.oid4vci_requests`, a
`full` form of each request with the same `id` and `at` as the ledger entry:

| Member | Content |
| --- | --- |
| `raw_headers` | Every header field in received order, `{name, value}`, with the original name casing. `Authorization`, `DPoP`, `Cookie`, and `Proxy-Authorization` values are replaced with presence and length metadata. |
| `headers` | As in the ledger, but with the `OAuth-Client-Attestation` and `OAuth-Client-Attestation-PoP` values in clear. |
| `query`, `body` | Proofs, attestations, `client_assertion`, and the `/authorize` `request_uri` in clear. Access and refresh tokens, authorization and pre-authorized codes, `tx_code`, `code_verifier`, `client_secret`, and `password` stay redacted. |
| `raw_body` | PAR, token, and Credential Requests only: `content_type`, the declared `Content-Type`, and `base64`, the exact received body bytes, so duplicate member names, invalid UTF-8, or a byte order mark stay visible. An `application/jwt` body is kept as `text` instead. A token request body is described as `{content_type, redacted: true, length}`, because it carries the codes and verifier that stay redacted. |
| `response.body` | The PAR `request_uri` and `expires_in`, the Nonce Endpoint `c_nonce`, the token response members other than tokens, and Credential error responses, in clear. Access and refresh tokens and issued credentials stay redacted. |

A body is read for `raw_body` even when its media type matches no parser, and a request whose
body a parser rejects, such as malformed JSON, is still captured and attributed, with `body: null`
and the error response the service returned.

Every capture, in both modes, records the delivered response in `response`: `status`,
`content_type`, and `body`, taken from the bytes finally written, after any response encryption.
A JSON body is redacted by the same rules as the request in that mode, so the ledger shows a PAR
`request_uri`, tokens, and issued credentials as presence and length metadata and keeps `c_nonce`
in clear. Any other body, such as a redirect page carrying an authorization code or an encrypted
Credential Response, is always reduced to presence and length. `body` is absent when the response
had none.

The Nonce Endpoint takes no session context, so a nonce response is first recorded in the ledger
with `session_id: null`. When a Credential Request arrives, every string `nonce` in its proofs
(each `proofs.jwt` payload, its `key_attestation` payload, and each `proofs.attestation` payload) is
matched against the `response.body.c_nonce` of unattributed nonce responses from the same issuer.
A match gets the session's `session_id` and is appended to its `raw.oid4vci_requests`, after the
requests already there; order those entries by `at`. A nonce response no Credential Request used
stays unattributed in `GET /oid4vci/requests`, where a consumer can still match it by `c_nonce` and
`at`. Token responses carry no `c_nonce`, as OpenID4VCI 1.0 specifies.

`observed.client_authentication` records the first request carrying `OAuth-Client-Attestation` or
`OAuth-Client-Attestation-PoP`, in both modes: `method: "wallet_attestation"`, and for each of
`wallet_attestation` and `wallet_attestation_pop` whether it is `present`, its `source`, the
decoded JOSE `header` and `claims`, and the decode `error`. When a header is repeated, the first
value is decoded and `source` ends in `[0]`. `wallet_attestation.cnf_jwk` is the attestation's
`cnf.jwk`; `client_id_matches` compares its `sub` with the request's `client_id`, and is `null` when
the request states none; `wallet_attestation_pop.audience_matches` compares the PoP `aud` with the
authorization server identifier; `challenge` is the PoP `challenge`. The same comparisons are in
`checks.wallet_attestation_present`, `wallet_attestation_pop_present`,
`wallet_attestation_client_id_matches`, and `wallet_attestation_pop_audience_matches`.

In a `full` session, `raw.credential_request_proofs` records the latest Credential Request's proofs
when the request arrives, after an encrypted request is decrypted and before Credo-TS verifies
anything, so a proof Credo rejects is kept as fully as one it accepts. It carries `request_id`, the
`id` of the request's `raw.oid4vci_requests` entry, and `at`; `proofs`, the member exactly as
received with its JSON types, so a non-array `jwt` or a non-string element is visible; `jwt`, one
entry per string in `proofs.jwt` (or `proofs.jwt` itself when it is a string) with its `compact`
value, decoded `header` and `payload`, decode `error`, and `source` such as `proofs.jwt[0]`, plus
`key_attestation` decoded the same way when the JOSE header carries one as a string; and
`attestation`, the Key Attestations of `proofs.attestation` decoded the same way. The Key
Attestation's `x5c`, `attested_keys`, and `nonce` are in its decoded `header` and `payload`.
`raw.proof_headers` and the proof `checks` are unchanged: they are still written only once Credo
has accepted the proof.

| Evidence | FCAF tests |
| --- | --- |
| PAR `header_counts["oauth-client-attestation"]` and `["oauth-client-attestation-pop"]` | `WS_AP_MS_ProtocolMessages_035a`, `_036a` |
| `full`: PAR `raw_headers` attestation and PoP compact values | `WS_AP_MS_ProtocolMessages_035b`, `_036b`; `WS_AP_SM_DeviceBinding_001a`, `_001b`, `_002b`, `_003b` |
| `observed.client_authentication.wallet_attestation` `header`, `claims` | `WS_AP_MS_ProtocolMessages_037a`, `_037b`, `_037c`; `WS_AP_SM_DeviceBinding_002a` |
| `observed.client_authentication.wallet_attestation_pop` `header`, `claims`, `audience_matches`, `challenge` | `WS_AP_MS_ProtocolMessages_038a`; `WS_AP_SM_DeviceBinding_003a` |
| `observed.client_authentication.wallet_attestation.cnf_jwk` | `WS_AP_SM_DeviceBinding_003b` |
| `full`: `/authorize` `query.request_uri` | `WS_AP_MS_ProtocolMessages_039b` |
| `full`: Credential Request `raw_body` and its `content_type` | `WS_AP_IA_MainInteraction_030b` |
| `full`: `raw.credential_request_proofs.proofs` | `WS_AP_MS_ProtocolMessages_051a`, `_051b`, `_051c` |
| `full`: `raw.credential_request_proofs.jwt[]` `payload` | `WS_AP_MS_ProtocolMessages_053a`, `_053b`, `_053c`, `_053d` |
| `full`: `raw.credential_request_proofs.jwt[]` `compact` and `key_attestation` | `WS_AP_SM_DeviceBinding_010a`, `_010c`, `_011a`, `_011b` |
| `full`: `raw.credential_request_proofs.attestation[]` | `WS_AP_SM_DeviceBinding_011a`, `_011b` |
| `full`: PAR `response.body.request_uri` and the `/authorize` `query.request_uri` | `WS_AP_IA_MainInteraction_010c`, `WS_AP_IA_Supportive_011a` |
| Attributed nonce `response.body.c_nonce` and `raw.credential_request_proofs` `jwt[].payload.nonce` (`full`) | `WS_AP_SM_DeviceBinding_012a` |
| Attributed nonce `response.body.c_nonce` and `raw.credential_request_proofs` `attestation[].payload.nonce` (`full`) | `WS_AP_SM_DeviceBinding_013a` |
| `issuance_response_scenario.par` omitting `/request_uri`; later `raw.oid4vci_requests` and ledger entries | `WS_AP_IA_Supportive_011b_UF` |
| `issuance_response_scenario.credential` denying with `credential_request_denied`; later `raw.oid4vci_requests` entries | `WS_AP_IA_MainInteraction_031b_UF` |
| `offer_scheme: "haip-vci://"` and `"eu-eaa-offer://"` deeplinks; the session's later `raw.oid4vci_requests` | `WS_AP_IA_Engagement_007a`, `_007b` |
| Default by-value `deeplink` and `GET /sessions/{sessionId}/offer`; the session's later requests | `WS_AP_MS_ProtocolMessages_033a` |
| `offer_mutation` `{"unset":["/credential_configuration_ids"]}`, `raw.credential_offer_delivered`; the absence of later requests | `WS_AP_MS_ProtocolMessages_033c_UF` |
| `offer_mutation` `{"unset":["/credential_issuer"]}` engaged from `/ui/sessions/{sessionId}/engage`; `unattributed_requests` of `GET /sessions/{sessionId}/requests` | `WS_AP_MS_ProtocolMessages_033b_UF` |

#### Credential claim edits and mutations

Both options apply to SD-JWT VC configurations of the static catalogue only, are refused with
`claim_edits_not_enabled` / `credential_mutation_not_enabled` unless the deployment sets
`FCAF_SCENARIOS_ENABLED`, and are refused with `credential_edit_unsupported_for_credential` for an
mdoc or an imported Attestbook credential. An unknown member or value is a `400`
(`invalid_claim_edits`, `invalid_credential_mutation`), so a test cannot pass against an untouched
credential. The applied option is returned by `GET /sessions/{sessionId}` as `claim_edits` and
`credential_mutation`.

`claim_edits` changes the credential before Credo-TS signs it, which therefore stays validly signed:

| Member | Effect |
| --- | --- |
| `set` | `[{name, value?, merge?, sd?}]`: writes a top-level claim, adding it or replacing the fixture's value. A new claim is issuer-signed in clear unless `sd` is `true`; an existing claim keeps its disclosure status unless `sd` is given. `merge` (instead of `value`) deep-merges members into the claim's current object value, for adding to something the test cannot know, such as the holder key in `cnf`. In a `value` or `merge`, `{{url:name}}` becomes the URL of the `type_metadata` document `name`, so a claim can point at a document this service hosts and records; a name that is not one of `type_metadata.documents` is refused. |
| `omit` | Top-level claim names removed. |
| `selective_disclosure` | `false` issues no `_sd`, no `_sd_alg` and no Disclosures. |

`POST /sessions` accepts a body of up to 10 MB, so a claim value can be megabytes (an oversized image
for `WS_AP_MS_Metadata_108`, a credential too large for a URL for `WS_RP_IA_MainInteraction__046`);
every other endpoint keeps the default 100 kB limit.

A `set` entry without `value` keeps the claim's current value, so `{"name": "iss", "sd": true}` moves
the existing `iss` into a Disclosure; the claim must exist, otherwise the Credential Request fails.

Credo-TS 0.8 refuses a missing or non-string `vct`, a `vct` other than the one its credential
configuration advertises, `iss` and `cnf` edits, and `iss`, `nbf`, `exp`, `cnf`, `vct`, `vct#integrity`
and `status` in a Disclosure. An edit that needs any of those is signed with `@sd-jwt/core` instead
(approved for this purpose only): the credential Credo-TS signed is re-issued with the same issuer
key, header and holder binding, and a `credential_resigned` event records it. That path
preserves nested Disclosures of unedited claims; for the degree credential it requires the
`fcaf_metadata_e` fixture. Everything else, including
`sub` and `iat` as Disclosures, is signed by Credo-TS.

`credential_mutation` is `{"defect": <name>}` and breaks every credential of a successful Credential
Response as a string edit after signing, before any response encryption:

| `defect` | Delivered credential |
| --- | --- |
| `omit_trailing_tilde` | the final `~` removed |
| `drop_signature` | issuer-signed JWT of two segments: header and payload |
| `drop_header` | issuer-signed JWT of two segments: payload and signature |
| `alg_none` | `alg: none` and an empty signature |
| `corrupt_signature` | one signature character changed |
| `orphan_disclosure` | an extra well-formed Disclosure whose digest is in no `_sd` |
| `drop_disclosure` | the first Disclosure removed, its digest left in `_sd` |

Each application adds a `credential_mutation_applied` event with `defect`, `request_id`,
`credentials_mutated`, and the `original` and `delivered` responses (redacted per `evidence_mode`).
`credentials_mutated` is `0` when the defect had nothing to act on, for example `drop_disclosure` on a
credential without Disclosures, or when the response was not a success: assert that it is at least `1`.

#### mdoc key authorizations

`mdoc_key_authorizations` sets what the holder key of an issued mdoc may authenticate in
`deviceSigned` (ISO/IEC 18013-5 9.1.2.4), written into the Mobile Security Object as
`deviceKeyInfo.keyAuthorizations` by Credo-TS. It is test-only, mdoc-only (`400
mdoc_key_authorizations_requires_mdoc` for an SD-JWT VC or an imported Attestbook credential),
and `400 invalid_mdoc_key_authorizations` for anything malformed.

| Member | Effect |
| --- | --- |
| `namespaces` | Whole namespaces the holder key may authenticate. |
| `data_elements` | Individual data elements, by namespace: `{"eu.europa.ec.eudi.pid.1": ["family_name"]}`. |

An empty list is meaningful: `{"namespaces": []}` authorizes nothing, which is also what an mdoc without
the member means. For `WS_RP_MS_ProtocolMessages_183`, issue an mdoc that authorizes some elements,
then send a `transaction_data` entry of the Wallet's own type that names an element outside them: the
Wallet must reject the request. The session records what was authorized.

#### JWT VC Issuer Metadata

`jwt_vc_issuer_metadata` makes the SD-JWT VC resolve its issuer key through JWT VC Issuer Metadata
(SD-JWT VC Section 3.5) instead of `x5c`, for the Wallet's issuer-key resolution cases. It follows the
rules of [`claim_edits`](#credential-claim-edits-and-mutations) (test-only, SD-JWT VC, refused for the
degree credential, `400` with `invalid_jwt_vc_issuer_metadata` for anything malformed) and is
refused together with `signing_chain` and with a `claim_edits` entry for `iss`. `{}` selects every
default. The credential Credo-TS issued is re-issued with `@sd-jwt/core`: `iss` is
`https://<host>/jwt-vc-issuers/{session_id}`, `x5c` is removed, `kid` is the issuer key's, and the
claims and holder binding are unchanged.

```json
{
  "jwt_vc_issuer_metadata": {
    "iss_trailing_slash": true,
    "metadata_delivery": "jwks_uri",
    "signing_key": "issuer",
    "kid": "match",
    "documents": { "metadata": { "body": { "issuer": "{{iss}}", "jwks": "{{jwks}}" }, "status": 200 } }
  }
}
```

| Member | Effect |
| --- | --- |
| `iss` | A custom absolute `http` or `https` URL, such as a host that resolves to an internal address (`WS_AP_MS_Metadata_082`-`084`). Nothing is hosted for it, so `documents`, `metadata_delivery` and `iss_trailing_slash` are refused with it. The Wallet's behaviour is then visible only in the credential outcome and the absence of requests here. |
| `iss_trailing_slash` | `iss` ends with `/`, which the Wallet must remove before inserting the well-known segment (`WS_AP_IA_MetadataExchange_003`). |
| `signing_key` | `issuer` (default) signs with the key the metadata publishes; `unrelated` signs with a key published nowhere, so the signature cannot verify. |
| `kid` | `match` (default) carries the published key's `kid`, `mismatch` one no key has, `omit` none. |
| `metadata_delivery` | `jwks` (default) publishes the key inline; `jwks_uri` names a generated `jwks` document. |
| `documents` | `{body, status, content_type, cache_control}` by name, as for [`type_metadata`](#type-metadata). `metadata` replaces the generated well-known document; any other name is served at `GET /jwt-vc-issuers/{session_id}/{name}`. Placeholders `{{iss}}`, `{{jwks}}` (the issuer's public key set), `{{unrelated_jwks}}` (a set of one key that signed nothing), `{{url:name}}` and `{{integrity:name}}`; a JSON string that is exactly `{{jwks}}` or `{{unrelated_jwks}}` becomes the key set object. |

The `metadata` document is served only at `GET /.well-known/jwt-vc-issuer/jwt-vc-issuers/{session_id}`:
the segment inserted between host and path, with no terminating `/`. A Wallet that builds the URL some
other way, for example by appending `/.well-known/jwt-vc-issuer` to `iss`, gets a `404`. Every request
under `/jwt-vc-issuers/{session_id}/` or to the well-known URL is in `GET /sessions/{sessionId}/requests`
with its path, headers and the response served, so the URL the Wallet chose, and whether it fetched at all,
is evidence. `GET /sessions/{sessionId}` returns `jwt_vc_issuer_metadata` with `iss`, `well_known_url`,
`kid_header` and each document exactly as served.

#### Issuer signing chains

`signing_chain` signs the SD-JWT VC under a certificate chain generated for the credential, so a test
can check how a Wallet treats an issuer chain that is deep, or defective in exactly one way. It
follows the rules of [`claim_edits`](#credential-claim-edits-and-mutations) (test-only, SD-JWT VC,
refused for the degree credential, `invalid_signing_chain` for an unknown value). The credential Credo-TS
issued is re-issued with `x5c` replaced by the chain, signed by the end-entity key, and no `kid`; its
claims and holder binding are unchanged. The trust anchor is the issuer's own certificate, which a Wallet
is configured to trust and which is never in `x5c`.

| `signing_chain` | `x5c` | Defect |
| --- | --- | --- |
| `valid` | end-entity | none: the control |
| `three_level` | end-entity, CA | none: end-entity, a CA signed by the anchor key, then the anchor |
| `leaf_not_signed_by_ca` | end-entity | names the anchor, with its distinguished name and key identifier, but another key signed it |
| `intermediate_not_signed_by_anchor` | end-entity, CA | the end-entity is validly signed by a CA that names the anchor but another key signed |
| `self_signed` | one self-signed certificate | not the issuer's, and no Wallet trusts it; the signature matches |

`GET /sessions/{sessionId}` then returns `signing_chain.certificates`: each certificate's `role`
(`end_entity`, `intermediate`, `trust_anchor`), whether it is `in_x5c`, `subject`, `issuer`,
`sha256_fingerprint`, and subject and authority key identifiers as hex and base64url. A DCQL
`trusted_authorities` entry of type `aki` can be built from them: `three_level` puts a distinct
identifier in the end-entity, the CA and the anchor. A `credential_resigned` event records the use.

The anchor is the issuer certificate this service already has, which is not a CA certificate (it has
no `keyCertSign`), so a Wallet whose X.509 library enforces that rejects even `valid`. Issue `valid`
first: if the Wallet rejects it, a rejection of another variant says nothing about its defect.

#### Recipes

- `WS_RP_MS_Metadata_067`, a claim the Type Metadata marks mandatory that is not selectively disclosable:
  `type_metadata.documents.type.body` with `"claims":[{"path":["family_name"],"mandatory":true,"sd":"never"}]`,
  and `claim_edits: {"set":[{"name":"family_name","sd":false}]}`, which keeps the claim's value and
  issues it in clear.
- `WS_RP_SM_PrivacyMechanisms_002`, a holder key that carries an `x5u` the Wallet must not fetch:
  a `type_metadata` document `x5u` (any body, any `content_type`) and
  `claim_edits: {"set":[{"name":"cnf","merge":{"jwk":{"x5u":"{{url:x5u}}","x5t#S256":"<base64url>"}}}]}`.
  The holder key's own members stay; whether the Wallet fetched `x5u` is in
  `GET /sessions/{sessionId}/requests`.

#### Type Metadata

For FCAF's logical `default_credential_E`, set `fixture_id: "fcaf_metadata_e"` and
`status_list_enabled: true` on a degree SD-JWT session with `FCAF_SCENARIOS_ENABLED`. It adds
`attribute_A` (42), `attribute_B` ("example"), `attribute_C` ("2000-01-01"), `attribute_E`
(two strings), and `attribute_F` (two string properties). A, B and C, each E element, and each
F property are selectively disclosable; E and F themselves are not.

`type_metadata` makes the issued SD-JWT VC point at SD-JWT VC Type Metadata that this service serves
under the test's control, for the Wallet's metadata, caching, `extends`, integrity and rendering cases.
It follows the rules of [`claim_edits`](#credential-claim-edits-and-mutations) (test-only, SD-JWT VC,
`400` with `invalid_type_metadata` for anything malformed); the degree credential accepts it only with
the `fcaf_metadata_e` fixture.

```json
{
  "type_metadata": {
    "documents": {
      "primary": {
        "body": { "vct": "{{url:primary}}", "extends": "{{url:base}}", "extends#integrity": "{{integrity:base}}" },
        "cache_control": "max-age=60"
      },
      "base": { "body": { "vct": "{{url:base}}" }, "status": 200, "content_type": "application/json" }
    },
    "vct": "primary",
    "vct_integrity": "valid"
  }
}
```

The credential then carries `vct` = `https://<host>/type-metadata/{session_id}/primary` and
`vct#integrity` of that document's bytes. A document's `body` is JSON, or a string served verbatim (for
a non-JSON or corrupt document); `status`, `content_type` (default `application/json`) and
`cache_control` (default none) are sent as given, with no `ETag`. `{{url:name}}` and
`{{integrity:name}}` in a body become that document's URL and `sha256-...` integrity; an unknown name or
a circular integrity reference is refused. `vct_integrity` is `valid` (default), `invalid` (the digest of
other bytes), `malformed` (not an integrity string) or `omit`.

`reuse_session` instead takes another session that serves its own documents: the new credential carries
its `vct` and `vct#integrity`, serves nothing itself, and every fetch stays on the first session. Issue
two credentials of the same type this way to see whether a Wallet caches.

`GET /sessions/{sessionId}` returns `type_metadata` with each document's `url`, `status`,
`content_type`, `cache_control`, exact `body` and `integrity`. Every Wallet request to
`/type-metadata/{session_id}/{name}` is listed in `GET /sessions/{sessionId}/requests` with its time,
headers and the response served, so a count of fetches (or none) is evidence.

Credo-TS issues only the `vct` its credential configuration advertises, so this `vct` differs from the
one in Credential Issuer Metadata; the credential is re-issued with `@sd-jwt/core` as described above.

#### Issuer response scenarios

`issuance_response_scenario` controls what the Wallet receives from the session's PAR and Credential
endpoints, so a test can check how a Wallet reacts to a defective or refusing issuer. It is refused
with `issuance_response_scenario_not_enabled` unless the deployment sets `FCAF_SCENARIOS_ENABLED`,
and with `invalid_issuance_response_scenario` when the shape, an endpoint name, a member, or a
pointer is not valid. Each of `par` and `credential` takes the members of the verifier's
[`response_scenario`](#verifier-response-scenarios) plus `omit_parameters`:

| Member | Effect |
| --- | --- |
| `status` | The delivered HTTP status, 100 to 599. |
| `content_type` | The delivered media type. |
| `body` | The exact delivered body, replacing the response Credo-TS produced. |
| `extra_parameters` | Members merged into the produced JSON body. |
| `omit_parameters` | RFC 6901 JSON Pointers removed from the produced JSON body, after `extra_parameters`. |

The required FCAF cases are data, not named modes:

```json
{ "issuance_response_scenario": { "par": { "omit_parameters": ["/request_uri"] } } }
```

delivers the PAR `201` with `expires_in` and no `request_uri`, and

```json
{ "issuance_response_scenario": { "credential": {
  "status": 400, "content_type": "application/json",
  "body": "{\"error\":\"credential_request_denied\"}" } } }
```

answers every Credential Request with that Credential Error Response.

The scenario is applied at the HTTP boundary only. Credo-TS still handles the request and its state
moves as usual, so the session's `status` and `checks` describe what really happened: a denied
Credential Request whose credential Credo issued leaves the session `credential_issued`. When the
Wallet asked for an encrypted Credential Response, the scenario is applied to the plaintext first:
a delivered 2xx response is then encrypted, while a delivered error status, such as the 400 above,
is sent as plain JSON because Credential Error Responses are never encrypted (OpenID4VCI 1.0
Section 8.3.1). Each application logs an
`issuance_response_scenario_applied` event with `endpoint`, `request_id` (the
`raw.oid4vci_requests` entry), the `scenario`, and `original` and `delivered` responses, each
`{status, content_type, body}` with the body redacted for the session's evidence mode. The
delivered response is also the request's captured `response`. Every later request of the session,
including a retried `/token` or `/credential`, is attributed and captured as usual; a request that
carries nothing identifying the session, such as an `/authorize` without the omitted `request_uri`,
stays in the ledger with `session_id: null`.

## OpenID4VP presentation capture

### Create and inspect a session

`POST /openid4vp/sessions` creates a verifier session. Its optional JSON body accepts:

| Field | Values / shape | Default |
| --- | --- | --- |
| `scheme` | URL-scheme prefix, such as `openid4vp://` | `openid4vp://` |
| `request_uri_method` | Any string; OpenID4VP defines case-sensitive `get`, `post` | `get` |
| `client_id_scheme` | `x509_hash`, `x509_san_dns`, `decentralized_identifier`, `verifier_attestation`, `redirect_uri`, `openid_federation` (when enabled) | `x509_hash` |
| `verifier_attestation` | Object; requires `client_id_scheme: "verifier_attestation"` | Attestation with the real subject, the fixture issuer, and no `redirect_uris` |
| `request_delivery` | `by_reference`, `by_value`, `plain`, `multisigned` (DC API only) | `by_reference` |
| `response_type` | `vp_token`, `vp_token id_token`, `code` | `vp_token` |
| `response_mode` | `direct_post`, `direct_post.jwt`, `dc_api`, `dc_api.jwt` | `direct_post.jwt` |
| `presentation_request` | Request-object claim overrides | — |
| `dcql_query` | DCQL query object, or `null` to omit the parameter from the wallet-facing request | Default query |
| `state` | `null` to omit the parameter from the request; any other value is rejected with `invalid_state` | Generated per request |
| `scopes` | A string or string array | — |
| `transaction_data` | Array of transaction data entries, or any other JSON value | — |
| `verifier_info` | JSON value | — |
| `client_metadata` | Object whose members override generated verifier metadata, or `null` to omit the parameter; top-level only | Generated verifier metadata |
| `redirect_uri` | Absolute URI returned to the Wallet after a successful presentation; omitted from `direct_post` and `direct_post.jwt` Authorization Requests; use `{{base_url}}/openid4vp/redirect` for a capture redirect page | — |
| `allow_undecryptable_response` | `true` to publish a `client_metadata` object that omits the verifier encryption key | `false` |
| `request_mutation` | Deliberate JSON Pointer edits to the wallet-facing request; test-only | — |
| `request_behavior` | Request-delivery behaviour that is not a payload value; test-only | — |
| `response_scenario` | HTTP response the verifier returns after a presentation; test-only | — |

`request_uri_method` is valid only with `request_delivery: "by_reference"`. The service preserves any supplied string in the deeplink, including values other than the OpenID4VP-defined, case-sensitive `get` and `post`, exclusively to create malformed requests for wallet negative tests. `by_value` supplies a signed Request Object in `request`; `plain` supplies the Authorization Request's URL-encoded parameters directly in the deeplink and omits `request`, `request_uri`, and `request_uri_method`; `multisigned` applies only to the DC API response modes. `response_type`, top-level DCQL, scopes, transaction data, and verifier information are used to construct the wallet-facing request. Inspect the returned `authorization_request` to confirm the exact claims.

With `request_uri_method: post`, a Wallet whose `wallet_metadata` carries `jwks` receives the signed Request Object encrypted as a Nested JWT (`alg: ECDH-ES`, `cty: JWT`) to the first public EC or X25519 key usable for ECDH-ES. OpenID4VP 1.0 Section 5.10 names only `jwks` for Request Object encryption; the algorithm lists are a maintainer decision, consulted in this order for `enc` and, independently, for `alg`:

| Order | `enc` list | `alg` list | Recorded source |
| --- | --- | --- | --- |
| 1 | `request_object_encryption_enc_values_supported` | `request_object_encryption_alg_values_supported` | `request_object` |
| 2 | `authorization_encryption_enc_values_supported` | `authorization_encryption_alg_values_supported` | `authorization_encryption` |
| 3 | neither present: `A128GCM` | neither present: `ECDH-ES` | `default` |

The first list present decides: the first value the Wallet lists in it that is one of `A128GCM`, `A192GCM`, `A256GCM`, `A128CBC-HS256`, `A192CBC-HS384`, and `A256CBC-HS512` is the `enc`, and it must include `ECDH-ES` for `alg`. A list that cannot be met is answered `400 {"error":"invalid_request","error_description":"…"}` naming the list, and recorded as `vp_request_object_encryption_unsupported`; it never falls through to the next source. A successful encryption is recorded as `vp_request_object_encrypted` with `alg`, `enc`, the recipient `kid` (or `null`), `alg_source`, and `enc_source`; the same object is kept in the capture as `request_object_encryption`, with the JWE in `raw.authorization_request_jwe` and the enclosed signed JWT in `raw.authorization_request_jwt`.

`dcql_query: null` omits the query from the request the Wallet receives, which is how a Section 5.1 scope-based request is sent: combine it with `scopes`. The Verifier keeps a query regardless, because the Authorization Response is matched against the request object this service signs, so a presentation returned for a scope-only request still verifies. The kept query appears in `authorization_request` and the delivered request in `raw.authorization_request_delivered`. Scope values are caller-supplied and resolved by the Wallet's profile; this service defines none.

`require_cryptographic_holder_binding` belongs to each credential entry in `dcql_query`, not at
the request top level. The service carries it unchanged into the signed query; `false` requests a
presentation without cryptographic holder binding where the Wallet and credential format permit it.
For a session whose query sets `false` on any credential entry, an SD-JWT VC presentation with no Key
Binding JWT is verified (issuer signature, disclosures and DCQL match) and accepted; the checks then
report `holder_binding_verified: false` and `nonce_verified: false`, because the nonce and audience
are proven only by a Key Binding JWT. With `true` or no value, such a presentation is rejected, and a
Key Binding JWT that is present is always verified. A credential without `cnf` to present this way
comes from [`claim_edits`](#credential-claim-edits-and-mutations) with `{"omit": ["cnf"]}`.

`state: null` omits `state` from the Authorization Request and from the request the Verifier
checks the response against, so a response without `state` is accepted. OpenID4VP Section 5.3
makes `state` mandatory when any credential entry sets `require_cryptographic_holder_binding: false`
and the request does not use the DC API. The service still lets you create that request, but it
captures the response as `presentation_invalid` with a Section 5.3 error, alongside Credo-TS's own
checks. DC API requests never carry `state`. A response to a request without `state` must be
posted to the session's `response_uri`; `POST /openid4vp/response` selects the session by `state`.

`verifier_info` is delivered exactly as supplied. OpenID4VP Section 5.11 leaves the format and semantics of these attestations to ecosystems and profiles, so this service signs none of its own. To bind a key-bound attestation to the request, read the Client Identifier from `/openid4vp/client-identifiers`, choose the `nonce`, sign the attestation and its proof of possession over that `nonce` and Client Identifier in the structure the profile defines, then create the session with the same `nonce` and the whole `verifier_info` array. A missing `nonce` or `client_id` in the proof, a broken signature, and an unrecognised format are all differences in what the caller signs.

Each decoded SD-JWT VC presentation carries `digest_algorithm`, the credential's `_sd_alg` defaulted to `sha-256` when the issuer omitted it, since that value is absent from the disclosed claims but determines the digest algorithm a Wallet needed to support.

A session that sent transaction data records `checks.transaction_data_verified`: `true` when the presentation was accepted, which includes the Section 8.4 binding Credo-TS verifies from the signed request object; `false` when the presentation was rejected with `invalid_transaction_data`; and `null` when no transaction data was sent, or when the presentation failed for an unrelated reason that says nothing about the binding. The binding requires the Wallet to return, in `transaction_data_hashes`, a hash of each base64url-encoded entry that applies to the presented Credential, using an algorithm the entry offered in `transaction_data_hashes_alg`.

Entries of a `transaction_data` array that are JSON objects are base64url-encoded as OpenID4VP Section 5.1 requires, so a caller supplies the entry it wants the Wallet to decode; entries of any other type, strings included, are delivered exactly as supplied, and a `transaction_data` value that is not an array is passed through untouched. Use `request_mutation` on `/transaction_data` to deliver a parameter that bypasses encoding entirely.

`scheme`, `request_uri_method`, `client_id_scheme`, `request_delivery`, `response_mode`, `client_metadata`, and `redirect_uri` are top-level fields only. They select how the service builds, signs, and delivers the request instead of being request-object claims, so nesting any of them inside `presentation_request` has no effect and is not reported as an error. `redirect_uri` is returned only in a successful direct-post response after the service adds its fresh response code. In particular, a `client_metadata` value inside `presentation_request` is discarded and the generated verifier metadata is used. Only `response_type`, `dcql_query`, `nonce`, `state`, `scopes`, `transaction_data`, and `verifier_info` are honoured in both positions, and a top-level `response_type` wins over a nested one.

`client_id_scheme: "x509_san_dns"` signs the request with the existing verifier certificate and uses its DNS Subject Alternative Name as the Client Identifier value. `client_id_scheme: "decentralized_identifier"` signs with a separate `did:web` key and publishes its DID Document at `/openid4vp/did.json`. `client_id_scheme: "verifier_attestation"` signs with the request key but publishes no certificate: the request object's `jwt` JOSE header carries a Verifier Attestation JWT whose `sub` is the Client Identifier after the prefix, whose `cnf.jwk` is the request signing key, and whose `iss` is the fixture attestation issuer published at `/openid4vp/verifier-attestation-issuer/jwks.json`. The optional `verifier_attestation` object sets `subject`, `issuer`, `redirect_uris`, extra `claims`, or `signature: "corrupt"`; the last requires `FCAF_SCENARIOS_ENABLED`, and supplying the object under any other client identifier prefix is refused with `verifier_attestation_requires_verifier_attestation_client_id`. `client_id_scheme: "redirect_uri"` creates an unsigned request and therefore requires `request_delivery: "plain"`; signed and by-reference delivery are rejected. The default remains the certificate hash prefix, `x509_hash`. It needs a `dNSName` equal to the host of `response_uri`: a verifier certificate without one, as a certificate issued by the EUDI service-provider registry is, is refused with `400 x509_san_dns_requires_dns_san`, and one whose names do not include that host with `400 x509_san_dns_host_mismatch`, each with an `error_description`.

An entry of `verifier_attestation.redirect_uris` equal to the literal `{{response_uri}}` is replaced with the session's own `response_uri` at session creation, so a caller can request an attestation whose `redirect_uris` names it. A DC API session has no `response_uri` and refuses the placeholder with `response_uri_placeholder_unsupported_for_dc_api`. The capture records the attestation content as signed, placeholder resolved, in `verifier_attestation`. A `verifier_attestation` request does not depend on the verifier certificate's Subject Alternative Names: a deployed certificate with only a URI SAN works, because the certificate is never delivered under this prefix.

When `dcql_query` is `null`, the service omits it from the wallet-facing request. Credo retains the normal default query only as internal verification-session state; a wallet response to this deliberately incomplete request may not validate.

With `FEDERATION_ENABLED=true`, `{"client_id_scheme":"openid_federation"}` requests a signed Request Object with `client_id` set to `openid_federation:{public_base_url}/openid4vp`. Use `by_reference` or `by_value` with `direct_post` or `direct_post.jwt`. Plain delivery returns `400 openid_federation_requires_signed_request`, DC API modes return `400 client_id_scheme_unsupported_for_dc_api`, and a disabled federation returns `400 unsupported_client_id_scheme`.

A Wallet resolves the Trust Chain by fetching `{public_base_url}/openid4vp/.well-known/openid-federation`, which names no session. Each fetch is recorded as a `vp_federation_entity_configuration_retrieved` event on every `openid_federation` session created in the 120 seconds before it, with the request's method, target and headers and `candidate_sessions`, the number of sessions it was recorded on: `1` means the fetch can only belong to that session. A session older than the window, or one that does not use the prefix, never receives it.

Under [OpenID4VP §5.9.3](https://openid.net/specs/openid-4-verifiable-presentations-1_0.html#section-5.9.3), the Wallet ignores inline `client_metadata`, including overrides, and resolves the Trust Chain from `authority_hints`. Use the resulting `openid_credential_verifier.jwks` to verify the Request Object by `kid` and encrypt responses to the persistent `use: "enc"` key. `client_metadata: null` is allowed even with `direct_post.jwt` under this prefix. No `trust_chain` is sent.

For other prefixes, if `client_metadata` is absent, the service uses its generated metadata. `null` omits the parameter for unencrypted responses.

An object overrides individual members of the generated metadata rather than replacing the whole object. A member you supply wins, a member you omit keeps its generated value, and a member set to `null` is dropped from the wallet-facing request. The merge is one level deep, so supplying `jwks` replaces the entire key set instead of editing individual JWK members. This is how the advertised response encryption is narrowed for wallet tests that require a specific JWE `enc`:

```json
{ "response_mode": "direct_post.jwt",
  "client_metadata": { "encrypted_response_enc_values_supported": ["A128GCM"] } }
```

The generated `jwks` and `vp_formats_supported` survive that request untouched, so the Wallet has exactly one content-encryption choice and the service still decrypts the response.

For non-federated `direct_post.jwt`, the merged metadata must still publish the session's generated verifier encryption public key. Keys are compared by RFC 7638 thumbprint, which covers the public key material only, so optional JOSE members such as `alg`, `use`, and `kid` may be altered or omitted. Because that key is minted inside the same `POST /openid4vp/sessions` call that returns it, a caller cannot reproduce it: omit `jwks` to keep it, and expect `invalid_client_metadata` when `jwks` is replaced or set to `null` without the flag below.

`allow_undecryptable_response: true` waives that check and publishes the supplied `jwks` verbatim, including a foreign or static key. It exists only to build requests that no wallet should answer, such as advertising a key the Verifier does not hold, omitting the key entirely, or reusing one key across sessions. The service can then no longer decrypt a `direct_post.jwt` response, and a wallet that answers anyway is captured as a decryption failure. It requires a `client_metadata` object and is otherwise rejected with `allow_undecryptable_response_requires_client_metadata`. Whenever a `direct_post.jwt` request goes out without the verifier encryption key, the session records a `vp_undecryptable_response_allowed` event.

The `201` response includes `session_id`, delivery and response settings, `deeplink`, `authorization_request`, and `status: "created"`. A redirect session also includes `request_uri`, `request_uri_method`, `response_uri`, and `scheme`; a DC API session omits those and includes `dc_api_request` instead.

When `redirect_uri` is supplied, the service appends a fresh 128-bit `response_code` query parameter and returns the resulting URI in the session-creation response. It omits the URI from `direct_post` and `direct_post.jwt` Authorization Requests. After a successful wallet submission, the response endpoint returns `200`, `Cache-Control: no-store`, and `{ "redirect_uri": "..." }`; the Wallet must redirect the user agent to it. A Wallet Authorization Error Response, including `invalid_request` for a malformed request, is captured as `presentation_invalid` but is acknowledged with `200`, `Cache-Control: no-store`, and `{}` as OpenID4VP Section 8.2 requires. For `direct_post.jwt` the error may arrive inside the encrypted `response` or, from a Wallet unable to encrypt, unencrypted as Section 8.3.1 permits; an unencrypted VP Token is still rejected. Invalid VP Tokens retain the normal `400` error response. The exact template `{{base_url}}/openid4vp/redirect`, or the equivalent concrete service URI, creates a service-hosted capture page. It displays the received `response_code` for both valid and invalid visits. A valid visit must include the generated `response_code`; it returns a `200` confirmation page and records `redirect_uri_visited_at` and `redirect_uri_visit_count` in the VP session.

| Method | Path | Purpose |
| --- | --- | --- |
| `GET` | `/openid4vp/did.json` | Verifier `did:web` Document used by `client_id_scheme: "decentralized_identifier"`. |
| `GET` | `/openid4vp/.well-known/openid-federation` | Self-signed verifier Entity Configuration (`application/entity-statement+jwt`) with `iss` and `sub` equal to `{public_base_url}/openid4vp`. Returns `404` when federation is disabled. |
| `GET` | `/openid4vp/client-identifiers` | Client Identifier presented under each supported prefix, for binding a caller-signed `verifier_info` attestation. |
| `GET` | `/openid4vp/verifier-attestation-issuer/jwks.json` | Public key of the fixture issuer of Verifier Attestation JWTs, for configuring a Wallet to trust it. |
| `GET` | `/openid4vp/sessions/{sessionId}` | Full current presentation capture. |
| `GET` | `/openid4vp/sessions/{sessionId}/deeplink` | `{ deeplink, authorization_request }`; records a deeplink event. |
| `GET` | `/openid4vp/sessions/{sessionId}/events` | Chronological presentation events. |
| `GET` | `/openid4vp/redirect?response_code=...` | Service-hosted capture redirect page created from the `redirect_uri` template. |

### Deliberate request mutations

`request_mutation` produces the malformed, incomplete, or self-contradicting Authorization
Requests that FCAF negative tests require, as data rather than as named scenarios. It is refused
with `request_mutation_not_enabled` unless the deployment sets `FCAF_SCENARIOS_ENABLED=true`, and
with `invalid_request_mutation` when the shape, a target name, or a pointer is not valid.

```json
{
  "request_mutation": {
    "request_object": { "unset": ["/response_uri"], "set": { "/state": null } },
    "request_object_header": { "set": { "/typ": "jwt" } },
    "outer_request": { "set": { "/client_id": "x509_hash:other" } },
    "verification_applies": false
  }
}
```

| Target | Edits |
| --- | --- |
| `request_object` | The signed Request Object payload. |
| `request_object_header` | The Request Object JOSE header. |
| `outer_request` | The deeplink query parameters, or the DC API `data` member. |

Members are addressed by RFC 6901 JSON Pointer; dotted paths are rejected, because protocol object
keys such as the mdoc namespace `eu.europa.ec.eudi.pid.1` and the credential format `dc+sd-jwt`
contain dots and plus signs. `set` writes any JSON value, including `null` and a wrong type;
`unset` removes the member, which `null` does not. Writes precede removals.

The mutation applies to the wallet-facing copy only. `authorization_request` keeps the request the
service generated and remains the basis of presentation verification, including the nonce, state,
and client identifier it expects; the Request Object is signed twice when a mutation is present, so
the copy the verifier reasons about is never the mutated one. Evidence:

| Field | Content |
| --- | --- |
| `authorization_request` | The generated request, unmutated. |
| `request_mutation` | The mutation as supplied. |
| `raw.authorization_request_delivered` | The mutated Request Object payload that was signed and served. |
| `raw.authorization_request_jwt` | The signed Request Object as served to the Wallet. |
| `raw.outer_request_delivered` | The delivered outer parameters, recorded for every session. |
| `vp_request_mutation_applied` event | The pointers touched and the recorded `verification_applies`. |

`verification_applies` is captured as evidence and never enforced; the verifier keeps its normal
checks in all cases.

### Confirmed FCAF protocol variants

Existing controls cover these FCAF protocol variants; they do not need a
separate service mode:

* **Client metadata:** an unrecognised member may be supplied normally; mutate
  `/client_metadata` to deliver a non-object value; or mutate a non-key member
  such as `/client_name` outside `client_metadata`.
* **Client identifiers:** mutate `/client_id` in both `request_object` and
  `outer_request` to deliver signed `redirect_uri:`, `origin:`, or unsupported
  prefixes. For a plain Authorization Request, mutate only the outer client
  identifier to an HTTPS value; the deeplink then has neither `request` nor
  `request_uri`.
* **Direct-post response:** the normal verifier response is HTTP `200` with an
  empty JSON object and no `redirect_uri`; its exact delivered form is captured
  in `raw.presentation_response_verifier_http`.

The session capture preserves the generated request separately from the
delivered request. Read the delivered fields and captured Wallet response to
evaluate the Wallet; do not infer its result from the selected mutation.


### Request-delivery behaviours

`request_behavior` selects a variation that is not a payload value, so no pointer edit can express
it. It is gated by the same `FCAF_SCENARIOS_ENABLED` flag, refused with
`request_behavior_not_enabled` when the flag is off and `invalid_request_behavior` when the shape
is not valid, recorded under `request_behavior`, and logged as `vp_request_behavior_applied`.

| Behaviour | Effect |
| --- | --- |
| `{"signature":"corrupt"}` | The delivered Request Object carries a signature that does not verify. The request is signed by the normal path first and the signature value is then invalidated, so the JWS stays well formed and the Wallet rejects it on the signature. Applies to `request_uri` retrieval, a `by_value` deeplink, the DC API `request` member, and a `wallet_nonce` re-sign. Refused with `signature_behavior_requires_a_signed_request` for the `redirect_uri` client identifier prefix. |
| `{"signing_algorithm":"PS384"}` | The Request Object is signed with the persistent RSA verifier key under PS384 (`WS_RP_SM_RpIntegrity_CryptographicSignature_007`). The `x509_hash` Client Identifier names the RSA certificate, which is the `x5c` leaf, and the verifier expects the response under it, so this is a valid request that differs only in algorithm and key. `verifier/verifier-rsa-private-jwk.json` and `verifier-rsa-certificate.pem` are created by `init` when `FCAF_SCENARIOS_ENABLED` is set; without them the session is refused with `verifier_rsa_material_not_configured`. A Wallet must be configured to trust that certificate, once, like the ES256 verifier certificate. Requires `x509_hash`; excludes `signing_key` and `certificate_chain`; not available with `request_delivery: "multisigned"`. |
| `{"signing_key":"unrelated"}` | The Request Object is signed with a key that is not the one bound to the advertised client identifier; the certificate in `x5c` and the DID document are untouched. Requires a signed request. |
| `{"certificate_chain":"unrelated_self_signed"\|"untrusted_root"\|"incomplete_chain"}` | A generated X.509 chain replaces `x5c`: one self-signed leaf, a leaf plus an untrusted generated root, or a leaf whose issuer is absent. The request is signed by that chain's leaf key and the `x509_hash` Client Identifier is recomputed from the new leaf, so the chain is the only defect. Requires `client_id_scheme: "x509_hash"`, otherwise `certificate_chain_requires_x509_hash_client_id`. Note that the delivered Client Identifier changes, so a presentation that does arrive fails audience verification. |
| `{"certificate_chain":"with_trust_anchor"}` | Negative fixture for `WS_RP_SM_RpIntegrity__025`, where the Wallet is expected to reject the request: `x5c` is `[deployed verifier certificate, configured CA certificate]` and the request is signed by the normal verifier key, so the `x509_hash` Client Identifier is unchanged and the trust anchor inside `x5c` is the only defect. The CA is the operator-supplied PEM at `verifier/verifier-ca-certificate.pem` in the data directory; it is never generated or fetched. Without it the control is refused with `400 {"error":"verifier_ca_certificate_not_configured",…}`. Credo's X.509 chain validation must confirm that the CA issued the deployed certificate (signature, validity, basic constraints, key usage); otherwise, or when the file does not parse, it is refused with `400 {"error":"verifier_ca_certificate_invalid","error_description":"…"}`, so a broken chain never becomes a second defect. Requires `client_id_scheme: "x509_hash"`. The delivered chain is in the `x5c` header of `raw.authorization_request_jwt`, as for the other chains, and a presentation a Wallet sends anyway still verifies. |
| `{"multisigned_placement":{"client_id":"payload","verifier_info":"payload","nonce":"protected_header"}}` | Each member is optional. Requires `request_delivery: "multisigned"`. `client_id` moves the x509_hash Client Identifier into the shared payload and out of every protected header; `verifier_info` puts the supplied `presentation_request.verifier_info` in the payload (multisigned delivery otherwise refuses it) and in no header; `nonce` moves the nonce from the payload into every protected header. Both signatures stay valid. For `WS_RP_MS_ProtocolMessages_179`, `_180` and `_182`; the delivered JWS JSON is `dc_api.request.data.request`. |
| `{"wallet_nonce":"echo"\|"mismatch"\|"omit"}` | How the POST Request URI flow answers the supplied `wallet_nonce`: echo it, return a fresh unrelated value, or leave the parameter out. `echo` is the default. The `vp_request_retrieved` event records `wallet_nonce_present`, `wallet_nonce_behavior`, and `wallet_nonce_returned`. Answering a `wallet_nonce` re-signs the Request Object, which otherwise stays the one originally delivered: same signer and Client Identifier, same mutations, same withheld `dcql_query`. A `request_object` mutation of `/wallet_nonce` still overrides the answered value. |
| `{"request_uri_response":{"status":…,"content_type":"…","body":"…"}}` | Serve the Request URI with a wrong status, media type, or body; each member is optional. It applies to both GET and POST Request URI retrieval. The Request Object is still generated and kept in `raw.authorization_request_jwt`; the raw retrieval and response actually delivered are recorded in `raw.request_uri_http` and `raw.request_uri_response_http`. |
| `{"request_object_encryption":"none"}` | Serve the signed Request Object unencrypted even when the Wallet's POST Request URI `wallet_metadata` asks for encryption; recorded as `vp_request_object_encryption_skipped`. |

### Verifier response scenarios

`response_scenario` controls the HTTP response returned to the Wallet after it submits an
Authorization Response, at both `POST /openid4vp/sessions/{sessionId}/response` and
`POST /openid4vp/response`. It is gated by `FCAF_SCENARIOS_ENABLED`, refused with
`response_scenario_not_enabled` when the flag is off and `invalid_response_scenario` when the shape
is not valid.

| Member | Effect |
| --- | --- |
| `status` | The delivered HTTP status, 100 to 599. |
| `content_type` | The delivered media type, for example `text/plain`. |
| `body` | The exact delivered body, replacing the normal JSON body. |
| `extra_parameters` | Members merged into the normal JSON body, for an unrecognised response parameter or an error member. |

The scenario is applied at the HTTP boundary and nowhere else. The verification result, session
status, and `checks` are recorded before it and are unaffected: a test-selected `400` does not mark
a valid presentation invalid, and a test-selected `200` does not mark an invalid one verified. The
delivered response is recorded in `raw.presentation_response_verifier_http`, the selection in
`response_scenario`, and a `vp_response_scenario_selected` event is logged at session creation.

### Digital Credentials API presentation

`response_mode: "dc_api"` or `"dc_api.jwt"` presents over the W3C Digital Credentials API, as
defined in OpenID4VP 1.0 Appendix A. The response mode alone selects the flow; there is no
separate transport field.

`request_delivery` decides how the request reaches the browser rather than how it reaches a
wallet: `by_value` — the default for DC API — produces a signed Request Object carrying `client_id`
and `expected_origins`, `multisigned` produces the same request signed under two Client
Identifiers, `plain` produces unsigned request parameters with neither, and `by_reference` is
rejected with `request_delivery_unsupported_for_dc_api`. `multisigned` is rejected outside the DC
API response modes with `multisigned_request_delivery_requires_dc_api`, with a `client_id_scheme`
other than `x509_hash` with `client_id_scheme_unsupported_for_multisigned`, with `verifier_info`
with `verifier_info_unsupported_for_multisigned`, and with signature-altering behaviours with
`signature_behavior_unsupported_for_multisigned`.
`client_id_scheme: "redirect_uri"` is rejected with `client_id_scheme_unsupported_for_dc_api`
because a signed DC API request requires a `client_id`, and `request_uri_method` is rejected with
`request_uri_method_unsupported_for_dc_api`. A DC API request carries no `request_uri`,
`request_uri_method`, `response_uri`, `redirect_uri`, `state`, or `aud`.

`dc_api_request` in the `201` response is the browser invocation payload:

```json
{
  "deeplink": "https://test-issuer-verifier.credimi.io/ui/openid4vp/sessions/sess_123/dc_api_presentation",
  "dc_api_request": {
    "protocol": "openid4vp-v1-signed",
    "data": { "request": "eyJhbGciOiJFUzI1NiIsInR5cCI6Im9hdXRoLWF1dGh6LXJlcStqd3QiLC..." }
  }
}
```

Pass it as one entry of `navigator.credentials.get({ digital: { requests: [ ... ] } })`. For
`plain` delivery the protocol is `openid4vp-v1-unsigned` and `data` holds the Authorization
Request parameters themselves. For `multisigned` delivery the protocol is
`openid4vp-v1-multisigned` and `data.request` is a JWS JSON Serialization object (Appendix
A.3.2.2): the `payload` omits `client_id`, and `signatures` holds one entry signed with the
`x509_hash` certificate key (`x5c`) and one with the `decentralized_identifier` did:web key (`kid`),
each carrying its `client_id` in the protected header.

`deeplink` keeps its field name and string type, but for DC API it is the HTTPS URL of this
service's presentation page rather than a wallet invocation URL. It is built from the configured
public base URL (`PUBLIC_BASE_URL`, defaulting to `issuer_base_url`) and never from a request
`Host` header. The operator UI renders the usual QR code for it; scanning that code opens a
webpage, and the wallet is invoked only from the button press on that page.

| Method | Path | Input | Result |
| --- | --- | --- | --- |
| `GET` | `/ui/openid4vp/sessions/{sessionId}/dc_api_presentation` | — | Unauthenticated presentation page carrying only this session's `dc_api_request`. Requires `GUI_ENABLED`. |
| `POST` | `/openid4vp/sessions/{sessionId}/response` | The wallet's Authorization Response as JSON or form | Same endpoint as the redirect flows, with no `state` required. |
| `POST` | `/openid4vp/sessions/{sessionId}/dc_api_invocation` | `outcome` plus optional `error_name`, `error_message`, `response_returned`, `vp_token_present` | `202` and `{ "status": "dc_api_invocation_reported" }`; records why the invocation produced no Authorization Response. |

`outcome` is one of `api_unavailable`, `rejected`, `no_vp_token`, or `failed`, and is captured
under `dc_api.invocation` together with the reported `DOMException` name and message, whether a
response object came back, whether it contained a `vp_token`, and the browser `Origin`. This is
the evidence a HAIP wallet leaves when it refuses the unencrypted `dc_api` response mode, and it
is deliberately distinct from a verification failure over a real response: `checks` stays
untouched and the session status becomes `dc_api_invocation_reported`. A wallet refusal and an
End-User cancellation are indistinguishable through the browser API, so `rejected` records what
the browser reported without asserting which occurred.

DC API verification is origin-bound: the expected SD-JWT VC Key Binding JWT audience is
`origin:<origin>` and the mdoc session transcript uses the `OpenID4VPDCAPIHandover` over the bare
origin, the request nonce, and — only for `dc_api.jwt` — the thumbprint of the verifier's
response-encryption key. The origin is the session's configured one; a submission whose `Origin`
header disagrees is refused with `403 unexpected_dc_api_origin`.

A DC API presentation window lasts 10 minutes. A submission after the first captured presentation
is refused with `409 vp_session_already_completed`, and one after the window closes with
`400 vp_session_expired`. `GET` and `POST /openid4vp/sessions/{sessionId}/request` return
`404 vp_request_uri_not_available_for_dc_api`, so a DC API session never records a request_uri
retrieval. Redirect sessions keep their existing behaviour, including recording repeated wallet
submissions.

### Wallet-facing request and response endpoints

| Method | Path | Input | Result |
| --- | --- | --- | --- |
| `GET` | `/openid4vp/sessions/{sessionId}/request` | — | Signed request object with media type `application/oauth-authz-req+jwt`; marks the request as retrieved. |
| `POST` | `/openid4vp/sessions/{sessionId}/request` | Form payload; `wallet_nonce` and `wallet_metadata` are recognized and other fields are captured | Signed request object, encrypted when `wallet_metadata` carries `jwks`; `400 invalid_request` when that encryption requirement cannot be met. Use only for a session with `request_uri_method: post`. |
| `POST` | `/openid4vp/sessions/{sessionId}/response` | Form-encoded wallet response | Captures and verifies the response for that session. `200` means valid; `400` returns `invalid_presentation` and verification errors. |
| `POST` | `/openid4vp/response` | Form-encoded wallet response with required `state` | Alternative direct-post endpoint; `state` selects the session. |

Raw form payloads are preserved in the presentation capture for fidelity. Treat them as sensitive evidence.

The session record additionally exposes `raw.authorization_request_jwt`, the exact signed Request Object returned to the Wallet, and `raw.request_uri_http`, the Wallet's GET or POST Request URI retrieval: `method`, `target`, headers with sensitive values redacted, and exact POST body when received. `target` is the request target, path plus query, as received by this service; behind a reverse proxy it is the target after the proxy, so a proxy that rewrites the path or query changes what is recorded. `raw.presentation_response_http` contains the received presentation response HTTP `method`, headers with sensitive values redacted, and exact body. `raw.presentation_response_verifier_http` captures the verifier reply's status, redacted headers, and exact body. The HTTP envelopes are retained for valid and invalid responses and are intentionally not shown as dedicated fields in the operator UI.

`raw.presentation_response_decrypted` is always wallet-originated evidence, never an error
constructed by Capture while verifying it. For `direct_post.jwt` and `dc_api.jwt`, it contains the
decrypted Authorization Response JWE payload, including either `vp_token` or the Wallet's `error`,
`error_description`, and `state`, even when verification fails. It is absent only when the response
cannot be decrypted, including an intentionally `allow_undecryptable_response` session. For plain
`direct_post` and `dc_api`, it contains the normalized posted Authorization Response when available;
`raw.presentation_response` preserves the unmodified form or JSON members. `checks.vp_token_format_valid`
and `vp_presentation_response_received.detail.vp_token_observed` describe whether that wallet
payload carried a `vp_token`, independently of the verifier's subsequent result. Verifier-side
failures remain in `checks.errors` and `raw.presentation_response_verifier_http`.

## Attestbook-defined credentials

Present only when the deployment sets `ATTESTBOOK_ENABLED`. The experimental `attestbook-experimental` issuer (compliance `experimental`) serves only the SD-JWT VC and mdoc credential types compiled from the latest published version of one configured Attestbook rulebook; before a version has been activated, its `credential_configurations_supported` is empty. Like `eu-pid-device-bound`, it requires key attestation: every configuration advertises `jwt` and `attestation` proof types, both with `key_attestations_required: {}`. Issuance uses the same session, offer, deeplink, QR, metadata and protocol endpoints as every other issuer.

| Method | Path | Purpose |
| --- | --- | --- |
| `GET` | `/integrations/attestbook/status` | Active version and digest, active credential configuration IDs, last observed event, pending notifications, last successful synchronization, and `sync.state` (`idle`, `fetching`, `validating`, `activating`, `failed`) with a typed `failure` (`stage`: `fetch`, `verify`, `compile`, `issuability`, `activate`, `persist`) and per-attestation `diagnostics`. Never contains a secret, token, key or claim value. |
| `POST` | `/integrations/attestbook/webhook` | Attestbook's subscription callback. An `attestbook.subscription.verification@1` message is answered `200` with `{ "challenge": "<the same challenge>" }`. A `rulebook.published` notification must carry a valid `X-AttestBook-Signature` (`v1=` HMAC-SHA-256 with the subscription's `webhookSecret` over `attestbook.webhook-signing-input@1`), an `X-AttestBook-Timestamp` within 300 seconds and an `X-AttestBook-Event-Id` equal to the body `id`, for the configured rulebook. It answers `202 { "status": "accepted" }` once recorded durably, `200 { "status": "duplicate" }` for an event already received, `400` for a malformed message, `401 invalid_signature` or `stale_timestamp`, `403 rulebook_not_subscribed`, `413` above 16 KiB, and `503` when no secret is configured or the notification cannot be recorded. It never waits for downloads or activation. |
| `POST` | `/integrations/attestbook/sync` | Recovery reconciliation, only with `Authorization: Bearer <ATTESTBOOK_ADMIN_TOKEN>` (`401` otherwise; `404` when no token is configured). Waits for the outcome and returns the status: `200`, or `502` when the reconciliation failed and the last-known-good catalogue was kept. |

An imported credential is compiled once per format the attestation type supports among `dc+sd-jwt` and `mso_mdoc`, each from the JSON Schema referenced for that format; an mdoc schema's root members are its namespaces. Its configuration ID and OAuth scope are both derived from the attestation name and format: `urn:attestbook:<slug>:sd_jwt` or `urn:attestbook:<slug>:mso_mdoc` (lowercase ASCII, diacritics dropped, other characters as `-`). They are identical across versions, and only the active version is advertised. Its `vct` (SD-JWT VC) or `doctype` (mdoc) is the `const` (or one-value `enum`) of a top-level `vct` or `docType` property in the JSON Schema when there is one, and otherwise `urn:attestbook:<slug>`; a referenced Type Metadata document must state the same `vct`. Its issuer-metadata display name is the Type Metadata name (SD-JWT VC only) or the attestation name followed by the format, e.g. `Italian PID (SD-JWT VC)` and `Italian PID (MDOC)`. Claims may be scalars, nested objects and arrays, up to five path segments below the root or namespace, with nullable or multi-type scalar `type` arrays, `minProperties` on nested objects, and strings with `format` `date` or `date-time` or `contentEncoding` `base64`, which an mdoc encodes as CBOR `full-date`, `tdate` and `bstr`; issuer metadata describes nested claims with OpenID4VCI claim paths, using `null` for every array element, and an mdoc's paths start with `[namespace, data element]`. Only the latest publication of the rulebook's event feed is activated, after its export digest, frozen schema references, schema document digests and SRI pins, compilation, value generation and a dry-run signature have all been verified. A session records the version it was offered with as `credential_definition` (`source`, `origin`, `rulebook_id`, `version`, `content_digest`, `attestation`, `format`, and `vct` with `vct_source` for an SD-JWT VC or `doctype` with `doctype_source` for an mdoc, each `"json_schema"` or `"attestation_name"`). If a newer version is activated before the Wallet's Credential Request, that request answers `400 {"error":"invalid_credential_request"}`, the session records a `credential_definition_superseded` event, and the Wallet must start again from a new offer.

For an imported credential, `POST /sessions` generates synthetic values for every claim with faker-js, seeded by the session id, within the schema's constraints (a random `enum` member, lengths, bounds, array sizes). They are returned and recorded as `generated_claims` (`generator`, `seed`, `reference_date`, `claims`), which regenerate them exactly, and the credential is issued with exactly those values. Every object member and array element is selectively disclosable unless Type Metadata says `sd: "never"`. `fixture_id`, `status_list_enabled`, `status_reference` and `document_number` answer `400 unsupported_for_imported_credential` with `unsupported_parameters`. A session for a definition that a concurrent activation just replaced answers `409 credential_configuration_superseded`.

## Test-only chained OAuth server

The authorization-code issuance flow uses an internal, auto-approving OAuth server between Credo and the issuer. These are test-service endpoints, not a general-purpose identity provider.

| Method | Path | Purpose |
| --- | --- | --- |
| `GET` | `/.well-known/oauth-authorization-server/authorization-servers/{issuerConfigurationId}` | Metadata for the fake OAuth server. |
| `GET` | `/authorization-servers/{issuerConfigurationId}/authorize` | Validates Credo's authorization request and immediately redirects with a code. |
| `POST` | `/authorization-servers/{issuerConfigurationId}/token` | Exchanges the chained code. Requires the configured client credentials, PKCE verifier, redirect URI, and client ID. |

## Browser-only routes

These routes support the server-rendered operator UI. They are not a stable programmatic contract; use the API routes above for integrations.

| Method | Path |
| --- | --- |
| `GET` | `/` |
| `GET` | `/issuers/{issuerConfigurationId}` (only when `Accept` prefers `text/html`) |
| `GET` | `/openid4vp` |
| `GET` | `/ui/help` |
| `POST` | `/ui/sessions` |
| `GET` | `/ui/sessions/{sessionId}` |
| `GET` | `/ui/sessions/{sessionId}/engage` |
| `POST` | `/ui/openid4vp/sessions` |
| `GET` | `/ui/openid4vp/sessions/{sessionId}` |
| `GET` | `/ui/openid4vp/sessions/{sessionId}/dc_api_presentation` |
| `GET` | `/favicon.svg` |
| `GET` | `/assets/style.css` |
| `GET` | `/assets/fonts/{file}` |
| `GET` | `/assets/credimi_logo.svg` |
| `GET` | `/assets/credimi_logo_negative.svg` |
| `GET` | `/assets/credimi_logo-transp.svg` |
| `GET` | `/assets/credimi_logo-transp_white.svg` |

GUI routes can be disabled with the service configuration; disabling them does not disable API or protocol routes.

`/assets/style.css` and the Inter and Source Code Pro fonts it loads from `/assets/fonts/` are unmodified copies of the Credimi Extras template's `brand/` assets, as are the four logos; a test pins each copy to the template's SHA-256.

`GET /issuers/{issuerConfigurationId}` is the Credential Issuer Identifier. It returns the issuer's operator page only to a request whose `Accept` header prefers `text/html` over `application/json`. Every other request, such as a Wallet probing the identifier with no `Accept` header, `*/*`, or `application/json`, still gets the 404 and is recorded as `unmatched` evidence, as before. The response varies on `Accept`.

The home page, the issuer page and the verifier page (`/openid4vp`) create sessions by calling `POST /sessions` and `POST /openid4vp/sessions` from the browser. On the home page, `Start` sends the request for the chosen flow: an issuance sends the selected credential's `issuer_configuration_id` and `credential_configuration_id`, and a presentation sends its `dcql_query`. Every page also sends the advanced settings the operator fills in for that flow, and nothing else; an issuance from either page sends `status_list_enabled: true` unless the operator turns that option off or the credential is an imported Attestbook credential. Requests for a presentation send the selected credential as a `dcql_query`, which is how the UI requests credentials from every issuer, including imported Attestbook credentials. Unlike `POST /ui/sessions`, a session created this way records no `credential_deeplink_generated` event. `POST /ui/sessions` and `POST /ui/openid4vp/sessions` are unchanged.

## Keeping this reference current

When the public contract changes, update this file and `src/openapi/` in the same change. Add or update route-level tests for every changed protocol, metadata, or security boundary. For exact schemas, error objects, and media types, consult `/openapi.json` and the relevant OpenID specification.

## Credimi FCAF deployment notes

FCAF scenarios target production at `https://test-issuer-verifier.credimi.io`.
The switch from `https://beta-capture-wallet.credimi.io` to production was on
30/09/2026. The production probes below predate the hostname change.
The public contract describes the service surface, but deployment
configuration can differ. In particular,
`request_mutation`, `request_behavior`, `response_scenario`, malformed
`status_reference` fixtures, and the issuance controls `evidence_mode: "full"`,
`issuance_response_scenario`, and `offer_mutation` are only usable when the
deployment enables `FCAF_SCENARIOS_ENABLED=true`. A published input does not
by itself prove that the Wallet received it or that the desired Wallet outcome
was captured.

Classify each FCAF candidate at three boundaries:

1. **Session input:** can the session-creation API express the setup?
2. **Wallet delivery:** does the returned/decrypted Request Object prove the
   exact property reached the Wallet?
3. **Evidence capture:** does the session record prove the required Wallet
   response rather than merely UI state?

If a required property is rejected before delivery, it remains
verifier-blocked. If the Wallet is shown the request but sends no required
response, record a reference-Wallet failure or discontinuation only when the
source test permits it.

### Deployment observations retained for FCAF

- On 16/09/2026 beta served the capture redirect page at
  `https://beta-capture-wallet.credimi.io/openid4vp/redirect`, for both that
  concrete URL and the `{{base_url}}/openid4vp/redirect` template, with the
  valid and the unknown, empty, or missing `response_code` behaviours
  described under the OpenID4VP "Create and inspect a session". An external
  `redirect_uri` such as `https://verifier.eudiw.dev/` records no visit.
- Since 17/09/2026 the degree SD-JWT VC is signed with
  `DEGREE_DISCLOSURE_FRAME`: `address` members, each `degrees` entry and its
  `type`/`university` members, and each `academic_programmes` element and its
  inner strings are separately disclosable, so a Wallet can withhold one array
  element and leave a trace in the response; before, each array was one atomic
  disclosure. `nationalities` stays one atomic disclosure. The frame indices
  must stay numeric: `@sd-jwt/core` selects array elements with
  `sd.includes(i)`, so the string indices Credo's `IDisclosureFrame` type
  suggests type-check and are silently ignored, collapsing each array back
  into one disclosure.
- On 17/09/2026, `GET /issuers/eu-pid-device-bound/credential-jwks.json`
  published one leaf `x5c` certificate for `CN = Beta Fake Issuer EU PID Device
  Bound`; its issuing CA was absent from `x5c`. Probe the deployed endpoint
  rather than inferring certificate shape from service source.
- On 17/09/2026, beta preserved a narrowed
  `encrypted_response_enc_values_supported: ["A128GCM"]` advertisement while
  retaining generated JWKs. Production returned the full advertised list on
  the same date.
- On 03/09/2026, beta preserved a DCQL credential without `meta`, an explicit
  empty `meta`, and an empty `trusted_authorities` array in its signed Request
  Object. On 07/09/2026 it also preserved null, integer, Boolean, and absent
  claim-path selectors in the named FCAF probes recorded in git history.
- On 18/09/2026, beta exposed
  `raw.presentation_response_decrypted` and `raw.decoded_presentations` after
  capture. They are parsed evidence, not byte-for-byte plaintext; a validator
  requiring JWT serialization details must pair them with the captured compact
  response and JOSE header evidence.
- On 05/10/2026, production sessions with `response_mode: direct_post.jwt`
  (SD-JWT VC and mdoc) and `dc_api.jwt` (SD-JWT VC) recorded only the
  compact JWE in `observed.wallet_response.value.response`; that object has no
  `vp_token`. The encoded `{ <query_id>: [<presentation>] }` map is at
  `raw.presentation_response_decrypted.vp_token`, and its decoded form at
  `raw.decoded_presentations`, which Capture also copies to the top-level
  `decoded_presentations` (the member `pkg/fcaf/validators/generic.go`
  reads). Scenarios with an encrypted response mode bind presentation
  evidence to `raw.presentation_response_decrypted.vp_token`.
- On 08/10/2026, a production `request_delivery: by_value` session returned
  no `request` member at `201`, and its session record had no
  `raw.authorization_request_jwt`, since no Request URI is retrieved. The
  signed Request Object the Wallet receives is the deeplink `request`
  parameter, recorded at `raw.outer_request_delivered.request`. Scenarios
  bind by-value request evidence there, and the Authorization Response
  parameters of an encrypted response to `raw.presentation_response_decrypted`.
- Resynced from upstream master on 08/10/2026 (`575d071`). Since `3d40a8d`
  the contract adds the domestic PID test credential and documents Credo's
  PKCE, DPoP access-token, and 60-second clock-skew enforcement. Upstream
  `README.md` describes the domestic PID: it carries every PID claim of the
  selected fixture plus `credimi_domestic_claim: "credimi-domestic-value"`.
  The SD-JWT VC has `vct: urn:eudi:pid:xx:1` and discloses the claim at the
  top level; the mdoc keeps doctype `eu.europa.ec.eudi.pid.1` and its
  namespace and adds the claim in namespace `eu.europa.ec.eudi.pid.xx.1`.
  `xx` is an ISO 3166-1 user-assigned code, and no SD-JWT VC Type Metadata is
  published for `urn:eudi:pid:xx:1`.
- On 08/10/2026, production `GET /issuers` advertised
  `urn:eudi:pid:xx:1.sd-jwt.*` and `urn:eudi:pid:xx:1.mdoc.*` on both
  issuers (`key-attestation-required` on `eu-pid-device-bound`, `jwt-proof`
  on `eu-pid-jwt-proof-only`). Issuer metadata listed `credimi_domestic_claim`
  among the SD-JWT VC claims, and `POST /sessions` created `201`
  pre-authorized sessions for both `key-attestation-required`
  configurations.
- On 08/10/2026, production created a `dc_api.jwt` session with
  `request_delivery: "multisigned"` (`openid4vp-v1-multisigned`). Its
  `dc_api.request.data.request` is a JWS JSON Serialization whose payload omits
  `client_id`, with two `ES256` signatures: one with `x5c` and an `x509_hash`
  Client Identifier, one with the DID `kid` and a `decentralized_identifier`
  Client Identifier. `client_id_scheme: "verifier_attestation"` still returned
  `500 internal_error` (`there are no SAN-DNS names`).
- Upstream `2422e58` (14/10/2026, fixes credimi-capture-wallet#10): before it,
  a presentation that failed Credo verification left
  `raw.presentation_response_decrypted` holding the error Credo built for the
  verifier's own reply (`{"error": "invalid_request", ...}`) instead of the
  Wallet's payload, for plain `direct_post` and for `direct_post.jwt` alike,
  and `vp_token_observed` was `false`. A Wallet that shared a non-matching
  credential therefore looked like a Wallet that refused, and negative FCAF
  checks passed falsely (reproduced on the emulator with the
  TrustMechanisms aki no-match request). Capture now decrypts the JWE itself
  on failure. A failed presentation keeps its `vp_token` in
  `raw.presentation_response_decrypted`, but `raw.decoded_presentations` is
  still absent because Credo did not decode it.

- Resynced from upstream master on 25/09/2026 (`5b03750`). Since the 22/09/2026
  sync (`6b94fa4`) the contract adds the SD-JWT VC `digest_algorithm` issuance
  option and its per-presentation echo, `client_id_scheme:
  "verifier_attestation"` with the optional `verifier_attestation` object,
  `GET /openid4vp/client-identifiers`, `GET
  /openid4vp/verifier-attestation-issuer/jwks.json`, guidance for binding a
  caller-signed `verifier_info` attestation, mdoc support for
  `status_reference`, and a numeric test credential. The earlier sync's
  `request_behavior.signing_key`, `request_behavior.certificate_chain`, Section
  5.1 `transaction_data` object encoding, and the `dcql_query: null` plus
  `scopes` scope-only request are still unprobed on beta; treat them as
  published contract rather than executable evidence. The tests they reclassify
  are listed in
  `config_templates/fcaf/wallet_solution/relying_party/ASSERTION_REVIEW_BACKLOG.md`.
- On 25/09/2026, beta served `GET /openid4vp/client-identifiers` and `GET
  /openid4vp/verifier-attestation-issuer/jwks.json` with `200`, publishing the
  `x509_hash`, `decentralized_identifier`, and `verifier_attestation` Client
  Identifiers and the ES256 attestation issuer key.
- On 25/09/2026, beta accepted `digest_algorithm: "sha-384"` and `"sha-512"`
  and recorded the selection in the issuance capture; `"sha-1"` was refused
  with `unsupported_digest_algorithm` and the supported list. This is
  executable evidence for `WS_RP_SH_Cryptography_CryptographicHash_010`.
- On 25/09/2026, `eu-pid-device-bound` and `eu-pid-jwt-proof-only` each
  advertised a fourth configuration, `urn:credimi:numeric-claims:1.sd-jwt.*`,
  and beta created an issuance session for it (`201`, vct
  `urn:credimi:numeric-claims:1`, format `dc+sd-jwt`). This is the numeric
  claim value the `WS_RP_IA_MainInteraction__033` data-type trap needs; no PID
  or degree claim is numeric.
- The `certificate_chain` behaviours recompute the `x509_hash` Client
  Identifier from the replaced leaf. A request built with them therefore
  carries a Client Identifier the verifier no longer expects, so a presentation
  that does arrive fails audience verification; bind those cases to rejection
  evidence only.
- On 28/09/2026, beta refused `client_id_scheme: "redirect_uri"` with
  `by_reference` and `by_value` delivery (`400
  redirect_uri_client_id_requires_plain_delivery`). A signed Request Object
  with a `redirect_uri:` Client Identifier is still deliverable through
  `request_mutation` on the default x509_hash session: beta signed and served
  the mutated `client_id` and `response_uri`, and `request_mutation` on
  `outer_request` also replaced the `client_id` of a `plain` request. The same
  path delivered `origin:` and unknown Client Identifier Prefixes.
- Resynced from upstream master on 28/09/2026 (`1c8162c`). Since `5b03750`
  the contract signs a supplied `redirect_uri`, with its fresh
  `response_code`, into the wallet-facing Authorization Request (`a2fc6a0`);
  documents `require_cryptographic_holder_binding` as a per-credential DCQL
  member; adds **Confirmed FCAF protocol variants** for client metadata,
  Client Identifiers, and the default direct-post reply; and extends
  `request_uri_response` to POST Request URI retrieval. Upstream
  `FCAF_FIXTURES.md` and `REMAINING_WORK.md` at the same commit assign the
  remaining blocked tests to concrete capabilities; the harness backlog
  follows that assignment where the source test agrees.
- On 28/09/2026, beta accepted every control the harness backlog now lists as
  constructible (`201`), and the retrieved or delivered request carried the
  property: a signed `redirect_uri` with `response_code`; `client_metadata:
  null` with POST retrieval and `direct_post` (parameter absent); a string
  `client_metadata`; an unrecognised `client_metadata` member; `client_name`
  outside `client_metadata`; a signed Request Object without `x5c`;
  `x509_hash:` and `x509_san_dns:` Client Identifiers that do not match the
  leaf; `decentralized_identifier` with `signing_key: "unrelated"`; an
  `http://` outer `request_uri`; `plain` `redirect_uri:` requests with an
  `http://` Client Identifier or without `response_uri`; `response_scenario`
  `400` with a `redirect_uri` member; and an mdoc PID issuance session with
  `status_list_enabled` and `status_reference: "negative_index"`.
  `client_id_scheme: "verifier_attestation"` and `"x509_san_dns"` still
  returned `500 internal_error` (`there are no SAN-DNS names`).
- On 28/09/2026 the reference Wallet omitted
  `request_object_signing_alg_values_supported` from the `wallet_metadata` it
  POSTed for an outer `redirect_uri:` Client Identifier and included it
  (`ES256`, `ES384`, `ES512`) for other prefixes: the evidence
  `WS_RP_MS_Metadata__136` and `__137` need is already captured by
  `observed.request_uri_payload`.
- On 30/09/2026 a beta `direct_post.jwt` session with a configured
  `redirect_uri` delivered a Request Object with `response_uri` and no
  `redirect_uri`, while session creation still returned the URI with its
  `response_code`. This fixes MOCK-VERIFIER-003: earlier the same day beta had
  signed the URI into the request, and wallet 2026.09.42 correctly refused it
  with `invalid_request` `RedirectUriMustNotBeProvided`.
- On 30/09/2026 production accepted
  `request_mutation`, `response_scenario`, `request_behavior`, and a malformed
  mdoc `status_reference` (`negative_index`), recording each selection and its
  event, so `FCAF_SCENARIOS_ENABLED` is on. It kept a configured `redirect_uri`
  out of the signed Request Object, issued the numeric credential and
  `digest_algorithm: "sha-384"`, created a `dc_api.jwt` session, and refused
  `x509_san_dns` with the same `500` as beta. It answered `http://` with `308`
  to `https://`. The verifier leaf (`CN = Fake Verifier`) and issuer leaf
  (`CN = Credimi Test Issuer`) had HTTPS SAN URIs on the then-current production
  host at `/` and `/issuers/eu-pid-device-bound`, respectively. Both chained
  to `PID Issuer CA 02`. No reference-Wallet run against production yet.
- Resynced from upstream master on 30/09/2026 (`3d40a8d`). The contract adds
  Request Object encryption on POST retrieval when `wallet_metadata` carries
  `jwks`, with the served JWE in `raw.authorization_request_jwe`; the
  `request_behavior` `{"request_object_encryption": "none"}`; and DC API
  `request_delivery: "multisigned"`. A same-day probe found none of them
  deployed: both production and beta answered `multisigned` with
  `unsupported_request_delivery`, refused `request_object_encryption` as
  `invalid_request_behavior`, and served a plain JWS to a POST retrieval that
  supplied `jwks`.
- On 30/09/2026 production signed a `decentralized_identifier` session with
  the DID key (`kid` of the form
  `did:web:<production-host>:openid4vp#credimi-fake-verifier-did-key`,
  no `x5c`), so MOCK-VERIFIER-002 does not reproduce there. The default
  Request Object carries `aud: https://self-issued.me/v2`, and
  `request_object_header` accepts `/x5c/-` appends and a `trust_chain`
  member. `alg: ESP256` is refused with `alg ESP256 is not supported either by
  JOSE or your javascript runtime`.
- Resynced from upstream master on 22/10/2026 (`faf1938`). The contract adds
  the five `uri_*` `status_reference` shapes, `POST /sessions/{id}/status`
  revocation with `status_list_references` and `status_list_updates`,
  `raw.request_uri_http.target`, `request_behavior.certificate_chain:
  "with_trust_anchor"`, the `{{response_uri}}` placeholder in
  `verifier_attestation.redirect_uris`, `verifier_attestation.signature:
  "corrupt"`, the Request Object encryption negotiation order with
  `alg_source`/`enc_source`, and `state: null`.
- On 22/10/2026 production accepted every new control (`201`), and the served
  Request Object or issued credential carried it:
  - `client_id_scheme: "verifier_attestation"` no longer answers `500`: the
    Request Object header carries `jwt` (`typ: verifier-attestation+jwt`, `iss`
    at `/openid4vp/verifier-attestation-issuer` on the production HTTPS origin,
    `sub` = its hostname, `cnf.jwk` = the request signing key, no
    `redirect_uris`), signed by the key at
    `/openid4vp/verifier-attestation-issuer/jwks.json`. `subject`, `issuer`,
    `redirect_uris` (placeholder resolved to the session's `response_uri`),
    `signature: "corrupt"`, `request_behavior.signing_key: "unrelated"`, an
    unset `/jwt` header and a top-level `/client_name` each changed exactly
    that binding, with GET and with POST + `wallet_nonce` retrieval. The
    session records the supplied `verifier_attestation` object only when one
    was given. `x509_san_dns` still answers `500` (no SAN-DNS names).
  - `certificate_chain: "with_trust_anchor"` served `x5c` = [`CN=Fake
    Verifier`, self-signed `CN=PID Issuer CA 02`, CA:true], the second issuing
    the first, signature valid against the leaf, Client Identifier unchanged.
  - `raw.request_uri_http.target` is recorded for GET and POST retrieval
    (`/openid4vp/sessions/<id>/request`, no query).
  - A POST retrieval whose `wallet_metadata` carried `jwks` with only
    `authorization_encryption_*` lists was answered with a Nested JWT
    (`ECDH-ES`/`A256GCM`) and logged `vp_request_object_encrypted` with
    `alg_source`/`enc_source` `authorization_encryption`.
  - Every `uri_*` shape issued for SD-JWT VC and mdoc. Pre-authorized
    issuances on `eu-pid-jwt-proof-only` showed the delivered `uri`:
    `//tsl.credimi.io/…`, `https://tsl.cre dimi.io/…`, `…%GG`,
    `…<token>|1`, `""`; `malformed_uri` is `not a uri`. Capture's own
    verifier refuses presentations of the space and illegal-character shapes.
  - `POST /sessions/{id}/status` answered `409
    status_list_references_not_allocated` before issuance, `400
    status_list_not_enabled` without a status list, `400 unsupported_status`
    for `suspended`, and `200` after an mdoc issuance; the list at
    `tsl.credimi.io` then had the bit set, served with `Cache-Control:
    max-age=43200`.
- Later on 22/10/2026 the Status List service was redeployed with a 120 s
  window: every fetch of a list (JWT and CWT) returned a freshly signed token
  with `exp = iat + 120` and `ttl: 120`, `Cache-Control: max-age=120`, and an
  `ETag` that changes with the content and the `exp` (`W/"jwt.0.<exp>"`
  before revocation, `W/"jwt.1.<exp>"` after). The revoked bit showed on the
  first fetch after `POST /sessions/{id}/status`.
- On 22/10/2026 the wallet-solution attestation-provider scenario ran the
  reference Wallet 2026.09.42 through an authorization-code issuance on both
  production and beta, which returned the same session shape, all in the
  default `redacted` evidence mode:
  - `raw.oid4vci_requests` of the session holds the Wallet's `POST …/par`,
    the chained `GET …/redirect`, `POST …/token` and `POST …/credential`,
    each with `method`, `path`, `query`, `body`, `headers` (including `host`
    and `x-forwarded-proto`) and `response.{status,content_type}`.
  - SUPERSEDED 26/10/2026: the Wallet's browser `GET /issuers/{id}/authorize`
    was recorded in the global `GET /oid4vci/requests` ledger only, with
    `session_id: null`. Since `759bab5` Capture attributes it to the session
    by the PAR `request_uri` (see the 26/10/2026 entry).
  - `raw.credential_request` is the decrypted Credential Request (the Wallet
    sends `application/jwt`); `raw.credential_request_raw` is the redacted JWE.
    Proof values (`proofs.jwt`, `proofs.attestation`) are redacted in this
    mode; a `full` session keeps them in clear.
  - `raw.proof_headers[]` records `typ`, `alg`, `kid`, `jwk`, `x5c`,
    `proof_type`, `key_attestation_present` and `source`, and is written only
    after Credo accepted the proof.
  - `observed.wallet_jwks.jwks.keys` holds the holder key Capture verified;
    the presented SD-JWT VC's `cnf.jwk` equals it.
  - The Wallet fetched the issuer metadata signed (`application/jwt`), while
    the scenario's `fetch-issuer-metadata` step fetches the JSON default:
    same content, different representation.
  - SUPERSEDED 26/10/2026: the PAR and token requests carried
    `OAuth-Client-Attestation` and `OAuth-Client-Attestation-PoP` headers
    (redacted), yet `checks.wallet_attestation_present` and
    `observed.client_authentication.wallet_attestation.present` stayed
    `false`. Production now records both as present.
- Resynced from upstream master on 26/10/2026 (`759bab5`). The contract adds
  the FCAF ws_ap evidence: `evidence_mode: "full"`, `header_counts`,
  `raw_headers`, `raw_body`, `response` and `raw.credential_request_proofs`;
  attribution of `/authorize` by `request_uri` and of nonce responses by a
  proof's `nonce`; `GET /sessions/{id}/requests`; `offer_scheme`,
  `offer_mutation`, `issuance_response_scenario`; and
  `/ui/sessions/{id}/engage`.
- On 26/10/2026 production served the whole
  `759bab5` contract; beta `beta-capture-wallet.credimi.io` served none of it:
  it ignored `evidence_mode` and `offer_scheme` (no echo, default
  `openid-credential-offer://` deeplink), its OpenAPI lacks the new members, and
  `GET /sessions/{id}/requests` answered `404`. The ws_ap scenarios therefore
  target production. Facts the validators rely on, from reference Wallet
  2026.09.42 and scripted clients against production:
  - A `full` session attributes the Wallet's `PAR`, browser `/authorize`
    (`query.request_uri` in clear), `/redirect`, `/token`, `/nonce` and
    `/credential`. The nonce entry is appended last; ordering by `at` puts it
    before the Credential Request. PAR and token entries carry
    `unmatched: true` although attributed, so `unmatched` is not a filter.
  - `raw_headers` names keep Node's casing (`Oauth-Client-Attestation`), so
    header lookups are case-insensitive. The Client Attestation and PoP are
    in clear there and in `headers`; `observed.client_authentication` decodes
    both and `checks.wallet_attestation_present`,
    `wallet_attestation_pop_present`, `wallet_attestation_client_id_matches`
    and `wallet_attestation_pop_audience_matches` were `true`.
  - The PAR `raw_body` is `{content_type, base64}`; the Wallet's encrypted
    Credential Request `raw_body` is `{content_type: "application/jwt",
    text}`, so the decrypted request bytes are not recorded and Shared_JSON
    cannot run on them. The decrypted request is in that entry's `body`.
  - `raw.credential_request` and `raw.proof_headers` stay absent when Credo
    rejects the Credential Request; `raw.credential_request_proofs` and the
    `/credential` entry's `body` are recorded in both cases.
  - `unattributed_requests` holds every caller's ledger entries of the
    window: Chrome's font fetches for the engagement page, other clients'
    metadata fetches and Capture's own `/authorization-servers/…/authorize`.
  - `/ui/sessions/{id}/engage` served the page ("Add a credential", "Open in
    wallet") and logged `credential_offer_engagement_page_served`. Chrome
    154 asks `Do you trust this site with your data?` before handing a
    `haip-vci://` link to the Wallet; for the `eu-eaa-offer://` link it does
    nothing, because no installed app handles that scheme.
  - A PAR carrying a JAR `request` (signed Request Object, `issuer_state`
    alongside) is attributed and answered `400 {"error":"invalid_request",
    "error_description":"Using JWT-secured authorization request is not
    supported."}`.
  - A Credential Request whose `jwt` proof carries only `key_attestation`
    (no `jwk`, `kid` or `x5c`) is answered `400 invalid_proof` (`Unable to
    verify jws with unsupported jws signer method 'custom'`), after Capture
    recorded the proof in `raw.credential_request_proofs`.
  - `issuance_response_scenario.par` omitting `/request_uri` delivered
    `201 {"expires_in":90}`. `issuance_response_scenario.credential` delivered
    `400 {"error":"credential_request_denied"}` as `application/json` to a
    scripted client that asked for no response encryption. To the reference
    Wallet, whose Credential Request carries `credential_response_encryption`,
    it delivered status `400` with `Content-Type: application/jwt`: Capture
    encrypts the scenario's error body like a Credential Response
    (`issuance_response_scenario_applied` keeps the scenario and the
    original `200`).
- Resynced from upstream master on 13/11/2026 (`07bd5f0`). Since `759bab5`
  the contract adds the `eu-pid-jwt-key-attestation` issuer (`8b7eaab`) and
  the caller `document_number` (`d000c7b`), both already recorded above; never
  encrypts a Credential Error Response, even when the Wallet asked for an
  encrypted Credential Response (`2ccd2a3`, the fix of the 26/10/2026
  observation above and MOCK-ISSUER-001); and acknowledges a `direct_post` or
  `direct_post.jwt` Wallet Authorization Error Response with `200`,
  `Cache-Control: no-store` and `{}` instead of `400 invalid_presentation`
  (`07bd5f0`, OpenID4VP 8.2). The session is still `presentation_invalid`;
  only `raw.presentation_response_verifier_http` changes, so a Wallet that
  showed "Verifier rejected the response" after sending its error should now
  end the flow normally. The endpoint table under "Wallet-facing request and
  response endpoints" still reads "`200` means valid; `400` returns
  `invalid_presentation`" upstream.
- In the 12/11/2026 relying-party run (before `07bd5f0`), five of the seven
  `direct_post.jwt` sessions of `WS_RP_MS_ProtocolMessages__093` recorded the
  Wallet's encrypted `invalid_request` without
  `raw.presentation_response_decrypted`, contrary to the contract above. The
  Wallet's error survived only inside Credo's verification error, in
  `checks.errors` and the `vp_presentation_response_received` event, as `The
  wallet returned an openid4vp authorization error response.` followed by the
  decrypted JSON object. `findWalletError`
  (`pkg/fcaf/validators/dcql.go`) reads that message when no `error` member
  is recorded.

### Known FCAF limitations

| Area | Finding | Status / source |
| --- | --- | --- |
| Empty `credential_sets[].options` | The reference Android Wallet displayed an error but did not POST `error=invalid_request`; beta captured only request retrieval. | Blocked for the required protocol assertion. `REFERENCE-WALLET-ISSUES.md` RI-WALLET-001 |
| Positive PID verification | Beta received a `vp_token` but rejected it because the PID issuer URI did not match the issuer certificate SAN. | Verifier-blocked acceptance, not a Wallet failure. `REFERENCE-WALLET-ISSUES.md` MOCK-VERIFIER-001 |
| Invalid `request_uri_method` | The contract permits malformed values in the Wallet-facing deeplink; production rejected `DELETE` on 14/09/2026. | Supported for beta-only negative tests; production deployment lag remains. |
| `client_id_scheme: x509_san_dns` | Session creation returns `500 internal_error`: `the domain of the OpenID4VCI issuer does not match a SAN DNS name in the x5c certificate` (25/09, 28/09 and 22/10/2026). `verifier_attestation` failed identically until it was deployed without the certificate dependency (probed working 22/10/2026). | Blocked by the deployed certificate. Upstream adds that the EUDI service-provider registry issues no `dNSName` SAN certificate, so a registry-trusted `x509_san_dns` request is not expected. |
| `http://` Request URI | `request_mutation` can only point the outer `request_uri` at a URI known before the session exists, so the wrong-scheme URI must target another, previously created session to capture a Wallet that connects anyway. On 28/09/2026 beta answered `http://` requests with `308` to the `https://` URL, so a Wallet that follows the redirect is still captured on that session. | Constraint on the scenario, not a blocker. |
| `client_id_scheme: decentralized_identifier` | On 28/09/2026 a beta session without `request_behavior` was signed with the X.509 verifier key (`kid: credimi-fake-verifier-key`, `x5c`), which the verification method in `/openid4vp/did.json` does not verify. Production signed with the DID key on 30/09/2026. | Beta deployment defect, not on production. `REFERENCE-WALLET-ISSUES.md` MOCK-VERIFIER-002 |
| JAR in PAR | Credo answers a PAR carrying `request` with `400 invalid_request` (`Using JWT-secured authorization request is not supported.`), probed 26/10/2026. `WS_AP_MS_ProtocolMessages_034b`–`034d` still read the captured PAR. | Every later ws_ap test is blocked for a JAR Wallet, until Credo supports JAR or Capture adds a shim. |
| `jwt` proof with key attestation | The `eu-pid-jwt-key-attestation` issuer offers only JWT proofs with `key_attestations_required`, so the dedicated FCAF scenario exercises the proof and key-attestation tests. Credo can still reject a JWT proof whose key is conveyed only by `key_attestation` with `invalid_proof` (`unsupported jws signer method 'custom'`). | `raw.credential_request_proofs` is recorded before Credo verifies, so the 16 proof-structure tests remain evaluable; the Credential Response and storage tests are blocked for such a Wallet. |
| ws_ap on beta | Beta lacked the `759bab5` issuance contract on 26/10/2026 (`evidence_mode`, `offer_scheme`, `offer_mutation`, `issuance_response_scenario`, `GET /sessions/{id}/requests`). | ws_ap scenarios target production. |
| Unattributed requests | Metadata fetches, unused nonces and unmatched paths carry no session; `unattributed_requests` lists every caller's in the window. | `WS_AP_MS_ProtocolMessages_033b_UF` and `WS_AP_IA_Supportive_011b_UF` report inconclusive when a forbidden path matches an unattributed request, which may be another client's; only a forbidden request attributed to the session fails (`.agents/HITL.md`, 27/10/2026). |
| Encrypted Credential Error Response | When the Wallet requested `credential_response_encryption`, `issuance_response_scenario.credential` with an error status was delivered as an `application/jwt` JWE (26/10/2026). OpenID4VCI 1.0 section 8.3.1: "Credential Error Responses are never encrypted", so this was not the valid Credential Error Response `WS_AP_IA_MainInteraction_031b_UF` sets up. | Resolved by 27/10/2026: the Credimi run of that day received the `400` as `application/json` and `031b_UF` passed. `REFERENCE-WALLET-ISSUES.md` MOCK-ISSUER-001 |
| Invalid-presentation error text | On 17/11/2026 the `dcql-degree-index-selector` session answered `400 invalid_presentation` with an `errors` entry that concatenated Credo's `invalid_request` body and `Cannot read properties of undefined (reading 'message')`. The presentation it rejected retained the array whose selected index does not exist (its array disclosure is present), so the rejection is substantive; only Capture's error formatting is broken. | Diagnostic defect, not a false rejection. The Wallet defect is asserted by `WS_RP_SH_Encoding_TextualEncoding__011`. |
| SD-JWT VC with a Token Status List reference | On 06/10/2026 the reference Wallet shared a PID carrying `status` (a DCQL `claims` path `["status"]` makes it offer only such a PID, and answer `not available` when it holds none), and Capture's verifier rejected it: `Status List JWT verification failed: The status list certificate chain could not be validated against the trusted status certificates`. No `raw.presentation_response_decrypted` was stored. Since upstream `2422e58` (14/10/2026) a failed presentation keeps its `vp_token` there, but `raw.decoded_presentations` stays absent. The `["status"]` path was not adopted for scenarios, because an mdoc's status sits in the MSO and DCQL cannot address it. | The SD-JWT status tests bound to `pipeline.credential-status.sdjwt` get no decoded presentation until Capture trusts its own status-list signer. |
| `certificate_chain: with_trust_anchor` on `test-issuer-verifier.credimi.io` | Session creation answers `400 verifier_ca_certificate_not_configured`: the deployment has no CA certificate at `verifier/verifier-ca-certificate.pem` in its data directory (15/12/2026). The former `capture-wallet.credimi.io` served it. | `WS_RP_SM_RpIntegrity__025` cannot run until the operator provisions it. |
| Requests from scripts | Cloudflare in front of the deployment refuses the default `User-Agent` of common HTTP libraries (for example Python's `urllib`) with error 1010, before Capture sees the request (15/12/2026). | Probes set their own `User-Agent`. |

## Safe scenario use

- Change source scenarios under
  `config_templates/fcaf/<sut>/<role>/scenarios/`, never the generated
  aggregate pipeline.
- Bind each validator to the exact scenario output that captured its request or
  response; a successful result from another scenario is never fallback
  evidence.
- Do not store live session URLs, raw tokens, DPoP proofs, or credential offers
  in fixtures or test output.
- A redirect-page screenshot is not proof of a callback. Bind a redirect claim
  to the session's recorded visit evidence. Any client can create a visit, so
  no pipeline step may fetch a session's configured redirect URI: the visit
  evidence would be fabricated.
- Configure the capture redirect page as
  `${fixture.verifier_url}/openid4vp/redirect`, never the
  `{{base_url}}/openid4vp/redirect` template, so the generated pipeline shows
  the real target instead of relying on deployment-side resolution.
- Record a dated beta probe before treating a newly published or gated field as
  executable FCAF evidence.
