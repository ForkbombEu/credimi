// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package pb

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/forkbombeu/credimi/pkg/internal/claudebilling"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/types"
)

const (
	claudeBillingMaintenanceCancelStoreKey = "claude_billing_maintenance_cancel"
	claudeBillingMaintenanceDelay          = 10 * time.Minute
	claudeBillingMaintenanceInterval       = 24 * time.Hour
	claudeBillingDayLayout                 = "2006-01-02"
)

// bindClaudeBillingMaintenance runs, 10 minutes after start and then daily,
// the idle unlink of linked organizations and the reconciliation of the
// ledger with Anthropic's usage. It does nothing when Claude billing is off.
func bindClaudeBillingMaintenance(app core.App) {
	app.OnServe().BindFunc(func(se *core.ServeEvent) error {
		cancelClaudeBillingMaintenance(app)

		client, enabled := claudebilling.DefaultClient()
		if !enabled {
			return se.Next()
		}
		cfg, _ := claudebilling.Default()

		ctx, cancel := context.WithCancel(context.Background())
		app.Store().Set(claudeBillingMaintenanceCancelStoreKey, cancel)

		go runClaudeBillingMaintenance(ctx, app, client, cfg)
		return se.Next()
	})

	app.OnTerminate().BindFunc(func(te *core.TerminateEvent) error {
		cancelClaudeBillingMaintenance(app)
		return te.Next()
	})
}

func cancelClaudeBillingMaintenance(app core.App) {
	raw := app.Store().Get(claudeBillingMaintenanceCancelStoreKey)
	cancel, ok := raw.(context.CancelFunc)
	if !ok {
		return
	}
	cancel()
	app.Store().Remove(claudeBillingMaintenanceCancelStoreKey)
}

func runClaudeBillingMaintenance(
	ctx context.Context,
	app core.App,
	client *claudebilling.Client,
	cfg claudebilling.Config,
) {
	var m claudeBillingMaintenance
	timer := time.NewTimer(claudeBillingMaintenanceDelay)
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			m.run(ctx, app, client, cfg, time.Now().UTC())
			timer.Reset(claudeBillingMaintenanceInterval)
		}
	}
}

// claudeBillingMaintenance remembers the last reconciled day, so a run that
// lands on the same day again does not repeat it.
type claudeBillingMaintenance struct {
	lastReconciled string
}

func (m *claudeBillingMaintenance) run(
	ctx context.Context,
	app core.App,
	client *claudebilling.Client,
	cfg claudebilling.Config,
	now time.Time,
) {
	if cfg.IdleDays > 0 {
		unlinkIdleClaudeOrganizations(ctx, app, client, cfg.IdleDays, now)
	}
	if cfg.AnalyticsAPIKey != "" {
		m.reconcile(ctx, app, client, now)
	}
}

// claudeBillingTime formats t as PocketBase stores dates, the format of the
// claude_billing_usage created column and of claude_linked_at.
func claudeBillingTime(t time.Time) string {
	return t.UTC().Format(types.DefaultDateLayout)
}

func unlinkIdleClaudeOrganizations(
	ctx context.Context,
	app core.App,
	client *claudebilling.Client,
	idleDays int,
	now time.Time,
) {
	cutoff := claudeBillingTime(now.AddDate(0, 0, -idleDays))
	var orgs []*core.Record
	err := app.RecordQuery("organizations").
		AndWhere(dbx.HashExp{"claude_link_status": "linked"}).
		AndWhere(dbx.NewExp("[[claude_linked_at]] < {:cutoff}", dbx.Params{"cutoff": cutoff})).
		AndWhere(dbx.NewExp(
			"NOT EXISTS (SELECT 1 FROM claude_billing_usage u"+
				" WHERE u.organization = [[organizations.id]] AND u.created >= {:cutoff})",
			dbx.Params{"cutoff": cutoff},
		)).
		All(&orgs)
	if err != nil {
		slog.Warn("claude billing idle unlink: list organizations failed", "error", err)
		return
	}

	for _, org := range orgs {
		if err := client.Unlink(ctx, org.GetString("claude_user_profile_id")); err != nil {
			slog.Warn("claude billing idle unlink failed", "organization", org.Id, "error", err)
			continue
		}
		org.Set("claude_link_status", "unlinked")
		org.Set("claude_connection_id", "")
		org.Set("claude_link_error", fmt.Sprintf("unlinked after %d days without use", idleDays))
		if err := app.Save(org); err != nil {
			slog.Warn(
				"claude billing idle unlink: save failed",
				"organization",
				org.Id,
				"error",
				err,
			)
			continue
		}
		slog.Info("claude billing idle unlink", "organization", org.Id, "idle_days", idleDays)
	}
}

// reconcile compares, for the UTC day two days ago (analytics lag up to
// 24 h), Anthropic's tokens per profile with the ledger, and logs an error for
// each organization billed well beyond its ledger.
func (m *claudeBillingMaintenance) reconcile(
	ctx context.Context,
	app core.App,
	client *claudebilling.Client,
	now time.Time,
) {
	from := now.UTC().Truncate(24*time.Hour).AddDate(0, 0, -2)
	to := from.AddDate(0, 0, 1)
	day := from.Format(claudeBillingDayLayout)
	if day == m.lastReconciled {
		return
	}

	var orgs []struct {
		ID      string `db:"id"`
		Profile string `db:"claude_user_profile_id"`
	}
	err := app.DB().NewQuery(
		"SELECT id, claude_user_profile_id FROM organizations WHERE claude_user_profile_id != ''",
	).All(&orgs)
	if err != nil {
		slog.Warn("claude billing reconciliation: list organizations failed", "error", err)
		return
	}
	if len(orgs) == 0 {
		m.lastReconciled = day
		return
	}

	var ledgerRows []struct {
		Organization string `db:"organization"`
		Total        int64  `db:"total"`
	}
	err = app.DB().NewQuery(
		"SELECT organization, COALESCE(SUM(total_tokens), 0) AS total FROM claude_billing_usage" +
			" WHERE created >= {:from} AND created < {:to} GROUP BY organization",
	).Bind(dbx.Params{"from": claudeBillingTime(from), "to": claudeBillingTime(to)}).All(&ledgerRows)
	if err != nil {
		slog.Warn("claude billing reconciliation: read ledger failed", "error", err)
		return
	}
	ledger := make(map[string]int64, len(ledgerRows))
	for _, row := range ledgerRows {
		ledger[row.Organization] = row.Total
	}

	profiles := make([]string, len(orgs))
	for i, org := range orgs {
		profiles[i] = org.Profile
	}
	usage, err := client.ProfileUsage(ctx, profiles, from, to)
	if err != nil {
		slog.Warn("claude billing reconciliation: read Anthropic usage failed", "error", err)
		return
	}

	for _, org := range orgs {
		anthropic := usage[org.Profile]
		ledgerTokens := ledger[org.ID]
		// anthropic > ledger*1.10 + 10000, in integers.
		if anthropic*10 > ledgerTokens*11+100000 {
			slog.Error(
				"claude billing usage without matching sessions",
				"organization", org.ID,
				"profile", org.Profile,
				"day", day,
				"anthropic_tokens", anthropic,
				"ledger_tokens", ledgerTokens,
			)
		}
	}
	m.lastReconciled = day
}
