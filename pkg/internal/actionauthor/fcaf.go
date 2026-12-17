// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package actionauthor

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/forkbombeu/credimi/pkg/fcaf/aggregate"
	"github.com/forkbombeu/credimi/pkg/fcaf/walletroles"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/types"
)

// FCAFScope is the role contract, its templates root and the suite of a
// session that authors FCAF actions. Fix, set only for a fix session, maps
// each role it fixes to the contract fixtures the role's action failed on
// in the wallet's last FCAF run (FCAFFixCoverage, FCAFFixRoles).
type FCAFScope struct {
	Contract *walletroles.Contract
	Root     string // the FCAF templates root the contract was loaded from
	Suite    string // e.g. "wallet_solution/relying_party"
	Fix      map[string][]string
}

// Coverage statuses of an FCAF role in the session wallet. FCAFIncomplete is
// a current action whose replays miss a fixture of the role's current
// authoring set (walletroles.Contract.AuthoringSet).
const (
	FCAFMissing    = "missing"
	FCAFCurrent    = "current"
	FCAFIncomplete = "incomplete"
	FCAFStale      = "stale"
	FCAFUnmanaged  = "unmanaged"
)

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
	// FailsWhen is the role's fails_when: what the wallet does when its
	// action's wallet check trips.
	FailsWhen  string   `json:"fails_when"`
	Outcome    string   `json:"outcome"`
	Category   string   `json:"category"`
	StartsFrom []string `json:"starts_from"`
	// Status is "missing", "current", "incomplete", "stale" (saved under
	// another fcaf_role_sha256, or without the IDs of its starting actions)
	// or "unmanaged".
	Status string `json:"status"`
	Action string `json:"action"` // canonified path of the wallet's record, "" when missing
	// Result is the agent's verdict on the saved FCAF action, "passed",
	// "unsupported" or "finding"; "" when not recorded or no action.
	Result string `json:"result"`
	// Note is the agent's note on the saved action, without the verdict
	// prefixes agents used to start it with (cleanFCAFNote).
	Note       string `json:"note"`
	RoleSHA256 string `json:"role_sha256"`
	// MissingFixtures are the fixtures of the role's authoring set the saved
	// action was not replayed on, set when Status is incomplete; never nil.
	MissingFixtures []string `json:"missing_fixtures"`
	// Replays are the saved FCAF action's fcaf_replays, which a runner merges
	// with its replays of MissingFixtures; never nil.
	Replays []FCAFReplay `json:"fcaf_replays"`
	// Run is how the role's action did in the wallet's last finished FCAF
	// pipeline run (FCAFCoverageWithRun); nil when that run did not run it,
	// there is none or runs were not read. A failing run changes neither
	// Status nor Result.
	Run *FCAFRoleRun `json:"run"`
	// Verdict is the role's verdict: for a current or incomplete action, the
	// pipeline's (Run.Verdict: passed, finding, failing or blocked) when the
	// last run covered the role and the action was not saved after that run
	// (VerdictSource pipeline), else the agent's Result (VerdictSource
	// authoring: not verified yet); "" with an empty VerdictSource otherwise.
	Verdict       string `json:"verdict"`
	VerdictSource string `json:"verdict_source"`
	// Fix is set, only in a fix session's listing (FCAFFixCoverage), on the
	// roles the session fixes; FixFixtures are the contract fixtures their
	// action failed on in the wallet's last FCAF run, FailedCommand the
	// Maestro command it failed at.
	Fix           bool     `json:"fix,omitempty"`
	FixFixtures   []string `json:"fix_fixtures,omitempty"`
	FailedCommand string   `json:"failed_command,omitempty"`
	// Unreviewed is set when the role's action was saved automatically and
	// no owner kept it yet; DiscardRestores when discarding it restores the
	// version it replaced instead of deleting it.
	Unreviewed      bool `json:"unreviewed"`
	DiscardRestores bool `json:"discard_restores"`
	// DiscardBlocked: the replaced version was too large to keep: Discard
	// answers 409.
	DiscardBlocked bool `json:"discard_blocked"`
	// Readiness is whether the wallet's action can run the role in the FCAF
	// pipeline (fcafReadiness): one of FCAFReadinessStates. Test results are
	// not part of it: they live in the pipeline's report.
	Readiness       string              `json:"readiness"`
	ReadinessDetail FCAFReadinessDetail `json:"readiness_detail"`
	// kinds is the size of the role's current authoring set, read for an
	// incomplete action (fcafMissingFixtures).
	kinds int
}

