// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package validators

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"math/big"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"
)

// issuerSignedSDJWT signs an Issuer-signed JWT with signer, advertises the
// certificate of certKey in x5c, and returns it as a presentation without
// disclosures ("<jwt>~").
func issuerSignedSDJWT(t *testing.T, typ string, signer, certKey *ecdsa.PrivateKey) string {
	t.Helper()
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "issuer"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &certKey.PublicKey, certKey)
	require.NoError(t, err)
	token := jwt.NewWithClaims(jwt.SigningMethodES256, jwt.MapClaims{"vct": "urn:eudi:pid:1"})
	token.Header["typ"] = typ
	token.Header["x5c"] = []string{base64.StdEncoding.EncodeToString(der)}
	signed, err := token.SignedString(signer)
	require.NoError(t, err)
	return signed + "~"
}

func TestSDJWTIssuerHeaderValueValidator(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	params := map[string]any{
		"member": "typ",
		"one_of": []string{"dc+sd-jwt", "application/dc+sd-jwt"},
	}
	for _, tt := range []struct {
		name   string
		typ    string
		params map[string]any
		status Status
	}{
		{"dc+sd-jwt", "dc+sd-jwt", params, StatusPass},
		{"application/dc+sd-jwt", "application/dc+sd-jwt", params, StatusPass},
		{"legacy vc+sd-jwt", "vc+sd-jwt", params, StatusFail},
		{"missing params", "dc+sd-jwt", map[string]any{}, StatusError},
	} {
		t.Run(tt.name, func(t *testing.T) {
			result := SDJWTIssuerHeaderValueValidator{}.Validate(context.Background(), Input{
				Value: issuerSignedSDJWT(t, tt.typ, key, key), Params: tt.params,
			})
			require.Equal(t, tt.status, result.Status, result.Message)
		})
	}
	t.Run("no presentation", func(t *testing.T) {
		result := SDJWTIssuerHeaderValueValidator{}.Validate(
			context.Background(),
			Input{Value: "", Params: params},
		)
		require.NotEqual(t, StatusPass, result.Status)
	})
}

func TestSDJWTIssuerSignatureX5CValidator(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	other, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	for _, tt := range []struct {
		name    string
		value   string
		status  Status
		message string
	}{
		{"signed by the x5c end-entity key", issuerSignedSDJWT(t, "dc+sd-jwt", key, key), StatusPass, ""},
		{"signed by another key", issuerSignedSDJWT(t, "dc+sd-jwt", other, key), StatusFail, "does not verify"},
		{"no Issuer-signed JWT", "~", StatusFail, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			result := SDJWTIssuerSignatureX5CValidator{}.Validate(
				context.Background(), Input{Value: tt.value},
			)
			require.Equal(t, tt.status, result.Status, result.Message)
			require.Contains(t, result.Message, tt.message)
		})
	}
}
