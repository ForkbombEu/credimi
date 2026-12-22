// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package validators

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func rawTestJWT(t *testing.T, header, payload map[string]any) string {
	t.Helper()
	encode := func(value map[string]any) string {
		raw, err := json.Marshal(value)
		require.NoError(t, err)
		return base64.RawURLEncoding.EncodeToString(raw)
	}
	return encode(header) + "." + encode(payload) + ".c2ln"
}

func rawTestDisclosure(
	t *testing.T,
	algorithm string,
	parts ...any,
) (string, string) {
	t.Helper()
	raw, err := json.Marshal(parts)
	require.NoError(t, err)
	segment := base64.RawURLEncoding.EncodeToString(raw)
	digest, err := sdjwtDigestBase64URL(algorithm, []byte(segment))
	require.NoError(t, err)
	return segment, digest
}

func rawTestSDJWT(
	t *testing.T,
	payload map[string]any,
	disclosures ...string,
) string {
	t.Helper()
	token := rawTestJWT(
		t,
		map[string]any{"alg": "ES256", "typ": "dc+sd-jwt"},
		payload,
	) + "~"
	for _, disclosure := range disclosures {
		token += disclosure + "~"
	}
	return token
}

func rawTestKB(
	t *testing.T,
	sdjwt string,
	hashAlgorithm string,
	header map[string]any,
	payload map[string]any,
) string {
	t.Helper()
	digest, err := sdjwtDigestBase64URL(hashAlgorithm, []byte(sdjwt))
	require.NoError(t, err)
	kbHeader := map[string]any{"alg": "ES256", "typ": "kb+jwt"}
	for key, value := range header {
		if value == nil {
			delete(kbHeader, key)
			continue
		}
		kbHeader[key] = value
	}
	kbPayload := map[string]any{
		"iat":     1700000000,
		"aud":     "x509_hash:verifier.example",
		"nonce":   "fcaf-device-binding-012",
		"sd_hash": digest,
	}
	for key, value := range payload {
		kbPayload[key] = value
	}
	return sdjwt + rawTestJWT(t, kbHeader, kbPayload)
}

func TestSDJWTKBJWTAlgorithmNotNoneValidator(t *testing.T) {
	sdjwt := rawTestSDJWT(t, map[string]any{"vct": "urn:eudi:pid:1"})
	withoutKB := sdjwt
	tests := []struct {
		name       string
		token      string
		wantStatus Status
		wantText   string
	}{
		{
			name:       "ES256 is not none",
			token:      rawTestKB(t, sdjwt, "sha-256", nil, nil),
			wantStatus: StatusPass,
		},
		{
			name:       "ES384 is not none even though ECCG allowlists are out of scope",
			token:      rawTestKB(t, sdjwt, "sha-256", map[string]any{"alg": "ES384"}, nil),
			wantStatus: StatusPass,
		},
		{
			name:       "none is rejected",
			token:      rawTestKB(t, sdjwt, "sha-256", map[string]any{"alg": "none"}, nil),
			wantStatus: StatusFail,
			wantText:   `"none"`,
		},
		{
			name:       "case variant of none is rejected",
			token:      rawTestKB(t, sdjwt, "sha-256", map[string]any{"alg": "None"}, nil),
			wantStatus: StatusFail,
			wantText:   `"none"`,
		},
		{
			name:       "missing alg is rejected",
			token:      rawTestKB(t, sdjwt, "sha-256", map[string]any{"alg": nil}, nil),
			wantStatus: StatusFail,
			wantText:   `"alg" must be a non-empty string`,
		},
		{
			name:       "missing KB-JWT is rejected",
			token:      withoutKB,
			wantStatus: StatusFail,
			wantText:   "does not contain a KB-JWT",
		},
	}
	validator := SDJWTKBJWTAlgorithmNotNoneValidator{}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := validator.Validate(context.Background(), Input{
				Value: map[string]any{"pid_sdjwt": []any{tt.token}},
			})
			require.Equal(t, tt.wantStatus, result.Status, result.Message)
			if tt.wantText != "" {
				require.Contains(t, result.Message, tt.wantText)
			}
		})
	}
}

