// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package activities

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestHeadlessWalletImages(t *testing.T) {
	const image = "data:image/png;base64,AAAA"
	const body = `{"display":[{"background_image":{"uri":"data:image/png;base64,AAAA","alt":"a"},"logo":{"uri":"https://example.org/logo.png"}}],"n":9007199254740993,"credential":"data:application/octet-stream;base64,AAAA"}`
	const filtered = `{"display":[{"background_image":{"alt":"a"},"logo":{"uri":"https://example.org/logo.png"}}],"n":9007199254740993,"credential":"data:application/octet-stream;base64,AAAA"}`
	var dir string
	for _, tc := range []struct {
		id, exit string
		omit     *bool
	}{
		{"default", "0", nil},
		{"explicit", "1", new(true)},
		{"keep", "0", new(false)},
	} {
		f := setupMedusaFake(t)
		f.setOperation(t, body, "issuer error", tc.exit)
		payload := HeadlessWalletActivityPayload{
			Operation: "receive",
			Deeplink:  "openid-credential-offer://dl",
		}
		payload.OmitImages = tc.omit
		result, err := f.activity().Execute(context.Background(), walletInput(payload))
		var output map[string]any
		if tc.exit == "0" {
			require.NoError(t, err)
			output = result.Output.(map[string]any)
		} else {
			_, failure := walletFailure(t, err)
			output = failure.Details
		}
		data, err := json.Marshal(output["result"])
		require.NoError(t, err)
		if tc.id == "keep" {
			require.Contains(t, string(data), image)
			// A literal link must preserve its opt-out without a source record.
			dir = f.directory(testHeadlessWalletID)
		} else {
			require.Contains(t, string(data), "https://example.org/logo.png")
			require.NotContains(t, string(data), image)
		}
	}
	log := []any{
		map[string]any{"id": "e1", "body": body},
		map[string]any{"id": "other", "body": body, "icon": image},
	}
	prepareWalletLog(dir, log, "")
	require.Equal(t, body, log[0].(map[string]any)["body"])
	other := log[1].(map[string]any)
	require.NotContains(t, other, "icon")
	got := other["body"].(string)
	require.JSONEq(t, filtered, got)
	require.Contains(t, got, "9007199254740993")
}

func TestHeadlessWalletImagesLeaveUnrelatedBodiesIntact(t *testing.T) {
	for _, text := range []string{
		` { "uri": "https://example.org/photo" } `,
		`{"uri":"data:image/png;base64,AAAA"} trailing`,
		`{"signature":"AAAA", "note":"inline data:image/png;base64,AAAA"}`,
		strings.Repeat("a", 10000),
	} {
		value := map[string]any{"body": text}
		require.False(t, omitWalletImages(value))
		require.Equal(t, text, value["body"])
	}
}
