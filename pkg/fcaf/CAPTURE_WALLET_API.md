<!--
SPDX-FileCopyrightText: 2026 Forkbomb BV

SPDX-License-Identifier: AGPL-3.0-or-later
-->

# Capture Wallet API capability reference

This Credimi reference tracks the published Capture Wallet API and records the
additional deployment facts required to decide whether an FCAF test is
implementable. The upstream API and the applicable OpenID specifications remain
the wire-contract authorities.
Synced from the upstream [Capture Wallet API reference](https://github.com/ForkbombEu/credimi-capture-wallet/blob/master/CAPTURE_WALLET_API.md)
at `759bab5` on 26/10/2026; the `document_number` override of `POST /sessions`
from `d000c7b` on 11/11/2026.

## Published service contract

The Capture Wallet service is a stateful [OpenID4VCI 1.0](https://openid.net/specs/openid-4-verifiable-credential-issuance-1_0.html) credential issuer and [OpenID4VP 1.0](https://openid.net/specs/openid-4-verifiable-presentations-1_0.html) verifier. It issues deterministic PID, domestic PID, degree, and numeric test credentials and captures wallet protocol evidence per session.

This is a companion to the machine-readable [OpenAPI document](/openapi.json). The OpenAPI document and the applicable OpenID specifications are authoritative for wire-level details. Use the issuer metadata rather than hard-coding credential configuration IDs, endpoints, or keys.

## Base URL and conventions

The base URL is configured by `--issuer-base-url`; production uses `https://test-issuer-verifier.credimi.io`. Paths below are relative to that URL.

- Issuer configuration IDs are `eu-pid-device-bound`, `eu-pid-jwt-key-attestation`, and `eu-pid-jwt-proof-only`.
- `GET /fcaf` lists, as a JSON array of two `{issuer_configuration_id, credential_configuration_ids[]}` entries, the key-attestation issuer (`eu-pid-device-bound`) and its jwt-proof fallback (`eu-pid-jwt-proof-only`); their credential configuration IDs pair by position. Credimi reads the jwt-proof twins only from it (`walletroles.CredentialTwinsURL`).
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
| `GET` | `/issuers` | Lists the always-on issuer configurations, metadata URLs, warnings, and credential configuration IDs. |
| `GET` | `/oid4vci/requests` | Bounded chronological ledger of OpenID4VCI requests and of every request no route handled (`unmatched: true`). Sensitive fields are redacted to presence/length metadata, whatever a session's `evidence_mode`. |

For each `{issuerConfigurationId}`:

| Method | Path | Purpose |
| --- | --- | --- |
| `GET` | `/.well-known/openid-credential-issuer/issuers/{issuerConfigurationId}` | OpenID4VCI credential issuer metadata. Send `Accept: application/jwt` for signed metadata; JSON is the default. |
| `GET` | `/.well-known/oauth-authorization-server/issuers/{issuerConfigurationId}` | OAuth authorization-server metadata for the issuer. |
| `GET` | `/.well-known/jwt-vc-issuer/issuers/{issuerConfigurationId}` | JWT VC issuer metadata. |
| `GET` | `/issuers/{issuerConfigurationId}/jwks.json` | Authorization-server signing JWKS. |
| `GET` | `/issuers/{issuerConfigurationId}/credential-jwks.json` | Credential-signing JWKS. |

## OpenID4VCI issuance capture

### Create and inspect a session

`POST /sessions` creates an issuance session. Its optional JSON body is:

| Field | Values | Default |
| --- | --- | --- |
| `issuer_configuration_id` | `eu-pid-device-bound`, `eu-pid-jwt-key-attestation`, `eu-pid-jwt-proof-only` | `eu-pid-device-bound` |
| `flow` | `pre_authorized_code`, `authorization_code` | `authorization_code` |
| `credential_offer_mode` | `credential_offer`, `credential_offer_uri` | `credential_offer` |
| `credential_configuration_id` | A configuration advertised by the selected issuer metadata | First configuration for the issuer |
| `status_list_enabled` | Boolean; allocate and embed a Token Status List reference in each issued credential | `false` |
| `fixture_id` | Predefined PID claim set the issued credential carries | `pid_default` |
| `document_number` | Any nonempty string; overrides the selected fixture's document number without changing its other claims | Selected fixture's document number |
| `status_reference` | Shape of the `status` structure in an issued SD-JWT VC or mdoc; anything but `valid` is test-only | `valid` |
| `digest_algorithm` | Hash function the issued SD-JWT VC digests its disclosures with: `sha-256`, `sha-384`, `sha-512` | `sha-256` |
| `evidence_mode` | `redacted`, `full`; `full` is test-only | `redacted` |
| `issuance_response_scenario` | HTTP responses the PAR and Credential endpoints deliver; test-only | — |
| `offer_scheme` | URL scheme of the offer deeplink: `openid-credential-offer://`, `eu-eaa-offer://`, `haip-vci://` | `openid-credential-offer://` |
| `offer_mutation` | JSON Pointer `set`/`unset` edits to the by-value Credential Offer; test-only | — |

It returns `201` with `session_id`, issuer and authorization-server identifiers, the selected flow and configuration, `fixture_id`, `document_number` when supplied, `offer_url`, `deeplink`, and `status: "created"`. A configuration belonging to another issuer is rejected.

`eu-pid-jwt-key-attestation` offers the SD-JWT VC and mdoc PID configurations
with `proof_types_supported` limited to `jwt` and
`key_attestations_required: {}`. It is the issuer for the FCAF ws_ap tests
whose profile applies when the Wallet conveys its Key Attestation in a JWT
proof.

`fixture_id` names a predefined PID claim set; an unknown value is rejected with `unsupported_fixture_id` and the supported list. Every fixture is a fully valid, normally signed PID and differs from the baseline along one value axis, which is what the DCQL value-matching tests need: `pid_default`, `pid_person_b` (a second complete identity), `pid_under_18` (`age_over_18: false`), `pid_family_name_uppercase`, `pid_family_name_trailing_space`, `pid_locality_diacritics`, `pid_locality_no_diacritics`, `pid_multiple_nationalities`, and `pid_expiry_2032`. Each carries a distinct `document_number`, the same in both formats: `pid_default` `CREDIMI-DEMO-001`, `pid_person_b` `CREDIMI-DEMO-002`, `pid_under_18` `CREDIMI-DEMO-U18`, `pid_family_name_uppercase` `CREDIMI-DEMO-CASE`, `pid_family_name_trailing_space` `CREDIMI-DEMO-SPACE`, `pid_locality_diacritics` `CREDIMI-DEMO-UMLAUT`, `pid_locality_no_diacritics` `CREDIMI-DEMO-NOUMLAUT`, `pid_multiple_nationalities` `CREDIMI-DEMO-ARRAY`, and `pid_expiry_2032` `CREDIMI-DEMO-EXPIRY` (upstream `pid-fixtures.ts`; the 001, 002, U18, EXPIRY, and CASE values were re-checked by issuance on production on 22/10/2026). `document_number` is the only caller-supplied PID claim override: provide it without `fixture_id` to issue the baseline PID with the supplied number. The selected fixture and supplied number are recorded in the issuance capture.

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
| `GET` | `/sessions/{sessionId}` | Full current issuance capture, including status, observed information, checks, and events. |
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
| `POST` | `/issuers/{issuerConfigurationId}/par` | DPoP header; form `response_type=code`, `client_id`, `redirect_uri`, `scope`, `code_challenge`, `code_challenge_method=S256`; optional `issuer_state`, `state` | `201` with `request_uri` and `expires_in`. |
| `GET` | `/issuers/{issuerConfigurationId}/authorize` | Query `client_id` and `request_uri` | Starts the auto-approved authorization-code flow with redirects. |
| `GET` | `/issuers/{issuerConfigurationId}/redirect` | Chained OAuth callback parameters | Redirects back to the wallet with the issuer authorization code. |
| `POST` | `/issuers/{issuerConfigurationId}/token` | DPoP header plus either pre-authorized-code or authorization-code form grant | DPoP-bound access token, expiry, credential nonce, and nonce expiry. |
| `POST` | `/issuers/{issuerConfigurationId}/nonce` | No body | Fresh `c_nonce`. |
| `POST` | `/issuers/{issuerConfigurationId}/credential` | `Authorization: DPoP …`, DPoP header, and a Credential Request | Credential response containing `credentials[].credential`. |

The token endpoint accepts either:

- `grant_type=urn:ietf:params:oauth:grant-type:pre-authorized_code` and `pre-authorized_code`, with optional `tx_code`; or
- `grant_type=authorization_code`, `code`, `code_verifier`, and `redirect_uri`, with optional `client_id`.

The credential request normally uses `application/json` with `credential_configuration_id` and one `proofs.jwt` or `proofs.attestation` entry. For encrypted credential requests, send an `application/jwt` compact JWE; a successful response is then also a compact JWE. A Credential Error Response (any non-2xx status) is never encrypted, as OpenID4VCI 1.0 Section 8.3.1 requires, and keeps its JSON body. The selected issuer's metadata determines supported proof and encryption capabilities.

Credo enforces the wallet's PKCE: a PAR request without `code_challenge` gets `400 invalid_request`, and a token request whose `code_verifier` does not match gets `400 invalid_grant`. A Credential Request without a valid DPoP-bound access token gets `401`. Time claims of Wallet Attestations, Client Attestation PoPs, and DPoP proofs are checked with a 60-second clock skew.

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
`at`. A `c_nonce` returned in a token response is part of that token request's own capture.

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
| `client_id_scheme` | `x509_hash`, `x509_san_dns`, `decentralized_identifier`, `verifier_attestation`, `redirect_uri` | `x509_hash` |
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
| `redirect_uri` | Absolute URI returned to the Wallet after a successful presentation; omitted from `direct_post` and `direct_post.jwt` Authorization Requests; the concrete `/openid4vp/redirect` URI of this service creates a capture redirect page (see [Safe scenario use](#safe-scenario-use)) | — |
| `allow_undecryptable_response` | `true` to publish a `client_metadata` object that omits the verifier encryption key | `false` |
| `request_mutation` | Deliberate JSON Pointer edits to the wallet-facing request; test-only | — |
| `request_behavior` | Request-delivery behaviour that is not a payload value; test-only | — |
| `response_scenario` | HTTP response the verifier returns after a presentation; test-only | — |

`request_uri_method` is valid only with `request_delivery: "by_reference"`. The service preserves any supplied string in the deeplink, including values other than the OpenID4VP-defined, case-sensitive `get` and `post`, exclusively to create malformed requests for wallet negative tests. `by_value` supplies a signed Request Object in `request`; `plain` supplies the Authorization Request's URL-encoded parameters directly in the deeplink and omits `request`, `request_uri`, and `request_uri_method`; `multisigned` applies only to the DC API response modes. A `plain` session record still keeps a bookkeeping top-level `request_uri`, so the absence of `request_uri` from a `plain` request is asserted on `authorization_request` only. `response_type`, DCQL, scopes, transaction data, and verifier information, taken from the positions described below, are used to construct the wallet-facing request. Inspect the returned `authorization_request` to confirm the exact claims.

With `request_uri_method: post`, a Wallet whose `wallet_metadata` carries `jwks` receives the signed Request Object encrypted as a Nested JWT (`alg: ECDH-ES`, `cty: JWT`) to the first public EC or X25519 key usable for ECDH-ES. OpenID4VP 1.0 Section 5.10 names only `jwks` for Request Object encryption; the algorithm lists are a maintainer decision, consulted in this order for `enc` and, independently, for `alg`:

| Order | `enc` list | `alg` list | Recorded source |
| --- | --- | --- | --- |
| 1 | `request_object_encryption_enc_values_supported` | `request_object_encryption_alg_values_supported` | `request_object` |
| 2 | `authorization_encryption_enc_values_supported` | `authorization_encryption_alg_values_supported` | `authorization_encryption` |
| 3 | neither present: `A128GCM` | neither present: `ECDH-ES` | `default` |

The first list present decides: the first value the Wallet lists in it that is one of `A128GCM`, `A192GCM`, `A256GCM`, `A128CBC-HS256`, `A192CBC-HS384`, and `A256CBC-HS512` is the `enc`, and it must include `ECDH-ES` for `alg`. A list that cannot be met is answered `400 {"error":"invalid_request","error_description":"…"}` naming the list, and recorded as `vp_request_object_encryption_unsupported`; it never falls through to the next source. A successful encryption is recorded as `vp_request_object_encrypted` with `alg`, `enc`, the recipient `kid` (or `null`), `alg_source`, and `enc_source`; the same object is kept in the capture as `request_object_encryption`, with the JWE in `raw.authorization_request_jwe` and the enclosed signed JWT in `raw.authorization_request_jwt`.

`dcql_query: null` omits the query from the request the Wallet receives, which is how a Section 5.1 scope-based request is sent: combine it with `scopes`. The Verifier keeps its default query regardless (the first supported PID credential per format, with every PID claim) and Credo verifies the Authorization Response against it: a `vp_token` must be keyed by exactly those credential query ids and present every listed credential with all listed claims. The Wallet never receives that query, so a response built from its own scope-to-DCQL mapping (other ids, credentials or claims) is rejected as `presentation_invalid`; Capture defines no OpenID4VP scope values (credimi-capture-wallet `b4d015f`, `request-construction.ts`, `authorization-request.ts`, `credo-verifier.ts`). The kept query appears in `authorization_request`. The omission puts the session on the separately signed path, so the delivered request is `raw.authorization_request_jwt`: the exact JWT the Wallet received and verified, with no `dcql_query` and a `scope` claim that joins `scopes` with spaces. `raw.authorization_request_delivered` is populated only when a `request_mutation` is present, so it is not evidence of a scope-only request. Scope values are caller-supplied and resolved by the Wallet's profile; this service defines none.

`require_cryptographic_holder_binding` belongs to each credential entry in `dcql_query`, not at
the request top level. The service carries it unchanged into the signed query; `false` requests a
presentation without cryptographic holder binding where the Wallet and credential format permit it.

`state: null` omits `state` from the Authorization Request and from the request the Verifier
checks the response against, so a response without `state` is accepted. OpenID4VP Section 5.3
makes `state` mandatory when any credential entry sets `require_cryptographic_holder_binding: false`
and the request does not use the DC API. The service still lets you create that request, but it
captures the response as `presentation_invalid` with a Section 5.3 error, alongside Credo-TS's own
checks. DC API requests never carry `state`. A response to a request without `state` must be
posted to the session's `response_uri`. `POST /openid4vp/response` looks the session up by treating
the posted `state` as the Capture session id, but the Authorization Request's `state` is Credo's
generated value, not the session id, so a Wallet response posted there, including an error, is
answered `404 vp_session_not_found` and attributed to no session. A scenario therefore keeps the
session's own `response_uri` and never pins `response_uri` to `/openid4vp/response`.

`verifier_info` is delivered exactly as supplied. OpenID4VP Section 5.11 leaves the format and semantics of these attestations to ecosystems and profiles, so this service signs none of its own. To bind a key-bound attestation to the request, read the Client Identifier from `/openid4vp/client-identifiers`, choose the `nonce`, sign the attestation and its proof of possession over that `nonce` and Client Identifier in the structure the profile defines, then create the session with the same `nonce` and the whole `verifier_info` array. A missing `nonce` or `client_id` in the proof, a broken signature, and an unrecognised format are all differences in what the caller signs.

Each decoded SD-JWT VC presentation carries `digest_algorithm`, the credential's `_sd_alg` defaulted to `sha-256` when the issuer omitted it, since that value is absent from the disclosed claims but determines the digest algorithm a Wallet needed to support.

A session that sent transaction data records `checks.transaction_data_verified`: `true` when the presentation was accepted, which includes the Section 8.4 binding Credo-TS verifies from the signed request object; `false` when the presentation was rejected with `invalid_transaction_data`; and `null` when no transaction data was sent, or when the presentation failed for an unrelated reason that says nothing about the binding. The binding requires the Wallet to return, in `transaction_data_hashes`, a hash of each base64url-encoded entry that applies to the presented Credential, using an algorithm the entry offered in `transaction_data_hashes_alg`.

Entries of a `transaction_data` array that are JSON objects are base64url-encoded as OpenID4VP Section 5.1 requires, so a caller supplies the entry it wants the Wallet to decode; entries of any other type, strings included, are delivered exactly as supplied, and a `transaction_data` value that is not an array is passed through untouched. Use `request_mutation` on `/transaction_data` to deliver a parameter that bypasses encoding entirely. `transaction_data` must be a sibling of `dcql_query`: a `transaction_data` member nested inside the `dcql_query` object is copied as a stray member into the signed query, and no top-level `transaction_data` Authorization Request parameter is delivered (probed on production, 14/10/2026).

`scheme`, `request_uri_method`, `client_id_scheme`, `request_delivery`, `response_mode`, `client_metadata`, and `redirect_uri` are top-level fields only. They select how the service builds, signs, and delivers the request instead of being request-object claims, so nesting any of them inside `presentation_request` has no effect and is not reported as an error. `redirect_uri` is returned only in a successful direct-post response after the service adds its fresh response code. In particular, a `client_metadata` value inside `presentation_request` is discarded and the generated verifier metadata is used. `dcql_query`, `nonce`, `state`, `scopes`, `transaction_data`, and `verifier_info` are read from `presentation_request` when that object is present and from the top level only when it is absent: the service composes the request as `presentation_request ?? <top-level body>`, so a top-level copy beside a `presentation_request` is discarded without an error (the 4t9hxzgxlf run of 14/10/2026 delivered the default query and no `scope` for a top-level `dcql_query: null` and `scopes`). Only `response_type` is honoured in both positions, and a top-level `response_type` wins over a nested one.

`client_id_scheme: "x509_san_dns"` signs the request with the existing verifier certificate and uses its DNS Subject Alternative Name as the Client Identifier value. `client_id_scheme: "decentralized_identifier"` signs with a separate `did:web` key and publishes its DID Document at `/openid4vp/did.json`. `client_id_scheme: "verifier_attestation"` signs with the request key but publishes no certificate: the request object's `jwt` JOSE header carries a Verifier Attestation JWT whose `sub` is the Client Identifier after the prefix, whose `cnf.jwk` is the request signing key, and whose `iss` is the fixture attestation issuer published at `/openid4vp/verifier-attestation-issuer/jwks.json`. The optional `verifier_attestation` object sets `subject`, `issuer`, `redirect_uris`, extra `claims`, or `signature: "corrupt"`; the last requires `FCAF_SCENARIOS_ENABLED`, and supplying the object under any other client identifier prefix is refused with `verifier_attestation_requires_verifier_attestation_client_id`. `client_id_scheme: "redirect_uri"` creates an unsigned request and therefore requires `request_delivery: "plain"`; signed and by-reference delivery are rejected. The default remains the certificate hash prefix, `x509_hash`.

An entry of `verifier_attestation.redirect_uris` equal to the literal `{{response_uri}}` is replaced with the session's own `response_uri` at session creation, so a caller can request an attestation whose `redirect_uris` names it. A DC API session has no `response_uri` and refuses the placeholder with `response_uri_placeholder_unsupported_for_dc_api`. The capture records the attestation content as signed, placeholder resolved, in `verifier_attestation`. A `verifier_attestation` request does not depend on the verifier certificate's Subject Alternative Names: a deployed certificate with only a URI SAN works, because the certificate is never delivered under this prefix.

If `client_metadata` is absent, the service uses its generated metadata. `null` omits the parameter entirely, which is intentionally limited to `direct_post`.

An object overrides individual members of the generated metadata rather than replacing the whole object. A member you supply wins, a member you omit keeps its generated value, and a member set to `null` is dropped from the wallet-facing request. The merge is one level deep, so supplying `jwks` replaces the entire key set instead of editing individual JWK members. This is how the advertised response encryption is narrowed for wallet tests that require a specific JWE `enc`:

```json
{ "response_mode": "direct_post.jwt",
  "client_metadata": { "encrypted_response_enc_values_supported": ["A128GCM"] } }
```

The generated `jwks` and `vp_formats_supported` survive that request untouched, so the Wallet has exactly one content-encryption choice and the service still decrypts the response.

For `direct_post.jwt`, the merged metadata must still publish the session's generated verifier encryption public key. Keys are compared by RFC 7638 thumbprint, which covers the public key material only, so optional JOSE members such as `alg`, `use`, and `kid` may be altered or omitted. Because that key is minted inside the same `POST /openid4vp/sessions` call that returns it, a caller cannot reproduce it: omit `jwks` to keep it, and expect `invalid_client_metadata` when `jwks` is replaced or set to `null` without the flag below.

`allow_undecryptable_response: true` waives that check and publishes the supplied `jwks` verbatim, including a foreign or static key. It exists only to build requests that no wallet should answer, such as advertising a key the Verifier does not hold, omitting the key entirely, or reusing one key across sessions. The service can then no longer decrypt a `direct_post.jwt` response, and a wallet that answers anyway is captured as a decryption failure. It requires a `client_metadata` object and is otherwise rejected with `allow_undecryptable_response_requires_client_metadata`. Whenever a `direct_post.jwt` request goes out without the verifier encryption key, the session records a `vp_undecryptable_response_allowed` event.

The `201` response includes `session_id`, delivery and response settings, `deeplink`, `authorization_request`, and `status: "created"`. A redirect session also includes `request_uri`, `request_uri_method`, `response_uri`, and `scheme`; a DC API session omits those and includes `dc_api_request` instead.

When `redirect_uri` is supplied, the service appends a fresh 128-bit `response_code` query parameter and returns the resulting URI in the session-creation response. It omits the URI from `direct_post` and `direct_post.jwt` Authorization Requests. After a successful wallet submission, the response endpoint returns `200`, `Cache-Control: no-store`, and `{ "redirect_uri": "..." }`; the Wallet must redirect the user agent to it. A Wallet Authorization Error Response, including `invalid_request` for a malformed request, is captured as `presentation_invalid` but is acknowledged with `200`, `Cache-Control: no-store`, and `{}` as OpenID4VP Section 8.2 requires. Invalid VP Tokens retain the normal `400` error response. The concrete service URI `<verifier_url>/openid4vp/redirect` creates a service-hosted capture page; the service also resolves the `{{base_url}}/openid4vp/redirect` template, but FCAF scenarios must not use it (see "Safe scenario use"). The page displays the received `response_code` for both valid and invalid visits. A valid visit must include the generated `response_code`; it returns a `200` `Presentation complete` page and records `redirect_uri_visited_at`, `redirect_uri_visit_count`, a `vp_redirect_uri_visited` event, and a `raw.redirect_uri_visits` HTTP envelope in the VP session. An unknown, empty, or missing `response_code` returns `404` and records nothing, so a recorded visit identifies the exact URI that was opened.

| Method | Path | Purpose |
| --- | --- | --- |
| `GET` | `/openid4vp/did.json` | Verifier `did:web` Document used by `client_id_scheme: "decentralized_identifier"`. |
| `GET` | `/openid4vp/client-identifiers` | Client Identifier presented under each supported prefix, for binding a caller-signed `verifier_info` attestation. The `x509_hash` value is the SHA-256 of the deployed verifier certificate, so every call and every session returns the same value. |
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
| `{"signing_key":"unrelated"}` | The Request Object is signed with a key that is not the one bound to the advertised client identifier; the certificate in `x5c` and the DID document are untouched. Requires a signed request. |
| `{"certificate_chain":"unrelated_self_signed"\|"untrusted_root"\|"incomplete_chain"}` | A generated X.509 chain replaces `x5c`: one self-signed leaf, a leaf plus an untrusted generated root, or a leaf whose issuer is absent. The request is signed by that chain's leaf key and the `x509_hash` Client Identifier is recomputed from the new leaf, so the chain is the only defect. Requires `client_id_scheme: "x509_hash"`, otherwise `certificate_chain_requires_x509_hash_client_id`. Note that the delivered Client Identifier changes, so a presentation that does arrive fails audience verification. |
| `{"certificate_chain":"with_trust_anchor"}` | Negative fixture for `WS_RP_SM_RpIntegrity__025`, where the Wallet is expected to reject the request: `x5c` is `[deployed verifier certificate, configured CA certificate]` and the request is signed by the normal verifier key, so the `x509_hash` Client Identifier is unchanged and the trust anchor inside `x5c` is the only defect. The CA is the operator-supplied PEM at `verifier/verifier-ca-certificate.pem` in the data directory; it is never generated or fetched. Without it the control is refused with `400 {"error":"verifier_ca_certificate_not_configured",…}`. Credo's X.509 chain validation must confirm that the CA issued the deployed certificate (signature, validity, basic constraints, key usage); otherwise, or when the file does not parse, it is refused with `400 {"error":"verifier_ca_certificate_invalid","error_description":"…"}`, so a broken chain never becomes a second defect. Requires `client_id_scheme: "x509_hash"`. The delivered chain is in the `x5c` header of `raw.authorization_request_jwt`, as for the other chains, and a presentation a Wallet sends anyway still verifies. |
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
| `POST` | `/openid4vp/response` | Form-encoded wallet response with required `state` | Alternative direct-post endpoint; the posted `state` is looked up as the session id, which a Credo-generated `state` never matches (see the `state: null` paragraph above). |

Raw form payloads are preserved in the presentation capture for fidelity. Treat them as sensitive evidence.

The session record additionally exposes `raw.authorization_request_jwt`, the exact signed Request Object returned to the Wallet, and `raw.request_uri_http`, the Wallet's GET or POST Request URI retrieval: `method`, `target`, headers with sensitive values redacted, and exact POST body when received. `target` is the request target, path plus query, as received by this service; behind a reverse proxy it is the target after the proxy, so a proxy that rewrites the path or query changes what is recorded. `raw.presentation_response_http` contains the received presentation response HTTP `method`, headers with sensitive values redacted, and exact body. `raw.presentation_response_verifier_http` captures the verifier reply's status, redacted headers, and exact body. The HTTP envelopes are retained for valid and invalid responses and are intentionally not shown as dedicated fields in the operator UI.

`raw.presentation_response_decrypted` is always wallet-originated evidence, never an error
constructed by Capture while verifying it. For `direct_post.jwt` and `dc_api.jwt`, it contains the
decrypted Authorization Response JWE payload, including either `vp_token` or the Wallet's `error`,
`error_description`, and `state`, even when verification fails. Its exact UTF-8 plaintext is stored
alongside it as `raw.presentation_response_decrypted_raw`, so byte-level JSON checks never rely on
re-serializing the parsed response. Both are absent only when the response cannot be decrypted,
including an intentionally `allow_undecryptable_response` session. For plain `direct_post` and
`dc_api`, `presentation_response_decrypted` contains the normalized posted Authorization Response
when available; `raw.presentation_response` preserves the unmodified form or JSON members.
`checks.vp_token_format_valid` and `vp_presentation_response_received.detail.vp_token_observed`
describe whether that wallet payload carried a `vp_token`, independently of the verifier's subsequent
result. Verifier-side failures remain in `checks.errors` and `raw.presentation_response_verifier_http`.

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
| `GET` | `/ui/help` |
| `POST` | `/ui/sessions` |
| `GET` | `/ui/sessions/{sessionId}` |
| `GET` | `/ui/sessions/{sessionId}/engage` |
| `POST` | `/ui/openid4vp/sessions` |
| `GET` | `/ui/openid4vp/sessions/{sessionId}` |
| `GET` | `/ui/openid4vp/sessions/{sessionId}/dc_api_presentation` |
| `GET` | `/favicon.svg` |
| `GET` | `/assets/style.css` |
| `GET` | `/assets/credimi_logo.svg` |
| `GET` | `/assets/credimi_logo_negative.svg` |
| `GET` | `/assets/credimi_logo-transp.svg` |
| `GET` | `/assets/credimi_logo-transp_white.svg` |

GUI routes can be disabled with the service configuration; disabling them does not disable API or protocol routes.

## Keeping this reference current

When the public contract changes, update this file and `src/openapi.ts` in the same change. Add or update route-level tests for every changed protocol, metadata, or security boundary. For exact schemas, error objects, and media types, consult `/openapi.json` and the relevant OpenID specification.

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
