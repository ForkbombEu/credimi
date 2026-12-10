// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package claudebilling

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"sync"
	"time"
)

// PendingLinkTTL is how long a link can be completed: the lifetime of the
// pushed authorization request.
const PendingLinkTTL = 10 * time.Minute

// maxPendingLinks bounds the pending links this process keeps.
const maxPendingLinks = 4096

// maxPendingLinksPerUser bounds the pending links of one user, so a single
// account cannot fill the process-wide bound.
const maxPendingLinksPerUser = 5

// ErrTooManyLinks is returned when maxPendingLinks unexpired links are pending.
var ErrTooManyLinks = errors.New("too many pending Claude links")

// ErrTooManyUserLinks is returned when the user already has
// maxPendingLinksPerUser unexpired links pending.
var ErrTooManyUserLinks = errors.New("too many pending Claude links for the user")

// PendingLink is a started link of organization OrganizationID by user
// UserID, completed with the PKCE Verifier until Expires, in the browser
// holding BrowserNonce.
type PendingLink struct {
	OrganizationID string
	UserID         string
	Verifier       string
	BrowserNonce   string
	Expires        time.Time
}

// PendingLinks holds pending links by OAuth state. It lives in this process's
// memory: a restart drops them and owners link again.
type PendingLinks struct {
	mu    sync.Mutex
	links map[string]PendingLink
}

// NewPendingLinks returns an empty store.
func NewPendingLinks() *PendingLinks {
	return &PendingLinks{links: map[string]PendingLink{}}
}

// Issue stores link, expiring PendingLinkTTL after now, under a new random
// state and returns the state. Expired links are dropped first; then a user
// with maxPendingLinksPerUser pending links gets ErrTooManyUserLinks and a
// store with maxPendingLinks ErrTooManyLinks.
func (s *PendingLinks) Issue(link PendingLink, now time.Time) (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generate link state: %w", err)
	}
	state := base64.RawURLEncoding.EncodeToString(raw)
	link.Expires = now.Add(PendingLinkTTL)

	s.mu.Lock()
	defer s.mu.Unlock()
	pending := 0
	for k, v := range s.links {
		if !now.Before(v.Expires) {
			delete(s.links, k)
			continue
		}
		if v.UserID == link.UserID {
			pending++
		}
	}
	if pending >= maxPendingLinksPerUser {
		return "", ErrTooManyUserLinks
	}
	if len(s.links) >= maxPendingLinks {
		return "", ErrTooManyLinks
	}
	s.links[state] = link
	return state, nil
}

// Redeem removes state and returns its link when it had not expired at now.
// A state can be redeemed once.
func (s *PendingLinks) Redeem(state string, now time.Time) (PendingLink, bool) {
	s.mu.Lock()
	link, ok := s.links[state]
	delete(s.links, state)
	s.mu.Unlock()
	if !ok || !now.Before(link.Expires) {
		return PendingLink{}, false
	}
	return link, true
}

// Discard removes state, for a link that could not start.
func (s *PendingLinks) Discard(state string) {
	s.mu.Lock()
	delete(s.links, state)
	s.mu.Unlock()
}
