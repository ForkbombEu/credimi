// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package actionauthor

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/forkbombeu/credimi/pkg/fcaf/aggregate"
	"github.com/forkbombeu/credimi/pkg/fcaf/walletroles"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/types"
)

// FCAFScope is the role contract, its templates root and the suite of a
// session that authors FCAF actions. Fix, set only for a fix session, maps
// each role it fixes to the contract fixtures the role's action failed on
// in the wallet's last FCAF run (activities.FCAFFixScope).
type FCAFScope struct {
	Contract *walletroles.Contract
	Root     string // the FCAF templates root the contract was loaded from
	Suite    string // e.g. "wallet_solution/relying_party"
	Fix      map[string][]string
}

// Coverage statuses of an FCAF role in the session wallet.
const (
	FCAFMissing   = "missing"
	FCAFCurrent   = "current"
	FCAFStale     = "stale"
	FCAFUnmanaged = "unmanaged"
	// FCAFEdited is an action a person wrote or changed by hand: campaigns never overwrite it.
	FCAFEdited = "edited"
)

// FCAFRoleChangedProblem is the problem of an edited action whose role changed since an
// authoring session saved it: its contract may now ask for what no code check can see.
const FCAFRoleChangedProblem = "what this action must do has changed since it was written: " +
	"check it against the current definition, or let the agent fix it"

// FCAFOutcome maps a contract outcome to the Spec outcome.
func FCAFOutcome(o walletroles.Outcome) string {
	switch o {
	case walletroles.OutcomeRejection:
		return OutcomeRejection
	case walletroles.OutcomeTolerant:
		return OutcomeTolerant
	case walletroles.OutcomeWait:
		return OutcomeWait
	default:
		return OutcomeSuccess
	}
}

// FCAFSuiteRole returns the role name of the scope's suite, ErrInvalid when
// the contract has no such role or the suite does not run it.
func FCAFSuiteRole(scope *FCAFScope, name string) (walletroles.Role, error) {
	role, ok := scope.Contract.Role(name)
	if !ok {
		return walletroles.Role{}, invalidf("fcaf_role: %s is not an FCAF role", name)
	}
	if !slices.Contains(role.Suites, scope.Suite) {
		return walletroles.Role{}, invalidf(
			"fcaf_role: %s is not part of the %s suite", role.Name, scope.Suite,
		)
	}
	return role, nil
}

// CheckFCAFPlan checks a normalized plan bound to an FCAF role against the
// contract: its slot, outcome, wait, parameters and number of starting
// actions follow the role. Its starting actions' and replaced action's names
// are checked against the role by CheckFCAFRecords once resolved.
func CheckFCAFPlan(scope *FCAFScope, spec *Spec) (walletroles.Role, error) {
	if scope == nil {
		return walletroles.Role{}, invalidf("fcaf_role: this session does not author FCAF actions")
	}
	role, err := FCAFSuiteRole(scope, spec.FCAFRole)
	if err != nil {
		return walletroles.Role{}, err
	}
	if slot, _ := SlotForCategory(role.Category); spec.Slot != slot {
		return walletroles.Role{}, invalidf(
			"fcaf_role: %s is a %s action: use the %s slot", role.Name, role.Category, slot,
		)
	}
	if outcome := FCAFOutcome(role.Outcome); spec.Outcome != outcome {
		return walletroles.Role{}, invalidf("fcaf_role: %s has the %s outcome", role.Name, outcome)
	}
	if spec.WaitSeconds != role.WaitSeconds {
		return walletroles.Role{}, invalidf("fcaf_role: %s waits %d s", role.Name, role.WaitSeconds)
	}
	given := ParameterNames(spec.Parameters)
	slices.Sort(given)
	wanted := slices.Sorted(slices.Values(role.Parameters))
	if !slices.Equal(given, wanted) {
		return walletroles.Role{}, invalidf(
			"fcaf_role: %s takes the parameters %v", role.Name, wanted,
		)
	}
	starts := scope.Contract.StartsFrom(role)
	if len(spec.Prerequisites) != len(starts) {
		return walletroles.Role{}, invalidf(
			"fcaf_role: %s starts from %v, in that order", role.Name, starts,
		)
	}
	return role, nil
}

