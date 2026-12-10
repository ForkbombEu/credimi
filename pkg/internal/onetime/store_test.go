// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package onetime

import (
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type item struct {
	owner   string
	expires time.Time
}

const (
	testMax         = 8
	testMaxPerOwner = 3
	testTTL         = time.Minute
)

var testNow = time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)

func newTestStore() *Store[item] {
	return New(
		testMax,
		testMaxPerOwner,
		func(i item) string { return i.owner },
		func(i item) time.Time { return i.expires },
	)
}

func testItem(owner string, now time.Time) item {
	return item{owner: owner, expires: now.Add(testTTL)}
}

func TestStoreRedeem(t *testing.T) {
	t.Run("a key is redeemed once", func(t *testing.T) {
		s := newTestStore()
		want := testItem("u1", testNow)
		key, err := s.Issue(want, testNow)
		require.NoError(t, err)
		assert.Len(t, key, 43)

		got, ok := s.Redeem(key, testNow.Add(time.Second))
		require.True(t, ok)
		assert.Equal(t, want, got)
		assert.Empty(t, s.entries)

		_, ok = s.Redeem(key, testNow.Add(time.Second))
		assert.False(t, ok)
	})

	t.Run("an expired value is refused and removed", func(t *testing.T) {
		s := newTestStore()
		key, err := s.Issue(testItem("u1", testNow), testNow)
		require.NoError(t, err)

		_, ok := s.Redeem(key, testNow.Add(testTTL))
		assert.False(t, ok)
		assert.Empty(t, s.entries)
	})

	t.Run("an unknown key is refused", func(t *testing.T) {
		s := newTestStore()
		_, ok := s.Redeem("nope", testNow)
		assert.False(t, ok)
	})
}

func TestStorePerOwnerCap(t *testing.T) {
	s := newTestStore()
	for range testMaxPerOwner {
		_, err := s.Issue(testItem("u1", testNow), testNow)
		require.NoError(t, err)
	}

	_, err := s.Issue(testItem("u1", testNow), testNow)
	require.ErrorIs(t, err, ErrOwnerFull)

	t.Run("other owners are not affected", func(t *testing.T) {
		_, err := s.Issue(testItem("u2", testNow), testNow)
		require.NoError(t, err)
	})

	t.Run("expired values no longer count", func(t *testing.T) {
		later := testNow.Add(testTTL)
		_, err := s.Issue(testItem("u1", later), later)
		require.NoError(t, err)
	})
}

func TestStoreGlobalCap(t *testing.T) {
	fill := func(s *Store[item], expires time.Time) {
		for i := range testMax {
			s.entries["key-"+strconv.Itoa(i)] = item{
				owner:   "owner-" + strconv.Itoa(i),
				expires: expires,
			}
		}
	}

	t.Run("a full store refuses new values", func(t *testing.T) {
		s := newTestStore()
		fill(s, testNow.Add(testTTL))

		_, err := s.Issue(testItem("someone", testNow), testNow)
		require.ErrorIs(t, err, ErrFull)
		assert.Len(t, s.entries, testMax)
	})

	t.Run("expired values are pruned before the bound is checked", func(t *testing.T) {
		s := newTestStore()
		fill(s, testNow)

		key, err := s.Issue(testItem("someone", testNow), testNow)
		require.NoError(t, err)
		assert.Len(t, s.entries, 1)
		assert.Contains(t, s.entries, key)
	})
}

func TestStoreDiscardFreesTheOwnersSlot(t *testing.T) {
	s := newTestStore()
	var key string
	for range testMaxPerOwner {
		var err error
		key, err = s.Issue(testItem("u1", testNow), testNow)
		require.NoError(t, err)
	}
	s.Discard(key)
	_, ok := s.Redeem(key, testNow)
	assert.False(t, ok)
	_, err := s.Issue(testItem("u1", testNow), testNow)
	require.NoError(t, err)
}
