// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package walletroles

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/forkbombeu/credimi/pkg/internal/pipelineexpr"
)

// CaptureURL is the base URL of Capture, the FCAF scenarios' issuer and
// verifier, for packages outside pkg/ that can't import pipelineexpr.
const CaptureURL = pipelineexpr.DefaultVerifierURL

// CredentialTwinsURL is Capture's list of key-attestation credentials and their jwt-proof twins.
var CredentialTwinsURL = CaptureURL + "/fcaf"

// NewCredentialTwinsClient is the client to read CredentialTwinsURL with: a
// 10 s timeout and no redirect followed, so a redirect answers its own
// non-200 status, which FetchCredentialTwins refuses.
func NewCredentialTwinsClient() *http.Client {
	return &http.Client{
		Timeout: 10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// credentialTwinID is the form of every id Capture's /fcaf lists: they end up
// in URL paths, pipeline YAML and the agent's plans.
var credentialTwinID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,199}$`)

// JWTProofRecordSuffix ends the canonified name of a stored credential's jwt-proof twin record.
const JWTProofRecordSuffix = "-jwt-proof"

const (
	maxCredentialTwinsBytes = 1 << 20
	issuerConfigurationKey  = "issuer_configuration_id"
	credentialConfigKey     = "credential_configuration_id"
	credentialOfferUse      = "credential-offer"
)

// CredentialTwins pairs Capture's key-attestation issuer and credential
// configurations with their jwt-proof twins, as Capture's /fcaf lists them.
type CredentialTwins struct {
	KeyAttestationIssuer string
	JWTProofIssuer       string
	// Configurations maps each key-attestation credential configuration to its twin.
	Configurations map[string]string
}

type captureTwinEntry struct {
	IssuerConfigurationID    string   `json:"issuer_configuration_id"`
	CredentialConfigurations []string `json:"credential_configuration_ids"`
}

// ParseCredentialTwins reads Capture's /fcaf answer: two entries, the
// key-attestation issuer first and its jwt-proof fallback second, whose
// credential configurations pair by position. Every id matches
// credentialTwinID.
func ParseCredentialTwins(data []byte) (CredentialTwins, error) {
	var entries []captureTwinEntry
	if err := json.Unmarshal(data, &entries); err != nil {
		return CredentialTwins{}, fmt.Errorf("capture /fcaf: %w", err)
	}
	fail := func(reason string, args ...any) (CredentialTwins, error) {
		return CredentialTwins{}, fmt.Errorf("capture /fcaf: "+reason, args...)
	}
	if len(entries) != 2 {
		return fail("expected 2 entries, got %d", len(entries))
	}
	keyAttestation, jwtProof := entries[0], entries[1]
	for _, issuer := range []string{keyAttestation.IssuerConfigurationID, jwtProof.IssuerConfigurationID} {
		if !credentialTwinID.MatchString(issuer) {
			return fail("invalid id %q", issuer)
		}
	}
	if keyAttestation.IssuerConfigurationID == jwtProof.IssuerConfigurationID {
		return fail("both entries name issuer %s", keyAttestation.IssuerConfigurationID)
	}
	if len(keyAttestation.CredentialConfigurations) == 0 {
		return fail("no credential_configuration_ids")
	}
	if len(keyAttestation.CredentialConfigurations) != len(jwtProof.CredentialConfigurations) {
		return fail(
			"%d key-attestation and %d jwt-proof credential configurations",
			len(keyAttestation.CredentialConfigurations),
			len(jwtProof.CredentialConfigurations),
		)
	}
	seen := map[string]bool{}
	twins := CredentialTwins{
		KeyAttestationIssuer: keyAttestation.IssuerConfigurationID,
		JWTProofIssuer:       jwtProof.IssuerConfigurationID,
		Configurations:       make(map[string]string, len(keyAttestation.CredentialConfigurations)),
	}
	for i, id := range keyAttestation.CredentialConfigurations {
		twin := jwtProof.CredentialConfigurations[i]
		for _, value := range []string{id, twin} {
			if !credentialTwinID.MatchString(value) {
				return fail("invalid id %q", value)
			}
			if seen[value] {
				return fail("credential configuration %s listed twice", value)
			}
			seen[value] = true
		}
		twins.Configurations[id] = twin
	}
	return twins, nil
}

// FetchCredentialTwins reads CredentialTwinsURL with client.
func FetchCredentialTwins(ctx context.Context, client *http.Client) (CredentialTwins, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, CredentialTwinsURL, nil)
	if err != nil {
		return CredentialTwins{}, fmt.Errorf("capture /fcaf: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return CredentialTwins{}, fmt.Errorf("capture /fcaf: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return CredentialTwins{}, fmt.Errorf("capture /fcaf: status %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxCredentialTwinsBytes))
	if err != nil {
		return CredentialTwins{}, fmt.Errorf("capture /fcaf: %w", err)
	}
	return ParseCredentialTwins(data)
}

// JWTProofRecordPath is the path of the jwt-proof twin record of the stored credential at path.
func JWTProofRecordPath(path string) string {
	return path + JWTProofRecordSuffix
}

// errNotTwinned stops a rewrite that met an issuer /fcaf does not list.
var errNotTwinned = errors.New("issuer without jwt-proof twin")

// Request returns r issuing the jwt-proof twin of its credential. false: r
// names an issuer Capture's /fcaf does not list, and is returned unchanged.
func (t CredentialTwins) Request(r FixtureRequest) (FixtureRequest, bool, error) {
	twinned, err := t.rewrite(r.URL, false)
	if err != nil {
		return notTwinned(r, err)
	}
	body, err := t.rewrite(r.Body, false)
	if err != nil {
		return notTwinned(r, err)
	}
	r.URL, _ = twinned.(string)
	r.Body = body
	return r, true, nil
}

func notTwinned(r FixtureRequest, err error) (FixtureRequest, bool, error) {
	if errors.Is(err, errNotTwinned) {
		return r, false, nil
	}
	return FixtureRequest{}, false, err
}

// Steps returns pipeline steps issuing the jwt-proof twin of every
// credential, stored credential-offer records included. false: a step names
// an issuer Capture's /fcaf does not list, and steps are returned unchanged.
func (t CredentialTwins) Steps(steps []map[string]any) ([]map[string]any, bool, error) {
	out := make([]map[string]any, len(steps))
	for i, step := range steps {
		twinned, err := t.rewrite(step, true)
		if err != nil {
			if errors.Is(err, errNotTwinned) {
				return steps, false, nil
			}
			return nil, false, err
		}
		out[i], _ = twinned.(map[string]any)
	}
	return out, true, nil
}

// rewrite deep-copies value with every key-attestation issuer and credential
// configuration replaced by its twin; records also twins stored
// credential-offer records of steps.
func (t CredentialTwins) rewrite(value any, records bool) (any, error) {
	switch typed := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(typed))
		keyAttestation := false
		if issuer, ok := typed[issuerConfigurationKey]; ok {
			switch issuer {
			case t.KeyAttestationIssuer:
				keyAttestation = true
			case t.JWTProofIssuer:
			default:
				return nil, errNotTwinned
			}
		}
		for key, child := range typed {
			switch {
			case key == issuerConfigurationKey && keyAttestation:
				out[key] = t.JWTProofIssuer
			case key == credentialConfigKey && keyAttestation:
				id, _ := child.(string)
				twin, ok := t.Configurations[id]
				if !ok {
					return nil, fmt.Errorf(
						"no jwt-proof twin for credential configuration %v",
						child,
					)
				}
				out[key] = twin
			default:
				copied, err := t.rewrite(child, records)
				if err != nil {
					return nil, err
				}
				out[key] = copied
			}
		}
		if records && typed["use"] == credentialOfferUse {
			if with, ok := out["with"].(map[string]any); ok {
				if id, ok := with["credential_id"].(string); ok && id != "" {
					with["credential_id"] = JWTProofRecordPath(id)
				}
			}
		}
		return out, nil
	case []any:
		out := make([]any, len(typed))
		for i, child := range typed {
			copied, err := t.rewrite(child, records)
			if err != nil {
				return nil, err
			}
			out[i] = copied
		}
		return out, nil
	case []map[string]any:
		out := make([]map[string]any, len(typed))
		for i, child := range typed {
			copied, err := t.rewrite(child, records)
			if err != nil {
				return nil, err
			}
			out[i], _ = copied.(map[string]any)
		}
		return out, nil
	case string:
		return t.twinIssuerPath(typed), nil
	default:
		return value, nil
	}
}

// twinIssuerPath replaces each /issuers/<key-attestation issuer> path segment
// of value with the jwt-proof issuer's.
func (t CredentialTwins) twinIssuerPath(value string) string {
	segment := "/issuers/" + t.KeyAttestationIssuer
	var out strings.Builder
	rest := value
	for {
		index := strings.Index(rest, segment)
		if index < 0 {
			out.WriteString(rest)
			return out.String()
		}
		after := rest[index+len(segment):]
		out.WriteString(rest[:index])
		if after == "" || after[0] == '/' || after[0] == '?' {
			out.WriteString("/issuers/" + t.JWTProofIssuer)
		} else {
			out.WriteString(segment)
		}
		rest = after
	}
}
