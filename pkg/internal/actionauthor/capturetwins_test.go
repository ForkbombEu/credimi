// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package actionauthor

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/forkbombeu/credimi/pkg/fcaf/walletroles"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testCaptureTwinsJSON = `[` +
	`{"issuer_configuration_id":"eu-pid-device-bound","credential_configuration_ids":` +
	`["urn:eu.europa.ec.eudi:pid:1.mdoc.key-attestation-required"]},` +
	`{"issuer_configuration_id":"eu-pid-jwt-proof-only","credential_configuration_ids":` +
	`["urn:eu.europa.ec.eudi:pid:1.mdoc.jwt-proof"]}]`

// serveCaptureTwins points Capture's /fcaf at handler with an empty cache.
func serveCaptureTwins(t *testing.T, handler http.HandlerFunc) {
	t.Helper()
	server := httptest.NewServer(handler)
	url := walletroles.CredentialTwinsURL
	walletroles.CredentialTwinsURL = server.URL
	ResetCaptureCredentialTwins()
	t.Cleanup(func() {
		server.Close()
		walletroles.CredentialTwinsURL = url
		ResetCaptureCredentialTwins()
	})
}

// testCaptureTwins is testCaptureTwinsJSON parsed.
func testCaptureTwins(t *testing.T) walletroles.CredentialTwins {
	t.Helper()
	twins, err := walletroles.ParseCredentialTwins([]byte(testCaptureTwinsJSON))
	require.NoError(t, err)
	return twins
}

// storeCaptureTwins caches twins as a good copy due for a refresh at refreshAt.
func storeCaptureTwins(twins walletroles.CredentialTwins, refreshAt time.Time) {
	captureTwinsCache.Lock()
	defer captureTwinsCache.Unlock()
	captureTwinsCache.twins, captureTwinsCache.good = twins, true
	captureTwinsCache.refreshAt = refreshAt
}

func TestCaptureCredentialTwinsKeepsTheLastGoodCopy(t *testing.T) {
	var failing atomic.Bool
	var requests atomic.Int32
	serveCaptureTwins(t, func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		if failing.Load() {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte(testCaptureTwinsJSON))
	})

	// Without a good copy every call fetches.
	failing.Store(true)
	for range 2 {
		_, err := CaptureCredentialTwins(context.Background())
		require.ErrorContains(t, err, "capture /fcaf: status 500")
	}
	assert.Equal(t, int32(2), requests.Load())

	failing.Store(false)
	twins, err := CaptureCredentialTwins(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "eu-pid-jwt-proof-only", twins.JWTProofIssuer)

	// Expire the copy: the failed refetch falls back on it, and the next
	// refresh waits a minute.
	failing.Store(true)
	captureTwinsCache.Lock()
	captureTwinsCache.refreshAt = time.Now().Add(-time.Second)
	captureTwinsCache.Unlock()
	before := requests.Load()
	for range 3 {
		again, err := CaptureCredentialTwins(context.Background())
		require.NoError(t, err)
		assert.Equal(t, twins, again)
	}
	assert.Equal(t, before+1, requests.Load())
	captureTwinsCache.Lock()
	retry := time.Until(captureTwinsCache.refreshAt)
	captureTwinsCache.Unlock()
	assert.InDelta(t, time.Minute.Seconds(), retry.Seconds(), 5)
}

// While one caller refreshes a stale good copy against a hanging Capture,
// the others get the good copy at once, and Capture sees one request.
func TestCaptureCredentialTwinsServesTheStaleCopyDuringARefresh(t *testing.T) {
	release := make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	var requests atomic.Int32
	serveCaptureTwins(t, func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		<-release
		w.WriteHeader(http.StatusInternalServerError)
	})
	t.Cleanup(unblock)
	twins := testCaptureTwins(t)
	storeCaptureTwins(twins, time.Now().Add(-time.Second))

	const callers = 8
	type answer struct {
		twins walletroles.CredentialTwins
		err   error
	}
	answers := make(chan answer, callers)
	for range callers {
		go func() {
			got, err := CaptureCredentialTwins(context.Background())
			answers <- answer{got, err}
		}()
	}
	timeout := time.After(5 * time.Second)
	for range callers - 1 {
		select {
		case got := <-answers:
			require.NoError(t, got.err)
			assert.Equal(t, twins, got.twins)
		case <-timeout:
			t.Fatal("callers waited on the refresh")
		}
	}
	unblock()
	got := <-answers
	require.NoError(t, got.err)
	assert.Equal(t, twins, got.twins)

	// Within the retry window nobody asks Capture again.
	for range callers {
		_, err := CaptureCredentialTwins(context.Background())
		require.NoError(t, err)
	}
	assert.Equal(t, int32(1), requests.Load())
}

// A fetch in flight holds no lock: a caller finding a fresh copy is not
// held up by it.
func TestCaptureCredentialTwinsFetchesOutsideTheLock(t *testing.T) {
	arrived := make(chan struct{}, 1)
	release := make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	serveCaptureTwins(t, func(w http.ResponseWriter, _ *http.Request) {
		arrived <- struct{}{}
		<-release
		w.WriteHeader(http.StatusInternalServerError)
	})
	t.Cleanup(unblock)

	done := make(chan error, 1)
	go func() {
		_, err := CaptureCredentialTwins(context.Background())
		done <- err
	}()
	select {
	case <-arrived:
	case <-time.After(5 * time.Second):
		t.Fatal("the fetch never reached Capture")
	}

	twins := testCaptureTwins(t)
	type answer struct {
		twins walletroles.CredentialTwins
		err   error
	}
	fresh := make(chan answer, 1)
	go func() {
		storeCaptureTwins(twins, time.Now().Add(time.Hour))
		got, err := CaptureCredentialTwins(context.Background())
		fresh <- answer{got, err}
	}()
	select {
	case got := <-fresh:
		require.NoError(t, got.err)
		assert.Equal(t, twins, got.twins)
	case <-time.After(5 * time.Second):
		t.Fatal("a caller with a fresh copy waited on the fetch")
	}

	// The fetch fails, and its caller gets the good copy stored meanwhile.
	unblock()
	require.NoError(t, <-done)
}

// Capture's redirects are not followed: the redirect is a failed fetch.
func TestCaptureCredentialTwinsRefusesRedirects(t *testing.T) {
	var followed atomic.Bool
	serveCaptureTwins(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/elsewhere" {
			followed.Store(true)
			_, _ = w.Write([]byte(testCaptureTwinsJSON))
			return
		}
		http.Redirect(w, r, "/elsewhere", http.StatusFound)
	})

	_, err := CaptureCredentialTwins(context.Background())
	require.ErrorContains(t, err, "capture /fcaf: status 302")
	assert.False(t, followed.Load())
}

func TestFCAFProfileCredentialIssuerReadsBothKeys(t *testing.T) {
	assert.Equal(t, "key-attestation", FCAFProfileCredentialIssuer(nil))
	assert.Equal(
		t,
		"jwt-proof",
		FCAFProfileCredentialIssuer(map[string]any{"pid_issuer": "jwt-proof"}),
	)
	assert.Equal(t, "jwt-proof",
		FCAFProfileCredentialIssuer(map[string]any{"credential_issuer": "jwt-proof"}))
	for _, key := range []string{"credential_issuer", "pid_issuer"} {
		assert.Equal(t, []string{FCAFKeyAttestationFinding},
			FCAFWarnings(map[string]any{key: "jwt-proof"}), key)
	}
	assert.Equal(
		t,
		[]string{},
		FCAFWarnings(map[string]any{"credential_issuer": "key-attestation"}),
	)
}
