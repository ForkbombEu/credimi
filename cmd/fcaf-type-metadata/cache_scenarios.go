// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"

	"github.com/forkbombeu/credimi/pkg/fcaf/typefixtures"
	"gopkg.in/yaml.v3"
)

const (
	issuanceAction = "fcaf-1/eudiw-beta-wallet/getcredential-generic-credential-without-authentication"
	observeAction  = "fcaf-1/eudiw-beta-wallet/fcaf-observe-wallet"
)

// writeCacheScenarios writes the two caching scenarios: a credential whose Type Metadata
// carries a Cache-Control, then, after waiting, a second credential of the same type.
func writeCacheScenarios() error {
	for _, tc := range []struct {
		id, slug string
		waits    int
		note     string
	}{
		{"WS_AP_IA_MetadataExchange_004", "ia-004", 0, "Cache-Control: no-store: the second credential needs a new fetch at once."},
		// Each wait is 20 s of fcaf-observe-wallet; the fixture's max-age is 60 s and the gap
		// is measured from the Wallet's first fetch, so four waits leave a margin.
		{"WS_AP_IA_MetadataExchange_005", "ia-005", 4, "Cache-Control: max-age=60: the second credential comes after it expired."},
	} {
		first, err := typefixtures.Request(tc.id)
		if err != nil {
			return err
		}
		second, err := typefixtures.Reused(tc.id, "${{ create-first.outputs.body.session_id }}")
		if err != nil {
			return err
		}
		withDocumentNumber(first, "CREDIMI-FCAF-CACHE-"+tc.slug+"-1")
		withDocumentNumber(second, "CREDIMI-FCAF-CACHE-"+tc.slug+"-2")
		http := func(id, method, url string, body any) map[string]any {
			with := map[string]any{"method": method, "url": url, "expected_status": 200}
			if body != nil {
				with["expected_status"] = 201
				with["headers"] = map[string]any{"Content-Type": "application/json"}
				with["body"] = body
			}
			return map[string]any{"id": id, "use": "http-request", "with": with}
		}
		wallet := func(id, action string, parameters map[string]any, keepGoing bool) map[string]any {
			with := map[string]any{
				"action_id":  action,
				"version_id": "installed_from_external_source",
			}
			if parameters != nil {
				with["parameters"] = parameters
			}
			step := map[string]any{"id": id, "use": "mobile-automation", "with": with}
			if keepGoing {
				step["continue_on_error"] = true
			}
			return step
		}
		issuer := "${fixture.issuer_url}/sessions"
		steps := []any{
			http("create-first", "POST", issuer, first),
			wallet(
				"offer-first",
				issuanceAction,
				map[string]any{"deeplink": "${{ create-first.outputs.body.deeplink }}"},
				true,
			),
			http("fetch-first", "GET", issuer+"/${{ create-first.outputs.body.session_id }}", nil),
			http(
				"fetch-first-requests-before",
				"GET",
				issuer+"/${{ create-first.outputs.body.session_id }}/requests",
				nil,
			),
		}
		for i := 1; i <= tc.waits; i++ {
			steps = append(steps, wallet(fmt.Sprintf("wait-%d", i), observeAction, nil, false))
		}
		steps = append(
			steps,
			http("create-second", "POST", issuer, second),
			wallet(
				"offer-second",
				issuanceAction,
				map[string]any{"deeplink": "${{ create-second.outputs.body.deeplink }}"},
				true,
			),
			http(
				"fetch-second",
				"GET",
				issuer+"/${{ create-second.outputs.body.session_id }}",
				nil,
			),
			http(
				"fetch-first-requests-after",
				"GET",
				issuer+"/${{ create-first.outputs.body.session_id }}/requests",
				nil,
			),
			map[string]any{
				"id":  "run-fcaf-validators",
				"use": "fcaf-validation",
				"with": map[string]any{
					"suite":    "wallet_solution/attestation_provider",
					"test_ids": []any{tc.id},
					"pipeline_outputs": map[string]any{
						"pipeline.ap.type-metadata-" + tc.slug: map[string]any{
							"output": map[string]any{
								"refetch": map[string]any{
									"first": map[string]any{
										"issuer_session":     "${{ fetch-first.outputs.body | optional }}",
										"wallet_screenshots": "${{ offer-first.outputs.flow_output.maestro_screenshot_urls | optional }}",
									},
									"second": map[string]any{
										"issuer_session":     "${{ fetch-second.outputs.body | optional }}",
										"wallet_screenshots": "${{ offer-second.outputs.flow_output.maestro_screenshot_urls | optional }}",
									},
									"requests_before": "${{ fetch-first-requests-before.outputs.body | optional }}",
									"requests_after":  "${{ fetch-first-requests-after.outputs.body | optional }}",
								},
							},
						},
					},
				},
			},
		)
		scenario := map[string]any{
			"name": "FCAF attestation provider Type Metadata caching " + tc.slug,
			"runtime": map[string]any{
				"fixture": map[string]any{
					"issuer_url":   "https://test-issuer-verifier.credimi.io",
					"verifier_url": "https://test-issuer-verifier.credimi.io",
					"log_checker":  "capture-wallet",
				},
				"temporal": map[string]any{"activity_options": map[string]any{
					"schedule_to_close_timeout": "50m", "start_to_close_timeout": "50m",
					"retry_policy": map[string]any{"maximum_attempts": 1},
				}},
			},
			"steps": steps,
		}
		encoded, err := yaml.Marshal(scenario)
		if err != nil {
			return err
		}
		header := "# SPDX-FileCopyrightText: 2026 Forkbomb BV\n#\n# SPDX-License-Identifier: AGPL-3.0-or-later\n" +
			"# Generated by go run ./cmd/fcaf-type-metadata --write-cache-scenarios.\n" +
			"# " + tc.note + "\n" +
			"# The second credential carries type_metadata.reuse_session: it serves nothing, so each fetch of\n" +
			"# the Type Metadata stays on the first session's ledger, read before and after the second issuance.\n\n"
		path := filepath.Join(
			scenarioDirectory,
			"fcaf-wallet-solution-attestation-provider-type-metadata-"+tc.slug+".yaml",
		)
		content := append([]byte(header), encoded...)
		if existing, err := os.ReadFile(path); err == nil && !bytes.Equal(existing, content) {
			return fmt.Errorf("refusing to overwrite %s", path)
		}
		if err := os.WriteFile(path, content, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// withDocumentNumber marks a credential so it can be told from the wallet's others.
func withDocumentNumber(request map[string]any, number string) {
	edits, _ := request["claim_edits"].(map[string]any)
	if edits == nil {
		edits = map[string]any{}
		request["claim_edits"] = edits
	}
	sets, _ := edits["set"].([]any)
	edits["set"] = append(
		sets,
		map[string]any{"name": "document_number", "value": number, "sd": true},
	)
}
