// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package claudebilling

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"golang.org/x/sync/singleflight"
)

const (
	// AnthropicVersion is the API version Credimi sends when the caller sent none.
	AnthropicVersion = "2026-10-21"
	// BillingBeta enables user-profile billing on forwarded model calls.
	BillingBeta = "user-profiles-billing-2026-10-01"

	profilesSearchBeta = "user-profiles-search-2026-08-30"
	analyticsBeta      = "analytics-usage-cost-2026-08-24"

	jwtBearerGrant          = "urn:ietf:params:oauth:grant-type:jwt-bearer"
	clientAssertionType     = "urn:ietf:params:oauth:client-assertion-type:jwt-bearer"
	tokenRefreshBefore      = 120 * time.Second
	requestTimeout          = 30 * time.Second
	usageTimeout            = 2 * time.Minute
	errorBodyLimit          = 512
	controlResponseLimit    = 1 << 20
	usageProfilesPerRequest = 100
	usagePageLimit          = 1000
)

// LinkState is the state of a profile's connection to Credimi's OAuth app.
type LinkState string

const (
	LinkConnected    LinkState = "connected"
	LinkDisconnected LinkState = "disconnected"
	LinkNotConnected LinkState = "not_connected"
	LinkUnknown      LinkState = "unknown"
)

// OAuthError is an OAuth error answered by Anthropic's authorization server.
type OAuthError struct {
	Code        string
	Description string
}

func (e *OAuthError) Error() string {
	if e.Description == "" {
		return "anthropic oauth error " + e.Code
	}
	return "anthropic oauth error " + e.Code + ": " + e.Description
}

// Client calls Anthropic as Credimi's operator service account. It never
// retries: a 429 or 5xx is returned to the caller as an error.
type Client struct {
	cfg         Config
	http        *http.Client
	tokenFlight singleflight.Group
	mu          sync.Mutex
	saToken     string
	saExpires   time.Time
}

// New returns a client for cfg.
func New(cfg Config) *Client {
	return &Client{
		cfg:  cfg,
		http: &http.Client{Transport: otelhttp.NewTransport(http.DefaultTransport)},
	}
}

// statusError is a non-success answer from Anthropic.
func statusError(op string, resp *http.Response) error {
	body, _ := io.ReadAll(io.LimitReader(resp.Body, errorBodyLimit))
	return fmt.Errorf("%s: status %d: %s", op, resp.StatusCode, bytes.TrimSpace(body))
}

// oauthStatusError reads an OAuth error body into *OAuthError, else falls
// back to statusError.
func oauthStatusError(op string, resp *http.Response) error {
	body, _ := io.ReadAll(io.LimitReader(resp.Body, controlResponseLimit))
	var oe struct {
		Error            string `json:"error"`
		ErrorDescription string `json:"error_description"`
	}
	if json.Unmarshal(body, &oe) == nil && oe.Error != "" {
		return fmt.Errorf("%s: status %d: %w", op, resp.StatusCode, &OAuthError{
			Code:        oe.Error,
			Description: oe.ErrorDescription,
		})
	}
	if len(body) > errorBodyLimit {
		body = body[:errorBodyLimit]
	}
	return fmt.Errorf("%s: status %d: %s", op, resp.StatusCode, bytes.TrimSpace(body))
}

// call sends req and decodes a JSON answer with status want into out. When
// oauth is true, an error answer is decoded as *OAuthError when possible.
func (c *Client) call(req *http.Request, op string, want int, oauth bool, out any) error {
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	defer resp.Body.Close()
	ok := resp.StatusCode == want || (want == 0 && resp.StatusCode/100 == 2)
	if !ok {
		if oauth {
			return oauthStatusError(op, resp)
		}
		return statusError(op, resp)
	}
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, controlResponseLimit)).
		Decode(out); err != nil {
		return fmt.Errorf("%s: decode answer: %w", op, err)
	}
	return nil
}

func jsonRequest(ctx context.Context, method, target string, body any) (*http.Request, error) {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("encode request: %w", err)
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, reader)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return req, nil
}

// serviceAccountToken returns the operator service account's access token,
// exchanging a fresh federation assertion when the cached one is about to
// expire. Concurrent callers share one exchange; each returns when its own
// ctx ends.
func (c *Client) serviceAccountToken(ctx context.Context) (string, error) {
	c.mu.Lock()
	if c.saToken != "" && time.Now().Before(c.saExpires) {
		token := c.saToken
		c.mu.Unlock()
		return token, nil
	}
	c.mu.Unlock()
	ch := c.tokenFlight.DoChan("service-account", c.exchangeServiceAccountToken)
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case res := <-ch:
		if res.Err != nil {
			return "", res.Err
		}
		return res.Val.(string), nil
	}
}

