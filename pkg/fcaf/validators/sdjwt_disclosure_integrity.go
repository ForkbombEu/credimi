// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package validators

import (
	"context"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/forkbombeu/credimi/pkg/fcaf/evidence"
)

// rawSDJWTDisclosure is one base64url-encoded disclosure segment as received,
// before any claim reconstruction. The digest is computed over Encoded exactly
// as the Wallet presented it.
type rawSDJWTDisclosure struct {
	Encoded string
	Digest  string
	Name    string
	Value   any
	IsArray bool
}

type rawSDJWTPresentation struct {
	Raw               string
	SDJWT             string
	KeyBindingJWT     string
	DigestAlgorithm   string
	IssuerHeader      map[string]any
	IssuerPayload     map[string]any
	KeyBindingHeader  map[string]any
	KeyBindingPayload map[string]any
	Disclosures       []rawSDJWTDisclosure
}

// rawSDJWTPresentations reads the same evidence shapes as sdjwtPresentations
// but parses compact SD-JWT presentations with the digest algorithm named by
// _sd_alg, including sha-384 and sha-512.
func rawSDJWTPresentations(value any) ([]rawSDJWTPresentation, error) {
	switch typed := value.(type) {
	case *evidence.SDJWTPresentation:
		if typed == nil {
			return nil, errNoPresentation
		}
		presentation, err := rawPresentationFromEvidence(*typed)
		if err != nil {
			return nil, err
		}
		return []rawSDJWTPresentation{presentation}, nil
	case evidence.SDJWTPresentation:
		presentation, err := rawPresentationFromEvidence(typed)
		if err != nil {
			return nil, err
		}
		return []rawSDJWTPresentation{presentation}, nil
	case []*evidence.SDJWTPresentation:
		return rawPresentationsFromEvidencePointers(typed)
	case []evidence.SDJWTPresentation:
		if len(typed) == 0 {
			return nil, errNoPresentation
		}
		out := make([]rawSDJWTPresentation, len(typed))
		for index := range typed {
			presentation, err := rawPresentationFromEvidence(typed[index])
			if err != nil {
				return nil, fmt.Errorf("presentation[%d]: %w", index, err)
			}
			out[index] = presentation
		}
		return out, nil
	case []string:
		if len(typed) == 0 {
			return nil, errNoPresentation
		}
		out := make([]rawSDJWTPresentation, len(typed))
		for index, token := range typed {
			presentation, err := parseRawSDJWTPresentation(token)
			if err != nil {
				return nil, fmt.Errorf("presentation[%d]: %w", index, err)
			}
			out[index] = presentation
		}
		return out, nil
	case []any:
		if len(typed) == 0 {
			return nil, errNoPresentation
		}
		tokens := make([]string, len(typed))
		for index, raw := range typed {
			token, ok := raw.(string)
			if !ok {
				return nil, fmt.Errorf(
					"presentation[%d] must be a string, got %T",
					index,
					raw,
				)
			}
			tokens[index] = token
		}
		return rawSDJWTPresentations(tokens)
	case string:
		text := strings.TrimSpace(typed)
		if text == "" {
			return nil, errNoPresentation
		}
		if json.Valid([]byte(text)) {
			return rawSDJWTPresentationsFromJSON([]byte(text))
		}
		presentation, err := parseRawSDJWTPresentation(typed)
		if err != nil {
			return nil, err
		}
		return []rawSDJWTPresentation{presentation}, nil
	case map[string]any:
		encoded, err := json.Marshal(typed)
		if err != nil {
			return nil, errNoPresentation
		}
		return rawSDJWTPresentationsFromJSON(encoded)
	default:
		return nil, errNoPresentation
	}
}

func rawPresentationsFromEvidencePointers(
	values []*evidence.SDJWTPresentation,
) ([]rawSDJWTPresentation, error) {
	if len(values) == 0 || slices.Contains(values, nil) {
		return nil, errNoPresentation
	}
	out := make([]rawSDJWTPresentation, len(values))
	for index, value := range values {
		presentation, err := rawPresentationFromEvidence(*value)
		if err != nil {
			return nil, fmt.Errorf("presentation[%d]: %w", index, err)
		}
		out[index] = presentation
	}
	return out, nil
}

