// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package validators

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	euEAAPInvokedURL = "https://credimi.io/api/files/pipeline_results/e34qcz24hpcfode/" +
		"engagement_eu_eaap_6cbe4a87_invoke_wallet_fcaf_engagement_eu_eaap_invoked_a1b2c3d4e5.png"
	euEAAPOnboardURL = "https://credimi.io/api/files/pipeline_results/e34qcz24hpcfode/" +
		"engagement_eu_eaap_6cbe4a87_invoke_wallet_pid_issued_a1b2c3d4e5.png"
)

// unhandledLink is the flow report's unhandled_link of an openLink of
// ${deeplink} under scheme that no installed app handles.
func unhandledLink(scheme string) map[string]any {
	return map[string]any{
		"command":    "Open ${deeplink}",
		"parameters": []any{"deeplink"},
		"scheme":     scheme,
	}
}

func TestEvidenceCustomSchemeInvokedValidator(t *testing.T) {
	params := map[string]any{"name": "fcaf-engagement-eu-eaap-invoked", "scheme": "eu-eaap://"}
	tests := []struct {
		name        string
		params      map[string]any
		value       any
		wantStatus  Status
		wantMessage string
	}{
		{
			name:       "the engagement screenshot proves the invocation",
			params:     params,
			value:      map[string]any{"wallet_screenshots": []any{euEAAPInvokedURL}},
			wantStatus: StatusPass,
		},
		{
			name:   "an unhandled link fails without screenshots",
			params: params,
			value: map[string]any{
				"wallet_screenshots": nil,
				"unhandled_link":     unhandledLink("eu-eaap"),
			},
			wantStatus: StatusFail,
			wantMessage: "the wallet registers no handler for eu-eaap://: " +
				"Android could not resolve the intent of Open ${deeplink}",
		},
		{
			name:   "an unhandled link of another case fails beside other screenshots",
			params: params,
			value: map[string]any{
				"wallet_screenshots": []any{euEAAPOnboardURL},
				"unhandled_link":     unhandledLink("EU-EAAP"),
			},
			wantStatus:  StatusFail,
			wantMessage: "the wallet registers no handler for eu-eaap://",
		},
		{
			name:   "no screenshot and no unhandled link stays blocked",
			params: params,
			value: map[string]any{
				"wallet_screenshots": nil,
				"unhandled_link":     nil,
			},
			wantStatus:  StatusBlocked,
			wantMessage: ScreenshotEvidenceMissingMessage,
		},
		{
			name:   "another failure stays blocked",
			params: params,
			value: map[string]any{
				"wallet_screenshots": []any{},
			},
			wantStatus:  StatusBlocked,
			wantMessage: ScreenshotEvidenceMissingMessage,
		},
		{
			name:   "an unhandled link of another scheme stays blocked",
			params: params,
			value: map[string]any{
				"unhandled_link": unhandledLink("openid-credential-offer"),
			},
			wantStatus:  StatusBlocked,
			wantMessage: ScreenshotEvidenceMissingMessage,
		},
		{
			name:        "other screenshots without the engagement one fail as screenshot_named",
			params:      params,
			value:       map[string]any{"wallet_screenshots": []any{euEAAPOnboardURL}},
			wantStatus:  StatusFail,
			wantMessage: `no screenshot named "fcaf-engagement-eu-eaap-invoked" was stored`,
		},
		{
			name:        "scheme is required",
			params:      map[string]any{"name": "fcaf-engagement-eu-eaap-invoked"},
			value:       map[string]any{},
			wantStatus:  StatusError,
			wantMessage: "scheme param is required",
		},
		{
			name:        "name is required",
			params:      map[string]any{"scheme": "eu-eaap://"},
			value:       map[string]any{"unhandled_link": unhandledLink("eu-eaap")},
			wantStatus:  StatusError,
			wantMessage: "name param is required",
		},
		{
			name:        "a non-object value fails",
			params:      params,
			value:       []any{euEAAPInvokedURL},
			wantStatus:  StatusFail,
			wantMessage: "expected an object",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			result := EvidenceCustomSchemeInvokedValidator{}.Validate(context.Background(), Input{
				Value:  test.value,
				Params: test.params,
			})
			require.Equal(t, test.wantStatus, result.Status, result.Message)
			require.Contains(t, result.Message, test.wantMessage)
		})
	}
}
