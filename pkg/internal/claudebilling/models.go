// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package claudebilling

import (
	"time"

	"github.com/pocketbase/pocketbase/tools/types"
)

// StoredTime formats t as PocketBase stores dates.
func StoredTime(t time.Time) string {
	return t.UTC().Format(types.DefaultDateLayout)
}

// DayStart is the start of t's UTC day.
func DayStart(t time.Time) time.Time {
	return t.UTC().Truncate(24 * time.Hour)
}

const (
	// MaxReplyTokens is the agent's per-call max_tokens.
	MaxReplyTokens = 8192
	// MaxRequestBody bounds a forwarded model request, as the runner proxy does.
	MaxRequestBody = 8 << 20
	// MaxResponseBody bounds a forwarded model reply, as the runner proxy does.
	MaxResponseBody = 64 << 20
)

// SupportedModels are the models Anthropic can bill to a linked organization.
var SupportedModels = map[string]bool{
	"claude-fable-5-2":          true,
	"claude-mythos-5-2":         true,
	"claude-fable-5-1":          true,
	"claude-mythos-5-1":         true,
	"claude-fable-5":            true,
	"claude-mythos-5":           true,
	"claude-mythos-preview":     true,
	"claude-opus-5-5":           true,
	"claude-opus-5":             true,
	"claude-sonnet-5-5":         true,
	"claude-sonnet-5":           true,
	"claude-haiku-5-5":          true,
	"claude-haiku-4-5-20251001": true,
	"claude-opus-4-8":           true,
	"claude-opus-4-7":           true,
	"claude-opus-4-6":           true,
	"claude-sonnet-4-6":         true,
	"claude-opus-4-5-20251101":  true,
}

// ModelSupported reports whether model can be billed to a linked organization.
func ModelSupported(model string) bool {
	return SupportedModels[model]
}

// Claude link states of an organization (claude_link_status).
const (
	LinkStatusLinked   = "linked"
	LinkStatusUnlinked = "unlinked"
	LinkStatusError    = "error"
)

// Credimi's own claude_link_error codes; the others are Anthropic's.
const (
	LinkErrorUnlinkedInConsole = "unlinked_in_claude_console"
	LinkErrorUnlinkedIdle      = "unlinked_idle"
)
