// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package webpush

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNotifyActionAuthorCampaignSendsToTheStarterOnly(t *testing.T) {
	app := setupWebPushApp(t)
	defer app.Cleanup()

	t.Setenv(EnvVAPIDPublicKey, "")
	t.Setenv(EnvVAPIDPrivateKey, "")

	_, starterID := firstOrgMember(t, app)

	var mu sync.Mutex
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		w.WriteHeader(http.StatusCreated)
	}))
	defer server.Close()

	createPushSubscription(t, app, starterID, server.URL+"/starter")
	createPushSubscription(t, app, firstNonMemberUser(t, app, starterID), server.URL+"/other")

	req := CampaignRequest{
		UserID:     starterID,
		WalletName: "EUDI wallet",
		SessionID:  "session-1",
		Summary:    "2 saved, 1 blocked, 0 skipped",
		AppURL:     "https://credimi.test",
	}
	sent, err := NotifyActionAuthorCampaign(context.Background(), app, req)
	require.NoError(t, err)
	require.Equal(t, 1, sent)
	require.Equal(t, []string{"/starter"}, paths)

	payload, err := json.Marshal(campaignPayload(req))
	require.NoError(t, err)
	require.JSONEq(t, `{
		"pipeline_name": "FCAF actions — EUDI wallet",
		"result": "authoring_done",
		"summary": "2 saved, 1 blocked, 0 skipped",
		"url": "https://credimi.test/my/action-author/session-1"
	}`, string(payload))
}