// The readiness of an FCAF role (FCAFRoleCoverage.Readiness, fcafReadiness),
// in the order the coverage sheet sorts them.
const (
	FCAFReadinessBroken        = "broken"
	FCAFReadinessCannotJudge   = "cannot_judge"
	FCAFReadinessToWrite       = "to_write"
	FCAFReadinessOutOfDate     = "out_of_date"
	FCAFReadinessPartlyChecked = "partly_checked"
	FCAFReadinessNotPossible   = "not_possible"
	FCAFReadinessNotRun        = "not_run"
	FCAFReadinessReady         = "ready"
)

// FCAFReadinessStates are the readiness states, in the coverage sheet's order.
var FCAFReadinessStates = []string{
	FCAFReadinessBroken,
	FCAFReadinessCannotJudge,
	FCAFReadinessToWrite,
	FCAFReadinessOutOfDate,
	FCAFReadinessPartlyChecked,
	FCAFReadinessNotPossible,
	FCAFReadinessNotRun,
	FCAFReadinessReady,
}

// FCAFReadinessDetail is what the coverage sheet says of a role's readiness.
// For broken: FailedCommand (the first broken step's that has one),
// BrokenSteps (every broken step), FalsePassSteps (the broken steps that
// passed), StepsRun, Scenarios and the run's RunURL and RunDate; for
// cannot_judge: UnjudgedSteps (every unjudged step), StepsRun, Scenarios,
// RunURL and RunDate; for ready: FindingSteps (the wallet findings),
// StepsRun, RunURL and RunDate; for partly_checked: CheckedKinds of
// TotalKinds (the role's current authoring set); for not_possible: Note;
// for not_run: AgentChecked, whether the agent replayed the action or
// recorded a verdict on it. Other fields are empty; Scenarios is never nil.
type FCAFReadinessDetail struct {
	FailedCommand  string `json:"failed_command"`
	BrokenSteps    int    `json:"broken_steps"`
	FalsePassSteps int    `json:"false_pass_steps"`
	FindingSteps   int    `json:"finding_steps"`
	UnjudgedSteps  int    `json:"unjudged_steps"`
	StepsRun       int    `json:"steps_run"`
	// Scenarios are the readable names (walletroles Contract.ScenarioNames)
	// of the scenarios of every broken step (for cannot_judge, of every
	// unjudged step), once each in step order.
	Scenarios []string `json:"scenarios"`
	RunURL    string   `json:"run_url"`
	// RunDate is when the pipeline result that ran the action was created
	// (RFC 3339).
	RunDate      string `json:"run_date"`
	CheckedKinds int    `json:"checked_kinds"`
	TotalKinds   int    `json:"total_kinds"`
	// Note is the first sentence of the agent's cleaned note (cleanFCAFNote),
	// at most maxFCAFReadinessNote runes.
	Note string `json:"note"`
	// Notes are the agent's cleaned note with every fixture ID replaced by
	// readable text (fcafReadableNote), set for a role with an action and a
	// note that no run ran since its last save, other than not_possible: the
	// agent's observations, which no pipeline verified.
	Notes        string `json:"notes"`
	AgentChecked bool   `json:"agent_checked"`
}

// FCAFRerunScenario is a scenario to run again after a fix
// (FCAFLastRun.RerunScenarios): File, its base name without .yaml, as
// POST /api/action-author/fcaf-pipeline takes it, and Name, its readable
// name (fcafScenarioNames).
type FCAFRerunScenario struct {
	File string `json:"file"`
	Name string `json:"name"`
}

// maxFCAFReadinessNote bounds FCAFReadinessDetail.Note, in runes.
const maxFCAFReadinessNote = 160

// fcafRunEvidence is the wallet's last FCAF run's outcome of a role's action
// when that run ran the action after its last save (FCAFLastRun.evidence),
// when it was created, and the scenario base names of every broken step.
type fcafRunEvidence struct {
	run             FCAFRoleRun
	ranAt           types.DateTime
	brokenScenarios []string
}

