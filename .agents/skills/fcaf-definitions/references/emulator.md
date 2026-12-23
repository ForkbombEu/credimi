# Reference wallet emulator

## Runtime

- Serial: `emulator-5580`
- AVD: `credimi`
- Wallet app ID: `eu.europa.ec.euidi`
- Maestro: the `maestro` on your `PATH`
- Java: the JDK your Maestro install uses (25.0.2 on the original setup)
- Viewer: `http://127.0.0.1:9999/`
- Wallet PIN used by repository flows: `123456`

Known launch shape:

```sh
QT_QPA_PLATFORM=xcb emulator @credimi -port 5580 -no-boot-anim -no-snapshot -no-snapshot-load -no-snapshot-save -skip-adb-auth -no-metrics -no-location-ui -no-audio
```

## State control

Clear Chrome before each independent pipeline run:

```sh
adb -s emulator-5580 shell pm clear com.android.chrome
```

Clearing Chrome brings back its first-run `Make Chrome your own` screen. The
authorization-code issuance opens the Authorization Request in Chrome and only
returns to the wallet once that screen is dismissed, so after clearing, launch
Chrome once and tap `Stay signed out` before any authorization-code issuance.
The FCAF issuance actions do not handle that screen.

Never clear wallet state when the test needs an issued PID. Use `clearState: false`.

Attestation-provider engagement flows (`fcaf-engage-credential-offer`) open
Capture's `/ui/sessions/{id}/engage` page in Chrome. For a scheme an installed
app handles (`haip-vci://` on the reference Wallet), Chrome first asks `Do you
trust this site with your data?`; the flow taps `Continue`. For a scheme no app
handles (`eu-eaa-offer://` on 2026.09.42), the page stays and the flow records
`wallet-not-invoked`.

When the emulator runs on a Windows host and adb in WSL points at it with
`ADB_SERVER_SOCKET`, the Maestro CLI ignores that variable and still dials
`127.0.0.1:5037`: relay that port to the host's adb server. Free the port first
with `adb -H localhost -P 5037 kill-server`, and run Maestro with
`ADB_SERVER_SOCKET` unset. If Gboard collapses to its floating handle, enable
"Show on-screen keyboard": the flows tap the `6` key of the PIN keypad.

If issuance fails with `invalid_client` `jwt 'nbf' is in the future`, the
emulator clock runs ahead of Capture (seen at about 1 s ahead of beta): set it
about 20 s behind with `adb shell cmd alarm set-time`.

Common starting states:

- `Welcome back`: enter the PIN (see PIN entry under Maestro).
- `Authenticate` bottom sheet: dismiss via its close surface or a verified safe top-area tap.
- Previous result screen: close it or relaunch the wallet without clearing state.
- Chrome on an issuer login page: clear Chrome, then relaunch the wallet.

Opening a deep link can trigger another `Welcome back` screen even after the wallet was unlocked. Handle it after `openLink`.

## PID

PID issuance: the `fcaf-issue-pid` action (`config_templates/fcaf/imports/fcaf-1/wallet/fcaf-issue-pid.yaml`), injected by `cmd/fcaf-pipeline-gen`. Credential offer route: `https://credimi.io/api/credential/deeplink?id=fcaf-1/misc-issuer-integration-demo/capture-issuer-pid-dc-sd-jwt&redirect=true`.

## UI inspection

Dump the hierarchy when selectors or state are unclear:

```sh
adb -s emulator-5580 shell uiautomator dump /sdcard/window.xml
adb -s emulator-5580 shell cat /sdcard/window.xml
```

Prefer stable resource IDs over text when available. For expandable credential cards, expand the request accordion before sharing and expand the result accordion again after sharing; they have independent state.

## Maestro

- Flow parameters are bare names: write `${deeplink}`. `${env.X}` never
  resolves, because Maestro evaluates `${...}` as JavaScript and has no `env`
  object (`Cannot read property 'X' of undefined`). Inside a YAML flow mapping
  `{ }` quote the reference (`"${X}"`), or the braces parse as a nested mapping
  and Maestro reports `Parsing Failed at <file>:<line>`.
- Text selectors match an element's whole text, case-sensitively, as a regex:
  add a trailing `.*` to match a prefix (`The requested document is not
  available.*`). Never wait for a bare `Error`: the no-match screen's icon has
  the accessibility text `Error`, so such a wait passes on it.
- PIN entry: a PIN keyboard left open covers the bottom action bar and removes
  `Share` and `Accept` from the hierarchy. The flows wait for the keypad (`1`
  visible), type `12345` and tap `6`. Only the Credential Offer flow
  (`fcaf-engage-credential-offer`) runs `hideKeyboard`, after the sixth digit;
  the presentation flows never call it, and inside the credential-manager
  window (DC API flows) it leaves the Wallet. After `openLink`, enter the PIN with no
  settle before the sixth digit; otherwise Maestro waits through the
  short-lived request-screen transition and observes Home.
- Several credentials matching one query appear as radio cards `Option N of
  M`; the cards expose no text or id and only the selected card's text is in
  the accessibility tree, so `fcaf-select-and-share-candidate` taps the next
  card at `15%,53%`.
- `launchApp` with `permissions: { ..., all: unset }` resets every permission
  on each launch (06/10/2026, `emulator-5554`: Wallet launch 15 s against 9.5 s
  with only `camera` + `notifications`; Chrome 12 s against 9.7 s with
  `notifications: allow`). Omitting `permissions` is no faster, because Maestro
  then allows every permission. Name only the permissions the flow needs.

## Timings

06/10/2026, `emulator-5554`, wallet 2026.09.42, Maestro CLI wall time including
its start-up:

- `fcaf-reset-and-onboard`: 19 s with `camera` + `notifications` (the shipped
  form), 24-25 s without a `permissions` block, 25 s with `all: unset` added.
- `launchApp clearState: true` costs about 0.7 s more than `false`.
- SD-JWT issuance right after a reset: 31 s. Clearing the app state does not
  break `key-attestation-required` issuance.

## Wallet 2026.09.42 UI contract

Verified 25/09/2026 on `eu.europa.ec.euidi` 2026.09.42 build 42; the flows'
selectors follow it.

- Consent screen title: `Data sharing request` (2026.06.38 showed `DATA
  SHARING REQUEST`; whole-text matching makes the case matter).
- Credential offer: `Issuance request` with `Accept` / `Cancel`; no `Add`.
- Claim labels: `Given Name`, `Family Name`, `Nationalities` and a lowercase
  `address` group.
- Error screen headline: exactly `Oups! Something went wrong`.
- After a successful share the wallet stays on `Authentication successful` /
  `You successfully shared the following information with` with `Close`, not
  Home, so terminal waits must accept that screen.
- Stable ids: `request_screen_requested_document_N`,
  `document_success_screen_document_N`, `request_screen_button`,
  `biometric_screen_pin_text`, `pin_text_field_0` to `pin_text_field_5`.