// rawPresentationFromEvidence reparses the compact bytes so the digest
// algorithm and every disclosure remain available to the validators.
func rawPresentationFromEvidence(
	value evidence.SDJWTPresentation,
) (rawSDJWTPresentation, error) {
	raw := value.Raw
	if raw == "" {
		raw = value.SDJWT + value.KeyBindingJWT
	}
	if raw == "" {
		return rawSDJWTPresentation{}, errors.New("compact SD-JWT bytes are missing")
	}
	return parseRawSDJWTPresentation(raw)
}

func rawSDJWTPresentationsFromJSON(data []byte) ([]rawSDJWTPresentation, error) {
	var parsed map[string]any
	if err := json.Unmarshal(data, &parsed); err != nil {
		return nil, fmt.Errorf("decode vp_token json: %w", err)
	}
	key := ""
	if _, ok := parsed["query_0"]; ok {
		key = "query_0"
	} else if len(parsed) == 1 {
		for candidate := range parsed {
			key = candidate
		}
	}
	if key == "" {
		return nil, errors.New(
			`vp_token json must contain "query_0" or exactly one credential entry`,
		)
	}
	rawQuery, ok := parsed[key]
	if !ok {
		return nil, fmt.Errorf("vp_token json missing %q", key)
	}
	query, ok := rawQuery.([]any)
	if !ok {
		return nil, fmt.Errorf("vp_token %q must be an array", key)
	}
	if len(query) == 0 {
		return nil, fmt.Errorf("vp_token %q is empty", key)
	}
	out := make([]rawSDJWTPresentation, len(query))
	for index, rawToken := range query {
		token, ok := rawToken.(string)
		if !ok {
			return nil, fmt.Errorf("vp_token %q[%d] must be a string", key, index)
		}
		presentation, err := parseRawSDJWTPresentation(token)
		if err != nil {
			return nil, fmt.Errorf("vp_token %q[%d]: %w", key, index, err)
		}
		out[index] = presentation
	}
	return out, nil
}

func parseRawSDJWTPresentation(token string) (rawSDJWTPresentation, error) {
	segments := strings.Split(token, "~")
	if len(segments) < 2 {
		return rawSDJWTPresentation{}, errors.New("invalid SD-JWT presentation")
	}
	header, payload, err := decodeRawJWT(segments[0])
	if err != nil {
		return rawSDJWTPresentation{}, err
	}
	algorithm, err := sdjwtDisclosureDigestAlgorithm(payload)
	if err != nil {
		return rawSDJWTPresentation{}, err
	}

	presentation := rawSDJWTPresentation{
		Raw:             token,
		SDJWT:           token,
		DigestAlgorithm: algorithm,
		IssuerHeader:    header,
		IssuerPayload:   payload,
	}
	disclosureEnd := len(segments) - 1
	if last := segments[len(segments)-1]; last != "" {
		if strings.Count(last, ".") != 2 {
			return rawSDJWTPresentation{}, errors.New(
				"SD-JWT presentation does not end with a KB-JWT or tilde",
			)
		}
		kbHeader, kbPayload, err := decodeRawJWT(last)
		if err != nil {
			return rawSDJWTPresentation{}, fmt.Errorf("decode key binding jwt: %w", err)
		}
		presentation.KeyBindingJWT = last
		presentation.KeyBindingHeader = kbHeader
		presentation.KeyBindingPayload = kbPayload
		presentation.SDJWT = strings.TrimSuffix(token, last)
	}

	for index, segment := range segments[1:disclosureEnd] {
		if segment == "" {
			return rawSDJWTPresentation{}, fmt.Errorf(
				"SD-JWT disclosure[%d] is empty",
				index,
			)
		}
		disclosure, err := parseRawSDJWTDisclosure(segment, algorithm)
		if err != nil {
			return rawSDJWTPresentation{}, fmt.Errorf(
				"SD-JWT disclosure[%d]: %w",
				index,
				err,
			)
		}
		presentation.Disclosures = append(presentation.Disclosures, disclosure)
	}
	return presentation, nil
}

