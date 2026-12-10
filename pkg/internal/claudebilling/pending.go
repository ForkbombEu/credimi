// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package claudebilling

import (
	"time"

	"github.com/forkbombeu/credimi/pkg/internal/onetime"
)

// PendingLinkTTL is how long a link can be completed: the lifetime of the
// pushed authorization request.
const PendingLinkTTL = 10 * time.Minute

// maxPendingLinks bounds the pending links this process keeps.
const maxPendingLinks = 4096

// maxPendingLinksPerUser bounds the pending links of one user, so a single
// account cannot fill the process-wide bound.
const maxPendingLinksPerUser = 5

// PendingLink is a started link of organization OrganizationID by user
// UserID, completed with the PKCE Verifier until Expires, in the browser
// holding BrowserNonce. RedirectURI is the callback its authorization request
// named, which the code exchange must repeat.
type PendingLink struct {
	OrganizationID string
	UserID         string
	Verifier       string
	BrowserNonce   string
	RedirectURI    string
	Expires        time.Time
}

// NewPendingLinks returns an empty store of pending links by OAuth state,
// at most maxPendingLinksPerUser per user. A restart drops them and owners
// link again.
func NewPendingLinks() *onetime.Store[PendingLink] {
	return onetime.New(
		maxPendingLinks,
		maxPendingLinksPerUser,
		func(l PendingLink) string { return l.UserID },
		func(l PendingLink) time.Time { return l.Expires },
	)
}
