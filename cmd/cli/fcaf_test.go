// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package cli

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/forkbombeu/credimi/pkg/fcaf/walletroles"
	"github.com/stretchr/testify/require"
)

func TestRetryableFCAFQueueStatus(t *testing.T) {
	t.Parallel()

	require.False(t, retryableFCAFQueueStatus(http.StatusOK))
	require.False(t, retryableFCAFQueueStatus(http.StatusBadRequest))
	require.False(t, retryableFCAFQueueStatus(http.StatusUnauthorized))
	require.True(t, retryableFCAFQueueStatus(http.StatusRequestTimeout))
	require.True(t, retryableFCAFQueueStatus(http.StatusTooManyRequests))
	require.True(t, retryableFCAFQueueStatus(http.StatusInternalServerError))
	require.True(t, retryableFCAFQueueStatus(http.StatusServiceUnavailable))
}

func TestRewriteFCAFOrganization(t *testing.T) {
	t.Parallel()

	input := []byte(
		"global_device_id: fcaf-1/usb/device\n" +
			"action_id: fcaf-1/eudiw-beta-wallet/onboarding-1\n",
	)

	t.Run("rewrites to target org", func(t *testing.T) {
		got := string(rewriteFCAFOrganization(input, "acme-org"))
		require.Contains(t, got, "global_device_id: acme-org/usb/device")
		require.Contains(t, got, "action_id: acme-org/eudiw-beta-wallet/onboarding-1")
		require.NotContains(t, got, "fcaf-1/")
	})

	t.Run("keeps source org unchanged", func(t *testing.T) {
		require.Equal(t, string(input), string(rewriteFCAFOrganization(input, fcafSourceOrg)))
	})

	t.Run("empty target org is a no-op", func(t *testing.T) {
		require.Equal(t, string(input), string(rewriteFCAFOrganization(input, "")))
	})
}

func TestWalkFCAFImports(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	write := func(rel, content string) {
		path := filepath.Join(root, rel)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	}
	write("bundle/credentials/issuer/cred.yaml", "yaml: x\n")
	write("bundle/wallet/action.yaml", "yaml: y\n")
	write("bundle/credential-issuers/issuer.yaml", "yaml: z\n")

	paths, err := walkFCAFImports(root, "/credentials/")
	require.NoError(t, err)
	require.Len(t, paths, 1)
	require.Contains(t, paths[0], "credentials")
}

func TestSyncFCAFWalletActionSyncsTags(t *testing.T) {
	tests := []struct {
		name    string
		records []map[string]any
		method  string
		path    string
	}{
		{
			name:    "create",
			records: []map[string]any{},
			method:  http.MethodPost,
			path:    "/api/collections/wallet_actions/records",
		},
		{
			name:    "update",
			records: []map[string]any{{"id": "action-id"}},
			method:  http.MethodPatch,
			path:    "/api/collections/wallet_actions/records/action-id",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var payload map[string]any
			server := newTestServer(
				t,
				http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.Method == http.MethodGet {
						require.Equal(
							t,
							`owner="org-id" && wallet="wallet-id" && name="action"`,
							r.URL.Query().Get("filter"),
						)
						require.NoError(t, json.NewEncoder(w).Encode(map[string]any{
							"items": test.records,
						}))
						return
					}
					require.Equal(t, test.method, r.Method)
					require.Equal(t, test.path, r.URL.Path)
					require.NoError(t, json.NewDecoder(r.Body).Decode(&payload))
				}),
			)
			defer server.Close()
			restoreDefaults := overrideHTTPDefaults(server)
			defer restoreDefaults()

			err := syncFCAFWalletAction(
				context.Background(),
				"token",
				"org-id",
				"wallet-id",
				fcafWalletActionRef{
					Name:     "action",
					Category: "other",
					Tags:     "fcaf, ws_rp, helper",
				},
				"code",
			)
			require.NoError(t, err)
			require.Equal(t, "fcaf, ws_rp, helper", payload["tags"])
		})
	}
}

