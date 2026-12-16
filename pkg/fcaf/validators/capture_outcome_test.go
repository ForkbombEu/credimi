// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package validators

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func issuanceRecord(status string, requests ...any) map[string]any {
	return map[string]any{
		"session_id":            captureSessionID,
		"status":                status,
		"flow":                  "pre_authorized_code",
		"credential_offer_mode": "credential_offer",
		"raw":                   map[string]any{"oid4vci_requests": requests},
	}
}

func issuanceRequest(path string, status float64) map[string]any {
	return map[string]any{
		"path":     path,
		"method":   "POST",
		"at":       "2026-12-01T10:00:00Z",
		"response": map[string]any{"status": status},
	}
}

func TestClassifyCaptureSession(t *testing.T) {
	validated := retrievedSessionWithPresentation(nil, "pid", "ey.e30.sig~")
	validated["status"] = "presentation_validated"
	tests := []struct {
		name   string
		record any
		want   CaptureOutcome
	}{
		{"never retrieved", neverRetrievedSession(nil), CaptureNotReached},
		{"retrieved without response", retrievedSessionWithoutResponse(nil), CaptureWalletStopped},
		{
			"invalid presentation",
			retrievedSessionWithPresentation(nil, "pid"),
			CaptureWalletStopped,
		},
		{"validated presentation", validated, CapturePresentationValidated},
		{"by value, nothing recorded", func() map[string]any {
			session := capturePresentationRecord("created")
			session["request_delivery"] = "by_value"
			return session
		}(), CaptureNotReached},
		{"dc api never invoked", dcAPICaptureRecord(nil), CaptureNotReached},
		{
			"dc api unavailable",
			dcAPICaptureRecord(map[string]any{"outcome": dcAPIOutcomeAPIUnavailable}),
			CaptureNotReached,
		},
		{
			"dc api invoked, no response",
			dcAPICaptureRecord(map[string]any{"outcome": "error"}),
			CaptureWalletStopped,
		},
		{"verifier record without status", capturePresentationRecord(""), CaptureNoRecord},
		{"credential issued", issuanceRecord("credential_issued"), CaptureCredentialIssued},
		{
			"issuer refused a wallet request",
			issuanceRecord("created", issuanceRequest("/token", 400)),
			CaptureWalletStopped,
		},
		{
			"wallet stopped after the token",
			issuanceRecord("created", issuanceRequest("/token", 200)),
			CaptureWalletStopped,
		},
		{
			"only Capture's own authorization server",
			issuanceRecord(
				"created",
				issuanceRequest(chainedAuthorizationServerPrefix+"x/token", 200),
			),
			CaptureNotReached,
		},
		{"offer never taken", issuanceRecord("created"), CaptureNotReached},
		{"not a session", map[string]any{"status": "created"}, CaptureNoRecord},
		{"no value", nil, CaptureNoRecord},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, ClassifyCaptureSession(tt.record))
		})
	}
}

func TestWalletAnswerOf(t *testing.T) {
	validated := retrievedSessionWithPresentation(nil, "pid")
	validated["status"] = "presentation_validated"
	tests := []struct {
		name  string
		value any
		want  string
	}{
		{"never retrieved", neverRetrievedSession(nil), WalletAnswerNone},
		{"dc api never invoked", dcAPICaptureRecord(nil), WalletAnswerNone},
		{"retrieved without response", retrievedSessionWithoutResponse(nil), ""},
		{"posted presentation", retrievedSessionWithPresentation(nil, "pid"), WalletAnswerSent},
		{"validated", validated, WalletAnswerSent},
		{
			"a bare vp_token",
			map[string]any{"vp_token": map[string]any{"pid": []any{"ey"}}},
			WalletAnswerSent,
		},
		{"no session", map[string]any{"screenshots": []any{}}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, WalletAnswerOf(tt.value))
		})
	}
}

// issuedWithNotification is an issued credential whose Wallet notified
// event (none when empty), as Capture records it.
func issuedWithNotification(event string) map[string]any {
	record := issuanceRecord("credential_issued", issuanceRequest("/credential", 200))
	events := []any{map[string]any{"type": "notification_issued", "detail": map[string]any{}}}
	if event != "" {
		events = append(events, map[string]any{
			"type":   "notification_received",
			"detail": map[string]any{"notification_id": "n1", "event": event},
		})
	}
	record["events"] = events
	return record
}

