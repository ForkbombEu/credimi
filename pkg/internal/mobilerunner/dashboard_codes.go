// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package mobilerunner

import (
	"time"

	"github.com/forkbombeu/credimi/pkg/internal/onetime"
)

// DashboardCodeTTL is how long a dashboard sign-in code can be redeemed.
const DashboardCodeTTL = 60 * time.Second

// maxDashboardCodes bounds the pending codes this process keeps.
const maxDashboardCodes = 4096

// maxDashboardCodesPerUser bounds the pending codes of one user, so a single
// account cannot fill the process-wide bound.
const maxDashboardCodesPerUser = 5

// DashboardCode is a pending sign-in to a runner's dashboard: the user with
// record UserID in AuthCollection may sign in to the dashboard of the runner
// with record ID RunnerID until Expires. ReturnTo is the dashboard callback
// the code was sent to; only that dashboard may redeem it.
type DashboardCode struct {
	RunnerID       string
	UserID         string
	AuthCollection string
	ReturnTo       string
	Expires        time.Time
}

// NewDashboardCodeStore returns an empty store of pending sign-ins by code,
// at most maxDashboardCodesPerUser per user. A restart drops them and users
// sign in again.
func NewDashboardCodeStore() *onetime.Store[DashboardCode] {
	return onetime.New(
		maxDashboardCodes,
		maxDashboardCodesPerUser,
		func(c DashboardCode) string { return c.AuthCollection + "/" + c.UserID },
		func(c DashboardCode) time.Time { return c.Expires },
	)
}
