// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package activities

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/forkbombeu/credimi/pkg/internal/errorcodes"
	"github.com/forkbombeu/credimi/pkg/internal/webpush"
	"github.com/pocketbase/pocketbase/core"
	"github.com/stretchr/testify/require"
)

// savePushSubscription subscribes userID to Web Push at endpoint.
func savePushSubscription(t *testing.T, app core.App, userID, endpoint string) {
	t.Helper()
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	require.NoError(t, err)
	collection, err := app.FindCollectionByNameOrId("push_subscriptions")
	require.NoError(t, err)
	record := core.NewRecord(collection)
	record.Set("user", userID)
	record.Set("endpoint", endpoint)
	record.Set("keys", map[string]any{
		"p256dh": base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes()),
		"auth":   base64.RawURLEncoding.EncodeToString([]byte("test-auth-16byte")),
	})
	require.NoError(t, app.Save(record))
}

func TestNotifyActionAuthorCampaignNotifiesTheSessionStarter(t *testing.T) {
	setFCAFTestEnv(t)
	t.Setenv(webpush.EnvVAPIDPublicKey, "")
	t.Setenv(webpush.EnvVAPIDPrivateKey, "")
	app, session, _ := authorSaveFixture(t)

	t.Cleanup(notifiedCampaigns.Clear)
	var mu sync.Mutex
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		w.WriteHeader(http.StatusCreated)
	}))
	t.Cleanup(server.Close)
	savePushSubscription(t, app, session.ActorID, server.URL+"/starter")
	other, err := app.FindAuthRecordByEmail("users", "userB@example.org")
	require.NoError(t, err)
	savePushSubscription(t, app, other.Id, server.URL+"/other")

	a := NewNotifyActionAuthorCampaignActivity(app)
	a.authorSessionLookup = fcafAutoSaveSessionLookup(t, app, session).lookup()
	output, err := a.notify(t.Context(), authorTestCaller(), NotifyActionAuthorCampaignInput{
		Saved: 2, Blocked: 1, Skipped: 0,
	})
	require.NoError(t, err)
	require.Equal(t, NotifyActionAuthorCampaignOutput{Sent: 1}, output)
	require.Equal(t, []string{"/starter"}, paths)

	// The campaign of a session is notified once.
	a.authorSessionLookup = fcafAutoSaveSessionLookup(t, app, session).lookup()
	_, err = a.notify(t.Context(), authorTestCaller(), NotifyActionAuthorCampaignInput{Saved: 2})
	requireActivityError(t, err, errorcodes.RecordNotAccessible, true)
	require.ErrorContains(t, err, "this session's campaign was already notified")
	require.Equal(t, []string{"/starter"}, paths)

	chat := NewNotifyActionAuthorCampaignActivity(app)
	chat.authorSessionLookup = buildSessionLookup(t, app, session).lookup()
	_, err = chat.notify(t.Context(), authorTestCaller(), NotifyActionAuthorCampaignInput{})
	requireActivityError(t, err, errorcodes.RecordNotAccessible, true)
	require.ErrorContains(t, err, "this session does not author FCAF actions")

	reviewed := NewNotifyActionAuthorCampaignActivity(app)
	reviewed.authorSessionLookup = fcafSessionLookup(t, app, session).lookup()
	_, err = reviewed.notify(t.Context(), authorTestCaller(), NotifyActionAuthorCampaignInput{})
	requireActivityError(t, err, errorcodes.RecordNotAccessible, true)
	require.ErrorContains(t, err, "only a session started with fcaf_auto_save")
	require.Equal(t, []string{"/starter"}, paths)
}

func TestNotifyActionAuthorCampaignSendsOnceUnderConcurrentCalls(t *testing.T) {
	setFCAFTestEnv(t)
	t.Setenv(webpush.EnvVAPIDPublicKey, "")
	t.Setenv(webpush.EnvVAPIDPrivateKey, "")
	app, session, _ := authorSaveFixture(t)

	const calls = 8
	t.Cleanup(notifiedCampaigns.Clear)
	var pushes, refused atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		pushes.Add(1)
		// Hold the push until every other call returned, so a call that
		// checked the session before this send ended would send too.
		for deadline := time.Now().Add(2 * time.Second); refused.Load() < calls-1 &&
			time.Now().Before(deadline); {
			time.Sleep(time.Millisecond)
		}
		w.WriteHeader(http.StatusCreated)
	}))
	t.Cleanup(server.Close)
	savePushSubscription(t, app, session.ActorID, server.URL+"/starter")

	activities := make([]*NotifyActionAuthorCampaignActivity, calls)
	for i := range activities {
		activities[i] = NewNotifyActionAuthorCampaignActivity(app)
		activities[i].authorSessionLookup = fcafAutoSaveSessionLookup(t, app, session).lookup()
	}
	errs := make([]error, calls)
	var wg sync.WaitGroup
	for i, a := range activities {
		wg.Go(func() {
			_, errs[i] = a.notify(
				t.Context(),
				authorTestCaller(),
				NotifyActionAuthorCampaignInput{Saved: 1},
			)
			if errs[i] != nil {
				refused.Add(1)
			}
		})
	}
	wg.Wait()

	require.EqualValues(t, 1, pushes.Load())
	for _, err := range errs {
		if err != nil {
			require.ErrorContains(t, err, "this session's campaign was already notified")
		}
	}
	require.EqualValues(t, calls-1, refused.Load())
}

func TestNotifyActionAuthorCampaignRetriesAFailedSend(t *testing.T) {
	setFCAFTestEnv(t)
	t.Setenv(webpush.EnvVAPIDPublicKey, "")
	t.Setenv(webpush.EnvVAPIDPrivateKey, "")
	app, session, _ := authorSaveFixture(t)

	t.Cleanup(notifiedCampaigns.Clear)
	var failing atomic.Bool
	failing.Store(true)
	var pushes atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if failing.Load() {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		pushes.Add(1)
		w.WriteHeader(http.StatusCreated)
	}))
	t.Cleanup(server.Close)
	savePushSubscription(t, app, session.ActorID, server.URL+"/starter")

	a := NewNotifyActionAuthorCampaignActivity(app)
	a.authorSessionLookup = fcafAutoSaveSessionLookup(t, app, session).lookup()
	_, err := a.notify(t.Context(), authorTestCaller(), NotifyActionAuthorCampaignInput{Saved: 1})
	require.ErrorContains(t, err, "send action author campaign notifications")

	failing.Store(false)
	a.authorSessionLookup = fcafAutoSaveSessionLookup(t, app, session).lookup()
	output, err := a.notify(
		t.Context(),
		authorTestCaller(),
		NotifyActionAuthorCampaignInput{Saved: 1},
	)
	require.NoError(t, err)
	require.Equal(t, NotifyActionAuthorCampaignOutput{Sent: 1}, output)
	require.EqualValues(t, 1, pushes.Load())
}

func TestNotifyActionAuthorCampaignDisplaysNegativeCountsAsZero(t *testing.T) {
	require.Equal(
		t,
		"0 saved, 1 blocked, 0 skipped",
		campaignSummary(NotifyActionAuthorCampaignInput{
			Saved: -3, Blocked: 1, Skipped: -1,
		}),
	)
}