// checkSDJWTDisclosureReferences applies the RFC 9901 section 7.1 rules that
// only the disclosure integrity check asks for: the other validators read a
// presentation that breaks them.
func checkSDJWTDisclosureReferences(presentation rawSDJWTPresentation) error {
	byDigest := make(map[string]rawSDJWTDisclosure, len(presentation.Disclosures))
	seen := make(map[string]int, len(presentation.Disclosures))
	for _, disclosure := range presentation.Disclosures {
		seen[disclosure.Encoded]++
	}
	for _, disclosure := range presentation.Disclosures {
		if _, exists := byDigest[disclosure.Digest]; exists {
			return fmt.Errorf(
				"duplicate SD-JWT disclosure for claim %q repeated %d times",
				disclosure.Name,
				seen[disclosure.Encoded],
			)
		}
		byDigest[disclosure.Digest] = disclosure
	}

	used := map[string]struct{}{}
	if _, err := reconstructRawSDJWT(presentation.IssuerPayload, byDigest, used); err != nil {
		return err
	}
	for _, disclosure := range presentation.Disclosures {
		if _, ok := used[disclosure.Digest]; !ok {
			return fmt.Errorf(
				"disclosure digest is not referenced by the SD-JWT: claim %q",
				disclosure.Name,
			)
		}
	}
	return nil
}

func parseRawSDJWTDisclosure(
	segment string,
	algorithm string,
) (rawSDJWTDisclosure, error) {
	decoded, err := base64.RawURLEncoding.Strict().DecodeString(segment)
	if err != nil {
		return rawSDJWTDisclosure{}, fmt.Errorf("decode disclosure: %w", err)
	}
	if !utf8.Valid(decoded) {
		return rawSDJWTDisclosure{}, errors.New("disclosure is not valid UTF-8")
	}
	var parts []any
	if err := json.Unmarshal(decoded, &parts); err != nil {
		return rawSDJWTDisclosure{}, fmt.Errorf("parse disclosure json: %w", err)
	}
	if len(parts) != 2 && len(parts) != 3 {
		return rawSDJWTDisclosure{}, errors.New("disclosure must contain 2 or 3 elements")
	}
	if _, ok := parts[0].(string); !ok {
		return rawSDJWTDisclosure{}, errors.New("disclosure salt must be a string")
	}
	digest, err := sdjwtDigestBase64URL(algorithm, []byte(segment))
	if err != nil {
		return rawSDJWTDisclosure{}, err
	}
	if len(parts) == 2 {
		return rawSDJWTDisclosure{
			Encoded: segment,
			Digest:  digest,
			Value:   parts[1],
			IsArray: true,
		}, nil
	}
	name, ok := parts[1].(string)
	if !ok {
		return rawSDJWTDisclosure{}, errors.New("disclosure claim name must be a string")
	}
	return rawSDJWTDisclosure{
		Encoded: segment,
		Digest:  digest,
		Name:    name,
		Value:   parts[2],
	}, nil
}

