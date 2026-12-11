// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package actionauthor

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBillingOptions(t *testing.T) {
	app, runner, ownOrg, otherOrg := usageFixture(t)
	cases := []struct {
		name          string
		org           string
		adminManaged  bool
		linkedBilling bool
		othersTokens  int
		orgLinked     bool
		enabled       bool
		want          []string
	}{
		{"own linked", ownOrg, false, true, 0, true, true, []string{BillingLinked, BillingRunner}},
		{"own not linked", ownOrg, false, true, 0, false, true, []string{BillingRunner}},
		{"own linked, runner without linked billing", ownOrg, false, false, 0, true, true,
			[]string{BillingRunner}},
		{"admin-managed foreign linked", otherOrg, true, true, 100, true, true,
			[]string{BillingLinked}},
		{"admin-managed foreign linked, no allowance", otherOrg, true, true, 0, true, true,
			[]string{BillingLinked}},
		{"admin-managed foreign not linked", otherOrg, true, true, 100, false, true,
			[]string{BillingRunner}},
		{
			"admin-managed foreign not linked, no allowance",
			otherOrg,
			true,
			true,
			0,
			false,
			true,
			nil,
		},
		{"tenant foreign linked with allowance", otherOrg, false, true, 100, true, true,
			[]string{BillingRunner}},
		{"tenant foreign linked without allowance", otherOrg, false, true, 0, true, true, nil},
		{"feature off, own", ownOrg, false, true, 0, true, false, []string{BillingRunner}},
		{"feature off, admin-managed foreign", otherOrg, true, true, 100, true, false,
			[]string{BillingRunner}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			runner.Set("admin_managed", tc.adminManaged)
			runner.Set("agent_linked_billing", tc.linkedBilling)
			runner.Set("agent_others_daily_tokens", tc.othersTokens)
			require.NoError(t, app.Save(runner))
			assert.Equal(t, tc.want, BillingOptions(runner, tc.org, tc.orgLinked, tc.enabled))
		})
	}
}

func TestMayHoldSessions(t *testing.T) {
	_, runner, ownOrg, otherOrg := usageFixture(t)
	runner.Set("agent_others_daily_tokens", 0)
	assert.True(t, MayHoldSessions(runner, ownOrg))
	assert.False(t, MayHoldSessions(runner, otherOrg))
	runner.Set("admin_managed", true)
	assert.False(t, MayHoldSessions(runner, otherOrg))
	runner.Set("agent_linked_billing", true)
	assert.True(t, MayHoldSessions(runner, otherOrg))
}