// CheckFCAFRecords checks the resolved starting actions and the replaced action of a plan bound
// to an FCAF role by record name, which is the role name: a canonified path may carry a suffix
// on another organization's wallet. Unsaved candidates pass; Save checks them once resolved.
func CheckFCAFRecords(
	scope *FCAFScope,
	spec *Spec,
	prerequisites []ResolvedPrerequisite,
	target *core.Record,
) error {
	if scope == nil {
		return invalidf("fcaf_role: this session does not author FCAF actions")
	}
	role, err := FCAFSuiteRole(scope, spec.FCAFRole)
	if err != nil {
		return err
	}
	starts := scope.Contract.StartsFrom(role)
	if len(prerequisites) != len(starts) {
		return invalidf("fcaf_role: %s starts from %v, in that order", role.Name, starts)
	}
	for i, prerequisite := range prerequisites {
		if prerequisite.Candidate == "" && prerequisite.Name != starts[i] {
			return invalidf("fcaf_role: %s starts from %v, in that order", role.Name, starts)
		}
	}
	if target != nil && target.GetString("name") != role.Name {
		return fcafReplacesMismatch(role)
	}
	return nil
}

// fcafReplacesMismatch is the error for an FCAF plan that replaces an action
// not named after its role.
func fcafReplacesMismatch(role walletroles.Role) error {
	return invalidf(
		"replaces: an FCAF %s action replaces only the wallet's %s action",
		role.Name, role.Name,
	)
}

// FCAFRoleCoverage is one role of the session suite and the state of the
// session wallet's action for it.
type FCAFRoleCoverage struct {
	Role    string `json:"role"`
	Summary string `json:"summary"`
	// FailsWhen is the role's fails_when: what the wallet does that makes
	// its action fail.
	FailsWhen  string   `json:"fails_when"`
	Outcome    string   `json:"outcome"`
	Category   string   `json:"category"`
	StartsFrom []string `json:"starts_from"`
	// Status is "missing", "current", "stale" (saved under another
	// fcaf_role_sha256, or without the IDs of its starting actions),
	// "edited" (written or changed by hand, never overwritten by a campaign) or
	// "unmanaged".
	Status     string `json:"status"`
	RoleSHA256 string `json:"role_sha256"`
	Action     string `json:"action"` // canonified path of the wallet's record, "" when missing
	// Run is how the role's action did in the wallet's last finished FCAF
	// pipeline run (FCAFCoverageWithRun); nil when that run did not run it,
	// there is none or runs were not read.
	Run *FCAFRoleRun `json:"run"`
	// Note is the agent's note on the role (RecordFCAFNote), with or without
	// an action; empty without one.
	Note string `json:"note"`
	// Problems are what ValidateCode, for a person's code (CodeScope.Trusted), finds in the
	// action of an edited role, against the role's current contract, and whether it was saved
	// without the IDs of its starting actions; never null, empty for any other status.
	Problems []string `json:"problems"`
	// State is one of FCAFStates (fcafState).
	State string `json:"state"`
	// Fixable is whether a fix session may work on the role (FCAFCoverageWithRun): its state
	// is failed, or its action is edited with problems. Always false in FCAFCoverage.
	Fixable bool `json:"fixable"`
}

// The state of an FCAF role (FCAFRoleCoverage.State, fcafState).
const (
	FCAFStateToWrite   = "to_write"
	FCAFStateOutOfDate = "out_of_date"
	FCAFStateNotRun    = "not_run"
	FCAFStateCompleted = "completed"
	FCAFStateFailed    = "failed"
)

// FCAFStates are the role states, in the coverage sheet's order.
var FCAFStates = []string{
	FCAFStateFailed,
	FCAFStateToWrite,
	FCAFStateOutOfDate,
	FCAFStateNotRun,
	FCAFStateCompleted,
}

// FCAFRerunScenario is a scenario to run again after a fix
// (FCAFLastRun.RerunScenarios): File, its base name without .yaml, as
// POST /api/action-author/fcaf-pipeline takes it, and Name, its readable
// name (fcafScenarioNames).
type FCAFRerunScenario struct {
	File string `json:"file"`
	Name string `json:"name"`
}