func TestSDJWTKeyBindingSDHashValidatorUsesSelectedHashAlgorithm(t *testing.T) {
	tests := []struct {
		name       string
		algorithm  string
		hashAlg    string
		kbPayload  map[string]any
		withoutKB  bool
		wantStatus Status
		wantText   string
	}{
		{
			name:       "default sha-256 when _sd_alg is absent",
			wantStatus: StatusPass,
		},
		{
			name:       "explicit sha-256",
			algorithm:  "sha-256",
			hashAlg:    "sha-256",
			wantStatus: StatusPass,
		},
		{
			name:       "sha-384 digest selected by _sd_alg",
			algorithm:  "sha-384",
			hashAlg:    "sha-384",
			wantStatus: StatusPass,
		},
		{
			name:       "sha-512 digest selected by _sd_alg",
			algorithm:  "sha-512",
			hashAlg:    "sha-512",
			wantStatus: StatusPass,
		},
		{
			name:       "sha-256 sd_hash does not match a sha-384 SD-JWT",
			algorithm:  "sha-384",
			hashAlg:    "sha-256",
			wantStatus: StatusFail,
			wantText:   "sha-384",
		},
		{
			name:       "missing sd_hash fails",
			kbPayload:  map[string]any{"sd_hash": nil},
			wantStatus: StatusFail,
			wantText:   "sd_hash",
		},
		{
			name:       "missing KB-JWT fails",
			withoutKB:  true,
			wantStatus: StatusFail,
			wantText:   "does not contain a KB-JWT",
		},
	}

	validator := SDJWTKeyBindingSDHashValidator{}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			payload := map[string]any{"vct": "urn:eudi:pid:1"}
			if tt.algorithm != "" {
				payload["_sd_alg"] = tt.algorithm
			}
			sdjwt := rawTestSDJWT(t, payload)
			hashAlg := tt.hashAlg
			if hashAlg == "" {
				hashAlg = tt.algorithm
			}
			if hashAlg == "" {
				hashAlg = "sha-256"
			}
			token := sdjwt
			if !tt.withoutKB {
				token = rawTestKB(t, sdjwt, hashAlg, nil, tt.kbPayload)
			}
			result := validator.Validate(context.Background(), Input{
				Value: map[string]any{"pid_sdjwt": []any{token}},
			})
			require.Equal(t, tt.wantStatus, result.Status, result.Message)
			if tt.wantText != "" {
				require.Contains(t, result.Message, tt.wantText)
			}
		})
	}
}

func TestSDJWTKeyBindingSDHashValidatorRejectsAlteredPresentationBytes(t *testing.T) {
	sdjwt := rawTestSDJWT(t, map[string]any{"_sd_alg": "sha-256"})
	token := rawTestKB(t, sdjwt, "sha-256", nil, nil)
	otherDigest := sha256.Sum256([]byte("different SD-JWT~"))
	tampered := rawTestKB(t, sdjwt, "sha-256", nil, map[string]any{
		"sd_hash": base64.RawURLEncoding.EncodeToString(otherDigest[:]),
	})

	validator := SDJWTKeyBindingSDHashValidator{}
	pass := validator.Validate(context.Background(), Input{Value: token})
	require.Equal(t, StatusPass, pass.Status, pass.Message)
	fail := validator.Validate(context.Background(), Input{Value: tampered})
	require.Equal(t, StatusFail, fail.Status, fail.Message)
	require.Contains(t, fail.Message, "sd_hash")
}

