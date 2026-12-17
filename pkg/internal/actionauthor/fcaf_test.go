// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package actionauthor

import (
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

// TestFCAFReadiness pins each readiness rule, first match first: the
// pipeline's word counts only as evidence (a run of the action since its
// last save), a finding run is ready, and neither a run that did not run the
// action (a lost device) nor an older run makes it broken.
func TestFCAFReadiness(t *testing.T) {
	ranAt, err := types.ParseDateTime("2026-11-30 09:15:00.000Z")
	require.NoError(t, err)
	const url = "https://credimi.test/my/tests/runs/w/r"
	run := func(status string, failed, stepsRun int) *fcafRunEvidence {
		return &fcafRunEvidence{
			run: FCAFRoleRun{
				Status:        status,
				FailedSteps:   failed,
				FailedCommand: `Tap on "Share"`,
				StepsRun:      stepsRun,
				RunURL:        url,
			},
			ranAt:           ranAt,
			brokenScenarios: []string{"b", "a", "b"},
		}
	}
	entry := func(status, result string, missing ...string) FCAFRoleCoverage {
		return FCAFRoleCoverage{
			Status:          status,
			Result:          result,
			MissingFixtures: append([]string{}, missing...),
			kinds:           3,
		}
	}
	names := func(base string) string { return map[string]string{"a": "Alpha", "b": "Beta"}[base] }
	empty := FCAFReadinessDetail{Scenarios: []string{}}
	ready := FCAFReadinessDetail{
		StepsRun:  3,
		Scenarios: []string{},
		RunURL:    url,
		RunDate:   "2026-11-30T09:15:00Z",
	}
	findings := ready
	findings.FindingSteps = 2
	falsePass := run(FCAFRunFailing, 2, 5)
	falsePass.run.FailedCommand = ""
	falsePass.run.FalsePassSteps = 2
	replayed := entry(FCAFCurrent, "")
	replayed.Replays = []FCAFReplay{{Fixture: "x#1"}}
	finding := run(FCAFRunFinding, 0, 3)
	finding.run.FindingSteps = 2
	cases := []struct {
		name     string
		entry    FCAFRoleCoverage
		evidence *fcafRunEvidence
		want     string
		detail   FCAFReadinessDetail
	}{
		{"missing", entry(FCAFMissing, ""), nil, FCAFReadinessToWrite, empty},
		{"not saved for the role", entry(FCAFUnmanaged, ""), nil, FCAFReadinessToWrite, empty},
		{"stale, even when broken in a run", entry(FCAFStale, ""), run(FCAFRunFailing, 1, 2),
			FCAFReadinessOutOfDate, empty},
		{"agent's unsupported", entry(FCAFCurrent, FCAFResultUnsupported), nil,
			FCAFReadinessNotPossible, empty},
		{"broken in a run since the save", entry(FCAFCurrent, FCAFResultUnsupported),
			run(FCAFRunFailing, 4, 9), FCAFReadinessBroken, FCAFReadinessDetail{
				FailedCommand: `Tap on "Share"`,
				BrokenSteps:   4,
				StepsRun:      9,
				Scenarios:     []string{"Beta", "Alpha"},
				RunURL:        url,
				RunDate:       "2026-11-30T09:15:00Z",
			}},
		{"broken and incomplete", entry(FCAFIncomplete, "", "x#1"), run(FCAFRunFailing, 1, 1),
			FCAFReadinessBroken, FCAFReadinessDetail{
				FailedCommand: `Tap on "Share"`,
				BrokenSteps:   1,
				StepsRun:      1,
				Scenarios:     []string{"Beta", "Alpha"},
				RunURL:        url,
				RunDate:       "2026-11-30T09:15:00Z",
			}},
		{"broken by false passes", entry(FCAFCurrent, ""), falsePass,
			FCAFReadinessBroken, FCAFReadinessDetail{
				BrokenSteps:    2,
				FalsePassSteps: 2,
				StepsRun:       5,
				Scenarios:      []string{"Beta", "Alpha"},
				RunURL:         url,
				RunDate:        "2026-11-30T09:15:00Z",
			}},
		{"incomplete", entry(FCAFIncomplete, FCAFResultPassed, "x#1"), nil,
			FCAFReadinessPartlyChecked, FCAFReadinessDetail{
				Scenarios: []string{}, CheckedKinds: 2, TotalKinds: 3,
			}},
		{"incomplete, ok in a run", entry(FCAFIncomplete, "", "x#1", "x#2"), run(FCAFRunOK, 0, 3),
			FCAFReadinessPartlyChecked, FCAFReadinessDetail{
				Scenarios: []string{}, CheckedKinds: 1, TotalKinds: 3,
			}},
		{"ok in a run", entry(FCAFCurrent, FCAFResultPassed), run(FCAFRunOK, 0, 3),
			FCAFReadinessReady, ready},
		{"wallet finding in a run", entry(FCAFCurrent, FCAFResultFinding),
			finding, FCAFReadinessReady, findings},
		{"not run in the run, after an authoring pass", entry(FCAFCurrent, FCAFResultPassed),
			run(FCAFRunNotRun, 0, 0), FCAFReadinessNotRun,
			FCAFReadinessDetail{Scenarios: []string{}, AgentChecked: true}},
		{"lost device: failing steps not counted", entry(FCAFCurrent, ""),
			run(FCAFRunNotRun, 2, 0), FCAFReadinessNotRun, empty},
		{"never run", entry(FCAFCurrent, ""), nil, FCAFReadinessNotRun, empty},
		{"never run, replayed by the agent", replayed, nil, FCAFReadinessNotRun,
			FCAFReadinessDetail{Scenarios: []string{}, AgentChecked: true}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, detail := fcafReadiness(tc.entry, tc.evidence, names)
			assert.Equal(t, tc.want, got)
			assert.Equal(t, tc.detail, detail)
		})
	}
}

