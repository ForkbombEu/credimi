<!--
SPDX-FileCopyrightText: 2026 Forkbomb BV

SPDX-License-Identifier: AGPL-3.0-or-later
-->

# FCAF assertion review backlog: attestation provider

Open work only. A completed item is removed from this file; its reasoning stays
in git history.

## Blocked on Capture

- `WS_AP_IA_MainInteraction_030b`: evaluating a Wallet that encrypts its
  Credential Request needs an issuer configuration without
  `credential_request_encryption` (current handling: the test's comment;
  source question: `TEST-AUTHOR-FEEDBACK.md` Issue 31).