func TestDescribeCaptureSession(t *testing.T) {
	validated := retrievedSessionWithPresentation(nil, "pid", "ey.e30.sig~")
	validated["status"] = "presentation_validated"
	byValue := capturePresentationRecord("created")
	byValue["request_delivery"] = "by_value"
	ref := CaptureDeliveryByReference
	tests := []struct {
		name   string
		record any
		want   CaptureFacts
	}{
		{"validated", validated, CaptureFacts{CaptureWalletCompleted, ref}},
		{
			"invalid presentation",
			retrievedSessionWithPresentation(nil, "pid"),
			CaptureFacts{CaptureWalletDeclined, ref},
		},
		{
			"dc api without vp_token",
			dcAPICaptureRecord(map[string]any{"outcome": dcAPIOutcomeNoVPToken}),
			CaptureFacts{CaptureWalletDeclined, CaptureDeliveryDCAPI},
		},
		{
			"dc api rejected",
			dcAPICaptureRecord(map[string]any{"outcome": dcAPIOutcomeRejected}),
			CaptureFacts{CaptureWalletUnknown, CaptureDeliveryDCAPI},
		},
		{
			"dc api failed",
			dcAPICaptureRecord(map[string]any{"outcome": dcAPIOutcomeFailed}),
			CaptureFacts{CaptureWalletUnknown, CaptureDeliveryDCAPI},
		},
		{
			"dc api unavailable",
			dcAPICaptureRecord(map[string]any{"outcome": dcAPIOutcomeAPIUnavailable}),
			CaptureFacts{CaptureWalletNotReceived, CaptureDeliveryDCAPI},
		},
		{
			"dc api never invoked",
			dcAPICaptureRecord(nil),
			CaptureFacts{CaptureWalletNotReceived, CaptureDeliveryDCAPI},
		},
		{
			"retrieved without response",
			retrievedSessionWithoutResponse(nil),
			CaptureFacts{CaptureWalletSilent, ref},
		},
		{
			"never retrieved",
			neverRetrievedSession(nil),
			CaptureFacts{CaptureWalletNotReceived, ref},
		},
		{"by value, created", byValue, CaptureFacts{CaptureWalletNotReceived, "by_value"}},
		{"verifier without status", capturePresentationRecord(""), CaptureFacts{Delivery: ref}},
		{
			"issued, accepted",
			issuedWithNotification(notificationCredentialAccepted),
			CaptureFacts{Wallet: CaptureWalletCompleted},
		},
		{
			"issued, failure",
			issuedWithNotification(notificationCredentialFailure),
			CaptureFacts{Wallet: CaptureWalletDeclined},
		},
		{
			"issued, deleted",
			issuedWithNotification(notificationCredentialDeleted),
			CaptureFacts{Wallet: CaptureWalletDeclined},
		},
		{
			"issued without notification",
			issuedWithNotification(""),
			CaptureFacts{Wallet: CaptureWalletIssued},
		},
		{
			"issued without events",
			issuanceRecord("credential_issued"),
			CaptureFacts{Wallet: CaptureWalletIssued},
		},
		{
			"issuer refused a wallet request",
			issuanceRecord("created", issuanceRequest("/token", 400)),
			CaptureFacts{Wallet: CaptureWalletDeclined},
		},
		{
			"wallet stopped after the token",
			issuanceRecord("created", issuanceRequest("/token", 200)),
			CaptureFacts{Wallet: CaptureWalletSilent},
		},
		{
			"only Capture's own authorization server",
			issuanceRecord(
				"created",
				issuanceRequest(chainedAuthorizationServerPrefix+"x/token", 200),
			),
			CaptureFacts{Wallet: CaptureWalletNotReceived},
		},
		{
			"offer never taken",
			issuanceRecord("created"),
			CaptureFacts{Wallet: CaptureWalletNotReceived},
		},
		{"issuer, other status", issuanceRecord("expired"), CaptureFacts{}},
		{"not a session", map[string]any{"status": "created"}, CaptureFacts{}},
		{"no value", nil, CaptureFacts{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, DescribeCaptureSession(tt.record))
		})
	}
}