func TestSDJWTDisclosureJSONArraysValidator(t *testing.T) {
	validObject, objectDigest := rawTestDisclosure(
		t,
		"sha-256",
		"salt",
		"given_name",
		"Mario",
	)
	validArray, arrayDigest := rawTestDisclosure(t, "sha-256", "salt", "DE")
	valid := rawTestSDJWT(t, map[string]any{
		"_sd":         []any{objectDigest},
		"nationality": []any{map[string]any{"...": arrayDigest}},
	}, validObject, validArray)
	noDisclosure := rawTestSDJWT(t, map[string]any{"vct": "urn:eudi:pid:1"})
	oneElement, oneDigest := rawTestDisclosure(t, "sha-256", "salt")
	fourElements, fourDigest := rawTestDisclosure(t, "sha-256", "s", "a", "b", "c")
	notArray := base64.RawURLEncoding.EncodeToString([]byte(`{"salt":"x"}`))
	nonCanonical := validObject + "="

	tests := []struct {
		name       string
		token      string
		wantStatus Status
	}{
		{
			name:       "object and array disclosures of length 2 or 3",
			token:      valid,
			wantStatus: StatusPass,
		},
		{name: "no disclosure", token: noDisclosure, wantStatus: StatusFail},
		{
			name:       "one-element disclosure",
			token:      rawTestSDJWT(t, map[string]any{"_sd": []any{oneDigest}}, oneElement),
			wantStatus: StatusFail,
		},
		{
			name:       "four-element disclosure",
			token:      rawTestSDJWT(t, map[string]any{"_sd": []any{fourDigest}}, fourElements),
			wantStatus: StatusFail,
		},
		{
			name:       "disclosure is not a JSON array",
			token:      rawTestSDJWT(t, map[string]any{}, notArray),
			wantStatus: StatusFail,
		},
		{
			name:       "non-canonical base64url disclosure",
			token:      rawTestSDJWT(t, map[string]any{}, nonCanonical),
			wantStatus: StatusFail,
		},
	}

	validator := SDJWTDisclosureJSONArraysValidator{}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := validator.Validate(context.Background(), Input{Value: tt.token})
			require.Equal(t, tt.wantStatus, result.Status, result.Message)
		})
	}
}