// fcafScenarioNames looks up the readable name of a scenario of suite in
// names (walletroles Contract.ScenarioNames, keyed by file base name) by its
// base name; an unknown scenario is its base name without the suite's file
// prefix ("fcaf-<aggregate.SuiteSlug>-"), dashes spelled as spaces.
func fcafScenarioNames(names map[string]string, suite string) func(base string) string {
	prefix := "fcaf-" + aggregate.SuiteSlug(suite) + "-"
	return func(base string) string {
		if name := names[base]; name != "" {
			return name
		}
		return strings.ReplaceAll(strings.TrimPrefix(base, prefix), "-", " ")
	}
}

// fcafRunDate is a pipeline result's created time in RFC 3339, empty when
// unset.
func fcafRunDate(created types.DateTime) string {
	if created.IsZero() {
		return ""
	}
	return created.Time().UTC().Format(time.RFC3339)
}

// fcafState is the state of a coverage entry, first match wins: a missing
// or unmanaged action is to_write, a stale one out_of_date; an action no
// pipeline ran since it was saved (no run, a run that did not run it, or a
// run older than savedAt, FCAFLastRun.RanAfter) is not_run; one that failed
// in that run is failed, else completed.
func fcafState(entry FCAFRoleCoverage, lastRun *FCAFLastRun, savedAt time.Time) string {
	switch entry.Status {
	case FCAFMissing, FCAFUnmanaged:
		return FCAFStateToWrite
	case FCAFStale:
		return FCAFStateOutOfDate
	}
	switch {
	case entry.Run == nil || entry.Run.Status == FCAFRunNotRun ||
		!lastRun.RanAfter(entry.Action, savedAt):
		return FCAFStateNotRun
	case entry.Run.Status == FCAFRunFailing:
		return FCAFStateFailed
	}
	return FCAFStateCompleted
}

// FCAFStateCounts counts the roles of coverage per state, every state of
// FCAFStates present.
func FCAFStateCounts(coverage []FCAFRoleCoverage) map[string]int {
	counts := make(map[string]int, len(FCAFStates))
	for _, state := range FCAFStates {
		counts[state] = 0
	}
	for _, entry := range coverage {
		counts[entry.State]++
	}
	return counts
}

// SortFCAFByState sorts coverage the way the coverage sheet lists it: by
// state in FCAFStates order, then by role name.
func SortFCAFByState(coverage []FCAFRoleCoverage) {
	slices.SortStableFunc(coverage, func(a, b FCAFRoleCoverage) int {
		return cmp.Or(
			cmp.Compare(slices.Index(FCAFStates, a.State), slices.Index(FCAFStates, b.State)),
			strings.Compare(a.Role, b.Role),
		)
	})
}

// FCAFCoverage lists the roles of the session suite, the injected reset
// first, the injected issuance second, then in contract order, with the
// state of the caller organization's action of the same name for the
// selected wallet, without reading any run (every Run is nil; see
// FCAFCoverageWithRun). The second value is the FCAF profile of the FCAF
// action whose provenance's saved_at is newest (ties: the latest created)
// and that saved a valid one (CheckFCAFProfile), nil when none did.
func FCAFCoverage(
	app core.App,
	selection Selection,
	scope *FCAFScope,
) ([]FCAFRoleCoverage, map[string]any, error) {
	coverage, _, profile, err := fcafCoverage(app, selection, scope)
	return coverage, profile, err
}

