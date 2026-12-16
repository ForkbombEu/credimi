// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package walletroles

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

// captureTwinsJSON is the shape of Capture's /fcaf answer.
const captureTwinsJSON = `[{"issuer_configuration_id":"eu-pid-device-bound","credential_configuration_ids":[` +
	`"urn:eu.europa.ec.eudi:pid:1.sd-jwt.key-attestation-required",` +
	`"urn:eu.europa.ec.eudi:pid:1.mdoc.key-attestation-required",` +
	`"urn:credimi:degree:1.sd-jwt.key-attestation-required",` +
	`"urn:credimi:numeric-claims:1.sd-jwt.key-attestation-required",` +
	`"urn:eudi:pid:xx:1.sd-jwt.key-attestation-required",` +
	`"urn:eudi:pid:xx:1.mdoc.key-attestation-required"]},` +
	`{"issuer_configuration_id":"eu-pid-jwt-proof-only","credential_configuration_ids":[` +
	`"urn:eu.europa.ec.eudi:pid:1.sd-jwt.jwt-proof",` +
	`"urn:eu.europa.ec.eudi:pid:1.mdoc.jwt-proof",` +
	`"urn:credimi:degree:1.sd-jwt.jwt-proof",` +
	`"urn:credimi:numeric-claims:1.sd-jwt.jwt-proof",` +
	`"urn:eudi:pid:xx:1.sd-jwt.jwt-proof",` +
	`"urn:eudi:pid:xx:1.mdoc.jwt-proof"]}]`

func testCredentialTwins(t *testing.T) CredentialTwins {
	t.Helper()
	twins, err := ParseCredentialTwins([]byte(captureTwinsJSON))
	require.NoError(t, err)
	return twins
}

func TestParseCredentialTwinsPairsByPosition(t *testing.T) {
	twins := testCredentialTwins(t)
	assert.Equal(t, "eu-pid-device-bound", twins.KeyAttestationIssuer)
	assert.Equal(t, "eu-pid-jwt-proof-only", twins.JWTProofIssuer)
	assert.Len(t, twins.Configurations, 6)
	assert.Equal(t,
		"urn:credimi:numeric-claims:1.sd-jwt.jwt-proof",
		twins.Configurations["urn:credimi:numeric-claims:1.sd-jwt.key-attestation-required"],
	)
	assert.Equal(t,
		"urn:eu.europa.ec.eudi:pid:1.mdoc.jwt-proof",
		twins.Configurations["urn:eu.europa.ec.eudi:pid:1.mdoc.key-attestation-required"],
	)
}

func TestParseCredentialTwinsRejectsMalformedLists(t *testing.T) {
	entry := func(issuer string, ids ...string) string {
		return `{"issuer_configuration_id":"` + issuer + `","credential_configuration_ids":["` +
			strings.Join(ids, `","`) + `"]}`
	}
	tests := map[string]string{
		"one entry": `[` + entry("a", "x") + `]`,
		"three entries": `[` + entry(
			"a",
			"x",
		) + `,` + entry(
			"b",
			"y",
		) + `,` + entry(
			"c",
			"z",
		) + `]`,
		"lengths differ": `[` + entry("a", "x", "y") + `,` + entry("b", "z") + `]`,
		"duplicate id":   `[` + entry("a", "x", "y") + `,` + entry("b", "z", "x") + `]`,
		"equal issuers":  `[` + entry("a", "x") + `,` + entry("a", "y") + `]`,
		"empty issuer":   `[` + entry("", "x") + `,` + entry("b", "y") + `]`,
		"empty id":       `[` + entry("a", "") + `,` + entry("b", "y") + `]`,
		"no ids": `[{"issuer_configuration_id":"a","credential_configuration_ids":[]},` +
			`{"issuer_configuration_id":"b","credential_configuration_ids":[]}]`,
		"not json": `{`,
	}
	for name, data := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := ParseCredentialTwins([]byte(data))
			require.Error(t, err)
			assert.Contains(t, err.Error(), "capture /fcaf: ")
		})
	}
}

// Ids land in URLs, pipeline YAML and plans: only a plain character set.
func TestParseCredentialTwinsRejectsInvalidIDs(t *testing.T) {
	for _, id := range []string{"${{ x }}", "../a", "a?b", "a/b", ""} {
		for name, data := range map[string]string{
			"issuer": `[{"issuer_configuration_id":"` + id +
				`","credential_configuration_ids":["x"]},` +
				`{"issuer_configuration_id":"b","credential_configuration_ids":["y"]}]`,
			"configuration": `[{"issuer_configuration_id":"a","credential_configuration_ids":["x"]},` +
				`{"issuer_configuration_id":"b","credential_configuration_ids":["` + id + `"]}]`,
		} {
			_, err := ParseCredentialTwins([]byte(data))
			require.EqualError(t, err, `capture /fcaf: invalid id "`+id+`"`, name)
		}
	}
}

