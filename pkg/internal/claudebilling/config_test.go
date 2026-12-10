// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package claudebilling

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func encodedTestKey(t *testing.T) string {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	der, err := x509.MarshalPKCS8PrivateKey(priv)
	require.NoError(t, err)
	return base64.StdEncoding.EncodeToString(
		pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}),
	)
}

func setRequiredEnv(t *testing.T) {
	t.Helper()
	t.Setenv("CREDIMI_CLAUDE_CLIENT_ID", "client")
	t.Setenv("CREDIMI_CLAUDE_ORGANIZATION_ID", "org")
	t.Setenv("CREDIMI_CLAUDE_SERVICE_ACCOUNT_ID", "sa")
	t.Setenv("CREDIMI_CLAUDE_FEDERATION_RULE_ID", "rule")
	t.Setenv("CREDIMI_CLAUDE_WORKSPACE_ID", "ws")
	t.Setenv("CREDIMI_CLAUDE_ASSERTION_AUDIENCE", "assertion-aud")
	t.Setenv("CREDIMI_CLAUDE_FEDERATION_AUDIENCE", "federation-aud")
	t.Setenv("CREDIMI_CLAUDE_REDIRECT_URI", "https://credimi.test/api/claude-billing/callback")
	t.Setenv(JWTKeyEnvVar, encodedTestKey(t))
	for _, name := range []string{
		"CREDIMI_CLAUDE_ISSUER", "CREDIMI_CLAUDE_SUBJECT", "CREDIMI_CLAUDE_API_URL",
		"CREDIMI_CLAUDE_AUTH_URL", "CREDIMI_CLAUDE_ANALYTICS_API_KEY", "CREDIMI_CLAUDE_LINK_IDLE_DAYS",
	} {
		t.Setenv(name, "")
	}
}

func TestLoadConfigDisabledWithoutClientID(t *testing.T) {
	t.Setenv("CREDIMI_CLAUDE_CLIENT_ID", "")
	t.Setenv("CREDIMI_CLAUDE_ORGANIZATION_ID", "org")
	_, enabled, err := LoadConfig()
	require.NoError(t, err)
	assert.False(t, enabled)
}

func TestLoadConfigDefaults(t *testing.T) {
	setRequiredEnv(t)
	cfg, enabled, err := LoadConfig()
	require.NoError(t, err)
	require.True(t, enabled)
	assert.Equal(t, defaultIssuer, cfg.Issuer)
	assert.Equal(t, defaultSubject, cfg.Subject)
	assert.Equal(t, defaultAPIURL, cfg.APIURL)
	assert.Equal(t, defaultAuthURL, cfg.AuthURL)
	assert.Equal(t, 30, cfg.IdleDays)
	assert.Empty(t, cfg.AnalyticsAPIKey)
	jwks, err := cfg.signer.JWKS()
	require.NoError(t, err)
	assert.Contains(t, string(jwks), `"alg":"ES256"`)
}

func TestLoadConfigErrors(t *testing.T) {
	tests := []struct {
		name  string
		env   string
		value func(t *testing.T) string
		want  string
	}{
		{
			name: "missing workspace",
			env:  "CREDIMI_CLAUDE_WORKSPACE_ID",
			want: "missing CREDIMI_CLAUDE_WORKSPACE_ID",
		},
		{name: "missing key", env: JWTKeyEnvVar, want: "missing " + JWTKeyEnvVar},
		{
			name: "two keys",
			env:  JWTKeyEnvVar,
			value: func(t *testing.T) string {
				return encodedTestKey(t) + "," + encodedTestKey(t)
			},
			want: JWTKeyEnvVar + " must hold exactly one key",
		},
		{
			name:  "bad key",
			env:   JWTKeyEnvVar,
			value: func(*testing.T) string { return "%%%" },
			want:  JWTKeyEnvVar + " entry 1",
		},
		{
			name:  "negative idle days",
			env:   "CREDIMI_CLAUDE_LINK_IDLE_DAYS",
			value: func(*testing.T) string { return "-1" },
			want:  "CREDIMI_CLAUDE_LINK_IDLE_DAYS",
		},
		{
			name:  "non-integer idle days",
			env:   "CREDIMI_CLAUDE_LINK_IDLE_DAYS",
			value: func(*testing.T) string { return "ten" },
			want:  "CREDIMI_CLAUDE_LINK_IDLE_DAYS",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			setRequiredEnv(t)
			value := ""
			if tc.value != nil {
				value = tc.value(t)
			}
			t.Setenv(tc.env, value)
			_, enabled, err := LoadConfig()
			require.Error(t, err)
			assert.False(t, enabled)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}

func TestLoadConfigIdleDaysZero(t *testing.T) {
	setRequiredEnv(t)
	t.Setenv("CREDIMI_CLAUDE_LINK_IDLE_DAYS", "0")
	cfg, enabled, err := LoadConfig()
	require.NoError(t, err)
	require.True(t, enabled)
	assert.Equal(t, 0, cfg.IdleDays)
}

func TestSetDefaultForTest(t *testing.T) {
	cfg, err := NewTestConfig("http://api.test", "http://auth.test")
	require.NoError(t, err)
	restore := SetDefaultForTest(cfg, true)
	got, enabled := Default()
	assert.True(t, enabled)
	assert.Equal(t, "http://api.test", got.APIURL)
	client, enabled := DefaultClient()
	assert.True(t, enabled)
	assert.NotNil(t, client)
	restore()
	restore = SetDefaultForTest(Config{}, false)
	defer restore()
	_, enabled = Default()
	assert.False(t, enabled)
}
