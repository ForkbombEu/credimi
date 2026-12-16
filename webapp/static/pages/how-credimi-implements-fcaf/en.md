---
title: 'How Credimi implements FCAF conformance testing'
description: 'Follow an SD-JWT VC device binding check from an EUDI FCAF test case through a wallet presentation to the hashed evidence in a Credimi report.'
lead: 'One wallet presentation can answer several conformance questions. Credimi runs the exchange as a scenario, then evaluates each FCAF test case against its own evidence.'
date: 2026-12-15
updatedOn: 2026-12-15
socialCard: /og/fcaf-conformance.png
socialCardAlt: 'FCAF testing on real devices: 617 test cases in 184 scenarios, Maestro and StepCI flows, and SHA-256 hashed evidence.'
tags: [news]
---

A wallet can display a successful presentation without showing how the credential identifies
the holder's key. To check that detail, you need the protocol message. Here is how Credimi
connects that evidence to a test in the EUDI
[Functional Conformance Assessment Framework (FCAF)](https://conformance.eudi.dev/).

## Start with the test objective

Open [WS_RP_SM_DeviceBinding__007](/hub/conformance-checks/fcaf/wallet_solution/relying_party/WS_RP_SM_DeviceBinding__007)
in the Credimi Hub. The case applies to wallets supporting SD-JWT VC. When the wallet presents
an SD-JWT containing a confirmation claim (`cnf`), the case checks whether that claim follows
the required definition.

The distinction matters when reading a result. The [confirmation claim](https://www.rfc-editor.org/rfc/rfc7800.html)
identifies a key. Checking its structure alone cannot tell you whether the presenter proved
possession of the corresponding private key.

## Run the exchange and inspect the evidence

A Credimi pipeline uses Maestro to drive the wallet interface and StepCI to interact with
services. The scenario groups test cases that can use the same exchange. A device recording
shows what the holder saw and approved. For the confirmation claim, the relevant evidence is
the SD-JWT in the presentation received by the verifier.

When investigating a failure, start with the test case identifier in the FCAF report. Follow
its evidence link to the run, then compare the claim in the presented credential with the
case definition. If it differs, check the credential as issued before changing the wallet:
the issuer signs that part of the credential.

## Check the result independently

Credimi records SHA-256 hashes for evidence. A reviewer can hash the original evidence file
and compare it with the report to check that the bytes match. The reviewer still needs to
judge whether the evidence supports the result. A passing test is not a certification decision.

The [FCAF conformance guide](/pages/fcaf-conformance) includes a sample report and instructions
for running scenarios. To see whether a second verifier accepts the same credential, try the
[interoperability exercise](/pages/eudi-wallet-interoperability-2027).
