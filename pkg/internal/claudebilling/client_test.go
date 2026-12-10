// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package claudebilling

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeAnthropic serves the token endpoint and routes everything else to handler.
type fakeAnthropic struct {
	server     *httptest.Server
	tokenCalls atomic.Int32
	expiresIn  int
	tokenBody  map[string]string
}

func newFakeAnthropic(t *testing.T, handler http.HandlerFunc) (*fakeAnthropic, *Client) {
	t.Helper()
	f := &fakeAnthropic{expiresIn: 3600}
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/api/v1/oauth/token" {
			n := f.tokenCalls.Add(1)
			assert.NoError(t, json.NewDecoder(r.Body).Decode(&f.tokenBody))
			writeJSON(w, http.StatusOK, map[string]any{
				"access_token": fmt.Sprintf("sa-token-%d", n),
				"expires_in":   f.expiresIn,
			})
			return
		}
		handler(w, r)
	}))
	t.Cleanup(f.server.Close)
	cfg, err := NewTestConfig(f.server.URL+"/api", f.server.URL+"/auth")
	require.NoError(t, err)
	return f, New(cfg)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func decodeBody(t *testing.T, r *http.Request) map[string]string {
	t.Helper()
	var body map[string]string
	assert.NoError(t, json.NewDecoder(r.Body).Decode(&body))
	return body
}

// verifyAssertion checks token against cfg's JWKS and returns its claims.
func verifyAssertion(t *testing.T, cfg Config, token string) jwt.MapClaims {
	t.Helper()
	raw, err := cfg.signer.JWKS()
	require.NoError(t, err)
	var set struct {
		Keys []struct {
			Kid string `json:"kid"`
			X   string `json:"x"`
			Y   string `json:"y"`
		} `json:"keys"`
	}
	require.NoError(t, json.Unmarshal(raw, &set))
	require.Len(t, set.Keys, 1)
	x, err := base64.RawURLEncoding.DecodeString(set.Keys[0].X)
	require.NoError(t, err)
	y, err := base64.RawURLEncoding.DecodeString(set.Keys[0].Y)
	require.NoError(t, err)
	pub := &ecdsa.PublicKey{
		Curve: elliptic.P256(),
		X:     new(big.Int).SetBytes(x),
		Y:     new(big.Int).SetBytes(y),
	}
	claims := jwt.MapClaims{}
	parsed, err := jwt.ParseWithClaims(token, claims, func(tok *jwt.Token) (any, error) {
		assert.Equal(t, set.Keys[0].Kid, tok.Header["kid"])
		return pub, nil
	}, jwt.WithValidMethods([]string{"ES256"}))
	require.NoError(t, err)
	require.True(t, parsed.Valid)
	return claims
}

func TestAssertion(t *testing.T) {
	cfg, err := NewTestConfig("http://api.test", "http://auth.test")
	require.NoError(t, err)
	now := time.Now()
	first, err := cfg.assertion(cfg.AssertionAudience, now)
	require.NoError(t, err)
	second, err := cfg.assertion(cfg.AssertionAudience, now)
	require.NoError(t, err)

	claims := verifyAssertion(t, cfg, first)
	assert.Equal(t, cfg.Issuer, claims["iss"])
	assert.Equal(t, cfg.Subject, claims["sub"])
	assert.Equal(t, cfg.AssertionAudience, claims["aud"], "aud is a string, not an array")
	assert.InDelta(t, 300, claims["exp"].(float64)-claims["iat"].(float64), 0)
	assert.NotEqual(t, claims["jti"], verifyAssertion(t, cfg, second)["jti"])
}

