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
	tests := []struct {
		name   string
		record any
		want   CaptureFacts
	}{
		{"validated", validated, CaptureFacts{Wallet: CaptureWalletCompleted}},
		{
			"invalid presentation",
			retrievedSessionWithPresentation(nil, "pid"),
			CaptureFacts{Wallet: CaptureWalletDeclined},
		},
		{
			"dc api without vp_token",
			dcAPICaptureRecord(map[string]any{"outcome": dcAPIOutcomeNoVPToken}),
			CaptureFacts{Wallet: CaptureWalletDeclined},
		},
		{
			"dc api rejected",
			dcAPICaptureRecord(map[string]any{"outcome": dcAPIOutcomeRejected}),
			CaptureFacts{Wallet: CaptureWalletUnknown},
		},
		{
			"dc api failed",
			dcAPICaptureRecord(map[string]any{"outcome": dcAPIOutcomeFailed}),
			CaptureFacts{Wallet: CaptureWalletUnknown},
		},
		{
			"dc api unavailable",
			dcAPICaptureRecord(map[string]any{"outcome": dcAPIOutcomeAPIUnavailable}),
			CaptureFacts{Wallet: CaptureWalletNotReceived},
		},
		{
			"dc api never invoked",
			dcAPICaptureRecord(nil),
			CaptureFacts{Wallet: CaptureWalletNotReceived},
		},
		{
			"retrieved without response",
			retrievedSessionWithoutResponse(nil),
			CaptureFacts{Wallet: CaptureWalletSilent},
		},
		{
			"never retrieved",
			neverRetrievedSession(nil),
			CaptureFacts{Wallet: CaptureWalletNotReceived},
		},
		{"by value, created", byValue, CaptureFacts{Wallet: CaptureWalletNotReceived}},
		{"verifier without status", capturePresentationRecord(""), CaptureFacts{}},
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