// fcafCoverage is FCAFCoverage with, per action path, when its code last
// changed (Provenance.changedTime; the record's updated for an action
// written by hand).
func fcafCoverage(
	app core.App,
	selection Selection,
	scope *FCAFScope,
) ([]FCAFRoleCoverage, map[string]time.Time, map[string]any, error) {
	records, err := app.FindRecordsByFilter(
		"wallet_actions",
		"owner = {:owner} && wallet = {:wallet}",
		"created,id",
		0,
		0,
		dbx.Params{"owner": selection.Organization.Id, "wallet": selection.Wallet.Id},
	)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("list wallet actions: %w", err)
	}
	savedAt := map[string]time.Time{}
	walletPackage := ""
	byName := make(map[string]*core.Record, len(records))
	var profile map[string]any
	var newest *core.Record
	var newestSaved time.Time
	for _, record := range records {
		byName[record.GetString("name")] = record
		provenance := savedProvenance(record)
		if walletPackage == "" {
			walletPackage = provenance.PackageID
		}
		if provenance.FCAFRole == "" || provenance.FCAFProfile == nil ||
			CheckFCAFProfile(provenance.FCAFProfile, provenance.FCAFRole) != nil {
			continue
		}
		// Records come oldest first, so on equal saves the latest created wins.
		if saved := provenance.savedTime(); newest == nil || !saved.Before(newestSaved) {
			newest, newestSaved, profile = record, saved, provenance.FCAFProfile
		}
	}
	if walletPackage == "" {
		walletPackage, _, _ = playStoreApp(selection.Wallet)
	}
	notes, err := fcafNotes(app, selection.Organization.Id, selection.Wallet.Id)
	if err != nil {
		return nil, nil, nil, err
	}
	coverage := []FCAFRoleCoverage{}
	for _, role := range fcafSuiteRoles(scope) {
		entry := FCAFRoleCoverage{
			Role:       role.Name,
			Summary:    role.Summary,
			FailsWhen:  role.FailsWhen,
			Outcome:    FCAFOutcome(role.Outcome),
			Category:   role.Category,
			StartsFrom: scope.Contract.StartsFrom(role),
			Status:     FCAFMissing,
			RoleSHA256: role.SHA256(),
			Problems:   []string{},
		}
		if record, ok := byName[role.Name]; ok {
			entry.Action, err = walletActionPath(app, record)
			if err != nil {
				return nil, nil, nil, err
			}
			provenance := savedProvenance(record)
			savedAt[entry.Action] = provenance.changedTime()
			// An action saved without the IDs of its starting actions can't
			// start a plan (resolvePrerequisiteRecords), so it is stale like
			// one of an older contract: a campaign writes it again.
			_, startsKnown := savedStarts(provenance)
			switch {
			case provenance.FCAFRole == role.Name && provenance.HandEdited:
				entry.Status = FCAFEdited
			case provenance.FCAFRole == "" && record.GetString("category") == role.Category:
				// Written by hand: its edit time is the record's.
				entry.Status = FCAFEdited
				savedAt[entry.Action] = record.GetDateTime("updated").Time()
			case provenance.FCAFRole != role.Name:
				entry.Status = FCAFUnmanaged
			case provenance.FCAFRoleSHA256 == entry.RoleSHA256 && startsKnown:
				entry.Status = FCAFCurrent
			default:
				entry.Status = FCAFStale
			}
			if entry.Status == FCAFEdited {
				entry.Problems = append([]string{}, ValidateCode(
					record.GetString("code"),
					fcafPersonCodeScope(role, scope, walletPackage),
				)...)
				if !startsKnown {
					entry.Problems = append(entry.Problems,
						"the action "+unknownStarts+": ask the agent to fix it")
				}
				// A role change no code check can see (a revision) must still reach the person
				// who keeps this action: only an agent-saved action records the role it was for.
				if provenance.FCAFRoleSHA256 != "" &&
					provenance.FCAFRoleSHA256 != entry.RoleSHA256 {
					entry.Problems = append(entry.Problems, FCAFRoleChangedProblem)
				}
			}
		}
		entry.Note = notes[role.Name]
		entry.State = fcafState(entry, nil, time.Time{})
		coverage = append(coverage, entry)
	}
	return coverage, savedAt, profile, nil
}

// fcafPersonCodeScope is the scope ValidateCode checks the action of an edited role in: the
// role's contract, but none of the rules that protect against model-written code.
// walletPackage is the wallet's app package, "" when unknown (its header app is not checked).
func fcafPersonCodeScope(role walletroles.Role, scope *FCAFScope, walletPackage string) CodeScope {
	code := FCAFRoleCodeScope(role, map[walletroles.App]string{
		walletroles.AppWallet:  walletPackage,
		walletroles.AppBrowser: scope.Contract.Reference.AppIDs[walletroles.AppBrowser],
	})
	code.Trusted = true
	return code
}