func reconstructRawSDJWT(
	value any,
	disclosures map[string]rawSDJWTDisclosure,
	used map[string]struct{},
) (any, error) {
	switch typed := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(typed))
		claimed := make(map[string]struct{}, len(typed))
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			if key == "_sd" {
				continue
			}
			reconstructed, err := reconstructRawSDJWT(typed[key], disclosures, used)
			if err != nil {
				return nil, err
			}
			out[key] = reconstructed
			claimed[key] = struct{}{}
		}
		rawDigests, exists := typed["_sd"]
		if !exists {
			return out, nil
		}
		digests, ok := rawDigests.([]any)
		if !ok {
			return nil, errors.New("_sd must be an array")
		}
		for _, rawDigest := range digests {
			digest, ok := rawDigest.(string)
			if !ok {
				return nil, errors.New("_sd digest must be a string")
			}
			disclosure, disclosed := disclosures[digest]
			if !disclosed {
				continue
			}
			if disclosure.IsArray {
				return nil, errors.New("array disclosure referenced from object _sd")
			}
			if disclosure.Name == "_sd" || disclosure.Name == "..." {
				return nil, fmt.Errorf("disclosed claim name %q is reserved", disclosure.Name)
			}
			if _, duplicate := claimed[disclosure.Name]; duplicate {
				return nil, fmt.Errorf("duplicate disclosed claim %q", disclosure.Name)
			}
			if _, repeated := used[digest]; repeated {
				return nil, fmt.Errorf(
					"disclosure for claim %q referenced more than once",
					disclosure.Name,
				)
			}
			used[digest] = struct{}{}
			reconstructed, err := reconstructRawSDJWT(disclosure.Value, disclosures, used)
			if err != nil {
				return nil, err
			}
			out[disclosure.Name] = reconstructed
			claimed[disclosure.Name] = struct{}{}
		}
		return out, nil
	case []any:
		out := make([]any, 0, len(typed))
		for _, item := range typed {
			if placeholder, ok := item.(map[string]any); ok && len(placeholder) == 1 {
				if rawDigest, hasPlaceholder := placeholder["..."]; hasPlaceholder {
					digest, ok := rawDigest.(string)
					if !ok {
						return nil, errors.New("array disclosure digest must be a string")
					}
					disclosure, disclosed := disclosures[digest]
					if !disclosed {
						continue
					}
					if !disclosure.IsArray {
						return nil, errors.New("object disclosure referenced from array")
					}
					if _, repeated := used[digest]; repeated {
						return nil, errors.New("array disclosure referenced more than once")
					}
					used[digest] = struct{}{}
					reconstructed, err := reconstructRawSDJWT(disclosure.Value, disclosures, used)
					if err != nil {
						return nil, err
					}
					out = append(out, reconstructed)
					continue
				}
			}
			reconstructed, err := reconstructRawSDJWT(item, disclosures, used)
			if err != nil {
				return nil, err
			}
			out = append(out, reconstructed)
		}
		return out, nil
	default:
		return value, nil
	}
}

func decodeRawJWT(token string) (map[string]any, map[string]any, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, nil, errors.New("invalid jwt")
	}
	header, err := decodeRawJWTPart(parts[0])
	if err != nil {
		return nil, nil, fmt.Errorf("decode jwt header: %w", err)
	}
	payload, err := decodeRawJWTPart(parts[1])
	if err != nil {
		return nil, nil, fmt.Errorf("decode jwt payload: %w", err)
	}
	return header, payload, nil
}

