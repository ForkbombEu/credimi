// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package pb

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/forkbombeu/credimi/pkg/internal/claudebilling"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"
	"github.com/stretchr/testify/require"
)

// fakeClaudeAnthropic answers revoke and analytics calls and records them;
// onRevoke, when set, runs before a revoke is answered.
type fakeClaudeAnthropic struct {
	mu           sync.Mutex
	revoked      []string
	usage        map[string]int64
	usageQueries int
	onRevoke     func()
}

func (f *fakeClaudeAnthropic) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	switch r.URL.Path {
	case "/v1/oauth/revoke":
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.revoked = append(f.revoked, body["connection_id"])
		if f.onRevoke != nil {
			f.onRevoke()
		}
		_, _ = w.Write([]byte(`{"revoked_connection_ids":["conn"]}`))
	case "/v1/organizations/analytics/usage":
		f.usageQueries++
		type row struct {
			Group map[string]string `json:"group"`
			Usage map[string]int64  `json:"usage"`
		}
		data := []row{}
		for _, id := range r.URL.Query()["user_profile_ids[]"] {
			if tokens, ok := f.usage[id]; ok {
				data = append(data, row{
					Group: map[string]string{"user_profile_id": id},
					Usage: map[string]int64{"total_tokens": tokens},
				})
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data, "has_more": false})
	default:
		http.NotFound(w, r)
	}
}

func newClaudeBillingMaintenanceFixture(
	t *testing.T,
	fake *fakeClaudeAnthropic,
) (*tests.TestApp, *claudebilling.Client, claudebilling.Config) {
	t.Helper()
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	cfg, err := claudebilling.NewTestConfig(srv.URL, srv.URL)
	require.NoError(t, err)
	app, err := tests.NewTestApp(testDataDir)
	require.NoError(t, err)
	t.Cleanup(app.Cleanup)
	return app, claudebilling.New(cfg), cfg
}

func claudeBillingOrg(t *testing.T, app core.App, name string) *core.Record {
	t.Helper()
	org, err := app.FindFirstRecordByData("organizations", "name", name)
	require.NoError(t, err)
	return org
}

func linkClaudeBillingOrg(
	t *testing.T,
	app core.App,
	org *core.Record,
	profile string,
	linkedAt time.Time,
) {
	t.Helper()
	org.Set("claude_user_profile_id", profile)
	org.Set("claude_connection_id", "conn_"+profile)
	org.Set("claude_link_status", "linked")
	org.Set("claude_linked_at", linkedAt)
	require.NoError(t, app.Save(org))
}

func addClaudeBillingUsage(
	t *testing.T,
	app core.App,
	orgID string,
	tokens int64,
	created time.Time,
) {
	t.Helper()
	row := core.NewRecord(mustFindCollection(t, app, "claude_billing_usage"))
	row.Set("organization", orgID)
	row.Set("session_id", "session-"+orgID)
	row.Set("total_tokens", tokens)
	require.NoError(t, app.Save(row))
	_, err := app.DB().Update(
		"claude_billing_usage",
		dbx.Params{"created": claudebilling.StoredTime(created)},
		dbx.HashExp{"id": row.Id},
	).Execute()
	require.NoError(t, err)
}

func captureClaudeBillingLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &buf
}

func TestClaudeBillingMaintenanceUnlinksIdleOrganizations(t *testing.T) {
	fake := &fakeClaudeAnthropic{}
	app, client, cfg := newClaudeBillingMaintenanceFixture(t, fake)
	cfg.AnalyticsAPIKey = ""
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	old := now.AddDate(0, 0, -45)

	idle := claudeBillingOrg(t, app, "userA's organization")
	used := claudeBillingOrg(t, app, "userB's organization")
	fresh := claudeBillingOrg(t, app, "userC's organization")
	linkClaudeBillingOrg(t, app, idle, "uprof_idle", old)
	linkClaudeBillingOrg(t, app, used, "uprof_used", old)
	linkClaudeBillingOrg(t, app, fresh, "uprof_fresh", now.AddDate(0, 0, -2))
	addClaudeBillingUsage(t, app, idle.Id, 500, now.AddDate(0, 0, -40))
	addClaudeBillingUsage(t, app, used.Id, 500, now.AddDate(0, 0, -3))

	var m claudeBillingMaintenance
	m.run(context.Background(), app, client, cfg, now)

	require.Equal(t, []string{"conn_uprof_idle"}, fake.revoked)
	require.Zero(t, fake.usageQueries)

	idle, err := app.FindRecordById("organizations", idle.Id)
	require.NoError(t, err)
	require.Equal(t, "unlinked", idle.GetString("claude_link_status"))
	require.Empty(t, idle.GetString("claude_connection_id"))
	require.Equal(t, "uprof_idle", idle.GetString("claude_user_profile_id"))
	require.Equal(t, "unlinked_idle", idle.GetString("claude_link_error"))

	for _, id := range []string{used.Id, fresh.Id} {
		org, err := app.FindRecordById("organizations", id)
		require.NoError(t, err)
		require.Equal(t, "linked", org.GetString("claude_link_status"))
		require.NotEmpty(t, org.GetString("claude_connection_id"))
	}
}

