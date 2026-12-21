// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package actionauthor

import (
	"slices"
	"testing"
	"time"

	"github.com/forkbombeu/credimi/pkg/fcaf/walletroles"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const fcafTestSuite = "wallet_solution/relying_party"

// fcafTestScope is the relying-party scope of the repository contract.
func fcafTestScope(t *testing.T) *FCAFScope {
	t.Helper()
	const root = "../../../config_templates/fcaf"
	contract, err := walletroles.Load(root)
	require.NoError(t, err)
	return &FCAFScope{Contract: contract, Root: root, Suite: fcafTestSuite}
}

func deeplinkParameter() []ParameterSpec {
	return []ParameterSpec{{
		Name:   "deeplink",
		Source: SourceSpec{Kind: SourceLiteral, Value: "openid4vp://request"},
	}}
}

// haipPlan is a valid plan of fcaf-engagement-haip-vp.
func haipPlan() Spec {
	return Spec{
		Slot:    "verify-credential",
		Outcome: OutcomeSuccess,
		Prerequisites: []PrerequisiteSpec{
			{Action: "org/wallet/fcaf-reset-and-onboard"},
			{Candidate: "a1"},
		},
		Parameters: deeplinkParameter(),
		FCAFRole:   "fcaf-engagement-haip-vp",
	}
}

func TestFCAFOutcome(t *testing.T) {
	cases := map[walletroles.Outcome]string{
		walletroles.OutcomeSuccess:   OutcomeSuccess,
		walletroles.OutcomeRejection: OutcomeRejection,
		walletroles.OutcomeTolerant:  OutcomeTolerant,
		walletroles.OutcomeWait:      OutcomeWait,
	}
	for outcome, want := range cases {
		assert.Equal(t, want, FCAFOutcome(outcome), outcome)
	}
}

func TestCheckFCAFPlan(t *testing.T) {
	scope := fcafTestScope(t)
	cases := []struct {
		name    string
		chat    bool
		edit    func(*Spec)
		message string
	}{
		{name: "valid with a candidate", edit: func(*Spec) {}},
		{
			name: "valid with saved prerequisites",
			edit: func(s *Spec) {
				s.Prerequisites[1] = PrerequisiteSpec{Action: "org/wallet/fcaf-issue-pid"}
			},
		},
		{
			name: "valid onboarding",
			edit: func(s *Spec) {
				*s = Spec{
					Slot:     "onboarding",
					Outcome:  OutcomeSuccess,
					FCAFRole: "fcaf-reset-and-onboard",
				}
			},
		},
		{
			name: "valid wait",
			edit: func(s *Spec) {
				*s = Spec{
					Slot:          "other",
					Outcome:       OutcomeWait,
					WaitSeconds:   240,
					Prerequisites: []PrerequisiteSpec{{Candidate: "a1"}},
					FCAFRole:      "fcaf-wait-past-status-list-expiry",
				}
			},
		},
		{
			name: "valid replace",
			edit: func(s *Spec) {
				s.Replaces = &ReplaceSpec{Action: "org/wallet/fcaf-engagement-haip-vp"}
			},
		},
		{
			name:    "no FCAF session",
			chat:    true,
			edit:    func(*Spec) {},
			message: "fcaf_role: this session does not author FCAF actions",
		},
		{
			name:    "unknown role",
			edit:    func(s *Spec) { s.FCAFRole = "fcaf-unknown" },
			message: "fcaf_role: fcaf-unknown is not an FCAF role",
		},
		{
			name: "role of another suite",
			edit: func(s *Spec) {
				s.FCAFRole = "fcaf-engage-credential-offer"
			},
			message: "fcaf_role: fcaf-engage-credential-offer is not part of the " +
				"wallet_solution/relying_party suite",
		},
		{
			name: "wrong slot",
			edit: func(s *Spec) { s.Slot = "other" },
			message: "fcaf_role: fcaf-engagement-haip-vp is a verify-credential action: " +
				"use the verify-credential slot",
		},
		{
			name:    "wrong outcome",
			edit:    func(s *Spec) { s.Outcome = OutcomeRejection },
			message: "fcaf_role: fcaf-engagement-haip-vp has the success outcome",
		},
		{
			name: "wrong wait",
			edit: func(s *Spec) {
				*s = Spec{
					Slot:          "other",
					Outcome:       OutcomeWait,
					WaitSeconds:   20,
					Prerequisites: []PrerequisiteSpec{{Candidate: "a1"}},
					FCAFRole:      "fcaf-wait-past-status-list-expiry",
				}
			},
			message: "fcaf_role: fcaf-wait-past-status-list-expiry waits 240 s",
		},
		{
			name: "wrong parameters",
			edit: func(s *Spec) {
				s.Parameters = append(s.Parameters, ParameterSpec{
					Name:   "pin",
					Source: SourceSpec{Kind: SourceLiteral, Value: "123456"},
				})
			},
			message: "fcaf_role: fcaf-engagement-haip-vp takes the parameters [deeplink]",
		},
		{
			name: "missing prerequisite",
			edit: func(s *Spec) { s.Prerequisites = s.Prerequisites[:1] },
			message: "fcaf_role: fcaf-engagement-haip-vp starts from " +
				"[fcaf-reset-and-onboard fcaf-issue-pid], in that order",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			spec := haipPlan()
			tc.edit(&spec)
			current := scope
			if tc.chat {
				current = nil
			}
			role, err := CheckFCAFPlan(current, &spec)
			if tc.message == "" {
				require.NoError(t, err)
				assert.Equal(t, spec.FCAFRole, role.Name)
				return
			}
			require.ErrorIs(t, err, ErrInvalid)
			assert.Equal(t, ErrInvalid.Error()+": "+tc.message, err.Error())
		})
	}
}