// fcafReadiness is the readiness of a coverage entry (fcafReadinessState)
// and, when no run ran the action since its last save (evidence nil), the
// agent's notes on it (FCAFReadinessDetail.Notes). scenarioName gives a
// scenario's readable name and whether the scenario is known
// (fcafScenarioNames); nil spells out the base names and knows none.
func fcafReadiness(
	entry FCAFRoleCoverage,
	evidence *fcafRunEvidence,
	scenarioName func(base string) (string, bool),
) (string, FCAFReadinessDetail) {
	if scenarioName == nil {
		scenarioName = func(base string) (string, bool) {
			return strings.ReplaceAll(base, "-", " "), false
		}
	}
	readiness, detail := fcafReadinessState(entry, evidence, scenarioName)
	if readiness != FCAFReadinessNotPossible && entry.Action != "" && evidence == nil {
		detail.Notes = fcafReadableNote(entry.Note, scenarioName)
	}
	return readiness, detail
}

// fcafFixtureID matches a fixture ID in an agent's note, at the start or
// after any character that cannot be part of a name, path or URL (group 1):
// a scenario base name (full or short, with or without .yaml; group 2), "#"
// and a step id (group 3).
var fcafFixtureID = regexp.MustCompile(
	`(^|[^A-Za-z0-9_./#-])([a-z0-9][a-z0-9-]*?)(?:\.yaml)?#([A-Za-z0-9][A-Za-z0-9_-]*)`,
)

// fcafReadableNote replaces every fixture ID of note whose scenario is known
// by its scenario's readable name and its step id spelled out
// ("<name> (<step words>)"); any other text stays as it is.
func fcafReadableNote(note string, scenarioName func(base string) (string, bool)) string {
	var out strings.Builder
	last := 0
	for _, m := range fcafFixtureID.FindAllStringSubmatchIndex(note, -1) {
		name, known := scenarioName(note[m[4]:m[5]])
		if !known {
			continue
		}
		out.WriteString(note[last:m[3]])
		out.WriteString(name + " (")
		out.WriteString(strings.Join(strings.FieldsFunc(note[m[6]:m[7]], func(r rune) bool {
			return r == '-' || r == '_'
		}), " "))
		out.WriteString(")")
		last = m[1]
	}
	if last == 0 {
		return note
	}
	out.WriteString(note[last:])
	return out.String()
}

// fcafReadinessState is the readiness of a coverage entry, first match wins:
// a missing action is to_write, a stale one out_of_date, an action of the
// role's name not saved for it (unmanaged) to_write; with no run evidence
// (nil: no run ran the action since its last save), an agent's unsupported
// result is not_possible; a run that found the action failing (a broken
// step) makes it broken, never a lost device or a step not run; a run whose
// failing steps the wallet may never have received (unjudged) makes it
// cannot_judge; an incomplete action is partly_checked; a run where the
// action went through (ok or finding) makes it ready; anything else is
// not_run.
func fcafReadinessState(
	entry FCAFRoleCoverage,
	evidence *fcafRunEvidence,
	scenarioName func(base string) (string, bool),
) (string, FCAFReadinessDetail) {
	detail := FCAFReadinessDetail{Scenarios: []string{}}
	switch entry.Status {
	case FCAFMissing, FCAFUnmanaged:
		return FCAFReadinessToWrite, detail
	case FCAFStale:
		return FCAFReadinessOutOfDate, detail
	}
	if evidence == nil && entry.Result == FCAFResultUnsupported {
		detail.Note = fcafFirstSentence(fcafReadableNote(entry.Note, scenarioName))
		return FCAFReadinessNotPossible, detail
	}
	if evidence != nil &&
		(evidence.run.Status == FCAFRunFailing || evidence.run.Status == FCAFRunUnjudged) {
		run := evidence.run
		for _, scenario := range evidence.brokenScenarios {
			name, _ := scenarioName(scenario)
			if !slices.Contains(detail.Scenarios, name) {
				detail.Scenarios = append(detail.Scenarios, name)
			}
		}
		detail.RunURL = run.RunURL
		detail.RunDate = fcafRunDate(evidence.ranAt)
		if run.Status == FCAFRunUnjudged {
			detail.UnjudgedSteps = max(run.UnjudgedSteps, 1)
			detail.StepsRun = max(run.StepsRun, detail.UnjudgedSteps)
			return FCAFReadinessCannotJudge, detail
		}
		detail.FailedCommand = run.FailedCommand
		detail.BrokenSteps = max(run.FailedSteps, 1)
		detail.FalsePassSteps = run.FalsePassSteps
		detail.StepsRun = max(run.StepsRun, detail.BrokenSteps)
		return FCAFReadinessBroken, detail
	}
	if entry.Status == FCAFIncomplete {
		detail.TotalKinds = entry.kinds
		detail.CheckedKinds = max(entry.kinds-len(entry.MissingFixtures), 0)
		return FCAFReadinessPartlyChecked, detail
	}
	if evidence != nil &&
		(evidence.run.Status == FCAFRunOK || evidence.run.Status == FCAFRunFinding) {
		detail.RunURL = evidence.run.RunURL
		detail.RunDate = fcafRunDate(evidence.ranAt)
		detail.FindingSteps = evidence.run.FindingSteps
		detail.StepsRun = evidence.run.StepsRun
		return FCAFReadinessReady, detail
	}
	detail.AgentChecked = len(entry.Replays) > 0 || entry.Result != ""
	return FCAFReadinessNotRun, detail
}

