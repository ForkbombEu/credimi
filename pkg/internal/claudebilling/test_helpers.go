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
	"fmt"
	"strings"

	"github.com/forkbombeu/credimi/pkg/internal/temporalauth"
)

// SetDefaultForTest makes Default and DefaultClient return cfg and enabled
// until the returned restore function is called. Tests only.
func SetDefaultForTest(cfg Config, enabled bool) (restore func()) {
	v := &defaultValue{cfg: cfg, enabled: enabled}
	if enabled {
		v.client = New(cfg)
	}
	prev := defaultOverride.Swap(v)
	return func() { defaultOverride.Store(prev) }
}

// NewTestConfig returns a complete configuration signing with a fresh key and
// calling Anthropic at apiURL and authURL. Tests only.
func NewTestConfig(apiURL, authURL string) (Config, error) {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return Config{}, fmt.Errorf("generate key: %w", err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return Config{}, fmt.Errorf("marshal key: %w", err)
	}
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
	signer, err := temporalauth.ParseKeysNamed(
		JWTKeyEnvVar,
		base64.StdEncoding.EncodeToString(pemBytes),
	)
	if err != nil {
		return Config{}, err
	}
	return Config{
		ClientID:           "test-client",
		OrganizationID:     "test-organization",
		ServiceAccountID:   "test-service-account",
		FederationRuleID:   "test-federation-rule",
		WorkspaceID:        "test-workspace",
		Issuer:             defaultIssuer,
		Subject:            defaultSubject,
		AssertionAudience:  "test-assertion-audience",
		FederationAudience: "test-federation-audience",
		RedirectURI:        "http://localhost/api/claude-billing/callback",
		APIURL:             strings.TrimRight(apiURL, "/"),
		AuthURL:            strings.TrimRight(authURL, "/"),
		AnalyticsAPIKey:    "test-analytics-key",
		IdleDays:           defaultIdleDays,
		signer:             signer,
	}, nil
}
