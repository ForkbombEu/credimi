// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package claudebilling

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeAnthropic records the requests it receives.
type fakeAnthropic struct {
	mu        sync.Mutex
	bodies    map[string][]map[string]any
	headers   map[string][]http.Header
	refreshes atomic.Int32
	// refresh answers a refresh_token grant; nil rotates the token.
	refresh func(w http.ResponseWriter, token string)
	// revoke answers a revoke request; nil succeeds.
	revoke func(w http.ResponseWriter)
}

func newFakeAnthropic(t *testing.T) (*fakeAnthropic, *httptest.Server) {
	t.Helper()
	f := &fakeAnthropic{bodies: map[string][]map[string]any{}, headers: map[string][]http.Header{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		f.bodies[r.URL.Path] = append(f.bodies[r.URL.Path], body)
		f.headers[r.URL.Path] = append(f.headers[r.URL.Path], r.Header.Clone())
		f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/user_profiles":
			_, _ = w.Write([]byte(`{"id":"uprof_1"}`))
		case "/v1/oauth/par":
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"request_uri":"urn:req:1"}`))
		case "/v1/oauth/token":
			if body["grant_type"] == "refresh_token" {
				n := f.refreshes.Add(1)
				// Let concurrent callers pile up on the lock.
				time.Sleep(20 * time.Millisecond)
				if f.refresh != nil {
					f.refresh(w, body["refresh_token"].(string))
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]any{
					"access_token":  "access-" + strconv.Itoa(int(n)),
					"refresh_token": "refresh-" + strconv.Itoa(int(n)),
					"expires_in":    3600,
				})
				return
			}
			_, _ = w.Write([]byte(
				`{"connection_id":"conn_1","access_token":"access-0","refresh_token":"refresh-0","expires_in":3600}`,
			))
		case "/v1/oauth/revoke":
			if f.revoke != nil {
				f.revoke(w)
				return
			}
			_, _ = w.Write([]byte(`{"revoked_connection_ids":[]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return f, srv
}

func (f *fakeAnthropic) requests(path string) []map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.bodies[path]
}

func testKey(t *testing.T) (string, *ecdsa.PrivateKey) {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	der, err := x509.MarshalPKCS8PrivateKey(priv)
	require.NoError(t, err)
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
	return base64.StdEncoding.EncodeToString(pemBytes), priv
}

func testBilling(t *testing.T, url string) (*Billing, *ecdsa.PrivateKey) {
	t.Helper()
	key, priv := testKey(t)
	t.Setenv("CREDIMI_CLAUDE_CLIENT_ID", "client-1")
	t.Setenv("CREDIMI_CLAUDE_ASSERTION_AUDIENCE", "https://auth.example/aud")
	t.Setenv("CREDIMI_CLAUDE_API_KEY", "sk-dev")
	t.Setenv("CREDIMI_CLAUDE_JWT_KEY", key)
	t.Setenv("CREDIMI_CLAUDE_API_URL", url+"/")
	t.Setenv("CREDIMI_CLAUDE_AUTH_URL", url)
	cfg, on, err := LoadConfig()
	require.NoError(t, err)
	require.True(t, on)
	return New(cfg), priv
}

func TestLoadConfig(t *testing.T) {
	t.Setenv("CREDIMI_CLAUDE_CLIENT_ID", "")
	_, on, err := LoadConfig()
	require.NoError(t, err)
	assert.False(t, on)

	t.Setenv("CREDIMI_CLAUDE_CLIENT_ID", "client-1")
	t.Setenv("CREDIMI_CLAUDE_ASSERTION_AUDIENCE", "")
	t.Setenv("CREDIMI_CLAUDE_API_KEY", "")
	t.Setenv("CREDIMI_CLAUDE_JWT_KEY", "")
	_, _, err = LoadConfig()
	require.EqualError(t, err, "claude billing: missing CREDIMI_CLAUDE_ASSERTION_AUDIENCE, "+
		"CREDIMI_CLAUDE_API_KEY, CREDIMI_CLAUDE_JWT_KEY")

	key, _ := testKey(t)
	t.Setenv("CREDIMI_CLAUDE_ASSERTION_AUDIENCE", "aud")
	t.Setenv("CREDIMI_CLAUDE_API_KEY", "sk")
	t.Setenv("CREDIMI_CLAUDE_JWT_KEY", key+","+key)
	_, _, err = LoadConfig()
	require.EqualError(t, err, "CREDIMI_CLAUDE_JWT_KEY must hold exactly one key")

	t.Setenv("CREDIMI_CLAUDE_JWT_KEY", key)
	t.Setenv("CREDIMI_CLAUDE_API_URL", "")
	cfg, on, err := LoadConfig()
	require.NoError(t, err)
	assert.True(t, on)
	assert.Equal(t, defaultAPIURL, cfg.APIURL)
	assert.Equal(t, defaultIssuer, cfg.Issuer)
	assert.Equal(t, defaultSubject, cfg.Subject)
}

func TestPushAuthorizationSendsScopeAndAssertion(t *testing.T) {
	fake, srv := newFakeAnthropic(t)
	b, priv := testBilling(t, srv.URL)
	ctx := context.Background()

	for range 2 {
		uri, err := b.Client().PushAuthorization(ctx, "https://c/cb", "uprof_1", "st", "ch")
		require.NoError(t, err)
		assert.Equal(t, "urn:req:1", uri)
	}

	reqs := fake.requests("/v1/oauth/par")
	require.Len(t, reqs, 2)
	assert.Equal(t, "billing:attribution offline_access", reqs[0]["scope"])
	assert.Equal(t, "S256", reqs[0]["code_challenge_method"])
	assert.Equal(t, "client-1", reqs[0]["client_id"])

	jtis := map[string]bool{}
	for _, req := range reqs {
		claims := jwt.MapClaims{}
		_, err := jwt.ParseWithClaims(req["client_assertion"].(string), claims,
			func(*jwt.Token) (any, error) { return &priv.PublicKey, nil },
			jwt.WithValidMethods([]string{"ES256"}))
		require.NoError(t, err)
		assert.Equal(t, defaultIssuer, claims["iss"])
		assert.Equal(t, defaultSubject, claims["sub"])
		assert.Equal(t, "https://auth.example/aud", claims["aud"])
		jtis[claims["jti"].(string)] = true
	}
	assert.Len(t, jtis, 2)
}

func TestCreateUserProfileUsesAPIKey(t *testing.T) {
	fake, srv := newFakeAnthropic(t)
	b, _ := testBilling(t, srv.URL)

	id, err := b.Client().CreateUserProfile(context.Background(), "Org", "org1")
	require.NoError(t, err)
	assert.Equal(t, "uprof_1", id)

	fake.mu.Lock()
	h := fake.headers["/v1/user_profiles"][0]
	fake.mu.Unlock()
	assert.Equal(t, "sk-dev", h.Get("X-Api-Key"))
	assert.Empty(t, h.Get("Authorization"))
	assert.Equal(t, AnthropicVersion, h.Get("Anthropic-Version"))
}

// linkedOrg returns an organization of the test data whose link holds the
// refresh token "refresh-0".
func linkedOrg(t *testing.T, app core.App) string {
	t.Helper()
	orgs, err := app.FindAllRecords("organizations")
	require.NoError(t, err)
	require.NotEmpty(t, orgs)
	collection, err := app.FindCollectionByNameOrId(Collection)
	require.NoError(t, err)
	row := core.NewRecord(collection)
	row.Set("organization", orgs[0].Id)
	row.Set("profile_id", "uprof_1")
	row.Set("connection_id", "conn_1")
	row.Set("refresh_token", "refresh-0")
	require.NoError(t, app.Save(row))
	return orgs[0].Id
}

func TestAccessTokenRefreshesOnceAndStoresRotatedToken(t *testing.T) {
	fake, srv := newFakeAnthropic(t)
	b, _ := testBilling(t, srv.URL)
	app, err := tests.NewTestApp("../../../test_pb_data")
	require.NoError(t, err)
	defer app.Cleanup()
	orgID := linkedOrg(t, app)

	var wg sync.WaitGroup
	got := make([]AccessToken, 10)
	errs := make([]error, 10)
	for i := range 10 {
		wg.Go(func() {
			got[i], errs[i] = b.AccessToken(context.Background(), app, orgID, "")
		})
	}
	wg.Wait()

	for i := range 10 {
		require.NoError(t, errs[i])
		assert.Equal(t, "access-1", got[i].Token)
	}
	assert.Equal(t, int32(1), fake.refreshes.Load())
	assert.Equal(t, "refresh-0", fake.requests("/v1/oauth/token")[0]["refresh_token"])
	row, err := findLink(app, orgID)
	require.NoError(t, err)
	assert.Equal(t, "refresh-1", row.GetString("refresh_token"))
}

func TestAccessTokenUsesCachedToken(t *testing.T) {
	fake, srv := newFakeAnthropic(t)
	b, _ := testBilling(t, srv.URL)
	app, err := tests.NewTestApp("../../../test_pb_data")
	require.NoError(t, err)
	defer app.Cleanup()
	orgID := linkedOrg(t, app)
	b.cache(orgID, AccessToken{Token: "cached", Expires: time.Now().Add(6 * time.Minute)})

	tok, err := b.AccessToken(context.Background(), app, orgID, "")
	require.NoError(t, err)
	assert.Equal(t, "cached", tok.Token)
	assert.Empty(t, fake.requests("/v1/oauth/token"))

	// Within refreshBefore of its expiry, the token is refreshed.
	b.cache(orgID, AccessToken{Token: "cached", Expires: time.Now().Add(4 * time.Minute)})
	tok, err = b.AccessToken(context.Background(), app, orgID, "")
	require.NoError(t, err)
	assert.Equal(t, "access-1", tok.Token)
}

func TestAccessTokenRefreshesARefusedToken(t *testing.T) {
	fake, srv := newFakeAnthropic(t)
	b, _ := testBilling(t, srv.URL)
	app, err := tests.NewTestApp("../../../test_pb_data")
	require.NoError(t, err)
	defer app.Cleanup()
	orgID := linkedOrg(t, app)
	b.cache(orgID, AccessToken{Token: "dead", Expires: time.Now().Add(time.Hour)})

	// A refusal of an older token keeps the cached one.
	tok, err := b.AccessToken(context.Background(), app, orgID, "older")
	require.NoError(t, err)
	assert.Equal(t, "dead", tok.Token)
	assert.Equal(t, int32(0), fake.refreshes.Load())

	tok, err = b.AccessToken(context.Background(), app, orgID, "dead")
	require.NoError(t, err)
	assert.Equal(t, "access-1", tok.Token)
	assert.Equal(t, int32(1), fake.refreshes.Load())
}

func TestAccessTokenInvalidGrantEndsLink(t *testing.T) {
	fake, srv := newFakeAnthropic(t)
	fake.refresh = func(w http.ResponseWriter, _ string) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
	}
	b, _ := testBilling(t, srv.URL)
	app, err := tests.NewTestApp("../../../test_pb_data")
	require.NoError(t, err)
	defer app.Cleanup()
	orgID := linkedOrg(t, app)

	_, err = b.AccessToken(context.Background(), app, orgID, "")
	require.ErrorIs(t, err, ErrNotLinked)

	row, err := findLink(app, orgID)
	require.NoError(t, err)
	assert.Empty(t, row.GetString("connection_id"))
	assert.Empty(t, row.GetString("refresh_token"))
	assert.Equal(t, "uprof_1", row.GetString("profile_id"))
	linked, err := b.Linked(app, orgID)
	require.NoError(t, err)
	assert.False(t, linked)

	_, err = b.AccessToken(context.Background(), app, orgID, "")
	require.ErrorIs(t, err, ErrNotLinked)
	assert.Equal(t, int32(1), fake.refreshes.Load())
}

