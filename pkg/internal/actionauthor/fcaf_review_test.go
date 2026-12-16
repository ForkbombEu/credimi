// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package actionauthor

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/pocketbase/pocketbase/core"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// seedFCAFProfile saves an FCAF action of role with profile, saved at
// savedAt (RFC 3339), and returns its path.
func seedFCAFProfile(
	t *testing.T,
	app core.App,
	selection Selection,
	role string,
	profile map[string]any,
	savedAt string,
	unreviewed bool,
) string {
	t.Helper()
	record, path := seedWalletAction(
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
		FCAFProfile: profile,
		Unreviewed:  unreviewed,
		SavedAt:     savedAt,
	})
	require.NoError(t, app.Save(record))
	return path
}

// TestFCAFCoverageIgnoresUnreviewedProfiles pins that the profile is the one
// of the newest saved reviewed action: an unreviewed action's profile, and a
// stored profile off the schema, are ignored.
func TestFCAFCoverageIgnoresUnreviewedProfiles(t *testing.T) {
	app, request, namespace := authoringFixture(t)
	selection, err := Select(app, namespace, request)
	require.NoError(t, err)
	scope := fcafTestScope(t)
	seedFCAFProfile(t, app, selection, "fcaf-reset-and-onboard",
		map[string]any{"pin": "111111"}, "2026-01-01T00:00:00Z", false)
	seedFCAFProfile(t, app, selection, "fcaf-issue-pid",
		map[string]any{"pin": "999999"}, "2026-02-01T00:00:00Z", true)
	seedFCAFProfile(t, app, selection, "fcaf-engagement-haip-vp",
		map[string]any{"pid_issuer": "jwt-proof"}, "2026-03-01T00:00:00Z", false)

	_, profile, err := FCAFCoverage(app, selection, scope)
	require.NoError(t, err)
	require.Equal(t, map[string]any{"pin": "111111"}, profile)
}

// TestFCAFCoverageProfileIgnoresKeep pins that keeping an action does not
// make its profile the newest: Keep is no save.
func TestFCAFCoverageProfileIgnoresKeep(t *testing.T) {
	app, request, namespace := authoringFixture(t)
	selection, err := Select(app, namespace, request)
	require.NoError(t, err)
	seedFCAFProfile(t, app, selection, "fcaf-reset-and-onboard",
		map[string]any{"pin": "2222"}, "2026-02-01T00:00:00Z", false)
	kept := seedFCAFProfile(t, app, selection, "fcaf-issue-pid",
		map[string]any{"pin": "1111"}, "2026-01-01T00:00:00Z", true)
	require.NoError(t, KeepFCAFAction(app, selection.Organization.Id, kept, "keeper"))

	_, profile, err := FCAFCoverage(app, selection, fcafTestScope(t))
	require.NoError(t, err)
	require.Equal(t, map[string]any{"pin": "2222"}, profile)
}

// failingFCAFRun attaches a complete run in which the fixture's action of
// role broke on one step.
func failingFCAFRun(t *testing.T, f fcafRunFixture, role string) {
	t.Helper()
	attachFCAFRun(t, f.app, f.selection.Organization.Id, f.complete, "failing", f.report(0,
		f.prefix, failingAt(f.outcome(role, FCAFRunFailing), `Tap on "Share"`, "s.yaml#present")))
}

// TestFCAFKeepKeepsThePipelineVerdict pins that keeping an automatically
// saved action keeps the verdict of the run made since its save: it stays
// broken and a fix target.
func TestFCAFKeepKeepsThePipelineVerdict(t *testing.T) {
	f := newFCAFRunFixture(t)
	const role = "fcaf-engagement-haip-vp"
	record, err := f.app.FindFirstRecordByData("wallet_actions", "name", role)
	require.NoError(t, err)
	provenance := savedProvenance(record)
	provenance.Unreviewed = true
	provenance.SavedAt = time.Now().UTC().Format(time.RFC3339Nano)
	record.Set("authoring_provenance", provenance)
	require.NoError(t, f.app.Save(record))
	time.Sleep(5 * time.Millisecond)
	failingFCAFRun(t, f, role)

	require.NoError(
		t,
		KeepFCAFAction(f.app, f.selection.Organization.Id, f.actions[role], "keeper"),
	)

	byRole, _ := f.coverage(t, nil)
	assert.Equal(t, FCAFReadinessBroken, byRole[role].Readiness)
	assert.Equal(t, FCAFVerdictFromPipeline, byRole[role].VerdictSource)
	assert.Equal(t, FCAFRunFailing, byRole[role].Verdict)
	coverage, _, err := FCAFFixCoverage(f.app, f.selection, f.scope, nil, time.Now())
	require.NoError(t, err)
	for _, entry := range coverage {
		if entry.Role == role {
			assert.True(t, entry.Fix)
			assert.Equal(t, []string{"s#present"}, entry.FixFixtures)
		}
	}
}

