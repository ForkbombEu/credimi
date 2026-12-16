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

// GrantBilling is the billing a session grant carries: BillingLinked, or
// empty for the runner's key, so that grants of sessions the runner pays stay
// as they were before linked billing.
func GrantBilling(billing string) string {
	if billing == BillingLinked {
		return BillingLinked
	}
	return ""
}

// LinkedBillingRunner reports whether runner may run sessions of orgID paid
// by the organization's linked Claude organization: it can call Anthropic
// with an organization's token, and it is the organization's own runner or
// an admin-managed one.
func LinkedBillingRunner(runner *core.Record, orgID string) bool {
	return runner.GetBool("agent_linked_billing") &&
		(runner.GetString("owner") == orgID || runner.GetBool("admin_managed"))
}

// BillingOptions lists who may pay a session of orgID on runner, the default
// first. Empty: the runner is not offered to the organization. A linked
// organization always pays itself on an admin-managed runner of another
// organization, and chooses (linked by default) on its own runners.
func BillingOptions(runner *core.Record, orgID string, orgLinked bool) []string {
	own := runner.GetString("owner") == orgID
	linked := orgLinked && LinkedBillingRunner(runner, orgID)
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
	return AllowanceFor(runner, orgID).Offered() || LinkedBillingRunner(runner, orgID)
}
