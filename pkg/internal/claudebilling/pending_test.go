// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package claudebilling

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPendingLinksRedeemOnce(t *testing.T) {
	store := NewPendingLinks()
	now := time.Now()
	state, err := store.Issue(PendingLink{OrganizationID: "org", UserID: "u", Verifier: "v"}, now)
	require.NoError(t, err)
	assert.Len(t, state, 43)

	link, ok := store.Redeem(state, now.Add(time.Minute))
	require.True(t, ok)
	assert.Equal(t, "org", link.OrganizationID)
	assert.Equal(t, "v", link.Verifier)
	assert.Equal(t, now.Add(PendingLinkTTL), link.Expires)

	_, ok = store.Redeem(state, now.Add(time.Minute))
	assert.False(t, ok)
}

func TestPendingLinksExpire(t *testing.T) {
	store := NewPendingLinks()
	now := time.Now()
	state, err := store.Issue(PendingLink{UserID: "u"}, now)
	require.NoError(t, err)
	_, ok := store.Redeem(state, now.Add(PendingLinkTTL))
	assert.False(t, ok)
}

func TestPendingLinksDiscardFreesTheUsersSlot(t *testing.T) {
	store := NewPendingLinks()
	now := time.Now()
	var state string
	for range maxPendingLinksPerUser {
		var err error
		state, err = store.Issue(PendingLink{UserID: "u"}, now)
		require.NoError(t, err)
	}
	store.Discard(state)
	_, ok := store.Redeem(state, now)
	assert.False(t, ok)
	_, err := store.Issue(PendingLink{UserID: "u"}, now)
	require.NoError(t, err)
}

func TestPendingLinksPerUserCap(t *testing.T) {
	store := NewPendingLinks()
	now := time.Now()
	for range maxPendingLinksPerUser {
		_, err := store.Issue(PendingLink{UserID: "u"}, now)
		require.NoError(t, err)
	}
	_, err := store.Issue(PendingLink{UserID: "u"}, now)
	require.ErrorIs(t, err, ErrTooManyUserLinks)
	_, err = store.Issue(PendingLink{UserID: "other"}, now)
	require.NoError(t, err)
	_, err = store.Issue(PendingLink{UserID: "u"}, now.Add(PendingLinkTTL))
	require.NoError(t, err, "expired links no longer count")
}