func TestLinkAndUnlink(t *testing.T) {
	fake, srv := newFakeAnthropic(t)
	b, _ := testBilling(t, srv.URL)
	app, err := tests.NewTestApp("../../../test_pb_data")
	require.NoError(t, err)
	defer app.Cleanup()
	orgs, err := app.FindAllRecords("organizations")
	require.NoError(t, err)
	org := orgs[0]
	users, err := app.FindAllRecords("users")
	require.NoError(t, err)
	ctx := context.Background()

	profileID, err := b.ProfileID(ctx, app, org)
	require.NoError(t, err)
	assert.Equal(t, "uprof_1", profileID)
	_, err = b.ProfileID(ctx, app, org)
	require.NoError(t, err)
	assert.Len(t, fake.requests("/v1/user_profiles"), 1)

	require.NoError(t, b.CompleteLink(ctx, app, org.Id, users[0].Id, "code", "ver", "https://c/cb"))
	status, err := b.Status(app, org.Id)
	require.NoError(t, err)
	assert.True(t, status.Linked)
	assert.Equal(t, users[0].Id, status.LinkedBy)
	tok, err := b.AccessToken(ctx, app, org.Id, "")
	require.NoError(t, err)
	assert.Equal(t, "access-0", tok.Token)
	assert.Equal(t, int32(0), fake.refreshes.Load())

	require.NoError(t, b.Unlink(ctx, app, org.Id))
	assert.Equal(t, "conn_1", fake.requests("/v1/oauth/revoke")[0]["connection_id"])
	_, err = b.AccessToken(ctx, app, org.Id, "")
	require.ErrorIs(t, err, ErrNotLinked)
	require.ErrorIs(t, b.Unlink(ctx, app, org.Id), ErrNotLinked)
}

func TestUnlinkKeepsTheLinkWhenRevokeFails(t *testing.T) {
	fake, srv := newFakeAnthropic(t)
	fake.revoke = func(w http.ResponseWriter) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"invalid_client"}`))
	}
	b, _ := testBilling(t, srv.URL)
	app, err := tests.NewTestApp("../../../test_pb_data")
	require.NoError(t, err)
	defer app.Cleanup()
	orgID := linkedOrg(t, app)

	var oauthErr *OAuthError
	require.ErrorAs(t, b.Unlink(context.Background(), app, orgID), &oauthErr)
	linked, err := b.Linked(app, orgID)
	require.NoError(t, err)
	assert.True(t, linked)
}