func TestCheckFCAFRecords(t *testing.T) {
	scope := fcafTestScope(t)
	app, request, namespace := authoringFixture(t)
	selection, err := Select(app, namespace, request)
	require.NoError(t, err)
	const code = "appId: eu.europa.ec.euidi\n---\n- launchApp\n"
	owner := selection.Organization.Id
	haip, _ := seedWalletAction(t, app, owner, selection.Wallet,
		"fcaf-engagement-haip-vp", "verify-credential", code, false)
	other, _ := seedWalletAction(t, app, owner, selection.Wallet,
		"verify-pid", "verify-credential", code, false)
	reset := ResolvedPrerequisite{Action: "org/wallet/fcaf-reset-and-onboard-1",
		Name: "fcaf-reset-and-onboard"}
	issue := ResolvedPrerequisite{Action: "org/wallet/fcaf-issue-pid-2", Name: "fcaf-issue-pid"}
	const startsFrom = "fcaf_role: fcaf-engagement-haip-vp starts from " +
		"[fcaf-reset-and-onboard fcaf-issue-pid], in that order"
	cases := []struct {
		name          string
		prerequisites []ResolvedPrerequisite
		target        *core.Record
		message       string
	}{
		{
			name:          "suffixed paths of records named after the roles",
			prerequisites: []ResolvedPrerequisite{reset, issue},
			target:        haip,
		},
		{
			name:          "an unsaved candidate passes",
			prerequisites: []ResolvedPrerequisite{reset, {Candidate: "a1"}},
		},
		{
			name:          "prerequisites out of order",
			prerequisites: []ResolvedPrerequisite{issue, reset},
			message:       startsFrom,
		},
		{
			name: "a prerequisite named otherwise",
			prerequisites: []ResolvedPrerequisite{
				reset,
				{Action: "org/wallet/fcaf-issue-pid", Name: "issue-pid"},
			},
			message: startsFrom,
		},
		{
			name:          "replaces another action",
			prerequisites: []ResolvedPrerequisite{reset, issue},
			target:        other,
			message: "replaces: an FCAF fcaf-engagement-haip-vp action replaces only " +
				"the wallet's fcaf-engagement-haip-vp action",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			spec := haipPlan()
			err := CheckFCAFRecords(scope, &spec, tc.prerequisites, tc.target)
			if tc.message == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, ErrInvalid)
			assert.Equal(t, ErrInvalid.Error()+": "+tc.message, err.Error())
		})
	}
}

