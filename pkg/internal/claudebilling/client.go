// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package claudebilling

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

const (
	// AnthropicVersion is the API version Credimi sends.
	AnthropicVersion = "2026-10-21"

	clientAssertionType  = "urn:ietf:params:oauth:client-assertion-type:jwt-bearer"
	assertionTTL         = 5 * time.Minute
	requestTimeout       = 30 * time.Second
	errorBodyLimit       = 512
	controlResponseLimit = 1 << 20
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

// Tokens are the credentials of a connection, as Anthropic issued them.
type Tokens struct {
	ConnectionID string
	AccessToken  string
	RefreshToken string
	Expires      time.Time
}

// Client calls Anthropic for Credimi's OAuth app. It never retries: a
// refresh token is single use, and every error goes back to the caller.
type Client struct {
	cfg  Config
	http *http.Client
}

func newClient(cfg Config) *Client {
	return &Client{
		cfg: cfg,
		http: &http.Client{
			Transport: otelhttp.NewTransport(http.DefaultTransport),
			Timeout:   requestTimeout,
		},
	}
}

// assertion returns a fresh client assertion. Anthropic rejects a reused
// jti, so every call mints a new one.
func (c *Client) assertion(now time.Time) (string, error) {
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generate jti: %w", err)
	}
	signed, err := c.cfg.signer.SignClaims(jwt.MapClaims{
		"iss": c.cfg.Issuer,
		"sub": c.cfg.Subject,
		"aud": c.cfg.AssertionAudience,
		"iat": now.Unix(),
		"exp": now.Add(assertionTTL).Unix(),
		"jti": base64.RawURLEncoding.EncodeToString(raw),
	})
	if err != nil {
		return "", fmt.Errorf("sign assertion: %w", err)
	}
	return signed, nil
}

// statusError is a non-success answer from Anthropic.
func statusError(op string, resp *http.Response) error {
	body, _ := io.ReadAll(io.LimitReader(resp.Body, errorBodyLimit))
	return fmt.Errorf("%s: status %d: %s", op, resp.StatusCode, bytes.TrimSpace(body))
}

// oauthStatusError reads an OAuth error body into *OAuthError, else falls
// back to the body text.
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

// call sends req and decodes a JSON answer with status want (any 2xx when
// want is 0) into out. When oauth is true, an error answer is decoded as
// *OAuthError when possible.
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
	data, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("encode request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	return req, nil
}

// oauthRequest builds a request to the authorization server at path with
// fields, adding the client id and a fresh client assertion.
func (c *Client) oauthRequest(
	ctx context.Context,
	path string,
	fields map[string]string,
) (*http.Request, error) {
	assertion, err := c.assertion(time.Now())
	if err != nil {
		return nil, err
	}
	fields["client_id"] = c.cfg.ClientID
	fields["client_assertion_type"] = clientAssertionType
	fields["client_assertion"] = assertion
	return jsonRequest(ctx, http.MethodPost, c.cfg.AuthURL+path, fields)
}

// CreateUserProfile creates the user profile that represents a Credimi
// organization and returns its id. It is not idempotent: callers serialize it.
func (c *Client) CreateUserProfile(ctx context.Context, name, referenceID string) (string, error) {
	req, err := jsonRequest(ctx, http.MethodPost, c.cfg.APIURL+"/v1/user_profiles", map[string]any{
		"name":                  name,
		"external_user_details": map[string]string{"reference_id": referenceID},
	})
	if err != nil {
		return "", fmt.Errorf("create user profile: %w", err)
	}
	req.Header.Set("X-Api-Key", c.cfg.APIKey)
	req.Header.Set("Anthropic-Version", AnthropicVersion)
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

// PushAuthorization pushes the authorization request linking profileID,
// answered at redirectURI, and returns its request_uri.
func (c *Client) PushAuthorization(
	ctx context.Context,
	redirectURI, profileID, state, challenge string,
) (string, error) {
	req, err := c.oauthRequest(ctx, "/v1/oauth/par", map[string]string{
		"response_type":          "code",
		"redirect_uri":           redirectURI,
		"scope":                  "billing:attribution offline_access",
		"connection_type":        "organization_shared",
		"connection_auth_target": "platform",
		"user_profile_id":        profileID,
		"state":                  state,
		"code_challenge":         challenge,
		"code_challenge_method":  "S256",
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

type tokenAnswer struct {
	ConnectionID string `json:"connection_id"`
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int64  `json:"expires_in"`
}

// token sends a token request and checks that both tokens came back.
func (c *Client) token(ctx context.Context, op string, fields map[string]string) (Tokens, error) {
	sent := time.Now()
	req, err := c.oauthRequest(ctx, "/v1/oauth/token", fields)
	if err != nil {
		return Tokens{}, fmt.Errorf("%s: %w", op, err)
	}
	var out tokenAnswer
	if err := c.call(req, op, 0, true, &out); err != nil {
		return Tokens{}, err
	}
	if out.AccessToken == "" || out.RefreshToken == "" {
		return Tokens{}, fmt.Errorf("%s: missing access_token or refresh_token", op)
	}
	return Tokens{
		ConnectionID: out.ConnectionID,
		AccessToken:  out.AccessToken,
		RefreshToken: out.RefreshToken,
		Expires:      sent.Add(time.Duration(out.ExpiresIn) * time.Second),
	}, nil
}

// ExchangeCode completes a link whose authorization request named
// redirectURI. OAuth errors are *OAuthError.
func (c *Client) ExchangeCode(
	ctx context.Context,
	code, verifier, redirectURI string,
) (Tokens, error) {
	toks, err := c.token(ctx, "exchange code", map[string]string{
		"grant_type":    "authorization_code",
		"code":          code,
		"code_verifier": verifier,
		"redirect_uri":  redirectURI,
	})
	if err != nil {
		return Tokens{}, err
	}
	if toks.ConnectionID == "" {
		return Tokens{}, errors.New("exchange code: empty connection_id")
	}
	return toks, nil
}

// Refresh spends refreshToken, which is single use, for new tokens. OAuth
// errors are *OAuthError.
func (c *Client) Refresh(ctx context.Context, refreshToken string) (Tokens, error) {
	return c.token(ctx, "refresh token", map[string]string{
		"grant_type":    "refresh_token",
		"refresh_token": refreshToken,
	})
}

// Revoke ends connectionID.
func (c *Client) Revoke(ctx context.Context, connectionID string) error {
	req, err := c.oauthRequest(ctx, "/v1/oauth/revoke", map[string]string{
		"connection_id": connectionID,
	})
	if err != nil {
		return fmt.Errorf("revoke: %w", err)
	}
	return c.call(req, "revoke", 0, true, nil)
}

// JWKS returns the public keys of the client assertions, which are uploaded
// in the Claude Console.
func (c *Client) JWKS() ([]byte, error) {
	return c.cfg.signer.JWKS()
}
