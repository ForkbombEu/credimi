---
title: 'Preparing for EUDI wallet interoperability testing in 2027'
description: 'Plan a 2027 EUDI wallet test with a partner: agree on a credential, isolate issuance from presentation and capture a failure both teams can reproduce.'
lead: 'Before a joint test session, agree on one credential you can issue, one claim you can request and what each team expects to see on its side of the exchange.'
date: 2026-12-15
updatedOn: 2026-12-15
socialCard: /og/eudi-wallet-interoperability-testing.png
socialCardAlt: 'Android and iOS wallets, OpenID4VCI issuers with SD-JWT VC and mDoc, and OpenID4VP verifiers using DCQL.'
tags: [news]
---

A useful first exercise for EUDI wallet interoperability testing in 2027 is a change of verifier.
Can the same wallet present the same test credential to a second service? Keeping issuance fixed
makes it easier to explain a difference in the two results.

## Agree on a test case before the session

Choose a synthetic identity and a credential that contains an explicit proof of age. Agree on
the credential format, type identifier, exact claim path and trust anchors. Record the wallet
build, operating system and service versions. Compare the versions of
[OpenID4VCI](https://openid.net/specs/openid-4-verifiable-credential-issuance-1_0.html) and
[OpenID4VP](https://openid.net/specs/openid-4-verifiable-presentations-1_0.html) each team uses,
including any profile restrictions.

Write down the expected result: the wallet offers the credential, the holder approves sharing
the age claim and the verifier accepts the proof without receiving a date of birth.

## Change one participant at a time

1. **Issue once.** Confirm the wallet stores the test credential. If issuance fails, resolve that
   exchange before testing either verifier.
2. **Establish a baseline.** Ask the first verifier to request only the agreed age claim. Check
   what the wallet displays and what the verifier receives.
3. **Switch verifiers.** Generate a fresh request with the second service using the same claim
   selection. Keep the device, wallet build and credential unchanged.
4. **Try refusal.** Start another request and decline it in the wallet. Confirm the verifier
   receives no presentation and does not grant access.

## Record the first difference

If the wallet shows no prompt for the second verifier, check whether it retrieved the request
before comparing claim paths. If it sent a presentation, start with the verifier's validation
result instead. Record the first step where the two runs differ, a timestamp with time zone and
both teams' run references. Share redacted excerpts rather than live links, tokens or credentials.

Use the [interoperability testing guide](/pages/eudi-wallet-interoperability-testing) to extend
this exercise to more wallets. If the difference points to a specific requirement, see
[how Credimi checks individual FCAF cases](/pages/how-credimi-implements-fcaf).