func TestSDJWTDisclosureIntegrityValidatorChecksHashAlgorithmAndReferences(t *testing.T) {
	tests := []struct {
		name       string
		digestAlg  string
		present    func(t *testing.T, digestAlg string) string
		wantStatus Status
		wantText   string
	}{
		{
			name:       "default sha-256 with referenced disclosure",
			wantStatus: StatusPass,
			present: func(t *testing.T, digestAlg string) string {
				segment, digest := rawTestDisclosure(t, digestAlg, "salt", "given_name", "Mario")
				return rawTestSDJWT(t, map[string]any{
					"_sd": []any{digest},
				}, segment)
			},
		},
		{
			name:       "sha-384 selected by _sd_alg",
			digestAlg:  "sha-384",
			wantStatus: StatusPass,
			present: func(t *testing.T, digestAlg string) string {
				segment, digest := rawTestDisclosure(t, digestAlg, "salt", "given_name", "Mario")
				return rawTestSDJWT(t, map[string]any{
					"_sd_alg": "sha-384",
					"_sd":     []any{digest},
				}, segment)
			},
		},
		{
			name:       "sha-512 selected by _sd_alg",
			digestAlg:  "sha-512",
			wantStatus: StatusPass,
			present: func(t *testing.T, digestAlg string) string {
				segment, digest := rawTestDisclosure(t, digestAlg, "salt", "given_name", "Mario")
				return rawTestSDJWT(t, map[string]any{
					"_sd_alg": "sha-512",
					"_sd":     []any{digest},
				}, segment)
			},
		},
		{
			name:       "sha-256 digest does not match a sha-512 _sd_alg",
			digestAlg:  "sha-256",
			wantStatus: StatusFail,
			wantText:   "not referenced",
			present: func(t *testing.T, digestAlg string) string {
				segment, digest := rawTestDisclosure(t, digestAlg, "salt", "given_name", "Mario")
				return rawTestSDJWT(t, map[string]any{
					"_sd_alg": "sha-512",
					"_sd":     []any{digest},
				}, segment)
			},
		},
		{
			name:       "unsupported _sd_alg",
			wantStatus: StatusFail,
			wantText:   `unsupported SD-JWT disclosure digest algorithm "sha-1"`,
			present: func(t *testing.T, digestAlg string) string {
				segment, digest := rawTestDisclosure(t, digestAlg, "salt", "given_name", "Mario")
				return rawTestSDJWT(t, map[string]any{
					"_sd_alg": "sha-1",
					"_sd":     []any{digest},
				}, segment)
			},
		},
		{
			name:       "unreferenced disclosure",
			wantStatus: StatusFail,
			wantText:   "not referenced",
			present: func(t *testing.T, digestAlg string) string {
				segment, digest := rawTestDisclosure(t, digestAlg, "salt", "given_name", "Mario")
				unreferenced, _ := rawTestDisclosure(
					t,
					digestAlg,
					"other-salt",
					"family_name",
					"Rossi",
				)
				return rawTestSDJWT(t, map[string]any{
					"_sd": []any{digest},
				}, segment, unreferenced)
			},
		},
		{
			name:       "nested disclosures are verified recursively",
			wantStatus: StatusPass,
			present: func(t *testing.T, digestAlg string) string {
				country, countryDigest := rawTestDisclosure(
					t,
					digestAlg,
					"country-salt",
					"country",
					"IT",
				)
				address, addressDigest := rawTestDisclosure(
					t,
					digestAlg,
					"address-salt",
					"address",
					map[string]any{"_sd": []any{countryDigest}},
				)
				return rawTestSDJWT(t, map[string]any{
					"_sd": []any{addressDigest},
				}, address, country)
			},
		},
		{
			name:       "array disclosure is verified",
			wantStatus: StatusPass,
			present: func(t *testing.T, digestAlg string) string {
				item, itemDigest := rawTestDisclosure(t, digestAlg, "salt", "DE")
				return rawTestSDJWT(t, map[string]any{
					"nationalities": []any{map[string]any{"...": itemDigest}},
				}, item)
			},
		},
		{
			name:       "malformed disclosure is rejected",
			wantStatus: StatusFail,
			wantText:   "must contain 2 or 3 elements",
			present: func(t *testing.T, digestAlg string) string {
				segment, digest := rawTestDisclosure(t, digestAlg, "salt")
				return rawTestSDJWT(t, map[string]any{
					"_sd": []any{digest},
				}, segment)
			},
		},
		{
			name:       "claim named _sd is reserved",
			wantStatus: StatusFail,
			wantText:   "reserved",
			present: func(t *testing.T, digestAlg string) string {
				segment, digest := rawTestDisclosure(t, digestAlg, "salt", "_sd", "Mario")
				return rawTestSDJWT(t, map[string]any{"_sd": []any{digest}}, segment)
			},
		},
		{
			name:       "claim named ... is reserved",
			wantStatus: StatusFail,
			wantText:   "reserved",
			present: func(t *testing.T, digestAlg string) string {
				segment, digest := rawTestDisclosure(t, digestAlg, "salt", "...", "Mario")
				return rawTestSDJWT(t, map[string]any{"_sd": []any{digest}}, segment)
			},
		},
		{
			name:       "no disclosures fails",
			wantStatus: StatusFail,
			wantText:   "contains no disclosures",
			present: func(t *testing.T, digestAlg string) string {
				return rawTestSDJWT(t, map[string]any{"vct": "urn:eudi:pid:1"})
			},
		},
	}

	validator := SDJWTDisclosureIntegrityValidator{}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			digestAlg := tt.digestAlg
			if digestAlg == "" {
				digestAlg = "sha-256"
			}
			token := tt.present(t, digestAlg)
			result := validator.Validate(context.Background(), Input{Value: token})
			require.Equal(t, tt.wantStatus, result.Status, result.Message)
			if tt.wantText != "" {
				require.Contains(t, result.Message, tt.wantText)
			}
		})
	}
}

func TestSDJWTIntegrityRulesDoNotFailOtherSDJWTChecks(t *testing.T) {
	segment, _ := rawTestDisclosure(t, "sha-256", "salt", "given_name", "Mario")
	token := rawTestSDJWT(t, map[string]any{"vct": "urn:eudi:pid:1"}, segment, segment)

	integrity := SDJWTDisclosureIntegrityValidator{}.Validate(t.Context(), Input{Value: token})
	require.Equal(t, StatusFail, integrity.Status, integrity.Message)

	arrays := SDJWTDisclosureJSONArraysValidator{}.Validate(t.Context(), Input{Value: token})
	require.Equal(t, StatusPass, arrays.Status, arrays.Message)
}