func TestServiceAccountTokenExchangeAndCache(t *testing.T) {
	var auths []string
	f, client := newFakeAnthropic(t, func(w http.ResponseWriter, r *http.Request) {
		auths = append(auths, r.Header.Get("Authorization"))
		writeJSON(
			w,
			http.StatusOK,
			map[string]any{"connection_status": map[string]string{"type": "connected"}},
		)
	})
	ctx := context.Background()
	for range 2 {
		_, err := client.LinkStatus(ctx, "uprof_1")
		require.NoError(t, err)
	}
	assert.Equal(t, int32(1), f.tokenCalls.Load(), "the token is reused until 120s before expiry")
	assert.Equal(t, []string{"Bearer sa-token-1", "Bearer sa-token-1"}, auths)
	assert.Equal(t, jwtBearerGrant, f.tokenBody["grant_type"])
	assert.Equal(t, "test-federation-rule", f.tokenBody["federation_rule_id"])
	assert.Equal(t, "test-organization", f.tokenBody["organization_id"])
	assert.Equal(t, "test-service-account", f.tokenBody["service_account_id"])
	assert.Equal(t, "test-workspace", f.tokenBody["workspace_id"])
	claims := verifyAssertion(t, client.cfg, f.tokenBody["assertion"])
	assert.Equal(t, client.cfg.FederationAudience, claims["aud"])

	f.expiresIn = 120
	client.saToken = ""
	for range 2 {
		_, err := client.LinkStatus(ctx, "uprof_1")
		require.NoError(t, err)
	}
	assert.Equal(t, int32(3), f.tokenCalls.Load(), "a token within 120s of expiry is refreshed")
}

func TestServiceAccountTokenError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "nope", http.StatusUnauthorized)
	}))
	defer server.Close()
	cfg, err := NewTestConfig(server.URL, server.URL)
	require.NoError(t, err)
	_, err = New(cfg).CreateUserProfile(context.Background(), "Org", "org1")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "status 401")
	assert.Contains(t, err.Error(), "nope")
}

// newSlowTokenClient returns a client whose token endpoint answers after
// 100 ms, and the count of token requests it received.
func newSlowTokenClient(t *testing.T) (*Client, *atomic.Int32) {
	t.Helper()
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n := calls.Add(1)
		time.Sleep(100 * time.Millisecond)
		writeJSON(w, http.StatusOK, map[string]any{
			"access_token": fmt.Sprintf("sa-token-%d", n),
			"expires_in":   3600,
		})
	}))
	t.Cleanup(server.Close)
	cfg, err := NewTestConfig(server.URL, server.URL)
	require.NoError(t, err)
	return New(cfg), &calls
}

func TestServiceAccountTokenConcurrentCallersShareOneExchange(t *testing.T) {
	client, calls := newSlowTokenClient(t)
	tokens := make([]string, 10)
	errs := make([]error, 10)
	var wg sync.WaitGroup
	for i := range tokens {
		wg.Go(func() {
			tokens[i], errs[i] = client.serviceAccountToken(context.Background())
		})
	}
	wg.Wait()
	for i := range tokens {
		require.NoError(t, errs[i])
		assert.Equal(t, "sa-token-1", tokens[i])
	}
	assert.Equal(t, int32(1), calls.Load())
}

func TestServiceAccountTokenCancelledCallerDoesNotStopExchange(t *testing.T) {
	client, calls := newSlowTokenClient(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := client.serviceAccountToken(ctx)
	require.ErrorIs(t, err, context.Canceled)

	token, err := client.serviceAccountToken(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "sa-token-1", token)
	assert.Equal(
		t,
		int32(1),
		calls.Load(),
		"the cancelled caller's exchange completed and was shared",
	)
}

func TestCreateUserProfile(t *testing.T) {
	_, client := newFakeAnthropic(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/api/v1/user_profiles", r.URL.Path)
		assert.Equal(t, AnthropicVersion, r.Header.Get("Anthropic-Version"))
		var body struct {
			Name    string `json:"name"`
			Details struct {
				ReferenceID string `json:"reference_id"`
			} `json:"external_user_details"`
		}
		assert.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		assert.Equal(t, "Acme", body.Name)
		assert.Equal(t, "org1", body.Details.ReferenceID)
		writeJSON(w, http.StatusCreated, map[string]string{"id": "uprof_abc"})
	})
	id, err := client.CreateUserProfile(context.Background(), "Acme", "org1")
	require.NoError(t, err)
	assert.Equal(t, "uprof_abc", id)
}

