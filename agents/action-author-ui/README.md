<!--
SPDX-FileCopyrightText: 2026 Forkbomb BV

SPDX-License-Identifier: AGPL-3.0-or-later
-->

# Action author chat UI

The [Temporal Agent Kit](https://pypi.org/project/temporal-agent-kit/) chat UI that
Credimi embeds in its action author session pages (`/my/action-author/<session id>`). Credimi
starts each session from a wallet card on `/my/wallets`, on a device of a runner of your
organization or of another organization's published runner that offers the agent; the agent
itself runs on that runner (`credimi-runner/agent`). This service shows only the Agent Kit chat,
the session flow, the timeline and the other Agent Kit panes. The session page itself shows the
review of the written actions, the idle warning and the Android live view.

## Run

Docker Compose runs the service as `action_author_ui` (built from this directory, listening on
port 8080, no published port in production). Credimi reaches it at `ADDRESS_ACTION_AUTHOR_UI`
(default `http://localhost:8282`; the worktree dev stack publishes it on
`127.0.0.1:${ACTION_AUTHOR_UI_PORT}`, default 8282).

```sh
make action-author.ui-test   # lint and tests; the Temporal-backed test needs the temporal CLI
```

Environment:

- `TEMPORAL_ADDRESS`, and the other `TEMPORAL_*` settings of the Temporal client config. No
  namespace is configured: each request names its own.
- `ACTION_AUTHOR_UI_PORT`: the listening port (default 8080).

## Credimi's proxy

Browsers never reach the service directly. The session page frames
`/action-author-ui/<session id>/?s=<chat id>` on Credimi, and Credimi's proxy
(`pkg/internal/actionauthorui`) is the security boundary: it authenticates the user from the
browser session, checks that Credimi started the session for the caller's organization, allows
only the Agent Kit routes of that session's chat (`<session id>-author`), refuses cross-site state
changes, strips the Credimi credentials, and forwards the request without the
`/action-author-ui/<session id>` prefix with three headers:

- `X-Credimi-Namespace`: the runner namespace the session runs in, `runner-<runner record id>`;
- `X-Credimi-Action-Author-Chat`: the chat workflow ID;
- `X-Credimi-Temporal-Token`: Credimi's short-lived Temporal token for that namespace, which the
  service verifies against Credimi's `jwks.json` (ES256 signature, not expired, `permissions`
  holding `<namespace>:write`), answering `403 invalid_token` otherwise.

The service answers `400 missing_scope` to any request without all three headers (or with a
namespace that is not a Credimi namespace or a chat ID that is not one). It keeps one Agent Kit
app, with its own Temporal client, per namespace, created on first use; a failed connection
answers `503 temporal_unavailable` and is retried on the next request.

## Routes

Agent Kit's routes of the scoped chat (`/api/attach`, `/api/messages`, `/api/status/{id}`,
`/api/workflow-status/{id}`, `/api/agent-interface/{id}`, `POST /api/sessions/{id}/close`) run
unchanged, on the request's namespace. The service answers these itself:

- `GET /` serves the packaged chat page in its light theme (`data-theme="light"`; Agent Kit
  ships it dark) with `./action-embed.css` (relative, since the page sits
  under Credimi's sub-path), which hides Agent Kit's **New session** and **Start a new session**
  buttons, its Home button and breadcrumbs, its sessions drawer and its `review_wallet_actions`
  callback card: Credimi starts and lists sessions and shows the review of the actions on its
  session page. Agent Kit replays a closed chat by itself and closes its composer.
- `GET /api/agents` lists the agent on the chat's own task queue (`<runner_id>-ActionAuthor`)
  with whether a worker polls it.
- `GET /api/sessions` answers one page (`{"sessions": [...], "next_page_token": null}`) with only
  the scoped chat: running, closed, or none before it starts.
- `GET /api/attach` is Agent Kit's own: once the chat has ended, the
  workflow stream client reads its events through the workflow stream poll query
  (`__temporal_workflow_stream_poll`, temporalio 1.35+), which the runner agent answers on the
  closed run. Credimi embeds the UI for a closed chat only when that query answers
  (`GET /api/action-author/sessions/{id}/replay`), and shows the chat's transcript from its
  Temporal history otherwise.
- `POST /api/messages` answers `409 session_closed` once the chat has ended.
- `POST /api/chat` answers `403 chat_stream_disabled`: Agent Kit cuts its stream after 300 s,
  so the UI sends with `POST /api/messages` and follows `GET /api/attach`.
- `POST /api/sessions` answers `403 authenticated_start_required` and every
  `/api/callback-result` request `403 review_through_credimi`: Credimi signs save approvals
  through `POST /api/action-author/reviews`, so Agent Kit's route cannot settle a review.
- Any other API route (the agent registry, evals, experiments, `GET /api/sessions/{id}`) answers
  `403 route_disabled`.

The service never starts agent workflows: Credimi starts each chat on
`<runner_id>-ActionAuthor`. Temporal service errors (for example `RESOURCE_EXHAUSTED`) answer
`503 temporal_unavailable` with `Retry-After: 2` and one warning log line.

Every response sends `X-Frame-Options: SAMEORIGIN`, and HTML pages a `Content-Security-Policy`
with `frame-ancestors 'self'` that runs only scripts of the page's own origin (the packaged chat
page has no inline script): only Credimi's pages can frame the UI.

## Large payloads

The service reads Temporal payloads with the default Agent Kit converter and no offload storage:
it does not run on the runner host, so it cannot read payloads the runner agent offloads to its
private directory. Stream events stay below the offload threshold.
