// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package claudebilling talks to Anthropic for Claude linked billing: it links
// a Credimi organization's Claude organization to Credimi and forwards model
// calls billed to that organization.
package claudebilling

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/forkbombeu/credimi/pkg/internal/temporalauth"
)

// JWTKeyEnvVar holds the one base64-encoded PEM P-256 private key that signs
// Credimi's assertions to Anthropic.
const JWTKeyEnvVar = "CREDIMI_CLAUDE_JWT_KEY"

const (
	defaultIssuer   = "https://credimi.io/claude-billing"
	defaultSubject  = "credimi:linked-billing"
	defaultAPIURL   = "https://api.anthropic.com"
	defaultAuthURL  = "https://auth.claude.com"
	defaultIdleDays = 30
)

// Config is Credimi's linked-billing setup in the Claude Console.
type Config struct {
	ClientID           string
	OrganizationID     string
	ServiceAccountID   string
	FederationRuleID   string
	WorkspaceID        string
	Issuer             string
	Subject            string
	AssertionAudience  string
	FederationAudience string
	APIURL             string
	AuthURL            string
	AnalyticsAPIKey    string
	// IdleDays is the number of days without use after which a link is
	// removed; 0 disables auto-unlink.
	IdleDays int
	signer   *temporalauth.Signer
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
	cfg.OrganizationID = required("CREDIMI_CLAUDE_ORGANIZATION_ID")
	cfg.ServiceAccountID = required("CREDIMI_CLAUDE_SERVICE_ACCOUNT_ID")
	cfg.FederationRuleID = required("CREDIMI_CLAUDE_FEDERATION_RULE_ID")
	cfg.WorkspaceID = required("CREDIMI_CLAUDE_WORKSPACE_ID")
	cfg.AssertionAudience = required("CREDIMI_CLAUDE_ASSERTION_AUDIENCE")
	required(JWTKeyEnvVar)
	if len(missing) > 0 {
		return Config{}, false, fmt.Errorf(
			"claude billing: missing %s",
			strings.Join(missing, ", "),
		)
	}

	// A federation rule checks an audience only when the Console sets one;
	// without its own, the rule takes the app's audience.
	cfg.FederationAudience = envOr("CREDIMI_CLAUDE_FEDERATION_AUDIENCE", cfg.AssertionAudience)
	cfg.Issuer = envOr("CREDIMI_CLAUDE_ISSUER", defaultIssuer)
	cfg.Subject = envOr("CREDIMI_CLAUDE_SUBJECT", defaultSubject)
	cfg.APIURL = strings.TrimRight(envOr("CREDIMI_CLAUDE_API_URL", defaultAPIURL), "/")
	cfg.AuthURL = strings.TrimRight(envOr("CREDIMI_CLAUDE_AUTH_URL", defaultAuthURL), "/")
	cfg.AnalyticsAPIKey = env("CREDIMI_CLAUDE_ANALYTICS_API_KEY")

	cfg.IdleDays = defaultIdleDays
	if v := env("CREDIMI_CLAUDE_LINK_IDLE_DAYS"); v != "" {
		days, err := strconv.Atoi(v)
		if err != nil || days < 0 {
			return Config{}, false, fmt.Errorf(
				"claude billing: CREDIMI_CLAUDE_LINK_IDLE_DAYS must be a non-negative integer, got %q",
				v,
			)
		}
		cfg.IdleDays = days
	}

	signer, err := LoadSigner()
	if err != nil {
		return Config{}, false, fmt.Errorf("claude billing: %w", err)
	}
	cfg.signer = signer
	return cfg, true, nil
}

// LoadSigner reads the one assertion signing key of JWTKeyEnvVar.
func LoadSigner() (*temporalauth.Signer, error) {
	key := env(JWTKeyEnvVar)
	if strings.Contains(key, ",") {
		return nil, errors.New(JWTKeyEnvVar + " must hold exactly one key")
	}
	return temporalauth.ParseKeysNamed(JWTKeyEnvVar, key)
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

type defaultValue struct {
	cfg     Config
	enabled bool
	client  *Client
}

var loadDefault = sync.OnceValue(func() defaultValue {
	cfg, enabled, err := LoadConfig()
	if err != nil {
		slog.Error("claude billing disabled: invalid configuration", "error", err)
		return defaultValue{}
	}
	if !enabled {
		return defaultValue{}
	}
	return defaultValue{cfg: cfg, enabled: true, client: New(cfg)}
})

var defaultOverride atomic.Pointer[defaultValue]

func currentDefault() defaultValue {
	if o := defaultOverride.Load(); o != nil {
		return *o
	}
	return loadDefault()
}

// Default returns the configuration loaded once from the environment and
// whether the feature is on. An invalid configuration is logged once and
// turns the feature off.
func Default() (Config, bool) {
	d := currentDefault()
	return d.cfg, d.enabled
}

// DefaultClient returns the process-wide client of Default's configuration,
// which shares the service account token across callers, and whether the
// feature is on.
func DefaultClient() (*Client, bool) {
	d := currentDefault()
	return d.client, d.enabled
}
