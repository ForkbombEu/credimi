---
name: action-author
description: Contract of Credimi's action author, the agent sessions that write Maestro wallet actions on runner devices, in a chat or as an FCAF campaign. Use when changing or debugging action author sessions, plans, reviews, approvals and saves, `ValidateCode`, the chat UI proxy, runner token limits, FCAF authoring or fix sessions, FCAF role coverage, or a wallet's own FCAF pipeline (`/api/action-author/*`).
---

# Action author

The tenancy and security rules that hold for every change are in the root `AGENTS.md`, "Action Author Sessions". This skill holds the detailed contract. Read the reference your change touches; read `trust.md` as well when the change touches who may start, read or act for a session.

| Read                                                         | For                                                                                                                                                                                          |
| ------------------------------------------------------------ | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| [references/sessions.md](references/sessions.md)             | Starting a session, usable devices, agent availability, the session page, listing and closing, the chat UI proxy, transcript and replay, wallet builds (installer or store), daily token limits |
| [references/trust.md](references/trust.md)                   | Ticket, session and run grants, the trusted run, why a copied or replayed run is refused                                                                                                     |
| [references/plans-and-saves.md](references/plans-and-saves.md) | Plan slots and outcomes, starting actions, `replaces`, every activity the agent calls, reviews and approvals, `ValidateCode`, YAML walk limits, provenance                                   |
| [references/fcaf.md](references/fcaf.md)                     | FCAF sessions and saves, profile, authoring fixtures, the wallet's FCAF pipeline, coverage states and their display, fix sessions, agent notes                                                |

Related, kept elsewhere:

- Runner namespaces, tokens and the runner HTTP contract: `AGENTS.md`, "Tenancy And Temporal" and "Mobile runners and devices".
- FCAF scenarios, the role contract file and the pipeline generator: `AGENTS.md`, "FCAF Embedded Validation", and the `fcaf-definitions` skill.
- Accepted risks and past decisions: `.agents/HITL.md`.

## Where the code is

| Part                                                | Path                                                                         |
| --------------------------------------------------- | ---------------------------------------------------------------------------- |
| Plans, code validation, grants, builds, coverage    | `pkg/internal/actionauthor`                                                  |
| Session workflow                                    | `pkg/workflowengine/authorsession`                                           |
| Activities the agent calls, trusted run lookup      | `pkg/workflowengine/activities/action_author*.go`                            |
| HTTP endpoints                                      | `pkg/internal/apis/handlers/action_author*.go`                               |
| Runner settings and usage reports                   | `pkg/internal/apis/handlers/mobile_runner_action_author.go`                  |
| Chat UI proxy and service                           | `pkg/internal/actionauthorui`, `agents/action-author-ui`                     |
| Webapp                                              | `webapp/src/lib/action-author`, `webapp/src/routes/my/action-author`         |
| FCAF role contract                                  | `config_templates/fcaf/fcaf-roles.yaml`, `pkg/fcaf/walletroles`              |

When a change alters behavior described in a reference, update that reference in the same change.