func TestClaudeBillingMaintenanceIdleUnlinkKeepsANewLink(t *testing.T) {
	fake := &fakeClaudeAnthropic{}
	app, client, cfg := newClaudeBillingMaintenanceFixture(t, fake)
	cfg.AnalyticsAPIKey = ""
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	idle := claudeBillingOrg(t, app, "userA's organization")
	linkClaudeBillingOrg(t, app, idle, "uprof_idle", now.AddDate(0, 0, -45))
	// The owner links again while the idle link is being revoked. The hook
	// runs on the fake server's goroutine, where require cannot stop the test.
	fake.onRevoke = func() {
		org, err := app.FindRecordById("organizations", idle.Id)
		if err != nil {
			t.Errorf("find organization: %v", err)
			return
		}
		org.Set("claude_connection_id", "conn_new")
		org.Set("claude_linked_at", now)
		if err := app.Save(org); err != nil {
			t.Errorf("relink organization: %v", err)
		}
	}

	var m claudeBillingMaintenance
	m.run(context.Background(), app, client, cfg, now)

	require.Equal(t, []string{"conn_uprof_idle"}, fake.revoked)
	org, err := app.FindRecordById("organizations", idle.Id)
	require.NoError(t, err)
	require.Equal(t, "linked", org.GetString("claude_link_status"))
	require.Equal(t, "conn_new", org.GetString("claude_connection_id"))
	require.Empty(t, org.GetString("claude_link_error"))
}

func TestClaudeBillingMaintenanceIdleUnlinkDisabled(t *testing.T) {
	fake := &fakeClaudeAnthropic{}
	app, client, cfg := newClaudeBillingMaintenanceFixture(t, fake)
	cfg.AnalyticsAPIKey = ""
	cfg.IdleDays = 0
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	org := claudeBillingOrg(t, app, "userA's organization")
	linkClaudeBillingOrg(t, app, org, "uprof_idle", now.AddDate(-1, 0, 0))

	var m claudeBillingMaintenance
	m.run(context.Background(), app, client, cfg, now)

	require.Empty(t, fake.revoked)
}

func TestClaudeBillingMaintenanceReconciliation(t *testing.T) {
	logs := captureClaudeBillingLogs(t)
	fake := &fakeClaudeAnthropic{usage: map[string]int64{
		"uprof_over":  200000, // ledger 100000: limit 120000
		"uprof_close": 120000, // ledger 100000: exactly the limit
		"uprof_small": 9000,   // no ledger: below the 10000 slack
	}}
	app, client, cfg := newClaudeBillingMaintenanceFixture(t, fake)
	cfg.IdleDays = 0
	now := time.Date(2026, 12, 4, 3, 0, 0, 0, time.UTC)
	day := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)

	over := claudeBillingOrg(t, app, "userA's organization")
	closeOrg := claudeBillingOrg(t, app, "userB's organization")
	small := claudeBillingOrg(t, app, "userC's organization")
	linkClaudeBillingOrg(t, app, over, "uprof_over", day)
	linkClaudeBillingOrg(t, app, closeOrg, "uprof_close", day)
	linkClaudeBillingOrg(t, app, small, "uprof_small", day)
	addClaudeBillingUsage(t, app, over.Id, 100000, day.Add(time.Hour))
	addClaudeBillingUsage(t, app, closeOrg.Id, 60000, day)
	addClaudeBillingUsage(t, app, closeOrg.Id, 40000, day.Add(23*time.Hour))
	// Outside day D: not part of its ledger.
	addClaudeBillingUsage(t, app, over.Id, 500000, day.AddDate(0, 0, 1))
	addClaudeBillingUsage(t, app, over.Id, 500000, day.Add(-time.Second))

	var m claudeBillingMaintenance
	m.run(context.Background(), app, client, cfg, now)

	require.Equal(t, 1, fake.usageQueries)
	alerts := claudeBillingAlerts(t, logs)
	require.Len(t, alerts, 1)
	require.Equal(t, over.Id, alerts[0]["organization"])
	require.Equal(t, "uprof_over", alerts[0]["profile"])
	require.Equal(t, "2026-12-02", alerts[0]["day"])
	require.InDelta(t, 200000, alerts[0]["anthropic_tokens"], 0)
	require.InDelta(t, 100000, alerts[0]["ledger_tokens"], 0)

	logs.Reset()
	m.run(context.Background(), app, client, cfg, now.Add(20*time.Hour))
	require.Equal(t, 1, fake.usageQueries)
	require.Empty(t, claudeBillingAlerts(t, logs))
}

func TestClaudeBillingMaintenanceReconciliationWithoutLedger(t *testing.T) {
	logs := captureClaudeBillingLogs(t)
	fake := &fakeClaudeAnthropic{usage: map[string]int64{"uprof_a": 200000}}
	app, client, cfg := newClaudeBillingMaintenanceFixture(t, fake)
	cfg.IdleDays = 0
	now := time.Date(2026, 12, 4, 3, 0, 0, 0, time.UTC)
	org := claudeBillingOrg(t, app, "userA's organization")
	linkClaudeBillingOrg(t, app, org, "uprof_a", now.AddDate(0, 0, -10))

	var m claudeBillingMaintenance
	m.run(context.Background(), app, client, cfg, now)

	alerts := claudeBillingAlerts(t, logs)
	require.Len(t, alerts, 1)
	require.Equal(t, org.Id, alerts[0]["organization"])
	require.InDelta(t, 200000, alerts[0]["anthropic_tokens"], 0)
	require.InDelta(t, 0, alerts[0]["ledger_tokens"], 0)
}

func claudeBillingAlerts(t *testing.T, logs *bytes.Buffer) []map[string]any {
	t.Helper()
	var alerts []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(logs.String()), "\n") {
		if line == "" {
			continue
		}
		var entry map[string]any
		require.NoError(t, json.Unmarshal([]byte(line), &entry))
		if entry["msg"] == "claude billing usage without matching sessions" {
			require.Equal(t, "ERROR", entry["level"])
			alerts = append(alerts, entry)
		}
	}
	return alerts
}
