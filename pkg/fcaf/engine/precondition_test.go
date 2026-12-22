// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package engine

import (
	"testing"

	"github.com/forkbombeu/credimi/pkg/fcaf/dsl"
	"github.com/forkbombeu/credimi/pkg/fcaf/evidence"
	"github.com/forkbombeu/credimi/pkg/fcaf/validators"
	"github.com/stretchr/testify/require"
)

func TestFailedPreconditionBlocksInsteadOfFailing(t *testing.T) {
	registry, err := validators.DefaultRegistry()
	require.NoError(t, err)
	engine, err := New(registry)
	require.NoError(t, err)
	assertion := dsl.AssertionDefinition{
		ID:        "control",
		Validator: "json.field_required",
		Input:     "evidence.control",
		Params:    map[string]any{"field": "vp_token"},
	}
	run := func() validators.Status {
		return engine.executeAssertion(
			t.Context(), dsl.TestDefinition{}, assertion, evidence.Bundle{}, nil,
			map[string]any{"control": map[string]any{"other": "x"}}, Options{},
		).Status
	}

	require.Equal(t, validators.StatusFail, run())
	assertion.Precondition = true
	require.Equal(t, validators.StatusBlocked, run())
}
