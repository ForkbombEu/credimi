// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package onetime holds values under random single-use keys until they
// expire, in this process's memory: a restart drops them.
package onetime

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"sync"
	"time"
)

// ErrFull is returned when the store already holds its maximum of unexpired
// values.
var ErrFull = errors.New("too many pending entries")

// ErrOwnerFull is returned when the value's owner already has its maximum of
// unexpired values.
var ErrOwnerFull = errors.New("too many pending entries for the owner")

// Store holds values of type T by random key until they expire, at most max
// of them and maxPerOwner per owner.
type Store[T any] struct {
	mu          sync.Mutex
	max         int
	maxPerOwner int
	owner       func(T) string
	expires     func(T) time.Time
	entries     map[string]T
}

// New returns an empty store keeping at most limit unexpired values, and at
// most limitPerOwner of them with the same owner. owner and expires read a
// value's owner and expiry.
func New[T any](
	limit, limitPerOwner int,
	owner func(T) string,
	expires func(T) time.Time,
) *Store[T] {
	return &Store[T]{
		max:         limit,
		maxPerOwner: limitPerOwner,
		owner:       owner,
		expires:     expires,
		entries:     map[string]T{},
	}
}

// Issue stores value under a new random key and returns the key. Values
// expired at now are dropped first; then an owner with maxPerOwner values
// gets ErrOwnerFull and a store with max values ErrFull.
func (s *Store[T]) Issue(value T, now time.Time) (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generate key: %w", err)
	}
	key := base64.RawURLEncoding.EncodeToString(raw)
	owner := s.owner(value)

	s.mu.Lock()
	defer s.mu.Unlock()
	pending := 0
	for k, v := range s.entries {
		if !now.Before(s.expires(v)) {
			delete(s.entries, k)
			continue
		}
		if s.owner(v) == owner {
			pending++
		}
	}
	if pending >= s.maxPerOwner {
		return "", ErrOwnerFull
	}
	if len(s.entries) >= s.max {
		return "", ErrFull
	}
	s.entries[key] = value
	return key, nil
}

// Redeem removes key and returns its value when it had not expired at now.
// A key can be redeemed once.
func (s *Store[T]) Redeem(key string, now time.Time) (T, bool) {
	s.mu.Lock()
	v, ok := s.entries[key]
	delete(s.entries, key)
	s.mu.Unlock()
	if !ok || !now.Before(s.expires(v)) {
		var zero T
		return zero, false
	}
	return v, true
}

// Discard removes key, for a value that will not be redeemed.
func (s *Store[T]) Discard(key string) {
	s.mu.Lock()
	delete(s.entries, key)
	s.mu.Unlock()
}