func TestPushAuthorization(t *testing.T) {
	var body map[string]string
	f, client := newFakeAnthropic(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/auth/v1/oauth/par", r.URL.Path)
		assert.Empty(t, r.Header.Get("Authorization"), "no Basic or Bearer auth")
		body = decodeBody(t, r)
		writeJSON(w, http.StatusCreated, map[string]string{"request_uri": "urn:par:1"})
	})
	uri, err := client.PushAuthorization(
		context.Background(),
		testRedirectURI,
		"uprof_1",
		"state1",
		"challenge1",
	)
	require.NoError(t, err)
	assert.Equal(t, "urn:par:1", uri)
	assert.Equal(t, "billing:attribution", body["scope"])
	assert.Equal(t, "S256", body["code_challenge_method"])
	assert.Equal(t, "challenge1", body["code_challenge"])
	assert.Equal(t, "uprof_1", body["user_profile_id"])
	assert.Equal(t, "state1", body["state"])
	assert.Equal(t, "code", body["response_type"])
	assert.Equal(t, "organization_shared", body["connection_type"])
	assert.Equal(t, "platform", body["connection_auth_target"])
	assert.Equal(t, testRedirectURI, body["redirect_uri"])
	assert.Equal(t, clientAssertionType, body["client_assertion_type"])
	claims := verifyAssertion(t, client.cfg, body["client_assertion"])
	assert.Equal(t, client.cfg.AssertionAudience, claims["aud"])
	assert.Zero(t, f.tokenCalls.Load())

	authorize, err := url.Parse(client.AuthorizeURL(uri))
	require.NoError(t, err)
	assert.Equal(t, "/auth/oauth/authorize", authorize.Path)
	assert.Equal(t, "urn:par:1", authorize.Query().Get("request_uri"))
	assert.Equal(t, client.cfg.ClientID, authorize.Query().Get("client_id"))
}

func TestPushAuthorizationRateLimitedIsNotRetried(t *testing.T) {
	var calls atomic.Int32
	_, client := newFakeAnthropic(t, func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		http.Error(w, "slow down", http.StatusTooManyRequests)
	})
	_, err := client.PushAuthorization(context.Background(), testRedirectURI, "uprof_1", "s", "c")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "status 429")
	assert.Equal(t, int32(1), calls.Load())
}

const testRedirectURI = "https://credimi.test/api/claude-billing/callback"

func TestRedirectURIJoinsTheApplicationURL(t *testing.T) {
	assert.Equal(t, testRedirectURI, RedirectURI("https://credimi.test/"))
	assert.Equal(t, testRedirectURI, RedirectURI("https://credimi.test"))
}

func TestExchangeCode(t *testing.T) {
	tests := []struct {
		name     string
		status   int
		answer   map[string]string
		wantID   string
		wantCode string
	}{
		{
			name:   "connected",
			status: http.StatusOK,
			answer: map[string]string{"access_token": "discarded", "connection_id": "conn_1"},
			wantID: "conn_1",
		},
		{
			name:   "already linked",
			status: http.StatusBadRequest,
			answer: map[string]string{
				"error":             "user_profile_already_linked",
				"error_description": "linked",
			},
			wantCode: "user_profile_already_linked",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var body map[string]string
			_, client := newFakeAnthropic(t, func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, "/auth/v1/oauth/token", r.URL.Path)
				body = decodeBody(t, r)
				writeJSON(w, tc.status, tc.answer)
			})
			id, err := client.ExchangeCode(
				context.Background(),
				"code1",
				"verifier1",
				testRedirectURI,
			)
			assert.Equal(t, "authorization_code", body["grant_type"])
			assert.Equal(t, "code1", body["code"])
			assert.Equal(t, "verifier1", body["code_verifier"])
			assert.Equal(t, client.cfg.ClientID, body["client_id"])
			assert.Equal(t, testRedirectURI, body["redirect_uri"])
			if tc.wantCode != "" {
				var oe *OAuthError
				require.True(t, errors.As(err, &oe), "error %v", err)
				assert.Equal(t, tc.wantCode, oe.Code)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.wantID, id)
		})
	}
}