// exchangeServiceAccountToken exchanges a federation assertion for a service
// account token and caches it. It runs on its own context so that one caller
// giving up does not fail the others waiting on it. A token cached by an
// exchange that finished since the caller looked is returned as is.
func (c *Client) exchangeServiceAccountToken() (any, error) {
	now := time.Now()
	c.mu.Lock()
	if c.saToken != "" && now.Before(c.saExpires) {
		token := c.saToken
		c.mu.Unlock()
		return token, nil
	}
	c.mu.Unlock()
	assertion, err := c.cfg.assertion(c.cfg.FederationAudience, now)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), requestTimeout)
	defer cancel()
	req, err := jsonRequest(ctx, http.MethodPost, c.cfg.APIURL+"/v1/oauth/token", map[string]string{
		"grant_type":         jwtBearerGrant,
		"assertion":          assertion,
		"federation_rule_id": c.cfg.FederationRuleID,
		"organization_id":    c.cfg.OrganizationID,
		"service_account_id": c.cfg.ServiceAccountID,
		"workspace_id":       c.cfg.WorkspaceID,
	})
	if err != nil {
		return "", err
	}
	var out struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int64  `json:"expires_in"`
	}
	if err := c.call(req, "service account token", http.StatusOK, false, &out); err != nil {
		return "", err
	}
	if out.AccessToken == "" {
		return "", errors.New("service account token: empty access_token")
	}
	c.mu.Lock()
	c.saToken = out.AccessToken
	c.saExpires = now.Add(time.Duration(out.ExpiresIn)*time.Second - tokenRefreshBefore)
	c.mu.Unlock()
	return out.AccessToken, nil
}

// apiRequest builds a request to the API authenticated as the service account.
func (c *Client) apiRequest(
	ctx context.Context,
	method, target string,
	body any,
) (*http.Request, error) {
	token, err := c.serviceAccountToken(ctx)
	if err != nil {
		return nil, err
	}
	req, err := jsonRequest(ctx, method, target, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Anthropic-Version", AnthropicVersion)
	return req, nil
}

// CreateUserProfile creates the user profile that represents a Credimi
// organization and returns its id. It is not idempotent: callers serialize it.
func (c *Client) CreateUserProfile(ctx context.Context, name, referenceID string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	req, err := c.apiRequest(ctx, http.MethodPost, c.cfg.APIURL+"/v1/user_profiles", map[string]any{
		"name":                  name,
		"external_user_details": map[string]string{"reference_id": referenceID},
	})
	if err != nil {
		return "", fmt.Errorf("create user profile: %w", err)
	}
	var out struct {
		ID string `json:"id"`
	}
	if err := c.call(req, "create user profile", 0, false, &out); err != nil {
		return "", err
	}
	if out.ID == "" {
		return "", errors.New("create user profile: empty id")
	}
	return out.ID, nil
}

// CallbackPath is the path of Credimi's link callback, the redirect URI
// registered in the Claude Console under Credimi's Application URL.
const CallbackPath = "/api/claude-billing/callback"

// RedirectURI returns the link callback of the Credimi served at appURL.
func RedirectURI(appURL string) string {
	return strings.TrimRight(appURL, "/") + CallbackPath
}

// PushAuthorization pushes the authorization request linking profileID,
// answered at redirectURI, and returns its request_uri.
func (c *Client) PushAuthorization(
	ctx context.Context,
	redirectURI, profileID, state, challenge string,
) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	assertion, err := c.cfg.assertion(c.cfg.AssertionAudience, time.Now())
	if err != nil {
		return "", fmt.Errorf("push authorization: %w", err)
	}
	req, err := jsonRequest(ctx, http.MethodPost, c.cfg.AuthURL+"/v1/oauth/par", map[string]string{
		"response_type":          "code",
		"client_id":              c.cfg.ClientID,
		"redirect_uri":           redirectURI,
		"scope":                  "billing:attribution",
		"connection_type":        "organization_shared",
		"connection_auth_target": "platform",
		"user_profile_id":        profileID,
		"state":                  state,
		"code_challenge":         challenge,
		"code_challenge_method":  "S256",
		"client_assertion_type":  clientAssertionType,
		"client_assertion":       assertion,
	})
	if err != nil {
		return "", fmt.Errorf("push authorization: %w", err)
	}
	var out struct {
		RequestURI string `json:"request_uri"`
	}
	if err := c.call(req, "push authorization", http.StatusCreated, true, &out); err != nil {
		return "", err
	}
	if out.RequestURI == "" {
		return "", errors.New("push authorization: empty request_uri")
	}
	return out.RequestURI, nil
}

