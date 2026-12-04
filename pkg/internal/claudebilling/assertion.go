// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package claudebilling

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// assertionTTL is the lifetime of every assertion JWT.
const assertionTTL = 5 * time.Minute

// assertion returns a fresh JWT for audience. Anthropic rejects a reused jti,
// so every call mints a new one.
func (c Config) assertion(audience string, now time.Time) (string, error) {
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generate jti: %w", err)
	}
	signed, err := c.signer.SignClaims(jwt.MapClaims{
		"iss": c.Issuer,
		"sub": c.Subject,
		"aud": audience,
		"iat": now.Unix(),
		"exp": now.Add(assertionTTL).Unix(),
		"jti": base64.RawURLEncoding.EncodeToString(raw),
	})
	if err != nil {
		return "", fmt.Errorf("sign assertion: %w", err)
	}
	return signed, nil
}