func TestLinkStatus(t *testing.T) {
	tests := []struct {
		name   string
		answer string
		want   LinkState
	}{
		{
			name:   "connected",
			answer: `{"connection_status":{"type":"connected"}}`,
			want:   LinkConnected,
		},
		{
			name:   "disconnected",
			answer: `{"connection_status":{"type":"disconnected"}}`,
			want:   LinkDisconnected,
		},
		{
			name:   "not connected",
			answer: `{"connection_status":{"type":"not_connected"}}`,
			want:   LinkNotConnected,
		},
		{name: "null", answer: `{"connection_status":null}`, want: LinkUnknown},
		{
			name:   "unrecognized",
			answer: `{"connection_status":{"type":"paused"}}`,
			want:   LinkUnknown,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, client := newFakeAnthropic(t, func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, "/api/v1/user_profiles/uprof_1", r.URL.Path)
				assert.Equal(t, testClientID, r.URL.Query().Get("oauth_app_id"))
				assert.Equal(t, profilesSearchBeta, r.Header.Get("Anthropic-Beta"))
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, tc.answer)
			})
			got, err := client.LinkStatus(context.Background(), "uprof_1")
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

const testClientID = "test-client"

func TestUnlink(t *testing.T) {
	var body map[string]string
	_, client := newFakeAnthropic(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/auth/v1/oauth/revoke", r.URL.Path)
		body = decodeBody(t, r)
		writeJSON(w, http.StatusOK, map[string]any{"revoked_connection_ids": []string{}})
	})
	require.NoError(t, client.Unlink(context.Background(), "uprof_1"))
	assert.Equal(t, "uprof_1", body["user_profile_id"])
	assert.Equal(t, testClientID, body["client_id"])
	assert.NotEmpty(t, body["client_assertion"])
}

func TestUnlinkConnection(t *testing.T) {
	var body map[string]string
	_, client := newFakeAnthropic(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, "/auth/v1/oauth/revoke", r.URL.Path)
		body = decodeBody(t, r)
		writeJSON(w, http.StatusOK, map[string]any{"revoked_connection_ids": []string{"ocon_1"}})
	})
	require.NoError(t, client.UnlinkConnection(context.Background(), "ocon_1"))
	assert.Equal(t, "ocon_1", body["connection_id"])
	assert.NotContains(t, body, "user_profile_id")
	assert.Equal(t, testClientID, body["client_id"])
	assert.Equal(t, clientAssertionType, body["client_assertion_type"])
	assert.NotEmpty(t, body["client_assertion"])
}

func TestForwardMessagesHeaders(t *testing.T) {
	var got http.Header
	var gotBody string
	_, client := newFakeAnthropic(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/api/v1/messages", r.URL.Path)
		got = r.Header.Clone()
		raw, _ := io.ReadAll(r.Body)
		gotBody = string(raw)
		writeJSON(w, http.StatusOK, map[string]string{"id": "msg_1"})
	})
	in := http.Header{}
	in.Set("X-Api-Key", "runner-key")
	in.Set("Authorization", "Bearer runner")
	in.Set("Credimi-Api-Key", "credimi-key")
	in.Set("Anthropic-Version", "2023-06-01")
	in.Add("Anthropic-Beta", "a, "+BillingBeta)
	in.Add("Anthropic-Beta", "b,a")
	resp, err := client.ForwardMessages(
		context.Background(),
		"uprof_1",
		in,
		[]byte(`{"x":1}`),
	)
	require.NoError(t, err)
	defer resp.Body.Close()
	assert.Equal(t, http.StatusOK, resp.StatusCode)

	assert.Equal(t, `{"x":1}`, gotBody)
	assert.Equal(t, "Bearer sa-token-1", got.Get("Authorization"))
	assert.Empty(t, got.Get("X-Api-Key"))
	assert.Empty(t, got.Get("Credimi-Api-Key"))
	assert.Equal(t, "application/json", got.Get("Content-Type"))
	assert.Equal(t, "2023-06-01", got.Get("Anthropic-Version"))
	assert.Equal(t, "a,"+BillingBeta+",b", got.Get("Anthropic-Beta"))
	assert.Equal(t, "uprof_1", got.Get("Anthropic-User-Profile-Id"))

	resp, err = client.ForwardMessages(
		context.Background(),
		"uprof_1",
		http.Header{},
		nil,
	)
	require.NoError(t, err)
	resp.Body.Close()
	assert.Equal(t, AnthropicVersion, got.Get("Anthropic-Version"))
	assert.Equal(t, BillingBeta, got.Get("Anthropic-Beta"))
}