// FCAFCoverageWithRun is FCAFCoverage with how each role's action did in the
// wallet's last finished FCAF run (ReadFCAFLastRun with state, which may be
// nil), matched by the action's path whatever its role's name, and each
// role's state from it (fcafState). The third value is the last run, nil
// when there is none.
func FCAFCoverageWithRun(
	app core.App,
	selection Selection,
	scope *FCAFScope,
	state FCAFRunStateFunc,
) ([]FCAFRoleCoverage, map[string]any, *FCAFLastRun, error) {
	coverage, _, profile, lastRun, err := fcafCoverageWithRun(app, selection, scope, state)
	return coverage, profile, lastRun, err
}

// fcafCoverageWithRun is FCAFCoverageWithRun with, per action path, when
// its code last changed (fcafCoverage).
func fcafCoverageWithRun(
	app core.App,
	selection Selection,
	scope *FCAFScope,
	state FCAFRunStateFunc,
) ([]FCAFRoleCoverage, map[string]time.Time, map[string]any, *FCAFLastRun, error) {
	coverage, savedAt, profile, err := fcafCoverage(app, selection, scope)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	resetRole := scope.Contract.Injected(walletroles.InjectedReset).Name
	resetAction := ""
	for _, entry := range coverage {
		if entry.Role == resetRole {
			resetAction = entry.Action
		}
	}
	names, err := scope.Contract.ScenarioNames(scope.Root, scope.Suite)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	scenarioName := fcafScenarioNames(names, scope.Suite)
	lastRun, err := ReadFCAFLastRun(app, selection, resetAction, names, state)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	for i := range coverage {
		entry := &coverage[i]
		entry.Run = lastRun.Run(entry.Action)
		if entry.Run != nil && len(entry.Run.Steps) > 0 {
			tests, err := scope.Contract.FixtureTests(scope.Root, scope.Suite, entry.Role)
			if err != nil {
				return nil, nil, nil, nil, fmt.Errorf("load tests for %s: %w", entry.Role, err)
			}
			for j := range entry.Run.Steps {
				step := &entry.Run.Steps[j]
				step.TestIDs = tests[step.FixtureID]
				if step.TestIDs == nil {
					step.TestIDs = []string{}
				}
				scenario, _, _ := strings.Cut(step.FixtureID, "#")
				if scenario != "" {
					step.Scenario = scenarioName(scenario)
				}
			}
		}
		saved := savedAt[entry.Action]
		entry.State = fcafState(*entry, lastRun, saved)
		entry.Fixable = entry.State == FCAFStateFailed ||
			(entry.Status == FCAFEdited && len(entry.Problems) > 0)
		if entry.Run == nil || entry.Run.Status != FCAFRunFailing ||
			(entry.Status != FCAFCurrent && entry.Status != FCAFEdited) ||
			lastRun.RanAfter(entry.Action, saved) {
			continue
		}
		// Saved since its failing run: the failed scenarios are to run again.
		// The action is named after its role (byName in fcafCoverage).
		scenarios := lastRun.failedScenarios[entry.Action]
		if len(scenarios) > 0 {
			lastRun.RerunActions = append(lastRun.RerunActions, entry.Role)
		}
		for _, base := range scenarios {
			if !slices.ContainsFunc(lastRun.RerunScenarios, func(s FCAFRerunScenario) bool {
				return s.File == base
			}) {
				lastRun.RerunScenarios = append(lastRun.RerunScenarios,
					FCAFRerunScenario{File: base, Name: scenarioName(base)})
			}
		}
	}
	if lastRun != nil {
		slices.Sort(lastRun.RerunActions)
		slices.SortFunc(lastRun.RerunScenarios, func(a, b FCAFRerunScenario) int {
			return strings.Compare(a.File, b.File)
		})
	}
	return coverage, savedAt, profile, lastRun, nil
}

