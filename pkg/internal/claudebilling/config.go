// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package claudebilling links a Credimi organization to its Claude
// organization through Anthropic's Linked billing OAuth flow, keeps the
// connection's refresh token and issues the short-lived customer access
// tokens that bill model calls to that Claude organization.
package claudebilling

import (
	"fmt"
	"os"
	"strings"

	"github.com/forkbombeu/credimi/pkg/internal/temporalauth"
)

// JWTKeyEnvVar holds the one base64-encoded PEM P-256 private key that signs
// Credimi's client assertions to Anthropic.
const JWTKeyEnvVar = "CREDIMI_CLAUDE_JWT_KEY"

// The defaults below are the values the identity provider was configured
// with in the Claude Console.
const (
	defaultIssuer  = "https://credimi.io/api/claude-billing"
	defaultSubject = "credimi:linked-billing"
	defaultAPIURL  = "https://api.anthropic.com"
	defaultAuthURL = "https://auth.claude.com"
)

// Config is Credimi's OAuth app in the Claude Console.
type Config struct {
	ClientID          string
	AssertionAudience string
	// APIKey is a Developer API key, used only to create user profiles.
	APIKey  string
	Issuer  string
	Subject string
	APIURL  string
	AuthURL string
	signer  *temporalauth.Signer
}

// LoadConfig reads the CREDIMI_CLAUDE_* variables. It returns false and no
// error when CREDIMI_CLAUDE_CLIENT_ID is empty: the feature is off.
func LoadConfig() (Config, bool, error) {
	cfg := Config{ClientID: env("CREDIMI_CLAUDE_CLIENT_ID")}
	if cfg.ClientID == "" {
		return Config{}, false, nil
	}
	var missing []string
	required := func(name string) string {
		v := env(name)
		if v == "" {
			missing = append(missing, name)
		}
		return v
	}
	cfg.AssertionAudience = required("CREDIMI_CLAUDE_ASSERTION_AUDIENCE")
	cfg.APIKey = required("CREDIMI_CLAUDE_API_KEY")
	key := required(JWTKeyEnvVar)
	if len(missing) > 0 {
		return Config{}, false, fmt.Errorf(
			"claude billing: missing %s",
			strings.Join(missing, ", "),
		)
	}
	if strings.Contains(key, ",") {
		return Config{}, false, fmt.Errorf("%s must hold exactly one key", JWTKeyEnvVar)
	}
	signer, err := temporalauth.ParseKeysNamed(JWTKeyEnvVar, key)
	if err != nil {
		return Config{}, false, fmt.Errorf("claude billing: %w", err)
	}
	cfg.signer = signer
	cfg.Issuer = envOr("CREDIMI_CLAUDE_ISSUER", defaultIssuer)
	cfg.Subject = envOr("CREDIMI_CLAUDE_SUBJECT", defaultSubject)
	cfg.APIURL = strings.TrimRight(envOr("CREDIMI_CLAUDE_API_URL", defaultAPIURL), "/")
	cfg.AuthURL = strings.TrimRight(envOr("CREDIMI_CLAUDE_AUTH_URL", defaultAuthURL), "/")
	return cfg, true, nil
}

func env(name string) string {
	return strings.TrimSpace(os.Getenv(name))
}

func envOr(name, fallback string) string {
	if v := env(name); v != "" {
		return v
	}
	return fallback
}