func TestRunWalletFCAFBuildsThePipelineOnCredimi(t *testing.T) {
	var payload map[string]any
	server := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "Bearer token", r.Header.Get("Authorization"))
		switch r.URL.Path {
		case "/api/action-author/fcaf-pipeline":
			require.Equal(t, http.MethodPost, r.Method)
			require.NoError(t, json.NewDecoder(r.Body).Decode(&payload))
			require.NoError(t, json.NewEncoder(w).Encode(map[string]any{
				"pipeline":    "acme/fcaf-relying-party-validation-wallet-1-scenarios",
				"ticket_id":   "ticket",
				"device_id":   "acme/runner/pixel",
				"status":      "running",
				"workflow_id": "wf",
				"run_id":      "run",
				"run_url":     "https://credimi.test/my/tests/runs/wf/run",
				"skipped": []any{
					map[string]any{"scenario": "s.yaml", "missing_roles": []any{"r"}},
				},
				"test_count": 3,
			}))
		case "/api/pipeline/queue/ticket":
			_, _ = w.Write([]byte(`{"ticket_id":"ticket","status":"not_found"}`))
		case "/api/my/workflows/wf/runs/run":
			_, _ = w.Write(
				[]byte(
					`{"workflowExecutionInfo":{"status":"WORKFLOW_EXECUTION_STATUS_COMPLETED"}}`,
				),
			)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	restoreDefaults := overrideHTTPDefaults(server)
	defer restoreDefaults()
	wallet, device, scenarios := fcafWallet, fcafDeviceID, fcafScenarios
	timeout, interval, output := fcafTimeout, fcafInterval, fcafOutput
	t.Cleanup(func() {
		fcafWallet, fcafDeviceID, fcafScenarios = wallet, device, scenarios
		fcafTimeout, fcafInterval, fcafOutput = timeout, interval, output
	})
	fcafWallet = "acme/wallet/1-0"
	fcafDeviceID = "acme/runner/pixel"
	fcafScenarios = []string{"s.yaml"}
	fcafTimeout, fcafInterval, fcafOutput = time.Minute, time.Millisecond, ""

	run, err := runWalletFCAF(context.Background(), "token")
	require.NoError(t, err)
	require.Equal(t, map[string]any{
		"wallet_version_identifier": "acme/wallet/1-0",
		"device_id":                 "acme/runner/pixel",
		"scenarios":                 []any{"s.yaml"},
	}, payload)
	require.Equal(t, "completed", run.Status)
	require.Equal(t, "wf", run.WorkflowID)
	require.Equal(t, "fcaf-relying-party-validation-wallet-1-scenarios", run.Name)
}

// TestWaitFCAFTicketReportsHowTheRunEnded pins that a ticket's end is read
// from the queue while the run waits there, and from the run's Temporal
// status once the ticket left the queue after the run started.
func TestWaitFCAFTicketReportsHowTheRunEnded(t *testing.T) {
	for _, tc := range []struct {
		name       string
		queue      []string
		runs       []string
		wantStatus string
		wantError  string
		wantErr    string
	}{
		{
			name: "a failed run",
			queue: []string{
				`{"ticket_id":"ticket","status":"running","workflow_id":"wf","run_id":"run"}`,
				`{"ticket_id":"ticket","status":"not_found"}`,
			},
			runs: []string{
				`{"workflowExecutionInfo":{"status":"WORKFLOW_EXECUTION_STATUS_FAILED"},` +
					`"failure_reason":"boom"}`,
			},
			wantStatus: "failed",
			wantError:  "boom",
		},
		{
			name:    "a ticket whose run start was never seen",
			queue:   []string{`{"ticket_id":"ticket","status":"not_found"}`},
			wantErr: "left the queue without the CLI seeing its run start",
		},
		{
			name: "a run terminated after running",
			queue: []string{
				`{"ticket_id":"ticket","status":"running","workflow_id":"wf","run_id":"run"}`,
				`{"ticket_id":"ticket","status":"not_found"}`,
			},
			runs: []string{
				`{"workflowExecutionInfo":{"status":"WORKFLOW_EXECUTION_STATUS_RUNNING"}}`,
				`{"workflowExecutionInfo":{"status":"WORKFLOW_EXECUTION_STATUS_TERMINATED"}}`,
			},
			wantStatus: "terminated",
		},
		{
			name: "a ticket that failed in the queue",
			queue: []string{
				`{"ticket_id":"ticket","status":"failed","error_message":"queue wait timed out"}`,
			},
			wantStatus: "failed",
			wantError:  "queue wait timed out",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			next := func(answers []string, served *int) string {
				answer := answers[min(*served, len(answers)-1)]
				*served++
				return answer
			}
			queueServed, runServed := 0, 0
			server := newTestServer(
				t,
				http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					switch r.URL.Path {
					case "/api/pipeline/queue/ticket":
						_, _ = w.Write([]byte(next(tc.queue, &queueServed)))
					case "/api/my/workflows/wf/runs/run":
						require.NotEmpty(t, tc.runs, "the run is read only after it started")
						_, _ = w.Write([]byte(next(tc.runs, &runServed)))
					default:
						t.Errorf("unexpected request %s", r.URL.Path)
						w.WriteHeader(http.StatusNotFound)
					}
				}),
			)
			restoreDefaults := overrideHTTPDefaults(server)
			defer restoreDefaults()
			timeout, interval, output := fcafTimeout, fcafInterval, fcafOutput
			t.Cleanup(func() { fcafTimeout, fcafInterval, fcafOutput = timeout, interval, output })
			fcafTimeout, fcafInterval, fcafOutput = time.Minute, time.Millisecond, ""

			var run fcafRun
			err := waitFCAFTicket(context.Background(), "token", &run, pipelineQueueResponse{
				Status:    "queued",
				TicketID:  "ticket",
				DeviceIDs: []string{"acme/runner/pixel"},
			})
			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.wantStatus, run.Status)
			require.Equal(t, tc.wantError, run.Error)
			require.False(t, run.FinishedAt.IsZero())
		})
	}
}