func TestForwardModels(t *testing.T) {
	_, client := newFakeAnthropic(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/api/v1/models/claude-opus-5", r.URL.Path)
		assert.Equal(t, "Bearer sa-token-1", r.Header.Get("Authorization"))
		assert.Equal(t, AnthropicVersion, r.Header.Get("Anthropic-Version"))
		writeJSON(w, http.StatusNotFound, map[string]string{"type": "error"})
	})
	resp, err := client.ForwardModels(context.Background(), "/v1/models/claude-opus-5")
	require.NoError(t, err)
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())
	assert.Equal(t, http.StatusNotFound, resp.StatusCode)
	assert.Contains(t, string(body), "error")
}

func TestProfileUsage(t *testing.T) {
	var requests []url.Values
	_, client := newFakeAnthropic(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/api/v1/organizations/analytics/usage", r.URL.Path)
		assert.Equal(t, "test-analytics-key", r.Header.Get("X-Api-Key"))
		assert.Equal(t, analyticsBeta, r.Header.Get("Anthropic-Beta"))
		assert.Empty(t, r.Header.Get("Authorization"))
		q := r.URL.Query()
		requests = append(requests, q)
		ids := q["user_profile_ids[]"]
		answer := map[string]any{"has_more": false}
		switch {
		case q.Get("page") == "" && len(ids) == 100:
			answer = map[string]any{
				"data": []map[string]any{
					{
						"group": map[string]string{"user_profile_id": ids[0]},
						"usage": map[string]int64{"total_tokens": 10},
					},
				},
				"has_more":  true,
				"next_page": "p2",
			}
		case q.Get("page") == "p2":
			answer["data"] = []map[string]any{
				{
					"group": map[string]string{"user_profile_id": ids[0]},
					"usage": map[string]int64{"total_tokens": 5},
				},
			}
		default:
			answer["data"] = []map[string]any{
				{
					"group": map[string]string{"user_profile_id": ids[0]},
					"usage": map[string]int64{"total_tokens": 7},
				},
			}
		}
		writeJSON(w, http.StatusOK, answer)
	})
	ids := make([]string, 101)
	for i := range ids {
		ids[i] = fmt.Sprintf("uprof_%03d", i)
	}
	from := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	got, err := client.ProfileUsage(context.Background(), ids, from, from.AddDate(0, 0, 1))
	require.NoError(t, err)
	assert.Equal(t, map[string]int64{"uprof_000": 15, "uprof_100": 7}, got)
	require.Len(t, requests, 3)
	assert.Equal(t, "2026-12-02T00:00:00Z", requests[0].Get("starting_at"))
	assert.Equal(t, "2026-12-03T00:00:00Z", requests[0].Get("ending_at"))
	assert.Equal(t, []string{"user_profile_id"}, requests[0]["group_by[]"])
	assert.Equal(t, "1000", requests[0].Get("limit"))
	assert.Equal(t, []string{"uprof_100"}, requests[2]["user_profile_ids[]"])
}

func TestMergeBetas(t *testing.T) {
	assert.Equal(t, "x", mergeBetas(nil, "x"))
	assert.Equal(t, "a,b,x", mergeBetas([]string{" a ,b", "", "x"}, "x"))
}