// AuthorizeURL returns the page the owner approves the link on.
func (c *Client) AuthorizeURL(requestURI string) string {
	return c.cfg.AuthURL + "/oauth/authorize?client_id=" + url.QueryEscape(c.cfg.ClientID) +
		"&request_uri=" + url.QueryEscape(requestURI)
}

// ExchangeCode completes a link whose authorization request named
// redirectURI and returns its connection id. The access token Anthropic
// returns is discarded. OAuth errors are *OAuthError.
func (c *Client) ExchangeCode(
	ctx context.Context,
	code, verifier, redirectURI string,
) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	assertion, err := c.cfg.assertion(c.cfg.AssertionAudience, time.Now())
	if err != nil {
		return "", fmt.Errorf("exchange code: %w", err)
	}
	req, err := jsonRequest(
		ctx,
		http.MethodPost,
		c.cfg.AuthURL+"/v1/oauth/token",
		map[string]string{
			"grant_type":            "authorization_code",
			"code":                  code,
			"code_verifier":         verifier,
			"redirect_uri":          redirectURI,
			"client_id":             c.cfg.ClientID,
			"client_assertion_type": clientAssertionType,
			"client_assertion":      assertion,
		},
	)
	if err != nil {
		return "", fmt.Errorf("exchange code: %w", err)
	}
	var out struct {
		ConnectionID string `json:"connection_id"`
	}
	if err := c.call(req, "exchange code", 0, true, &out); err != nil {
		return "", err
	}
	if out.ConnectionID == "" {
		return "", errors.New("exchange code: empty connection_id")
	}
	return out.ConnectionID, nil
}

// LinkStatus returns the state of profileID's connection to Credimi's app.
// A missing or unrecognized state is LinkUnknown.
func (c *Client) LinkStatus(ctx context.Context, profileID string) (LinkState, error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	target := c.cfg.APIURL + "/v1/user_profiles/" + url.PathEscape(profileID) +
		"?oauth_app_id=" + url.QueryEscape(c.cfg.ClientID)
	req, err := c.apiRequest(ctx, http.MethodGet, target, nil)
	if err != nil {
		return LinkUnknown, fmt.Errorf("link status: %w", err)
	}
	req.Header.Set("Anthropic-Beta", profilesSearchBeta)
	var out struct {
		ConnectionStatus *struct {
			Type string `json:"type"`
		} `json:"connection_status"`
	}
	if err := c.call(req, "link status", 0, false, &out); err != nil {
		return LinkUnknown, err
	}
	if out.ConnectionStatus == nil {
		return LinkUnknown, nil
	}
	switch s := LinkState(out.ConnectionStatus.Type); s {
	case LinkConnected, LinkDisconnected, LinkNotConnected:
		return s, nil
	default:
		return LinkUnknown, nil
	}
}

// Unlink revokes every connection of profileID to Credimi's app. Revoking a
// profile with no connection succeeds.
func (c *Client) Unlink(ctx context.Context, profileID string) error {
	return c.revoke(ctx, "unlink", "user_profile_id", profileID)
}

// UnlinkConnection revokes connectionID only; a link made since keeps its
// own connection.
func (c *Client) UnlinkConnection(ctx context.Context, connectionID string) error {
	return c.revoke(ctx, "unlink connection", "connection_id", connectionID)
}

// revoke revokes the connections to Credimi's app selected by field: value.
func (c *Client) revoke(ctx context.Context, op, field, value string) error {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	assertion, err := c.cfg.assertion(c.cfg.AssertionAudience, time.Now())
	if err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	req, err := jsonRequest(
		ctx,
		http.MethodPost,
		c.cfg.AuthURL+"/v1/oauth/revoke",
		map[string]string{
			"client_id":             c.cfg.ClientID,
			"client_assertion_type": clientAssertionType,
			"client_assertion":      assertion,
			field:                   value,
		},
	)
	if err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	return c.call(req, op, 0, true, nil)
}