func TestSortFCAFByReadiness(t *testing.T) {
	inState := func(role, readiness string) FCAFRoleCoverage {
		return FCAFRoleCoverage{Role: role, Readiness: readiness}
	}
	coverage := []FCAFRoleCoverage{
		inState("z", FCAFReadinessReady),
		inState("b", FCAFReadinessNotRun),
		inState("a", FCAFReadinessNotRun),
		inState("c", FCAFReadinessNotPossible),
		inState("d", FCAFReadinessPartlyChecked),
		inState("e", FCAFReadinessOutOfDate),
		inState("f", FCAFReadinessToWrite),
		inState("h", FCAFReadinessCannotJudge),
		inState("g", FCAFReadinessBroken),
	}
	SortFCAFByReadiness(coverage)
	roles := make([]string, len(coverage))
	for i, entry := range coverage {
		roles[i] = entry.Role
	}
	assert.Equal(t, []string{"g", "h", "f", "e", "d", "c", "a", "b", "z"}, roles)
}

// TestFCAFLastRunEvidence pins that the pipeline's outcome is evidence only
// for an action the run ran at or after its provenance's saved_at
// (RanAfter), and for one saved without saved_at.
func TestFCAFLastRunEvidence(t *testing.T) {
	ranAt, err := types.ParseDateTime("2026-11-30 09:15:00.000Z")
	require.NoError(t, err)
	last := &FCAFLastRun{
		Actions:         map[string]FCAFRoleRun{"o/w/a": {Status: FCAFRunFailing, FailedSteps: 1}},
		NotRun:          &FCAFRoleRun{Status: FCAFRunNotRun},
		ranAt:           map[string]types.DateTime{"o/w/a": ranAt},
		brokenScenarios: map[string][]string{"o/w/a": {"s"}},
	}
	before, after := ranAt.Time().Add(-time.Minute), ranAt.Time().Add(time.Minute)
	evidence := last.evidence("o/w/a", before)
	require.NotNil(t, evidence)
	assert.Equal(t, FCAFRunFailing, evidence.run.Status)
	assert.Equal(t, []string{"s"}, evidence.brokenScenarios)
	assert.Nil(t, last.evidence("o/w/a", after), "saved since the run")
	assert.Nil(t, last.evidence("o/w/other", before), "an action the run left not run")
	assert.Nil(t, (*FCAFLastRun)(nil).evidence("o/w/a", before), "no run")
	assert.NotNil(t, last.evidence("o/w/a", time.Time{}), "provenance without saved_at")
	got, _ := fcafReadiness(
		FCAFRoleCoverage{Status: FCAFCurrent},
		last.evidence("o/w/a", after),
		nil,
	)
	assert.Equal(t, FCAFReadinessNotRun, got)
}

func TestFCAFReadinessCounts(t *testing.T) {
	counts := FCAFReadinessCounts([]FCAFRoleCoverage{
		{Readiness: FCAFReadinessReady},
		{Readiness: FCAFReadinessReady},
		{Readiness: FCAFReadinessCannotJudge},
		{Readiness: FCAFReadinessBroken},
	})
	assert.Equal(t, map[string]int{
		FCAFReadinessBroken:        1,
		FCAFReadinessCannotJudge:   1,
		FCAFReadinessToWrite:       0,
		FCAFReadinessOutOfDate:     0,
		FCAFReadinessPartlyChecked: 0,
		FCAFReadinessNotPossible:   0,
		FCAFReadinessNotRun:        0,
		FCAFReadinessReady:         2,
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