// CheckFCAFFixRole refuses, in a fix session (a scope whose Fix is set), an
// action of a role the session does not fix, a non-FCAF action included.
func CheckFCAFFixRole(scope *FCAFScope, role string) error {
	if scope == nil || scope.Fix == nil {
		return nil
	}
	if _, fixed := scope.Fix[role]; !fixed {
		return fmt.Errorf("%w: this fix session does not fix the role %q", ErrForbidden, role)
	}
	return nil
}

// FCAFFixFixtures returns the fixtures of the role, in Fixtures order, that
// a fix session's scope says its action failed on (FCAFScope.Fix); a failed
// step of a fixture the role does not have (an injected issuance or reset
// runs in another role's scenario step) has none. Empty outside a fix
// session.
func FCAFFixFixtures(scope *FCAFScope, role string) ([]walletroles.Fixture, error) {
	failed := scope.Fix[role]
	if len(failed) == 0 {
		return nil, nil
	}
	fixtures, err := scope.Contract.Fixtures(scope.Root, scope.Suite, role)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(fixtures, func(f walletroles.Fixture) bool {
		return !slices.Contains(failed, f.ID)
	}), nil
}

// FCAFKeyAttestationFinding is the FCAF finding about a wallet whose profile
// says credential_issuer jwt-proof.
const FCAFKeyAttestationFinding = "FCAF requirement not met: the wallet does not support key " +
	"attestation. Its FCAF pipelines issue every credential with JWT proof instead (Capture's " +
	"jwt-proof twins), so the tests that require key attestation fail or are blocked."

// FCAFWarnings returns the FCAF findings about the wallet of an FCAF
// profile: FCAFKeyAttestationFinding when its credential issuer is jwt-proof.
// It is empty, never nil.
func FCAFWarnings(profile map[string]any) []string {
	if FCAFProfileCredentialIssuer(profile) == walletroles.CredentialIssuerJWTProof {
		return []string{FCAFKeyAttestationFinding}
	}
	return []string{}
}

// FCAFFixturesRequired reports whether the role's action must be replayed on
// every fixture Describe lists: a role with parameters that is not injected.
// The injected PID issuance's fixtures are alternative PID issuers, of which
// one suffices.
func FCAFFixturesRequired(role walletroles.Role) bool {
	return role.Injected == "" && len(role.Parameters) > 0
}

// fcafSuiteRoles returns the roles of the scope suite: the injected reset,
// the injected issuance, then the others in contract order.
func fcafSuiteRoles(scope *FCAFScope) []walletroles.Role {
	roles := make([]walletroles.Role, 0, len(scope.Contract.Roles))
	for _, kind := range []walletroles.Injection{
		walletroles.InjectedReset,
		walletroles.InjectedIssuance,
	} {
		if role := scope.Contract.Injected(kind); slices.Contains(role.Suites, scope.Suite) {
			roles = append(roles, role)
		}
	}
	for _, role := range scope.Contract.Roles {
		if role.Injected == "" && slices.Contains(role.Suites, scope.Suite) {
			roles = append(roles, role)
		}
	}
	return roles
}

// fcafSuiteTags are the wallet_actions tags of the FCAF suites, in contract
// suite order.
var fcafSuiteTags = []struct{ suite, tag string }{
	{"wallet_solution/relying_party", "ws_rp"},
	{"wallet_solution/attestation_provider", "ws_ap"},
}

// fcafTags returns the tags an action of the role is saved with: fcaf, then
// the tag of each of the role's suites.
func fcafTags(role walletroles.Role) []string {
	tags := []string{"fcaf"}
	for _, suite := range fcafSuiteTags {
		if slices.Contains(role.Suites, suite.suite) {
			tags = append(tags, suite.tag)
		}
	}
	return tags
}

// mergeTags appends the tags missing from the comma-separated list tags,
// keeping its items, trimmed and without duplicates, and joins them with ", ".
func mergeTags(tags string, add []string) string {
	merged := []string{}
	for _, tag := range append(splitTags(tags), add...) {
		if tag = strings.TrimSpace(tag); tag != "" && !slices.Contains(merged, tag) {
			merged = append(merged, tag)
		}
	}
	return strings.Join(merged, ", ")
}