// ForwardMessages sends a Messages API call billed to profileID. Only the
// caller's anthropic-version and anthropic-beta headers are kept; the caller
// reads and closes the answer. The caller's context bounds the call.
func (c *Client) ForwardMessages(
	ctx context.Context,
	profileID string,
	header http.Header,
	body []byte,
) (*http.Response, error) {
	token, err := c.serviceAccountToken(ctx)
	if err != nil {
		return nil, fmt.Errorf("forward messages: %w", err)
	}
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		c.cfg.APIURL+"/v1/messages",
		bytes.NewReader(body),
	)
	if err != nil {
		return nil, fmt.Errorf("forward messages: build request: %w", err)
	}
	version := strings.TrimSpace(header.Get("Anthropic-Version"))
	if version == "" {
		version = AnthropicVersion
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Anthropic-Version", version)
	req.Header.Set("Anthropic-Beta", mergeBetas(header.Values("Anthropic-Beta"), BillingBeta))
	req.Header.Set("Anthropic-User-Profile-Id", profileID)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("forward messages: %w", err)
	}
	return resp, nil
}

// mergeBetas joins the comma-separated values with extra, without duplicates.
func mergeBetas(values []string, extra string) string {
	seen := map[string]bool{}
	var out []string
	for _, value := range append(values, extra) {
		for _, beta := range strings.Split(value, ",") {
			beta = strings.TrimSpace(beta)
			if beta == "" || seen[beta] {
				continue
			}
			seen[beta] = true
			out = append(out, beta)
		}
	}
	return strings.Join(out, ",")
}

// cancelBody cancels the request's context when the answer is closed.
type cancelBody struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (b cancelBody) Close() error {
	defer b.cancel()
	return b.ReadCloser.Close()
}

// ForwardModels sends a model lookup at path as the service account. The
// caller reads and closes the answer.
func (c *Client) ForwardModels(ctx context.Context, path string) (*http.Response, error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	req, err := c.apiRequest(ctx, http.MethodGet, c.cfg.APIURL+path, nil)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("forward models: %w", err)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("forward models: %w", err)
	}
	resp.Body = cancelBody{ReadCloser: resp.Body, cancel: cancel}
	return resp, nil
}

// ProfileUsage returns the tokens Anthropic reports for each of profileIDs
// in [from, to).
func (c *Client) ProfileUsage(
	ctx context.Context,
	profileIDs []string,
	from, to time.Time,
) (map[string]int64, error) {
	ctx, cancel := context.WithTimeout(ctx, usageTimeout)
	defer cancel()
	totals := make(map[string]int64, len(profileIDs))
	for start := 0; start < len(profileIDs); start += usageProfilesPerRequest {
		chunk := profileIDs[start:min(start+usageProfilesPerRequest, len(profileIDs))]
		if err := c.profileUsageChunk(ctx, chunk, from, to, totals); err != nil {
			return nil, err
		}
	}
	return totals, nil
}

func (c *Client) profileUsageChunk(
	ctx context.Context,
	profileIDs []string,
	from, to time.Time,
	totals map[string]int64,
) error {
	page := ""
	for {
		query := url.Values{}
		query.Set("starting_at", from.UTC().Format(time.RFC3339))
		query.Set("ending_at", to.UTC().Format(time.RFC3339))
		query.Add("group_by[]", "user_profile_id")
		for _, id := range profileIDs {
			query.Add("user_profile_ids[]", id)
		}
		query.Set("limit", strconv.Itoa(usagePageLimit))
		if page != "" {
			query.Set("page", page)
		}
		req, err := jsonRequest(
			ctx,
			http.MethodGet,
			c.cfg.APIURL+"/v1/organizations/analytics/usage?"+query.Encode(),
			nil,
		)
		if err != nil {
			return fmt.Errorf("profile usage: %w", err)
		}
		req.Header.Set("X-Api-Key", c.cfg.AnalyticsAPIKey)
		req.Header.Set("Anthropic-Version", AnthropicVersion)
		req.Header.Set("Anthropic-Beta", analyticsBeta)
		var out struct {
			Data []struct {
				Group struct {
					UserProfileID string `json:"user_profile_id"`
				} `json:"group"`
				Usage struct {
					TotalTokens int64 `json:"total_tokens"`
				} `json:"usage"`
			} `json:"data"`
			HasMore  bool   `json:"has_more"`
			NextPage string `json:"next_page"`
		}
		if err := c.call(req, "profile usage", 0, false, &out); err != nil {
			return err
		}
		for _, row := range out.Data {
			if row.Group.UserProfileID != "" {
				totals[row.Group.UserProfileID] += row.Usage.TotalTokens
			}
		}
		if !out.HasMore || out.NextPage == "" {
			return nil
		}
		page = out.NextPage
	}
}
