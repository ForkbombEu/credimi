// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package actionauthor

import (
	"strings"
	"testing"

	"github.com/pocketbase/pocketbase/core"
	"github.com/stretchr/testify/require"
)

func TestPreviousVersionBoundsTheProvenance(t *testing.T) {
	collection := core.NewBaseCollection("wallet_actions")
	record := core.NewRecord(collection)
	record.Set("name", "Onboarding")
	record.Set("code", "appId: eu.wallet\n")
	record.Set("category", "onboarding")
	record.Set("tags", " mine, fcaf,, ")
	record.Set("authoring_provenance", `{"yaml_sha256":"abc"}`)

	previous := previousVersion(record, Provenance{})
	require.NotNil(t, previous)
	require.Equal(t, "Onboarding", previous.Name)
	require.Equal(t, []string{"mine", "fcaf"}, previous.Tags)
	require.JSONEq(t, `{"yaml_sha256":"abc"}`, string(previous.Provenance))

	// A large previous provenance is dropped first.
	record.Set(
		"authoring_provenance",
		`{"note":"`+strings.Repeat("x", maxPreviousProvenanceBytes)+`"}`,
	)
	previous = previousVersion(record, Provenance{})
	require.NotNil(t, previous)
	require.Nil(t, previous.Provenance)
	require.Equal(t, "appId: eu.wallet\n", previous.Code)

	// Code that alone exceeds the bound keeps no previous version.
	record.Set("code", strings.Repeat("x", maxPreviousProvenanceBytes))
	require.Nil(t, previousVersion(record, Provenance{}))
}