// TestFCAFDiscardForgetsTheRunsOfTheDiscardedCode pins that discarding an
// automatically saved action restores the previous version as saved now: a
// run made before the discard ran the discarded code and judges nothing.
func TestFCAFDiscardForgetsTheRunsOfTheDiscardedCode(t *testing.T) {
	f := newFCAFRunFixture(t)
	const role = "fcaf-engagement-haip-vp"
	const oldCode = "appId: eu.wallet\n---\n- launchApp\n"
	record, err := f.app.FindFirstRecordByData("wallet_actions", "name", role)
	require.NoError(t, err)
	stored := savedProvenance(record)
	previous, err := json.Marshal(map[string]any{
		"fcaf_role":        stored.FCAFRole,
		"fcaf_role_sha256": stored.FCAFRoleSHA256,
		"yaml_sha256":      CodeSHA256(oldCode),
		"saved_at":         "2026-01-01T00:00:00Z",
	})
	require.NoError(t, err)
	const newCode = oldCode + "- back\n"
	record.Set("code", newCode)
	record.Set("authoring_provenance", Provenance{
		FCAFRole:       stored.FCAFRole,
		FCAFRoleSHA256: stored.FCAFRoleSHA256,
		YAMLSHA256:     CodeSHA256(newCode),
		Unreviewed:     true,
		Previous: &PreviousVersion{
			Name:       role,
			Code:       oldCode,
			Category:   record.GetString("category"),
			Provenance: previous,
		},
	})
	require.NoError(t, f.app.Save(record))
	failingFCAFRun(t, f, role)
	result, err := f.app.FindFirstRecordByData("pipeline_results", "workflow_id", "failing")
	require.NoError(t, err)

	restored, err := DiscardFCAFAction(f.app, f.selection.Organization.Id, f.actions[role])
	require.NoError(t, err)
	require.Equal(t, FCAFActionRestored, restored)
	record, err = f.app.FindRecordById("wallet_actions", record.Id)
	require.NoError(t, err)
	assert.Equal(t, oldCode, record.GetString("code"))
	assert.True(t, savedProvenance(record).savedTime().After(result.GetDateTime("created").Time()))

	byRole, _ := f.coverage(t, nil)
	require.NotNil(t, byRole[role].Run, "the run stays visible")
	assert.NotEqual(t, FCAFReadinessBroken, byRole[role].Readiness)
	assert.NotEqual(t, FCAFVerdictFromPipeline, byRole[role].VerdictSource)
	coverage, _, err := FCAFFixCoverage(f.app, f.selection, f.scope, nil, time.Now())
	require.NoError(t, err)
	for _, entry := range coverage {
		assert.False(t, entry.Fix, entry.Role)
	}
}

// TestWithSavedAtKeepsEveryStoredKey pins that restoring a provenance sets
// its saved_at and keeps the keys Provenance does not know.
func TestWithSavedAtKeepsEveryStoredKey(t *testing.T) {
	at := time.Date(2026, 12, 1, 10, 0, 0, 5, time.UTC)
	raw, err := withSavedAt(json.RawMessage(`{"unknown":1,"saved_at":"old"}`), at)
	require.NoError(t, err)
	assert.JSONEq(t, `{"unknown":1,"saved_at":"2026-12-01T10:00:00.000000005Z"}`, string(raw))
	raw, err = withSavedAt(json.RawMessage(`null`), at)
	require.NoError(t, err)
	assert.Nil(t, raw)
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
