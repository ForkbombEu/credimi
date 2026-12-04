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
