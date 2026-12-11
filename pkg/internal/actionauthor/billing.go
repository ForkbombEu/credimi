// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package actionauthor

import "github.com/pocketbase/pocketbase/core"

// Who pays a session's model calls.
const (
	// BillingRunner: the runner's own key, metered by the runner's pools.
	BillingRunner = "runner"
	// BillingLinked: the organization's linked Claude organization.
	BillingLinked = "linked"
)

// BillingOptions lists who may pay a session of orgID on runner, the default
// first. Empty: the runner is not offered to the organization. A linked
// organization always pays itself on an admin-managed runner of another
// organization, and chooses (linked by default) on its own runners.
func BillingOptions(runner *core.Record, orgID string, orgLinked, linkedEnabled bool) []string {
	own := runner.GetString("owner") == orgID
	linked := linkedEnabled && orgLinked && runner.GetBool("agent_linked_billing") &&
		(own || runner.GetBool("admin_managed"))
	switch {
	case linked && !own:
		return []string{BillingLinked}
	case linked:
		return []string{BillingLinked, BillingRunner}
	case AllowanceFor(runner, orgID).Offered():
		return []string{BillingRunner}
	}
	return nil
}

// MayHoldSessions reports whether runner can hold sessions of orgID under
// either billing, linked or not today.
func MayHoldSessions(runner *core.Record, orgID string) bool {
	return AllowanceFor(runner, orgID).Offered() ||
		(runner.GetBool("agent_linked_billing") &&
			(runner.GetString("owner") == orgID || runner.GetBool("admin_managed")))
}