// TestFCAFState pins each state rule, first match first: a run counts only
// when it ran the action at or after its last save (RanAfter).
func TestFCAFState(t *testing.T) {
	ranAt, err := types.ParseDateTime("2026-11-30 09:15:00.000Z")
	require.NoError(t, err)
	const action = "o/w/a"
	last := &FCAFLastRun{ranAt: map[string]types.DateTime{action: ranAt}}
	before, after := ranAt.Time().Add(-time.Minute), ranAt.Time().Add(time.Minute)
	entry := func(status, runStatus string) FCAFRoleCoverage {
		e := FCAFRoleCoverage{Status: status, Action: action}
		if runStatus != "" {
			e.Run = &FCAFRoleRun{Status: runStatus}
		}
		return e
	}
	cases := []struct {
		name    string
		entry   FCAFRoleCoverage
		lastRun *FCAFLastRun
		savedAt time.Time
		want    string
	}{
		{"missing", entry(FCAFMissing, ""), nil, time.Time{}, FCAFStateToWrite},
		{"not saved for the role", entry(FCAFUnmanaged, FCAFRunOK), last, before, FCAFStateToWrite},
		{"stale, even when it failed", entry(FCAFStale, FCAFRunFailing), last, before,
			FCAFStateOutOfDate},
		{"never run", entry(FCAFCurrent, ""), nil, before, FCAFStateNotRun},
		{"saved since the run", entry(FCAFCurrent, FCAFRunFailing), last, after, FCAFStateNotRun},
		{"not run in the run", entry(FCAFCurrent, FCAFRunNotRun), last, before, FCAFStateNotRun},
		{"failed", entry(FCAFCurrent, FCAFRunFailing), last, before, FCAFStateFailed},
		{"failed, saved without saved_at", entry(FCAFCurrent, FCAFRunFailing), last, time.Time{},
			FCAFStateFailed},
		{"completed", entry(FCAFCurrent, FCAFRunOK), last, ranAt.Time(), FCAFStateCompleted},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, fcafState(tc.entry, tc.lastRun, tc.savedAt))
		})
	}
}

func TestSortFCAFByState(t *testing.T) {
	inState := func(role, state string) FCAFRoleCoverage {
		return FCAFRoleCoverage{Role: role, State: state}
	}
	coverage := []FCAFRoleCoverage{
		inState("z", FCAFStateCompleted),
		inState("b", FCAFStateNotRun),
		inState("a", FCAFStateNotRun),
		inState("e", FCAFStateOutOfDate),
		inState("f", FCAFStateToWrite),
		inState("g", FCAFStateFailed),
	}
	SortFCAFByState(coverage)
	roles := make([]string, len(coverage))
	for i, entry := range coverage {
		roles[i] = entry.Role
	}
	assert.Equal(t, []string{"g", "f", "e", "a", "b", "z"}, roles)
}

func TestFCAFStateCounts(t *testing.T) {
	counts := FCAFStateCounts([]FCAFRoleCoverage{
		{State: FCAFStateCompleted},
		{State: FCAFStateCompleted},
		{State: FCAFStateFailed},
	})
	assert.Equal(t, map[string]int{
		FCAFStateFailed:    1,
		FCAFStateToWrite:   0,
		FCAFStateOutOfDate: 0,
		FCAFStateNotRun:    0,
		FCAFStateCompleted: 2,
	}, counts)
}

// seedFCAFProfile saves an FCAF action of role with profile, saved at
// savedAt (RFC 3339), and returns its path.
func seedFCAFProfile(
	t *testing.T,
	app core.App,
	selection Selection,
	role string,
	profile map[string]any,
	savedAt string,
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
		SavedAt:     savedAt,
	})
	require.NoError(t, app.Save(record))
	return path
}

// TestFCAFCoverageTakesTheNewestValidProfile pins that the profile is the
// one of the newest saved action, and that a stored profile off the schema
// is skipped.
func TestFCAFCoverageTakesTheNewestValidProfile(t *testing.T) {
	app, request, namespace := authoringFixture(t)
	selection, err := Select(app, namespace, request)
	require.NoError(t, err)
	scope := fcafTestScope(t)
	seedFCAFProfile(t, app, selection, "fcaf-reset-and-onboard",
		map[string]any{"pin": "111111"}, "2026-01-01T00:00:00Z")
	seedFCAFProfile(t, app, selection, "fcaf-issue-pid",
		map[string]any{"pin": "999999"}, "2026-02-01T00:00:00Z")
	seedFCAFProfile(t, app, selection, "fcaf-engagement-haip-vp",
		map[string]any{"pid_issuer": "jwt-proof"}, "2026-03-01T00:00:00Z")

	_, profile, err := FCAFCoverage(app, selection, scope)
	require.NoError(t, err)
	require.Equal(t, map[string]any{"pin": "999999"}, profile)
}

