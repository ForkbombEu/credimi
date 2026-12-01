// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package actionauthor

import (
	"strings"
	"testing"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/stretchr/testify/require"
)

func TestFCAFCoverageIgnoresUnreviewedProfiles(t *testing.T) {
	app, request, namespace := authoringFixture(t)
	selection, err := Select(app, namespace, request)
	require.NoError(t, err)
	scope := fcafTestScope(t)
	seed := func(role, pin, updated string, unreviewed bool) {
		t.Helper()
		record, _ := seedWalletAction(
			t,
			app,
			selection.Organization.Id,
			selection.Wallet,
			role,
			"onboarding",
			"appId: eu.europa.ec.euidi\n---\n- back\n",
			false,
		)
		record.Set("authoring_provenance", Provenance{
			FCAFRole:    role,
			FCAFProfile: map[string]any{"pin": pin},
			Unreviewed:  unreviewed,
		})
		require.NoError(t, app.Save(record))
		_, err := app.DB().NewQuery(
			"UPDATE wallet_actions SET updated = {:updated} WHERE id = {:id}",
		).Bind(dbx.Params{"updated": updated, "id": record.Id}).Execute()
		require.NoError(t, err)
	}
	seed("fcaf-reset-and-onboard", "111111", "2026-01-01 00:00:00.000Z", false)
	seed("fcaf-issue-pid", "999999", "2026-02-01 00:00:00.000Z", true)

	_, profile, err := FCAFCoverage(app, selection, scope)
	require.NoError(t, err)
	require.Equal(t, map[string]any{"pin": "111111"}, profile)
}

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
