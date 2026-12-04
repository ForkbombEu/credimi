// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package actionauthor

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/forkbombeu/credimi/pkg/fcaf/walletroles"
	"golang.org/x/sync/singleflight"
)

const (
	// captureCredentialTwinsTTL is how long a fetched copy is used as is.
	captureCredentialTwinsTTL = 10 * time.Minute
	// captureCredentialTwinsRetryAfter is how long the last good copy is used
	// after a failed refresh before the next one.
	captureCredentialTwinsRetryAfter = time.Minute
)

// captureTwinsClient follows no redirect (walletroles.NewCredentialTwinsClient).
var captureTwinsClient = walletroles.NewCredentialTwinsClient()

// captureTwinsCache holds the last good copy; its mutex is never held
// during a fetch.
var captureTwinsCache struct {
	sync.Mutex
	twins     walletroles.CredentialTwins
	good      bool
	refreshAt time.Time
	// refreshing is set while a refresh of the good copy is in flight, so
	// other callers keep using the good copy instead of waiting on it.
	refreshing bool
}

// captureTwinsFetches shares one fetch among the callers waiting on it.
var captureTwinsFetches singleflight.Group

// CaptureCredentialTwins returns Capture's jwt-proof twins
// (walletroles.CredentialTwinsURL), fetched at most every 10 minutes.
// While one caller refreshes a good copy, the others get the good copy. A
// failed refresh returns the last good copy and is retried at most once a
// minute; without a good copy every call fetches, concurrent calls sharing
// one fetch, and fails when the fetch does.
func CaptureCredentialTwins(ctx context.Context) (walletroles.CredentialTwins, error) {
	cache := &captureTwinsCache
	cache.Lock()
	if cache.good && (cache.refreshing || time.Now().Before(cache.refreshAt)) {
		twins := cache.twins
		cache.Unlock()
		return twins, nil
	}
	cache.refreshing = cache.good
	cache.Unlock()
	// The shared fetch outlives the caller that started it: the client's
	// timeout bounds it.
	fetchCtx := context.WithoutCancel(ctx)
	results := captureTwinsFetches.DoChan("fcaf", func() (any, error) {
		return refreshCaptureCredentialTwins(fetchCtx)
	})
	select {
	case result := <-results:
		if result.Err != nil {
			return walletroles.CredentialTwins{}, result.Err
		}
		return result.Val.(walletroles.CredentialTwins), nil
	case <-ctx.Done():
		return walletroles.CredentialTwins{}, ctx.Err()
	}
}

// refreshCaptureCredentialTwins fetches the twins into the cache; a failed
// fetch returns the last good copy, when there is one, until the next
// refresh a minute later.
func refreshCaptureCredentialTwins(ctx context.Context) (walletroles.CredentialTwins, error) {
	twins, err := walletroles.FetchCredentialTwins(ctx, captureTwinsClient)
	cache := &captureTwinsCache
	cache.Lock()
	defer cache.Unlock()
	cache.refreshing = false
	if err != nil {
		if !cache.good {
			return walletroles.CredentialTwins{}, err
		}
		slog.Warn("capture /fcaf unavailable, using the last good copy", "error", err)
		cache.refreshAt = time.Now().Add(captureCredentialTwinsRetryAfter)
		return cache.twins, nil
	}
	cache.twins, cache.good = twins, true
	cache.refreshAt = time.Now().Add(captureCredentialTwinsTTL)
	return twins, nil
}

// ResetCaptureCredentialTwins drops the cached copy; tests that point
// walletroles.CredentialTwinsURL at their own server call it.
func ResetCaptureCredentialTwins() {
	captureTwinsFetches.Forget("fcaf")
	captureTwinsCache.Lock()
	defer captureTwinsCache.Unlock()
	captureTwinsCache.twins, captureTwinsCache.good = walletroles.CredentialTwins{}, false
	captureTwinsCache.refreshAt, captureTwinsCache.refreshing = time.Time{}, false
}

// FCAFProfileCredentialIssuer is the credential issuer an FCAF profile
// records: credential_issuer, else its former name pid_issuer, else
// key-attestation.
func FCAFProfileCredentialIssuer(profile map[string]any) string {
	for _, key := range []string{"credential_issuer", "pid_issuer"} {
		if issuer, ok := profile[key].(string); ok {
			return issuer
		}
	}
	return walletroles.CredentialIssuerKeyAttestation
}