func TestCredentialTwinsStepsTwinBodiesURLsAndRecords(t *testing.T) {
	twins := testCredentialTwins(t)
	steps := []map[string]any{
		{
			"id":  "issuer-session",
			"use": "http-request",
			"with": map[string]any{
				"url": "${fixture.issuer_url}/.well-known/openid-credential-issuer/issuers/eu-pid-device-bound",
				"body": map[string]any{
					"issuer_configuration_id":     "eu-pid-device-bound",
					"credential_configuration_id": "urn:credimi:degree:1.sd-jwt.key-attestation-required",
					"status_list_enabled":         true,
				},
			},
		},
		{
			"id":  "offer",
			"use": "credential-offer",
			"with": map[string]any{
				"credential_id": "/fcaf-1/misc-issuer-integration-demo/capture-issuer-pid-mdoc",
			},
		},
	}
	twinned, ok, err := twins.Steps(steps)
	require.NoError(t, err)
	require.True(t, ok)
	with := twinned[0]["with"].(map[string]any)
	assert.Equal(t,
		"${fixture.issuer_url}/.well-known/openid-credential-issuer/issuers/eu-pid-jwt-proof-only",
		with["url"],
	)
	assert.Equal(t, map[string]any{
		"issuer_configuration_id":     "eu-pid-jwt-proof-only",
		"credential_configuration_id": "urn:credimi:degree:1.sd-jwt.jwt-proof",
		"status_list_enabled":         true,
	}, with["body"])
	assert.Equal(t,
		"/fcaf-1/misc-issuer-integration-demo/capture-issuer-pid-mdoc-jwt-proof",
		twinned[1]["with"].(map[string]any)["credential_id"],
	)
	// The input is copied, not changed.
	assert.Equal(t, "eu-pid-device-bound",
		steps[0]["with"].(map[string]any)["body"].(map[string]any)["issuer_configuration_id"])
	assert.Equal(t, "/fcaf-1/misc-issuer-integration-demo/capture-issuer-pid-mdoc",
		steps[1]["with"].(map[string]any)["credential_id"])
}

func TestCredentialTwinsKeepAnIssuerPathPrefix(t *testing.T) {
	twins := testCredentialTwins(t)
	request, ok, err := twins.Request(FixtureRequest{
		URL: "https://x/issuers/eu-pid-device-bound-other/issuers/eu-pid-device-bound?a=1",
	})
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(
		t,
		"https://x/issuers/eu-pid-device-bound-other/issuers/eu-pid-jwt-proof-only?a=1",
		request.URL,
	)
}

func TestCredentialTwinsLeaveAnUnlistedIssuerUnchanged(t *testing.T) {
	twins := testCredentialTwins(t)
	steps := []map[string]any{
		{"id": "a", "with": map[string]any{"body": map[string]any{
			"issuer_configuration_id":     "eu-pid-device-bound",
			"credential_configuration_id": "urn:eu.europa.ec.eudi:pid:1.sd-jwt.key-attestation-required",
		}}},
		{"id": "b", "with": map[string]any{"body": map[string]any{
			"issuer_configuration_id":     "eu-pid-jwt-key-attestation",
			"credential_configuration_id": "urn:eu.europa.ec.eudi:pid:1.sd-jwt.jwt-key-attestation-required",
		}}},
	}
	twinned, ok, err := twins.Steps(steps)
	require.NoError(t, err)
	assert.False(t, ok)
	assert.Equal(t, steps, twinned)
}

func TestCredentialTwinsRefuseAnUnknownKeyAttestationConfiguration(t *testing.T) {
	_, _, err := testCredentialTwins(t).Request(FixtureRequest{Body: map[string]any{
		"issuer_configuration_id":     "eu-pid-device-bound",
		"credential_configuration_id": "urn:unknown:1.key-attestation-required",
	}})
	require.EqualError(t, err,
		"no jwt-proof twin for credential configuration urn:unknown:1.key-attestation-required")
}

// Every stored credential a scenario offers has a jwt-proof twin record, so a
// wallet without key attestation can run it.
func TestRepositoryCredentialsHaveJWTProofTwinRecords(t *testing.T) {
	scenarios, err := filepath.Glob(
		filepath.Join(repositoryRoot, "wallet_solution", "*", "scenarios", "*.yaml"),
	)
	require.NoError(t, err)
	require.NotEmpty(t, scenarios)
	records := map[string]bool{}
	for _, path := range scenarios {
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		var scenario struct {
			Steps []struct {
				Use  string         `yaml:"use"`
				With map[string]any `yaml:"with"`
			} `yaml:"steps"`
		}
		require.NoError(t, yaml.Unmarshal(data, &scenario), path)
		for _, step := range scenario.Steps {
			if id, ok := step.With["credential_id"].(string); ok && step.Use == credentialOfferUse {
				records[id] = true
			}
		}
	}
	require.NotEmpty(t, records)
	for record := range records {
		parts := strings.Split(strings.Trim(record, "/"), "/")
		require.Len(t, parts, 3, record)
		twin := filepath.Join(repositoryRoot, "imports", parts[0], "credentials", parts[1],
			parts[2]+JWTProofRecordSuffix+".yaml")
		assert.FileExists(t, twin, "jwt-proof twin of %s", record)
	}
}