func TestRecordFCAFRunCountsRunStatuses(t *testing.T) {
	output := fcafOutput
	t.Cleanup(func() { fcafOutput = output })
	fcafOutput = ""
	var report fcafReport
	for _, status := range []string{
		"completed",
		"failed", "canceled", "terminated", "timed_out",
		"error", "continued_as_new",
	} {
		require.NoError(t, recordFCAFRun(&report, fcafRun{Name: status, Status: status}, status))
	}
	require.Equal(t, 1, report.Passed)
	require.Equal(t, 4, report.Failed)
	require.Equal(t, 2, report.Errors)
	require.Len(t, report.Runs, 7)
}

// TestRunWalletFCAFReportFailsWhenTheEndpointFails pins that --wallet exits
// non-zero with the endpoint's answer when Credimi refuses the build.
func TestRunWalletFCAFReportFailsWhenTheEndpointFails(t *testing.T) {
	const refusal = `{"message":"only an owner of the organization can build and run ` +
		`its FCAF pipelines"}`
	server := newTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(refusal))
	}))
	defer server.Close()
	restoreDefaults := overrideHTTPDefaults(server)
	defer restoreDefaults()
	wallet, device, output := fcafWallet, fcafDeviceID, fcafOutput
	t.Cleanup(func() { fcafWallet, fcafDeviceID, fcafOutput = wallet, device, output })
	fcafWallet, fcafDeviceID, fcafOutput = "acme/wallet/1-0", "acme/runner/pixel", ""

	err := runWalletFCAFReport(context.Background(), "token")
	require.ErrorContains(t, err, "HTTP 403")
	require.ErrorContains(t, err, "only an owner of the organization")
}

func TestApplyFCAFWalletFlags(t *testing.T) {
	wallet, scenarios, timeout := fcafWallet, fcafScenarios, fcafTimeout
	t.Cleanup(func() { fcafWallet, fcafScenarios, fcafTimeout = wallet, scenarios, timeout })

	fcafWallet, fcafScenarios = "", []string{"s.yaml"}
	require.ErrorContains(t, applyFCAFWalletFlags(false), "--scenarios needs --wallet")

	fcafWallet, fcafTimeout = "acme/wallet/1-0", time.Minute
	require.NoError(t, applyFCAFWalletFlags(true))
	require.Equal(t, time.Minute, fcafTimeout, "an explicit --timeout stays")
	require.NoError(t, applyFCAFWalletFlags(false))
	require.Equal(t, fcafWalletTimeout, fcafTimeout)
}

func TestCheckFCAFCredentialTwins(t *testing.T) {
	t.Parallel()

	twins, err := walletroles.ParseCredentialTwins([]byte(
		`[{"issuer_configuration_id":"eu-pid-device-bound","credential_configuration_ids":[` +
			`"urn:eu.europa.ec.eudi:pid:1.sd-jwt.key-attestation-required",` +
			`"urn:eu.europa.ec.eudi:pid:1.mdoc.key-attestation-required"]},` +
			`{"issuer_configuration_id":"eu-pid-jwt-proof-only","credential_configuration_ids":[` +
			`"urn:eu.europa.ec.eudi:pid:1.sd-jwt.jwt-proof",` +
			`"urn:eu.europa.ec.eudi:pid:1.mdoc.jwt-proof"]}]`,
	))
	require.NoError(t, err)
	paths, err := walkFCAFImports(
		filepath.Join("..", "..", "config_templates", "fcaf", "imports"),
		"/credentials/",
	)
	require.NoError(t, err)
	require.NoError(t, checkFCAFCredentialTwins(paths, twins))

	swapped := twins
	swapped.Configurations = map[string]string{
		"urn:eu.europa.ec.eudi:pid:1.sd-jwt.key-attestation-required": "urn:eu.europa.ec.eudi:pid:1.mdoc.jwt-proof",
		"urn:eu.europa.ec.eudi:pid:1.mdoc.key-attestation-required":   "urn:eu.europa.ec.eudi:pid:1.sd-jwt.jwt-proof",
	}
	require.ErrorContains(
		t,
		checkFCAFCredentialTwins(paths, swapped),
		"does not match capture /fcaf twin of",
	)
}