// fcafScenarioNames looks up the readable name of a scenario of suite in
// names (walletroles Contract.ScenarioNames, keyed by file base name), by its
// base name or by its short form without the suite's file prefix
// ("fcaf-<aggregate.SuiteSlug>-", as agents' notes may write it), and
// reports whether it found it; an unknown scenario is its short form with
// dashes spelled as spaces.
func fcafScenarioNames(names map[string]string, suite string) func(string) (string, bool) {
	prefix := "fcaf-" + aggregate.SuiteSlug(suite) + "-"
	return func(scenario string) (string, bool) {
		if name := cmp.Or(names[scenario], names[prefix+scenario]); name != "" {
			return name, true
		}
		return strings.ReplaceAll(strings.TrimPrefix(scenario, prefix), "-", " "), false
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

// fcafFirstSentence is the text up to its first sentence end
// (fcafSentenceEndIndex), cut to maxFCAFReadinessNote runes with "…" when
// longer.
func fcafFirstSentence(text string) string {
	if end := fcafSentenceEndIndex(text); end >= 0 {
		text = text[:end]
	}
	text = strings.TrimSpace(text)
	if runes := []rune(text); len(runes) > maxFCAFReadinessNote {
		text = strings.TrimSpace(string(runes[:maxFCAFReadinessNote-1])) + "…"
	}
	return text
}

// fcafSentenceEnd matches a candidate end of a note's first sentence: ".",
// "!" or "?" before whitespace and an uppercase letter or before the end of
// the text, or a line break.
var fcafSentenceEnd = regexp.MustCompile(`[.!?](\s+\p{Lu}|\s*$)|\n`)

// fcafAbbreviations are words a "." after which ends no sentence.
var fcafAbbreviations = []string{"approx", "cf", "eg", "etc", "fig", "ie", "vs"}

// fcafSentenceEndIndex is the index just past the first sentence of text
// (its closing punctuation, or before its first line break), -1 when text is
// one sentence. A "." after a list number (fcafListNumber), a single letter
// or an abbreviation ("e.g", fcafAbbreviations) ends no sentence.
func fcafSentenceEndIndex(text string) int {
	for _, loc := range fcafSentenceEnd.FindAllStringIndex(text, -1) {
		if text[loc[0]] == '\n' {
			return loc[0]
		}
		if text[loc[0]] == '.' {
			before := text[:loc[0]]
			word := before[strings.LastIndexFunc(before, unicode.IsSpace)+1:]
			word = strings.TrimLeft(word, `("'`)
			number := word != "" && strings.Trim(word, "0123456789") == ""
			if word == "" || strings.Contains(word, ".") ||
				(!number && utf8.RuneCountInString(word) == 1) ||
				(number && fcafListNumber(text, loc[0]-len(word), word)) ||
				slices.Contains(fcafAbbreviations, strings.ToLower(word)) {
				continue
			}
		}
		return loc[0] + 1
	}
	return -1
}

// fcafListNumber reports whether number, at text[at:] before a ".", numbers
// a list: it is 1 and "2." follows later, or "<number-1>." comes earlier.
func fcafListNumber(text string, at int, number string) bool {
	n, err := strconv.Atoi(number)
	if err != nil {
		return false
	}
	if n == 1 {
		return fcafHasNumberDot(text[at+len(number)+1:], 2)
	}
	return n > 1 && fcafHasNumberDot(text[:at], n-1)
}

// fcafHasNumberDot reports whether text has n followed by "." as a word of
// its own: at the start or after whitespace or one of `("'`, and before
// whitespace or the end.
func fcafHasNumberDot(text string, n int) bool {
	num := strconv.Itoa(n) + "."
	for i := 0; ; {
		j := strings.Index(text[i:], num)
		if j < 0 {
			return false
		}
		j += i
		end := j + len(num)
		if (j == 0 || strings.ContainsRune(" \t\n\r(\"'", rune(text[j-1]))) &&
			(end == len(text) || strings.ContainsRune(" \t\n\r", rune(text[end]))) {
			return true
		}
		i = j + 1
	}
}

// SetFCAFAgentReadiness sets the readiness of a coverage entry as coverage
// without runs gives it (from the agent's evidence alone), for a listing
// that drops what the runs say.
func SetFCAFAgentReadiness(entry *FCAFRoleCoverage) {
	entry.Readiness, entry.ReadinessDetail = fcafReadiness(*entry, nil, nil)
}

// FCAFReadinessCounts counts the roles of coverage per readiness, every
// state of FCAFReadinessStates present.
func FCAFReadinessCounts(coverage []FCAFRoleCoverage) map[string]int {
	counts := make(map[string]int, len(FCAFReadinessStates))
	for _, state := range FCAFReadinessStates {
		counts[state] = 0
	}
	for _, entry := range coverage {
		counts[entry.Readiness]++
	}
	return counts
}

// SortFCAFByReadiness sorts coverage the way the coverage sheet lists it: by
// readiness in FCAFReadinessStates order, then by role name.
func SortFCAFByReadiness(coverage []FCAFRoleCoverage) {
	slices.SortStableFunc(coverage, func(a, b FCAFRoleCoverage) int {
		return cmp.Or(
			cmp.Compare(
				slices.Index(FCAFReadinessStates, a.Readiness),
				slices.Index(FCAFReadinessStates, b.Readiness),
			),
			strings.Compare(a.Role, b.Role),
		)
	})
}

// Where FCAFRoleCoverage.Verdict comes from.
const (
	FCAFVerdictFromPipeline  = "pipeline"
	FCAFVerdictFromAuthoring = "authoring"
)

// FCAFCoverage lists the roles of the session suite, the injected reset
// first, the injected issuance second, then in contract order, with the
// state of the caller organization's action of the same name for the
// selected wallet, without reading any run (every Run is nil; see
// FCAFCoverageWithRun). The second value is the FCAF profile of the reviewed
// FCAF action whose provenance's saved_at is newest (ties: the latest
// created) and that saved a valid one (CheckFCAFProfile), nil when none did:
// an automatically saved profile counts once an owner keeps its action.
func FCAFCoverage(
	app core.App,
	selection Selection,
	scope *FCAFScope,
) ([]FCAFRoleCoverage, map[string]any, error) {
	coverage, _, profile, err := fcafCoverage(app, selection, scope)
	return coverage, profile, err
}

// fcafCoverage is FCAFCoverage with, per action path, its provenance's
// saved_at.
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
	byName := make(map[string]*core.Record, len(records))
	var profile map[string]any
	var newest *core.Record
	var newestSaved time.Time
	for _, record := range records {
		byName[record.GetString("name")] = record
		provenance := savedProvenance(record)
		if provenance.FCAFRole == "" || provenance.FCAFProfile == nil || provenance.Unreviewed ||
			CheckFCAFProfile(provenance.FCAFProfile, provenance.FCAFRole) != nil {
			continue
		}
		// Records come oldest first, so on equal saves the latest created wins.
		if saved := provenance.savedTime(); newest == nil || !saved.Before(newestSaved) {
			newest, newestSaved, profile = record, saved, provenance.FCAFProfile
		}
	}
	coverage := []FCAFRoleCoverage{}
	for _, role := range fcafSuiteRoles(scope) {
		entry := FCAFRoleCoverage{
			Role:            role.Name,
			Summary:         role.Summary,
			FailsWhen:       role.FailsWhen,
			Outcome:         FCAFOutcome(role.Outcome),
			Category:        role.Category,
			StartsFrom:      scope.Contract.StartsFrom(role),
			Status:          FCAFMissing,
			RoleSHA256:      role.SHA256(),
			MissingFixtures: []string{},
			Replays:         []FCAFReplay{},
		}
		if record, ok := byName[role.Name]; ok {
			entry.Action, err = walletActionPath(app, record)
			if err != nil {
				return nil, nil, nil, err
			}
			provenance := savedProvenance(record)
			savedAt[entry.Action] = provenance.savedTime()
			entry.Unreviewed = provenance.Unreviewed
			entry.DiscardRestores = provenance.Previous != nil
			entry.DiscardBlocked = provenance.Unreviewed && provenance.Previous == nil &&
				provenance.ReplacedCodeSHA256 != ""
			// An action saved without the IDs of its starting actions can't
			// start a plan (resolvePrerequisiteRecords), so it is stale like
			// one of an older contract: a campaign writes it again.
			_, startsKnown := savedStarts(provenance)
			switch {
			case provenance.FCAFRole != role.Name:
				entry.Status = FCAFUnmanaged
			case provenance.FCAFRoleSHA256 == entry.RoleSHA256 && startsKnown:
				entry.Status = FCAFCurrent
				var classes map[string]string
				entry.MissingFixtures, classes, entry.kinds, err = fcafMissingFixtures(
					scope,
					role,
					provenance.FCAFReplays,
				)
				if err != nil {
					return nil, nil, nil, err
				}
				if len(entry.MissingFixtures) > 0 {
					entry.Status = FCAFIncomplete
				}
				if len(provenance.FCAFReplays) > 0 {
					entry.Replays = fcafCurrentReplays(provenance.FCAFReplays, classes)
				}
			default:
				entry.Status = FCAFStale
			}
			if provenance.FCAFRole == role.Name && provenance.FCAFResult != nil {
				entry.Result = provenance.FCAFResult.Status
				entry.Note = cleanFCAFNote(provenance.FCAFResult.Note)
			}
			if entry.Result != "" &&
				(entry.Status == FCAFCurrent || entry.Status == FCAFIncomplete) {
				entry.Verdict, entry.VerdictSource = entry.Result, FCAFVerdictFromAuthoring
			}
		}
		SetFCAFAgentReadiness(&entry)
		coverage = append(coverage, entry)
	}
	return coverage, savedAt, profile, nil
}

// fcafNoteVerdictPrefix is a verdict an agent's note starts with, which the
// coverage shows on its own.
var fcafNoteVerdictPrefix = regexp.MustCompile(
	`(?i)^\s*(wallet findings?|unsupported|passed|finding)\s*:\s*`,
)

// cleanFCAFNote strips the leading verdict prefixes (fcafNoteVerdictPrefix,
// repeated) of the note and of each of its lines, and drops empty lines.
func cleanFCAFNote(note string) string {
	strip := func(text string) string {
		for {
			loc := fcafNoteVerdictPrefix.FindStringIndex(text)
			if loc == nil {
				return strings.TrimSpace(text)
			}
			text = text[loc[1]:]
		}
	}
	var lines []string
	for line := range strings.SplitSeq(strip(note), "\n") {
		if line = strip(line); line != "" {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "\n")
}

// FCAFCoverageWithRun is FCAFCoverage with how each role's action did in the
// wallet's last finished FCAF run (ReadFCAFLastRun with state, which may be
// nil, judged on the scope's walletroles Contract.RoleTests), matched by the
// action's path whatever its role's name; a current or incomplete action the
// run covered takes the pipeline's verdict unless it was saved after that
// run (FCAFLastRun.RanAfter). The third value is the last run, nil when
// there is none.
func FCAFCoverageWithRun(
	app core.App,
	selection Selection,
	scope *FCAFScope,
	state FCAFRunStateFunc,
) ([]FCAFRoleCoverage, map[string]any, *FCAFLastRun, error) {
	coverage, _, profile, lastRun, err := fcafCoverageWithRun(app, selection, scope, state)
	return coverage, profile, lastRun, err
}

// fcafCoverageWithRun is FCAFCoverageWithRun with, per action path, its
// provenance's saved_at.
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
	roleTests, err := scope.Contract.RoleTests(scope.Root, scope.Suite)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	names, err := scope.Contract.ScenarioNames(scope.Root, scope.Suite)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	scenarioName := fcafScenarioNames(names, scope.Suite)
	lastRun, err := ReadFCAFLastRun(app, selection, resetAction, roleTests, names, state)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	for i := range coverage {
		entry := &coverage[i]
		entry.Run = lastRun.Run(entry.Action)
		if entry.Run != nil && entry.Run.Verdict != FCAFRunNotRun &&
			(entry.Status == FCAFCurrent || entry.Status == FCAFIncomplete) &&
			lastRun.RanAfter(entry.Action, savedAt[entry.Action]) {
			entry.Verdict, entry.VerdictSource = entry.Run.Verdict, FCAFVerdictFromPipeline
		}
		entry.Readiness, entry.ReadinessDetail = fcafReadiness(
			*entry,
			lastRun.evidence(entry.Action, savedAt[entry.Action]),
			scenarioName,
		)
		if entry.Run != nil && entry.Run.Status == FCAFRunFailing &&
			(entry.Status == FCAFCurrent || entry.Status == FCAFIncomplete) &&
			!lastRun.RanAfter(entry.Action, savedAt[entry.Action]) {
			for _, base := range lastRun.brokenScenarios[entry.Action] {
				if !slices.ContainsFunc(lastRun.RerunScenarios, func(s FCAFRerunScenario) bool {
					return s.File == base
				}) {
					name, _ := scenarioName(base)
					lastRun.RerunScenarios = append(lastRun.RerunScenarios,
						FCAFRerunScenario{File: base, Name: name})
				}
			}
		}
	}
	if lastRun != nil {
		slices.SortFunc(lastRun.RerunScenarios, func(a, b FCAFRerunScenario) int {
			return strings.Compare(a.File, b.File)
		})
	}
	return coverage, savedAt, profile, lastRun, nil
}

// FCAFFixCoverage is FCAFCoverageWithRun for a fix session that started at
// since: every role, those the session fixes marked Fix, with the fixtures
// their action failed on in the wallet's last FCAF run (Run.FailedFixtures)
// as FixFixtures and the Maestro command it failed at. A role is fixed when
// its action is current or incomplete, the run's verdict on it is failing,
// and coverage takes that verdict (the action was not saved since the run)
// or the action was saved at or after since (as when the session saved it),
// so a role stays fixed after the session saves it. With since now, the
// fixed roles are exactly those whose coverage verdict is failing.
func FCAFFixCoverage(
	app core.App,
	selection Selection,
	scope *FCAFScope,
	state FCAFRunStateFunc,
	since time.Time,
) ([]FCAFRoleCoverage, map[string]any, error) {
	coverage, savedAt, profile, _, err := fcafCoverageWithRun(app, selection, scope, state)
	if err != nil {
		return nil, nil, err
	}
	for i := range coverage {
		entry := &coverage[i]
		if entry.Run == nil || entry.Run.Verdict != FCAFRunFailing ||
			(entry.Status != FCAFCurrent && entry.Status != FCAFIncomplete) {
			continue
		}
		if entry.VerdictSource != FCAFVerdictFromPipeline &&
			savedAt[entry.Action].Before(since) {
			continue
		}
		entry.Fix = true
		entry.FixFixtures = slices.Clone(entry.Run.FailedFixtures)
		entry.FailedCommand = entry.Run.FailedCommand
	}
	return coverage, profile, nil
}

// FCAFFixRoles returns, by role, the FixFixtures of the roles of coverage
// (FCAFFixCoverage) marked Fix, each never nil; empty when none is.
func FCAFFixRoles(coverage []FCAFRoleCoverage) map[string][]string {
	fix := map[string][]string{}
	for _, entry := range coverage {
		if entry.Fix {
			fix[entry.Role] = append([]string{}, entry.FixFixtures...)
		}
	}
	return fix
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

// FCAFReplay is how an FCAF action did on one fixture of its role's
// authoring set: passed, finding (the action did the role and the fixture's
// FCAF tests report wallet findings) or action_failed.
type FCAFReplay struct {
	Fixture string `json:"fixture"`
	Class   string `json:"class"`
	Status  string `json:"status"`
}

// FCAF replay statuses, and MaxFCAFReplays the bound of an action's replays.
const (
	FCAFReplayPassed       = "passed"
	FCAFReplayFinding      = "finding"
	FCAFReplayActionFailed = "action_failed"
	MaxFCAFReplays         = 64
)

// CheckFCAFReplays refuses replays of an action without an FCAF role, more
// than 64 of them, and a replay of a fixture that is neither in the role's
// current authoring set nor, in a fix session, a fixture of the role it
// failed on (FCAFScope.Fix), given twice, of another class than the
// fixture's or with a status other than passed, finding or action_failed.
func CheckFCAFReplays(scope *FCAFScope, replays []FCAFReplay, fcafRole string) error {
	if len(replays) == 0 {
		return nil
	}
	if fcafRole == "" || scope == nil {
		return fmt.Errorf("%w: fcaf_replays: only FCAF actions carry replays", ErrInvalid)
	}
	if len(replays) > MaxFCAFReplays {
		return fmt.Errorf("%w: fcaf_replays: at most %d replays", ErrInvalid, MaxFCAFReplays)
	}
	set, err := scope.Contract.AuthoringSet(scope.Root, scope.Suite, fcafRole)
	if err != nil {
		return fmt.Errorf("fcaf_replays: %w", err)
	}
	fix, err := FCAFFixFixtures(scope, fcafRole)
	if err != nil {
		return fmt.Errorf("fcaf_replays: %w", err)
	}
	classes := make(map[string]string, len(set)+len(fix))
	for _, fixture := range slices.Concat(set, fix) {
		classes[fixture.ID] = fixture.Class
	}
	seen := map[string]bool{}
	for _, replay := range replays {
		class, ok := classes[replay.Fixture]
		switch {
		case !ok:
			return fmt.Errorf(
				"%w: fcaf_replays: %s is not a fixture of the authoring set of %s",
				ErrInvalid, replay.Fixture, fcafRole,
			)
		case seen[replay.Fixture]:
			return fmt.Errorf("%w: fcaf_replays: %s is replayed twice", ErrInvalid, replay.Fixture)
		case replay.Class != class:
			return fmt.Errorf(
				"%w: fcaf_replays: the class of %s is %q", ErrInvalid, replay.Fixture, class,
			)
		case replay.Status != FCAFReplayPassed && replay.Status != FCAFReplayFinding &&
			replay.Status != FCAFReplayActionFailed:
			return fmt.Errorf(
				"%w: fcaf_replays: status must be passed, finding or action_failed", ErrInvalid,
			)
		}
		seen[replay.Fixture] = true
	}
	return nil
}

// FCAFFixturesRequired reports whether a verdict on the role's action needs a
// replay on every fixture Describe lists: a role with parameters that is not
// injected. The injected PID issuance's fixtures are alternative PID issuers,
// of which one suffices.
func FCAFFixturesRequired(role walletroles.Role) bool {
	return role.Injected == "" && len(role.Parameters) > 0
}

// fcafMissingFixtures returns the fixtures of the role's authoring set that
// no replay covers, in authoring set order, never nil, the current class of
// each fixture of the set, nil when the set was not read (no replays and
// none can be missing), and the size of the set, 0 when not read. A role
// whose fixtures are not required (FCAFFixturesRequired) needs none.
func fcafMissingFixtures(
	scope *FCAFScope,
	role walletroles.Role,
	replays []FCAFReplay,
) ([]string, map[string]string, int, error) {
	missing := []string{}
	needed := FCAFFixturesRequired(role)
	if !needed && len(replays) == 0 {
		return missing, nil, 0, nil
	}
	set, err := scope.Contract.AuthoringSet(scope.Root, scope.Suite, role.Name)
	if err != nil {
		return nil, nil, 0, err
	}
	classes := make(map[string]string, len(set))
	for _, fixture := range set {
		classes[fixture.ID] = fixture.Class
		if needed && !slices.ContainsFunc(
			replays,
			func(r FCAFReplay) bool { return r.Fixture == fixture.ID },
		) {
			missing = append(missing, fixture.ID)
		}
	}
	return missing, classes, len(set), nil
}

// fcafCurrentReplays returns copies of replays whose Class is the current
// class of their fixture; a replay of a fixture outside classes keeps its
// stored class.
func fcafCurrentReplays(replays []FCAFReplay, classes map[string]string) []FCAFReplay {
	current := slices.Clone(replays)
	for i, replay := range current {
		if class, ok := classes[replay.Fixture]; ok {
			current[i].Class = class
		}
	}
	return current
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