func decodeRawJWTPart(part string) (map[string]any, error) {
	decoded, err := base64.RawURLEncoding.DecodeString(part)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if err := json.Unmarshal(decoded, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func sdjwtDisclosureDigestAlgorithm(payload map[string]any) (string, error) {
	raw, exists := payload["_sd_alg"]
	if !exists {
		return "sha-256", nil
	}
	algorithm, ok := raw.(string)
	if !ok || algorithm == "" {
		return "", errors.New(`SD-JWT "_sd_alg" must be a non-empty string`)
	}
	switch algorithm {
	case "sha-256", "sha-384", "sha-512":
		return algorithm, nil
	default:
		return "", fmt.Errorf(
			"unsupported SD-JWT disclosure digest algorithm %q",
			algorithm,
		)
	}
}

func sdjwtDigestBase64URL(algorithm string, data []byte) (string, error) {
	digest, err := sdjwtDigest(algorithm, data)
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(digest), nil
}

func sdjwtDigest(algorithm string, data []byte) ([]byte, error) {
	switch algorithm {
	case "sha-256":
		sum := sha256.Sum256(data)
		return sum[:], nil
	case "sha-384":
		sum := sha512.Sum384(data)
		return sum[:], nil
	case "sha-512":
		sum := sha512.Sum512(data)
		return sum[:], nil
	default:
		return nil, fmt.Errorf(
			"unsupported SD-JWT disclosure digest algorithm %q",
			algorithm,
		)
	}
}

// SDJWTKBJWTAlgorithmNotNoneValidator verifies the only algorithm rule the
// FCAF source states for a key-binding JWT: alg is not "none". The source
// explicitly does not require an ECCG algorithm allowlist here.
type SDJWTKBJWTAlgorithmNotNoneValidator struct{}

func (SDJWTKBJWTAlgorithmNotNoneValidator) ID() string {
	return "sdjwt.kb_jwt_algorithm_not_none"
}

func (SDJWTKBJWTAlgorithmNotNoneValidator) Validate(_ context.Context, input Input) Result {
	presentations, err := rawSDJWTPresentations(input.Value)
	if err != nil {
		return sdjwtEvidenceFailure(err, "SD-JWT presentation evidence is missing")
	}
	algorithms := make([]string, 0, len(presentations))
	for index, presentation := range presentations {
		if presentation.KeyBindingJWT == "" {
			return Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					"presentation[%d]: SD-JWT presentation does not contain a KB-JWT",
					index,
				),
			}
		}
		algorithm, ok := presentation.KeyBindingHeader["alg"].(string)
		if !ok || algorithm == "" {
			return Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					`presentation[%d]: KB-JWT protected header "alg" must be a non-empty string`,
					index,
				),
			}
		}
		if strings.EqualFold(algorithm, "none") {
			return Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					`presentation[%d]: KB-JWT protected header "alg" must not be "none"`,
					index,
				),
			}
		}
		algorithms = append(algorithms, algorithm)
	}
	return Result{
		Status: StatusPass,
		Message: fmt.Sprintf(
			`all %d KB-JWTs use a protected header alg other than "none"`,
			len(presentations),
		),
		Details: map[string]any{"algorithms": algorithms},
	}
}

// SDJWTKeyBindingSDHashValidator verifies that the KB-JWT sd_hash equals the
// base64url-encoded digest of the presented SD-JWT, using _sd_alg or sha-256
// when that claim is absent.
type SDJWTKeyBindingSDHashValidator struct{}

func (SDJWTKeyBindingSDHashValidator) ID() string {
	return "sdjwt.key_binding_sd_hash"
}

func (SDJWTKeyBindingSDHashValidator) Validate(_ context.Context, input Input) Result {
	presentations, err := rawSDJWTPresentations(input.Value)
	if err != nil {
		return sdjwtEvidenceFailure(err, "SD-JWT presentation evidence is missing")
	}
	algorithms := make([]string, 0, len(presentations))
	for index, presentation := range presentations {
		if presentation.KeyBindingJWT == "" {
			return Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					"presentation[%d]: SD-JWT presentation does not contain a KB-JWT",
					index,
				),
			}
		}
		rawSDHash, ok := presentation.KeyBindingPayload["sd_hash"].(string)
		if !ok || rawSDHash == "" {
			return Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					`presentation[%d]: KB-JWT claim "sd_hash" must be a non-empty string`,
					index,
				),
			}
		}
		expected, err := sdjwtDigestBase64URL(
			presentation.DigestAlgorithm,
			[]byte(presentation.SDJWT),
		)
		if err != nil {
			return Result{Status: StatusFail, Message: err.Error()}
		}
		if subtle.ConstantTimeCompare([]byte(rawSDHash), []byte(expected)) != 1 {
			return Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					`presentation[%d]: KB-JWT "sd_hash" is not the %s base64url digest of the presented SD-JWT`,
					index,
					presentation.DigestAlgorithm,
				),
			}
		}
		algorithms = append(algorithms, presentation.DigestAlgorithm)
	}
	return Result{
		Status: StatusPass,
		Message: fmt.Sprintf(
			"all %d KB-JWT sd_hash values bind the presented SD-JWT with its selected digest algorithm",
			len(presentations),
		),
		Details: map[string]any{"digest_algorithms": algorithms},
	}
}

