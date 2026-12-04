// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package validators

import "strings"

// CaptureOutcome is what one Capture session record proves about the Wallet's
// part in it: whether the Wallet received the request or offer, and whether it
// took the exchange to its successful end.
type CaptureOutcome string

const (
	// CaptureNoRecord: the value is no Capture session record, or one whose
	// status cannot be read, so nothing is proved.
	CaptureNoRecord CaptureOutcome = ""
	// CaptureNotReached: the record shows no Wallet request at all: a
	// verifier session still created (request never retrieved, nothing
	// posted), a Digital Credentials API session never invoked, or an issuance
	// session the Wallet never called. The Wallet may never have received it.
	CaptureNotReached CaptureOutcome = "not_reached"
	// CaptureWalletStopped: the Wallet received the request or offer and did
	// not complete it: a verifier session it retrieved or answered without a
	// validated presentation, or an issuance session whose issuer refused a
	// Wallet request or that the Wallet left before the credential was issued.
	CaptureWalletStopped CaptureOutcome = "wallet_stopped"
	// CapturePresentationValidated: the verifier validated the Wallet's
	// presentation.
	CapturePresentationValidated CaptureOutcome = "presentation_validated"
	// CaptureCredentialIssued: the issuer issued the credential to the Wallet.
	CaptureCredentialIssued CaptureOutcome = "credential_issued"
)

// Capture session statuses the classification reads (Capture's state.ts).
const (
	captureStatusRequestRetrieved      = "request_retrieved"
	captureStatusPresentationValidated = "presentation_validated"
	captureStatusPresentationInvalid   = "presentation_invalid"
)

// ClassifyCaptureSession classifies a Capture session record, the body of
// GET /openid4vp/sessions/{id} (verifier) or GET /sessions/{id} (issuer).
func ClassifyCaptureSession(record any) CaptureOutcome {
	session, ok := normalizeJSONObject(record)
	if !ok {
		return CaptureNoRecord
	}
	if isCaptureVerifierSession(session) {
		return classifyVerifierSession(session)
	}
	if isCaptureIssuerSession(session) {
		return classifyIssuerSession(session)
	}
	return CaptureNoRecord
}

func classifyVerifierSession(session map[string]any) CaptureOutcome {
	status := normalizeString(session["status"])
	switch {
	case status == captureStatusPresentationValidated:
		return CapturePresentationValidated
	case status == captureStatusPresentationInvalid || sessionWalletResponseCaptured(session):
		return CaptureWalletStopped
	}
	if dcAPI, ok := normalizeJSONObject(session["dc_api"]); ok {
		invocation, reported := normalizeJSONObject(dcAPI["invocation"])
		if reported && normalizeString(invocation["outcome"]) != dcAPIOutcomeAPIUnavailable {
			return CaptureWalletStopped
		}
		return CaptureNotReached
	}
	switch {
	case status == captureStatusRequestRetrieved || sessionRetrievedRequest(session):
		return CaptureWalletStopped
	case status == captureSessionStatusCreated:
		return CaptureNotReached
	default:
		// An empty or unknown status may be a trimmed record: prove nothing.
		return CaptureNoRecord
	}
}

// isCaptureIssuerSession reports whether an object is a Capture OpenID4VCI
// issuance session record: a session_id and a status, no request_delivery
// (which only a verifier session carries), and a member only an issuance
// session has: its issuer identifier, flow, offer mode, or the Wallet
// requests Capture attributed to it.
func isCaptureIssuerSession(object map[string]any) bool {
	if identifier, _ := object["session_id"].(string); identifier == "" {
		return false
	}
	if _, ok := object["status"].(string); !ok {
		return false
	}
	if _, verifier := object["request_delivery"]; verifier {
		return false
	}
	for _, member := range []string{"issuer_identifier", "flow", "credential_offer_mode"} {
		if _, ok := object[member].(string); ok {
			return true
		}
	}
	raw, _ := normalizeJSONObject(object["raw"])
	_, requests := raw["oid4vci_requests"]
	return requests
}

func classifyIssuerSession(session map[string]any) CaptureOutcome {
	status := normalizeString(session["status"])
	if status == issuanceCompletedStatus {
		return CaptureCredentialIssued
	}
	exchange := oid4vciExchange{session: session}
	raw, _ := normalizeJSONObject(session["raw"])
	exchange.requests = decodeCapturedRequests(raw["oid4vci_requests"])
	if _, rejected := exchange.issuerRejection(); rejected {
		return CaptureWalletStopped
	}
	for _, request := range exchange.requests {
		if !strings.HasPrefix(request.path, chainedAuthorizationServerPrefix) {
			return CaptureWalletStopped
		}
	}
	if status == captureSessionStatusCreated {
		return CaptureNotReached
	}
	return CaptureNoRecord
}

// WalletAnswerDetail is the assertion Details key that says what the Wallet
// sent in the exchange a failed assertion judged (WalletAnswerOf).
const WalletAnswerDetail = "wallet_answer"

// What the Wallet sent, as WalletAnswerOf reads it from an assertion's
// evidence.
const (
	// WalletAnswerNone: the evidence holds no Wallet response, and the
	// Capture session it carries records no Wallet request at all (the
	// request was never retrieved, nothing was posted, the Digital
	// Credentials API was never invoked).
	WalletAnswerNone = "none"
	// WalletAnswerSent: the evidence holds the Wallet's response (a
	// vp_token), or the Capture session it carries recorded one.
	WalletAnswerSent = "sent"
)

// WalletAnswerOf says what the Wallet sent according to an assertion's
// evidence: WalletAnswerSent, WalletAnswerNone, or "" when the evidence
// proves neither (no Capture verifier session, or one the Wallet retrieved
// without answering).
func WalletAnswerOf(value any) string {
	if presentation, found := findObjectKey(value, "vp_token"); found &&
		!isEmptyDCQLValue(presentation) {
		return WalletAnswerSent
	}
	session, found := captureVerifierSession(value)
	if !found {
		return ""
	}
	switch classifyVerifierSession(session) {
	case CapturePresentationValidated:
		return WalletAnswerSent
	case CaptureWalletStopped:
		if sessionWalletResponseCaptured(session) {
			return WalletAnswerSent
		}
		return ""
	case CaptureNotReached:
		return WalletAnswerNone
	default:
		return ""
	}
}