// TestFCAFCoverageKeepsTheProfileWhenAnOlderActionIsEdited pins that a person's edit of an
// action leaves the save time the profile is chosen by: the newest saved profile stays.
func TestFCAFCoverageKeepsTheProfileWhenAnOlderActionIsEdited(t *testing.T) {
	app, request, namespace := authoringFixture(t)
	selection, err := Select(app, namespace, request)
	require.NoError(t, err)
	scope := fcafTestScope(t)
	seedFCAFProfile(t, app, selection, "fcaf-reset-and-onboard",
		map[string]any{"pin": "111111"}, "2026-01-01T00:00:00Z")
	seedFCAFProfile(t, app, selection, "fcaf-issue-pid",
		map[string]any{"pin": "999999"}, "2026-02-01T00:00:00Z")

	older, err := app.FindFirstRecordByData("wallet_actions", "name", "fcaf-reset-and-onboard")
	require.NoError(t, err)
	edited := savedProvenance(older)
	edited.HandEdited = true
	edited.HandEditedAt = time.Now().UTC().Format(time.RFC3339Nano)
	older.Set("authoring_provenance", edited)
	require.NoError(t, app.Save(older))

	_, profile, err := FCAFCoverage(app, selection, scope)
	require.NoError(t, err)
	require.Equal(t, map[string]any{"pin": "999999"}, profile)
}

// TestFCAFCoverageFlagsAnEditedActionWithUnknownStarts pins that an edited action saved
// without the IDs of its starting actions has a problem saying so, which makes it fixable.
func TestFCAFCoverageFlagsAnEditedActionWithUnknownStarts(t *testing.T) {
	app, request, namespace := authoringFixture(t)
	selection, err := Select(app, namespace, request)
	require.NoError(t, err)
	scope := fcafTestScope(t)
	role, ok := scope.Contract.Role("fcaf-present-claims-union")
	require.True(t, ok)
	record, _ := seedWalletAction(t, app, selection.Organization.Id, selection.Wallet,
		role.Name, role.Category, role.ReferenceCode, false)
	provenance := Provenance{
		FCAFRole:       role.Name,
		FCAFRoleSHA256: role.SHA256(),
		PackageID:      "eu.europa.ec.euidi",
		YAMLSHA256:     CodeSHA256(role.ReferenceCode),
		Prerequisites:  []string{"o/w/fcaf-reset-and-onboard"},
		HandEdited:     true,
	}
	record.Set("authoring_provenance", provenance)
	require.NoError(t, app.Save(record))
	problem := "the action " + unknownStarts + ": ask the agent to fix it"

	coverage, _, err := FCAFCoverage(app, selection, scope)
	require.NoError(t, err)
	i := slices.IndexFunc(coverage, func(e FCAFRoleCoverage) bool { return e.Role == role.Name })
	require.GreaterOrEqual(t, i, 0)
	assert.Equal(t, FCAFEdited, coverage[i].Status)
	assert.Equal(t, []string{problem}, coverage[i].Problems)

	provenance.PrerequisiteIDs = []string{"x"}
	record.Set("authoring_provenance", provenance)
	require.NoError(t, app.Save(record))
	coverage, _, err = FCAFCoverage(app, selection, scope)
	require.NoError(t, err)
	assert.Empty(t, coverage[i].Problems)
}

func TestFCAFCoverageFlagsAnEditedActionWhoseRoleChanged(t *testing.T) {
	app, request, namespace := authoringFixture(t)
	selection, err := Select(app, namespace, request)
	require.NoError(t, err)
	scope := fcafTestScope(t)
	role, ok := scope.Contract.Role("fcaf-present-claims-union")
	require.True(t, ok)
	record, _ := seedWalletAction(t, app, selection.Organization.Id, selection.Wallet,
		role.Name, role.Category, role.ReferenceCode, false)
	provenance := Provenance{
		FCAFRole:        role.Name,
		FCAFRoleSHA256:  "an older contract",
		PackageID:       "eu.europa.ec.euidi",
		YAMLSHA256:      CodeSHA256(role.ReferenceCode),
		Prerequisites:   []string{"o/w/fcaf-reset-and-onboard"},
		PrerequisiteIDs: []string{"x"},
		HandEdited:      true,
	}
	record.Set("authoring_provenance", provenance)
	require.NoError(t, app.Save(record))

	coverage, _, err := FCAFCoverage(app, selection, scope)
	require.NoError(t, err)
	i := slices.IndexFunc(coverage, func(e FCAFRoleCoverage) bool { return e.Role == role.Name })
	require.GreaterOrEqual(t, i, 0)
	// Still the person's action, but the change reaches them as a problem.
	assert.Equal(t, FCAFEdited, coverage[i].Status)
	assert.Equal(t, []string{FCAFRoleChangedProblem}, coverage[i].Problems)
}