// SDJWTDisclosureJSONArraysValidator verifies that every decoded disclosure
// between the first and last tilde is a JSON array of length 2 or 3.
type SDJWTDisclosureJSONArraysValidator struct{}

func (SDJWTDisclosureJSONArraysValidator) ID() string {
	return "sdjwt.disclosure_json_arrays"
}

func (SDJWTDisclosureJSONArraysValidator) Validate(_ context.Context, input Input) Result {
	presentations, err := rawSDJWTPresentations(input.Value)
	if err != nil {
		return sdjwtEvidenceFailure(err, "SD-JWT presentation evidence is missing")
	}
	disclosureCount := 0
	for index, presentation := range presentations {
		if len(presentation.Disclosures) == 0 {
			return Result{
				Status:  StatusFail,
				Message: fmt.Sprintf("presentation[%d]: SD-JWT has no disclosure", index),
			}
		}
		for disclosureIndex, disclosure := range presentation.Disclosures {
			decoded, err := base64.RawURLEncoding.Strict().DecodeString(disclosure.Encoded)
			if err != nil {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"presentation[%d] disclosure[%d] is not valid base64url: %v",
						index,
						disclosureIndex,
						err,
					),
				}
			}
			var array []any
			if err := json.Unmarshal(decoded, &array); err != nil {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"presentation[%d] disclosure[%d] is not a JSON array: %v",
						index,
						disclosureIndex,
						err,
					),
				}
			}
			if len(array) != 2 && len(array) != 3 {
				return Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"presentation[%d] disclosure[%d] is a JSON array of length %d, expected 2 or 3",
						index,
						disclosureIndex,
						len(array),
					),
				}
			}
			disclosureCount++
		}
	}
	return Result{
		Status: StatusPass,
		Message: fmt.Sprintf(
			"all %d disclosures are decoded JSON arrays of length 2 or 3",
			disclosureCount,
		),
		Details: map[string]any{"disclosure_count": disclosureCount},
	}
}

// SDJWTDisclosureIntegrityValidator verifies RFC 9901 section 7.1 disclosure
// integrity with the algorithm selected by _sd_alg: every disclosure digest
// matches an embedded digest, every referenced disclosure is structurally
// valid, and nested disclosures are processed recursively.
type SDJWTDisclosureIntegrityValidator struct{}

func (SDJWTDisclosureIntegrityValidator) ID() string {
	return "sdjwt.disclosure_integrity"
}

func (SDJWTDisclosureIntegrityValidator) Validate(_ context.Context, input Input) Result {
	presentations, err := rawSDJWTPresentations(input.Value)
	if err != nil {
		return sdjwtEvidenceFailure(err, "SD-JWT presentation evidence is missing")
	}
	algorithms := make([]string, 0, len(presentations))
	disclosureCount := 0
	for index, presentation := range presentations {
		if len(presentation.Disclosures) == 0 {
			return Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					"presentation[%d]: SD-JWT presentation contains no disclosures",
					index,
				),
			}
		}
		if err := checkSDJWTDisclosureReferences(presentation); err != nil {
			return Result{
				Status:  StatusFail,
				Message: fmt.Sprintf("presentation[%d]: %v", index, err),
			}
		}
		algorithms = append(algorithms, presentation.DigestAlgorithm)
		disclosureCount += len(presentation.Disclosures)
	}
	return Result{
		Status: StatusPass,
		Message: fmt.Sprintf(
			"all %d disclosures across %d SD-JWT presentations match embedded digests under the selected digest algorithm",
			disclosureCount,
			len(presentations),
		),
		Details: map[string]any{
			"digest_algorithms":  algorithms,
			"disclosure_count":   disclosureCount,
			"presentation_count": len(presentations),
		},
	}
}
