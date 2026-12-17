// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package actionauthor

import (
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/forkbombeu/credimi/pkg/fcaf/walletroles"
	"github.com/forkbombeu/credimi/pkg/internal/yamlwalk"
	"gopkg.in/yaml.v3"
)

// codeHeaderKeys are the keys the header document may carry.
var codeHeaderKeys = []string{"appId", "env", "name", "tags"}

// codeAllowedCommands is the Maestro command allowlist.
var codeAllowedCommands = map[string]bool{
	"launchApp":             true,
	"tapOn":                 true,
	"doubleTapOn":           true,
	"longPressOn":           true,
	"inputText":             true,
	"eraseText":             true,
	"hideKeyboard":          true,
	"pressKey":              true,
	"back":                  true,
	"swipe":                 true,
	"scroll":                true,
	"scrollUntilVisible":    true,
	"assertVisible":         true,
	"assertNotVisible":      true,
	"extendedWaitUntil":     true,
	"waitForAnimationToEnd": true,
	"takeScreenshot":        true,
	"runFlow":               true,
	"retry":                 true,
	"repeat":                true,
	"setPermissions":        true,
	"openLink":              true,
	"copyTextFrom":          true,
	"pasteText":             true,
}

// codeNestedCommands are the commands whose inline `commands` are walked.
var codeNestedCommands = map[string]bool{"runFlow": true, "retry": true, "repeat": true}

// codeInteractions are the commands that act on the app, as the final
// assertion rule reads them.
var codeInteractions = map[string]bool{
	"tapOn":              true,
	"doubleTapOn":        true,
	"longPressOn":        true,
	"inputText":          true,
	"eraseText":          true,
	"pressKey":           true,
	"back":               true,
	"swipe":              true,
	"scroll":             true,
	"scrollUntilVisible": true,
	"openLink":           true,
	"copyTextFrom":       true,
	"pasteText":          true,
}

// DevicePINVariable is the Maestro variable the runner sets to the device's
// screen lock PIN, for actions that type it into Android's own credential prompt.
const DevicePINVariable = "CREDIMI_DEVICE_PIN"

var (
	// codeSubstitution matches a Maestro `${...}` substitution, unterminated ones included.
	codeSubstitution = regexp.MustCompile(`\$\{([^}]*)\}?`)
	codeIdentifier   = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	// codeScreenshot bounds takeScreenshot names. The stored screenshot file
	// stem is Snakecase(<pipeline step id>-<name>), capped at 100 characters
	// by PocketBase, and evidence.screenshot_named
	// (pkg/fcaf/validators/evidence_screenshot_named.go) reports blocked when
	// a name was truncated: 64 leaves room for step ids and covers FCAF's
	// required names (up to 31 characters, e.g. fcaf-engagement-haip-vp-invoked).
	codeScreenshot = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
)

// ValidScreenshotName reports whether name is a takeScreenshot name an
// action may use: 1-64 letters, digits, '-' or '_'.
func ValidScreenshotName(name string) bool {
	return codeScreenshot.MatchString(name)
}

// PlayStoreAppID is the store app an Android install-app action may target
// besides the wallet.
const PlayStoreAppID = "com.android.vending"

// AllowedAppIDs returns the app IDs an action may target (header appId,
// launchApp, setPermissions): the package under test and, for an Android
// install-app action, the Play Store app. Web flows open the device's default
// browser with openLink instead of targeting it.
func AllowedAppIDs(packageID, slot, platform string) []string {
	if slot == SlotInstallApp && platform == PlatformAndroid {
		return []string{packageID, PlayStoreAppID}
	}
	return []string{packageID}
}

// StoreLinks returns the store pages an install-app action may open with
// openLink: none for another slot or platform; on Android the Play Store page
// of packageID in its two forms plus the wallet's own storeURL. An empty
// storeURL adds nothing.
func StoreLinks(slot, platform, packageID, storeURL string) []string {
	if slot != SlotInstallApp || platform != PlatformAndroid {
		return nil
	}
	links := []string{
		"market://details?id=" + packageID,
		"https://play.google.com/store/apps/details?id=" + packageID,
	}
	if storeURL != "" && !slices.Contains(links, storeURL) {
		links = append(links, storeURL)
	}
	return links
}

// CodeScope is what an action may use: AppIDs are the apps it may target,
// Parameters the session parameter names it may reference as `${name}`, and
// StoreLinks the store pages it may open. WaitSeconds is the wait of a wait
// action (0 for any other action): its last command must wait that long
// instead of asserting an outcome. FCAF, set for an action implementing an
// FCAF role, applies the role contract instead of the final assertion rule.
type CodeScope struct {
	AppIDs      []string
	Parameters  []string
	StoreLinks  []string
	WaitSeconds int
	FCAF        *FCAFCodeScope
}

// FCAFCodeScope is the FCAF role an action implements and the package of
// each app it drives: the wallet under test, and the contract's browser.
type FCAFCodeScope struct {
	Role     walletroles.Role
	Packages map[walletroles.App]string
}

// HeaderAppID is the package an FCAF action's header appId must name.
func (s *FCAFCodeScope) HeaderAppID() string { return s.Packages[s.Role.HeaderApp] }

// FCAFAppIDs returns the apps an FCAF role's action may target: the wallet
// package, plus the browser package when the role's header or launches name
// the browser. An empty package is left out.
func FCAFAppIDs(role walletroles.Role, packages map[walletroles.App]string) []string {
	apps := []walletroles.App{walletroles.AppWallet}
	if role.HeaderApp == walletroles.AppBrowser ||
		slices.Contains(role.LaunchApps, walletroles.AppBrowser) {
		apps = append(apps, walletroles.AppBrowser)
	}
	ids := []string{}
	for _, app := range apps {
		if id := packages[app]; id != "" {
			ids = append(ids, id)
		}
	}
	return ids
}

// ActionCodeScope returns the scope ValidateCode checks an action of the plan
// spec in, for the selection whose app is packageID: the apps it may target,
// the plan's parameters, the store pages it may open and its wait; for a plan
// bound to an FCAF role, the role (CheckFCAFPlan against fcaf, the session's
// FCAF scope, nil for chat) and its apps instead of store pages. An empty
// plan (no slot) may target only packageID.
func ActionCodeScope(
	spec *Spec,
	selection Selection,
	packageID string,
	fcaf *FCAFScope,
) (CodeScope, *walletroles.Role, error) {
	scope := CodeScope{
		AppIDs:      AllowedAppIDs(packageID, spec.Slot, selection.Platform),
		Parameters:  ParameterNames(spec.Parameters),
		StoreLinks:  StoreLinks(spec.Slot, selection.Platform, packageID, selection.StoreURL),
		WaitSeconds: spec.WaitSeconds,
	}
	if spec.FCAFRole == "" {
		return scope, nil, nil
	}
	if fcaf == nil {
		return CodeScope{}, nil, fmt.Errorf("%w: fcaf_role needs an FCAF session", ErrInvalid)
	}
	role, err := CheckFCAFPlan(fcaf, spec)
	if err != nil {
		return CodeScope{}, nil, err
	}
	packages := map[walletroles.App]string{
		walletroles.AppWallet:  packageID,
		walletroles.AppBrowser: fcaf.Contract.Reference.AppIDs[walletroles.AppBrowser],
	}
	scope.AppIDs = FCAFAppIDs(role, packages)
	scope.StoreLinks = nil
	scope.FCAF = &FCAFCodeScope{Role: role, Packages: packages}
	return scope, &role, nil
}

// ValidateCode returns every reason a Maestro action cannot be accepted, once
// each and in discovery order; an empty result means the action is valid.
func ValidateCode(code string, scope CodeScope) []string {
	return validateCode(code, scope, false)
}

// ValidateExploration returns every reason the agent may not run flow (a
// header and a command list) while exploring: ValidateCode's rules except
// those of a whole action (header name, FCAF header app, launch, start, state
// condition, tap anchors, screenshots and the final command).
func ValidateExploration(flow string, scope CodeScope) []string {
	return validateCode(flow, scope, true)
}

func validateCode(code string, scope CodeScope, exploration bool) []string {
	parameters := scope.Parameters
	docs, err := codeDocuments(code)
	if err != nil {
		return []string{fmt.Sprintf("invalid YAML: %v", err)}
	}
	if problems := codeKeyProblems(docs); len(problems) > 0 {
		return problems
	}
	if len(docs) != 2 {
		return []string{fmt.Sprintf(
			"expected two YAML documents (header, `---`, command list), found %d", len(docs))}
	}
	v := codeValidator{
		appIDs:      scope.AppIDs,
		parameters:  parameters,
		storeLinks:  scope.StoreLinks,
		fcaf:        scope.FCAF,
		exploration: exploration,
	}
	header, commands := docs[0], docs[1]
	if header == nil || header.Kind != yaml.MappingNode {
		v.add("the first document must be the header mapping (appId, ...)")
		header = nil
	}
	if commands == nil || commands.Kind != yaml.SequenceNode || len(commands.Content) == 0 {
		v.add("the second document must be a non-empty list of commands")
		commands = nil
	}

	var foreign []string
	foreignSeen := map[string]bool{}
	guard := v.guard(yamlwalk.NewOnce())
	for _, doc := range docs {
		codeStrings(guard, doc, func(text string) {
			for _, m := range codeSubstitution.FindAllStringSubmatch(text, -1) {
				ok := strings.HasSuffix(m[0], "}") && codeIdentifier.MatchString(m[1]) &&
					(slices.Contains(parameters, m[1]) || m[1] == DevicePINVariable)
				if !ok && !foreignSeen[m[0]] {
					foreignSeen[m[0]] = true
					foreign = append(foreign, m[0])
				}
			}
		})
	}
	if len(foreign) > 0 {
		v.add(fmt.Sprintf("substitutions are not allowed: %s; write literal values or session "+
			"parameters (Maestro must not evaluate expressions or read the host environment)",
			codeList(foreign)))
	}

	v.header(header)
	if scope.FCAF != nil && !exploration {
		v.fcafHeader(header, scope.FCAF)
		v.fcafLaunch(header, commands, scope.FCAF)
	}

	v.walk(v.guard(yamlwalk.NewOnce()), commands, "commands", v.command)
	for _, problem := range codeForeignIDs(v.guard(yamlwalk.NewOnce()), commands, scope.AppIDs) {
		v.add(problem)
	}
	for _, key := range codeRepeatedKeys(v.guard(yamlwalk.NewOnce()), commands) {
		v.add(codeRepeatedKeyProblem(key))
	}
	if scope.FCAF != nil && !exploration {
		if codeStateCondition(v.guard(yamlwalk.NewOnce()), commands) {
			v.add(fcafStateConditionProblem)
		}
		v.fcafStart(commands, scope.FCAF.Role)
		v.fcafTapAnchors(commands, scope.FCAF.Role)
	}

	if !exploration {
		v.final(code, commands, scope)
	}
	if slices.ContainsFunc(v.guards, (*yamlwalk.Guard).Stopped) {
		v.problems.last(CodeTooLargeProblem)
	}
	return v.problems.list
}

// CodeTooLargeProblem refuses an action that a validation walk could not
// check whole: it spent its yamlwalk budget, so commands it did not reach
// could hold a problem.
const CodeTooLargeProblem = "the action's commands are too many, or repeat themselves " +
	"through YAML aliases too often, to be checked; write them out without aliases"

// final checks how the action ends: the outcome assertion of a chat action,
// the wait of a wait action, and the contract screenshots of an FCAF role.
func (v *codeValidator) final(code string, commands *yaml.Node, scope CodeScope) {
	waitSeconds := scope.WaitSeconds
	var lastName string
	var lastArg *yaml.Node
	if commands != nil {
		for _, item := range commands.Content {
			if name, arg, ok := codeCommand(item); ok && name != "takeScreenshot" {
				lastName, lastArg = name, arg
			}
		}
	}
	switch {
	case scope.FCAF != nil:
		// FCAF roles end as their contract says; only a wait role's wait is checked.
		if scope.FCAF.Role.Outcome == walletroles.OutcomeWait &&
			!codeIsWait(lastName, lastArg, waitSeconds) {
			v.add(codeWaitProblem(waitSeconds))
		}
		if commands != nil {
			v.fcafScreenshots(code, commands, scope.FCAF.Role)
		}
	case waitSeconds > 0:
		if !codeIsWait(lastName, lastArg, waitSeconds) {
			v.add(codeWaitProblem(waitSeconds))
		}
	case !codeIsOutcomeAssertion(lastName, lastArg):
		v.add("the last command other than takeScreenshot must assert the outcome: " +
			"`assertVisible`, or `extendedWaitUntil` with `visible`")
	default:
		selector, ok := codeAssertedSelector(lastName, lastArg)
		switch {
		case !ok:
		case !selector.id && codeMatchesAny(selector.value):
			v.add("the final assertion checks \"" + selector.value + "\", which matches any " +
				"screen; assert text the outcome shows")
		case codeReachedBeforeLastInteraction(v.guard(yamlwalk.New()), commands, selector):
			v.add("the final assertion checks \"" + selector.String() + "\", which the action " +
				"already reached before its last interaction; assert the screen the outcome shows")
		}
	}
}

// codeWaitProblem refuses a wait action whose last command does not wait.
func codeWaitProblem(waitSeconds int) string {
	return fmt.Sprintf("the last command other than takeScreenshot must wait %d s: "+
		"extendedWaitUntil with visible: <text>, optional: true and timeout: %d",
		waitSeconds, waitSeconds*1000)
}

// codeValidator collects deduplicated problems for one action, and the
// guards of its walks. exploration checks a flow the agent runs while
// exploring rather than a whole action.
type codeValidator struct {
	appIDs      []string
	parameters  []string
	storeLinks  []string
	fcaf        *FCAFCodeScope
	exploration bool
	problems    codeProblems
	guards      []*yamlwalk.Guard
}

func (v *codeValidator) add(problem string) {
	v.problems.add(problem)
}

// guard returns guard, the guard of one validation walk: when it stops,
// ValidateCode reports CodeTooLargeProblem.
func (v *codeValidator) guard(guard *yamlwalk.Guard) *yamlwalk.Guard {
	v.guards = append(v.guards, guard)
	return guard
}

// maxCodeProblems is how many problems ValidateCode reports at most: later
// ones are dropped, except CodeTooLargeProblem, which takes the last slot.
const maxCodeProblems = 50

// codeProblems is a list of distinct problems, in discovery order, of at most
// maxCodeProblems.
type codeProblems struct {
	list []string
	seen map[string]bool
}

func (p *codeProblems) add(problem string) {
	if p.full() || p.seen[problem] {
		return
	}
	if p.seen == nil {
		p.seen = map[string]bool{}
	}
	p.seen[problem] = true
	p.list = append(p.list, problem)
}

// last adds problem after every other one, in place of the last one when the
// list is full.
func (p *codeProblems) last(problem string) {
	if p.full() {
		p.list = p.list[:maxCodeProblems-1]
	}
	p.add(problem)
}

// full reports whether the list holds maxCodeProblems problems.
func (p *codeProblems) full() bool {
	return len(p.list) >= maxCodeProblems
}

// codeHeaderNameProblem refuses a header name in an action without an FCAF
// role: Credimi stores the action's name, which a header name could contradict.
const codeHeaderNameProblem = "the header must not set name: Credimi stores the action's " +
	"name (describe_action action_name)"

func (v *codeValidator) header(header *yaml.Node) {
	var extra []string
	var appID, env *yaml.Node
	named := false
	if header != nil {
		for i := 0; i+1 < len(header.Content); i += 2 {
			key := codeResolve(header.Content[i])
			if !codeIsString(key) {
				v.add("header keys must be strings")
				continue
			}
			switch key.Value {
			case "appId":
				appID = codeResolve(header.Content[i+1])
			case "env":
				env = codeResolve(header.Content[i+1])
			case "name":
				named = true
			case "tags":
			default:
				extra = append(extra, key.Value)
			}
		}
	}
	if len(extra) > 0 {
		sort.Strings(extra)
		v.add(fmt.Sprintf("header keys not allowed: %s; allowed: %s",
			codeList(extra), codeList(codeHeaderKeys)))
	}
	switch {
	case !codeIsNull(appID) && !codeIsString(appID):
		v.add("appId must be a string")
	case !codeIsString(appID) || !slices.Contains(v.appIDs, appID.Value):
		v.add(
			fmt.Sprintf(
				"header appId must be %s, found %s",
				codeExpected(v.appIDs),
				codeRepr(appID),
			),
		)
	}
	if env != nil && env.Kind == yaml.MappingNode {
		var shadowed []string
		for i := 0; i < len(env.Content); i += 2 {
			key := codeResolve(env.Content[i])
			if codeIsString(key) && slices.Contains(v.parameters, key.Value) &&
				!slices.Contains(shadowed, key.Value) {
				shadowed = append(shadowed, key.Value)
			}
		}
		if len(shadowed) > 0 {
			sort.Strings(shadowed)
			v.add("header env must not set session parameters: " + codeList(shadowed))
		}
	}
	if named && v.fcaf == nil && !v.exploration {
		v.add(codeHeaderNameProblem)
	}
}

// walk visits every command, nested ones included, as (name, argument, location);
// guard bounds it (yamlwalk), and it stops once the problem list is full.
func (v *codeValidator) walk(
	guard *yamlwalk.Guard,
	commands *yaml.Node,
	path string,
	visit func(string, *yaml.Node, string),
) {
	if commands == nil || !guard.Enter(commands) {
		return
	}
	defer guard.Leave(commands)
	for i, item := range commands.Content {
		if v.problems.full() || !guard.Pay(item) {
			return
		}
		where := fmt.Sprintf("%s[%d]", path, i)
		name, arg, ok := codeCommand(item)
		if !ok {
			v.add(where + ": not a command (use `- name` or `- name: argument`)")
			continue
		}
		visit(name, arg, where)
		if !codeNestedCommands[name] {
			continue
		}
		if arg == nil || arg.Kind != yaml.MappingNode {
			v.add(fmt.Sprintf("%s %s: needs a mapping with inline `commands`", where, name))
			continue
		}
		if codeLookup(arg, "file") != nil {
			v.add(fmt.Sprintf("%s %s: `file` is not allowed; use inline `commands`", where, name))
		}
		nested := codeLookup(arg, "commands")
		if nested == nil || nested.Kind != yaml.SequenceNode || len(nested.Content) == 0 {
			v.add(fmt.Sprintf("%s %s: needs a non-empty inline `commands` list", where, name))
			continue
		}
		v.walk(guard, nested, fmt.Sprintf("%s.%s.commands", where, name), visit)
	}
}

func (v *codeValidator) command(name string, arg *yaml.Node, where string) {
	if v.fcaf != nil && name == "assertTrue" {
		if !codeIsDeliberateFailure(arg) {
			v.add(where + `: assertTrue may only fail the flow on purpose: ` +
				`assertTrue: {condition: "false"}`)
		}
		return
	}
	if !codeAllowedCommands[name] && (v.fcaf == nil || name != "stopApp") {
		v.add(fmt.Sprintf("%s: command `%s` is not allowed", where, name))
		return
	}
	switch name {
	case "launchApp", "setPermissions", "stopApp":
		if name == "launchApp" && v.fcaf != nil && arg != nil && arg.Kind == yaml.MappingNode &&
			v.fcaf.Role.Injected != walletroles.InjectedReset &&
			!codeKeepsState(codeLookup(arg, "clearState")) {
			v.add(where + ": only the FCAF reset role clears the app state")
		}
		target := arg
		if arg != nil && arg.Kind == yaml.MappingNode {
			target = codeLookup(arg, "appId")
		} else if name == "setPermissions" {
			target = nil
		}
		switch {
		case codeIsNull(target):
		case !codeIsString(target):
			v.add(where + ": appId must be a string")
		case !slices.Contains(v.appIDs, target.Value):
			v.add(
				fmt.Sprintf(
					"%s: %s targets %s, not the app under test",
					where,
					name,
					codeRepr(target),
				),
			)
		}
	case "openLink":
		v.openLink(arg, where)
	case "takeScreenshot":
		path := arg
		if arg != nil && arg.Kind == yaml.MappingNode {
			path = codeLookup(arg, "path")
		}
		if !codeIsString(path) || !codeScreenshot.MatchString(path.Value) {
			v.add(fmt.Sprintf("%s: screenshot names must be 1-64 letters, digits, '-' or '_', "+
				"found %s", where, codeRepr(path)))
		}
	}
}

func (v *codeValidator) openLink(arg *yaml.Node, where string) {
	link := arg
	if arg != nil && arg.Kind == yaml.MappingNode {
		link = codeLookup(arg, "link")
	}
	if codeIsString(link) && (slices.Contains(v.storeLinks, link.Value) ||
		strings.HasPrefix(link.Value, "${") && strings.HasSuffix(link.Value, "}") &&
			slices.Contains(v.parameters, link.Value[2:len(link.Value)-1])) {
		return
	}
	if len(v.storeLinks) > 0 {
		links := slices.Clone(v.storeLinks)
		sort.Strings(links)
		v.add(fmt.Sprintf(
			"%s: openLink must open a session parameter or the wallet's store page: %s",
			where,
			strings.Join(links, ", "),
		))
		return
	}
	if len(v.parameters) == 0 {
		v.add(where + ": openLink is not allowed: this session has no parameters")
		return
	}
	names := slices.Clone(v.parameters)
	sort.Strings(names)
	if len(names) == 1 {
		v.add(
			fmt.Sprintf(
				"%s: openLink must open a session parameter: write link: ${%s}",
				where,
				names[0],
			),
		)
		return
	}
	v.add(
		fmt.Sprintf(
			"%s: openLink must open a session parameter: write link: ${NAME}, with NAME one of %s",
			where,
			strings.Join(names, ", "),
		),
	)
}

// codeDocuments parses every YAML document of code; an empty document is nil.
func codeDocuments(code string) ([]*yaml.Node, error) {
	decoder := yaml.NewDecoder(strings.NewReader(code))
	var docs []*yaml.Node
	for {
		var doc yaml.Node
		err := decoder.Decode(&doc)
		if errors.Is(err, io.EOF) {
			return docs, nil
		}
		if err != nil {
			return nil, err
		}
		var root *yaml.Node
		if len(doc.Content) > 0 {
			root = codeResolve(doc.Content[0])
			if root.Kind == yaml.ScalarNode && root.Tag == "!!null" {
				root = nil
			}
		}
		docs = append(docs, root)
	}
}

// codeKeyProblems refuses duplicate mapping keys and merge keys in every
// document, in document order: either makes the mapping Credimi checks differ
// from the one Maestro runs. Aliased nodes are checked where they are defined.
func codeKeyProblems(docs []*yaml.Node) []string {
	var problems codeProblems
	add := problems.add
	var visit func(*yaml.Node)
	visit = func(node *yaml.Node) {
		if node == nil || node.Kind == yaml.AliasNode {
			return
		}
		if node.Kind != yaml.MappingNode {
			for _, child := range node.Content {
				visit(child)
			}
			return
		}
		seen := map[string]bool{}
		for i := 0; i+1 < len(node.Content); i += 2 {
			key := codeResolve(node.Content[i])
			switch {
			case key.Tag == "!!merge":
				add("merge keys are not allowed")
			case key.Kind == yaml.ScalarNode && seen[key.Value]:
				add(fmt.Sprintf("duplicate key '%s'", key.Value))
			case key.Kind == yaml.ScalarNode:
				seen[key.Value] = true
			}
			visit(node.Content[i])
			visit(node.Content[i+1])
		}
	}
	for _, doc := range docs {
		visit(doc)
	}
	return problems.list
}

// codeCommand returns the name and argument of one list item: `- back` or `- tapOn: ...`.
func codeCommand(item *yaml.Node) (string, *yaml.Node, bool) {
	item = codeResolve(item)
	if codeIsString(item) {
		return item.Value, nil, true
	}
	if item != nil && item.Kind == yaml.MappingNode && len(item.Content) == 2 {
		key := codeResolve(item.Content[0])
		if codeIsString(key) {
			arg := codeResolve(item.Content[1])
			if arg.Kind == yaml.ScalarNode && arg.Tag == "!!null" {
				arg = nil
			}
			return key.Value, arg, true
		}
	}
	return "", nil, false
}

func codeIsOutcomeAssertion(name string, arg *yaml.Node) bool {
	if name == "assertVisible" {
		return true
	}
	return name == "extendedWaitUntil" && arg != nil && arg.Kind == yaml.MappingNode &&
		codeLookup(arg, "visible") != nil
}

// codeSelector is the element an assertion targets: its text, or its id.
type codeSelector struct {
	id    bool
	value string
}

func (s codeSelector) String() string {
	if s.id {
		return "id: " + s.value
	}
	return s.value
}

// codeAssertedSelector returns the selector an `assertVisible`, or an
// `extendedWaitUntil` with `visible`, checks: a string is its text, a
// mapping its string `text`, else its string `id`. Other selectors, and
// selectors with a `${...}` substitution, have none.
func codeAssertedSelector(name string, arg *yaml.Node) (codeSelector, bool) {
	target := arg
	switch {
	case name == "assertVisible":
	case name == "extendedWaitUntil" && arg != nil && arg.Kind == yaml.MappingNode:
		target = codeLookup(arg, "visible")
	default:
		return codeSelector{}, false
	}
	var selector codeSelector
	switch {
	case codeIsString(target):
		selector = codeSelector{value: target.Value}
	case target != nil && target.Kind == yaml.MappingNode:
		if text := codeLookup(target, "text"); codeIsString(text) {
			selector = codeSelector{value: text.Value}
		} else if id := codeLookup(target, "id"); codeIsString(id) {
			selector = codeSelector{id: true, value: id.Value}
		} else {
			return codeSelector{}, false
		}
	default:
		return codeSelector{}, false
	}
	if strings.Contains(selector.value, "${") {
		return codeSelector{}, false
	}
	return selector, true
}

// codeMatchAll matches a text selector made only of regex punctuation; with a
// `.` it matches any text.
var codeMatchAll = regexp.MustCompile(`^[\s.*+?^$()|]*$`)

// codeMatchesAny reports whether a text selector matches any screen: empty
// once trimmed, or only regex punctuation with at least one `.`.
func codeMatchesAny(value string) bool {
	value = strings.TrimSpace(value)
	return value == "" || (codeMatchAll.MatchString(value) && strings.Contains(value, "."))
}

// codeFlatten lists the top-level commands in run order, each `runFlow`
// followed by its inline commands (never `retry` or `repeat` bodies, and never
// a `when:` condition), within guard's budget.
func codeFlatten(guard *yamlwalk.Guard, commands *yaml.Node) []*yaml.Node {
	return codeFlattenInto(guard, commands, func(name string, _ *yaml.Node) bool {
		return name == "runFlow"
	})
}

// codeFlattenInto lists the commands in run order, each nested command whose
// mapping argument into accepts followed by its inline commands, recursively,
// within guard's budget, which also pays for reading each listed command
// once or twice more.
func codeFlattenInto(
	guard *yamlwalk.Guard,
	commands *yaml.Node,
	into func(string, *yaml.Node) bool,
) []*yaml.Node {
	var flat []*yaml.Node
	var flatten func(*yaml.Node)
	flatten = func(list *yaml.Node) {
		if list == nil || list.Kind != yaml.SequenceNode || !guard.Enter(list) {
			return
		}
		defer guard.Leave(list)
		for _, item := range list.Content {
			if !guard.Pay(item) {
				return
			}
			flat = append(flat, item)
			if name, arg, ok := codeCommand(item); ok && codeNestedCommands[name] &&
				arg != nil && arg.Kind == yaml.MappingNode && into(name, arg) {
				flatten(codeLookup(arg, "commands"))
			}
		}
	}
	flatten(commands)
	return flat
}

// codeReachedBeforeLastInteraction reports whether selector was asserted or
// waited for before the last interaction, over codeFlatten's commands; false
// when guard stops the flattening, which may have missed the last interaction.
func codeReachedBeforeLastInteraction(
	guard *yamlwalk.Guard,
	commands *yaml.Node,
	selector codeSelector,
) bool {
	flat := codeFlatten(guard, commands)
	if guard.Stopped() {
		return false
	}
	last := -1
	for i, item := range flat {
		if name, _, ok := codeCommand(item); ok && codeInteractions[name] {
			last = i
		}
	}
	for _, item := range flat[:max(last, 0)] {
		name, arg, ok := codeCommand(item)
		if !ok {
			continue
		}
		if reached, ok := codeAssertedSelector(name, arg); ok && reached == selector {
			return true
		}
	}
	return false
}

// codeIsWait reports whether a command is the wait of a wait action:
// extendedWaitUntil on a visible condition (notVisible would complete as soon
// as the text is absent, so it would not wait), with `optional` written as the
// plain scalar `true` and `timeout` as a plain decimal integer equal to
// waitSeconds * 1000. The raw text is checked, so YAML 1.1 forms such as `yes`
// or `240_000` are refused.
func codeIsWait(name string, arg *yaml.Node, waitSeconds int) bool {
	if name != "extendedWaitUntil" || arg == nil || arg.Kind != yaml.MappingNode {
		return false
	}
	if codeLookup(arg, "visible") == nil {
		return false
	}
	optional, ok := codePlainScalar(codeLookup(arg, "optional"), "!!bool")
	if !ok || optional != "true" {
		return false
	}
	timeout, ok := codePlainScalar(codeLookup(arg, "timeout"), "!!int")
	if !ok || !codeDecimal.MatchString(timeout) {
		return false
	}
	value, err := strconv.Atoi(timeout)
	return err == nil && value == waitSeconds*1000
}

// codeDecimal matches a plain decimal integer: no sign, `_`, or base prefix.
var codeDecimal = regexp.MustCompile(`^[0-9]+$`)

// codePlainScalar returns the raw text of an unquoted, non-block scalar whose
// resolved tag is tag.
func codePlainScalar(node *yaml.Node, tag string) (string, bool) {
	node = codeResolve(node)
	if node == nil || node.Kind != yaml.ScalarNode || node.Tag != tag ||
		node.Style&^yaml.TaggedStyle != 0 {
		return "", false
	}
	return node.Value, true
}

// codeStrings calls visit with every scalar, mapping keys included, at any
// depth, as guard lets it (yamlwalk).
func codeStrings(guard *yamlwalk.Guard, node *yaml.Node, visit func(string)) {
	node = codeResolve(node)
	if !guard.Enter(node) {
		return
	}
	defer guard.Leave(node)
	if node.Kind == yaml.ScalarNode {
		visit(node.Value)
		return
	}
	for _, child := range node.Content {
		codeStrings(guard, child, visit)
	}
}

// codeIDPackage captures the package of an Android resource id such as
// `com.example:id/name`; `android:id/...` has no dot, so it never matches.
var codeIDPackage = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9_]*(?:\.[A-Za-z0-9_]+)+):id/`)

// codeForeignIDs refuses every string `id` of a mapping, at any depth of the
// commands (`when:` conditions, nested bodies and relative selectors
// included), whose package is not one of appIDs: such ids, like a keyboard's
// keys, break on another device. One problem per package, in discovery order,
// naming its first id. guard bounds the walk; a yamlwalk.NewOnce guard walks
// each node once.
func codeForeignIDs(guard *yamlwalk.Guard, commands *yaml.Node, appIDs []string) []string {
	var problems []string
	packages := map[string]bool{}
	var visit func(*yaml.Node)
	visit = func(node *yaml.Node) {
		node = codeResolve(node)
		if !guard.Enter(node) {
			return
		}
		defer guard.Leave(node)
		if node.Kind == yaml.MappingNode {
			if !guard.Pay(node) {
				return
			}
			for i := 0; i+1 < len(node.Content); i += 2 {
				key, value := codeResolve(node.Content[i]), codeResolve(node.Content[i+1])
				if !codeIsString(key) || key.Value != "id" || !codeIsString(value) {
					continue
				}
				m := codeIDPackage.FindStringSubmatch(value.Value)
				if m == nil || slices.Contains(appIDs, m[1]) || packages[m[1]] {
					continue
				}
				packages[m[1]] = true
				problems = append(
					problems,
					"selector id \""+value.Value+"\" belongs to another app ("+
						m[1]+"); target the wallet's own elements, or tap the on-screen keyboard's "+
						"keys by their text (e.g. tapOn: \"4\")",
				)
			}
		}
		for _, child := range node.Content {
			visit(child)
		}
	}
	visit(commands)
	return problems
}

// codeRepeatedKeyProblem refuses a key tap that directly follows a tap of the
// same key without below: the second tap can match the character the screen
// shows instead of the key.
func codeRepeatedKeyProblem(key string) string {
	return fmt.Sprintf(
		`the second "%[1]s" key tap can match the "%[1]s" the screen shows; tap the key `+
			`with below: a text between the field and the keyboard (e.g. tapOn: {text: "%[1]s", below: "<text>"})`,
		key,
	)
}

// codeKeyTap returns the character a keyboard key tap types: a tapOn whose
// text (codeTapText) is exactly one character.
func codeKeyTap(name string, arg *yaml.Node) (string, bool) {
	text, ok := codeTapText(name, arg)
	if !ok || utf8.RuneCountInString(text) != 1 {
		return "", false
	}
	return text, true
}

// codeRepeatedKeys returns, once each and in discovery order, every character
// whose key tap directly follows a tap of the same key without `below:`, in
// any command list; a runFlow, retry or repeat body is a list of its own, whose
// run never continues the outer one. `index:` is not enough: it picks the key
// only while the screen still shows the character. guard bounds the walk; a
// yamlwalk.NewOnce guard walks each list once.
func codeRepeatedKeys(guard *yamlwalk.Guard, commands *yaml.Node) []string {
	var keys []string
	var visit func(*yaml.Node)
	visit = func(list *yaml.Node) {
		list = codeResolve(list)
		if list == nil || list.Kind != yaml.SequenceNode || !guard.Enter(list) {
			return
		}
		defer guard.Leave(list)
		previous, tapped := "", false
		for _, item := range list.Content {
			if !guard.Pay(item) {
				return
			}
			name, arg, _ := codeCommand(item)
			key, isKey := codeKeyTap(name, arg)
			mapping := arg != nil && arg.Kind == yaml.MappingNode
			if isKey && tapped && key == previous &&
				(!mapping || codeLookup(arg, "below") == nil) &&
				!slices.Contains(keys, key) {
				keys = append(keys, key)
			}
			previous, tapped = key, isKey
			if codeNestedCommands[name] && mapping {
				visit(codeLookup(arg, "commands"))
			}
		}
	}
	visit(commands)
	return keys
}

// codeLookup returns the value of key in a mapping node, or nil.
func codeLookup(mapping *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if k := codeResolve(mapping.Content[i]); codeIsString(k) && k.Value == key {
			return codeResolve(mapping.Content[i+1])
		}
	}
	return nil
}

func codeResolve(node *yaml.Node) *yaml.Node {
	for node != nil && node.Kind == yaml.AliasNode {
		node = node.Alias
	}
	return node
}

func codeIsString(node *yaml.Node) bool {
	return node != nil && node.Kind == yaml.ScalarNode && node.Tag == "!!str"
}

func codeIsNull(node *yaml.Node) bool {
	return node == nil || (node.Kind == yaml.ScalarNode && node.Tag == "!!null")
}

// codeRepr renders a YAML value like Python: 'text' or None.
func codeRepr(node *yaml.Node) string {
	switch {
	case node == nil || (node.Kind == yaml.ScalarNode && node.Tag == "!!null"):
		return "None"
	case codeIsString(node):
		return "'" + node.Value + "'"
	case node.Kind == yaml.ScalarNode:
		return node.Value
	default:
		out, err := yaml.Marshal(node)
		if err != nil {
			return "?"
		}
		return strings.TrimSpace(string(out))
	}
}

// codeList renders strings like a Python list: ['a', 'b'].
func codeList(items []string) string {
	quoted := make([]string, len(items))
	for i, item := range items {
		quoted[i] = "'" + item + "'"
	}
	return "[" + strings.Join(quoted, ", ") + "]"
}

// codeExpected renders the accepted app IDs: 'a' or one of ['a', 'b'].
func codeExpected(ids []string) string {
	if len(ids) == 1 {
		return "'" + ids[0] + "'"
	}
	return "one of " + codeList(ids)
}

// fcafHeader requires the header appId of an FCAF action to be the package
// of the role's header app.
func (v *codeValidator) fcafHeader(header *yaml.Node, scope *FCAFCodeScope) {
	if header == nil {
		return
	}
	appID := codeLookup(header, "appId")
	want := scope.HeaderAppID()
	if codeIsString(appID) && appID.Value != want {
		v.add(fmt.Sprintf("header appId must be '%s' for the FCAF role %s, found '%s'",
			want, scope.Role.Name, appID.Value))
	}
}

// fcafLaunch requires a role that launches the wallet to run, at top level, a
// launchApp whose target is the wallet package: its scalar argument, else its
// appId, else the header appId. A role that launches nothing must not run one:
// it starts like its reference flow.
func (v *codeValidator) fcafLaunch(header, commands *yaml.Node, scope *FCAFCodeScope) {
	wallet := scope.Packages[walletroles.AppWallet]
	if commands == nil || wallet == "" {
		return
	}
	launchesWallet := slices.Contains(scope.Role.LaunchApps, walletroles.AppWallet)
	if !launchesWallet && len(scope.Role.LaunchApps) > 0 {
		return
	}
	headerApp := ""
	if header != nil {
		if appID := codeLookup(header, "appId"); codeIsString(appID) {
			headerApp = appID.Value
		}
	}
	launched := false
	guard := v.guard(yamlwalk.New())
	for _, item := range commands.Content {
		if !guard.Pay(item) {
			return
		}
		name, arg, ok := codeCommand(item)
		if !ok || name != "launchApp" {
			continue
		}
		target := headerApp
		switch {
		case codeIsString(arg):
			target = arg.Value
		case arg != nil && arg.Kind == yaml.MappingNode:
			if appID := codeLookup(arg, "appId"); codeIsString(appID) {
				target = appID.Value
			}
		}
		if target == wallet {
			launched = true
			break
		}
	}
	switch {
	case launchesWallet && !launched:
		v.add("the role launches the wallet: start the action with launchApp of " + wallet)
	case !launchesWallet && launched:
		v.add("the role does not launch the wallet: start like the reference, without launchApp")
	}
}

// fcafStateConditionProblem refuses a screen detected by a control's state:
// the wallet's no-match notice shares the consent screen's title and offers
// an enabled Share button, so only the listed data tells them apart.
const fcafStateConditionProblem = "a when condition checks the state of a control " +
	"(enabled, checked, focused or selected); identify the screen by what it lists, " +
	"e.g. the requested data on a consent screen"

// codeStateKeys are the selector keys that match a control's state.
var codeStateKeys = []string{"enabled", "checked", "focused", "selected"}

// codeStateCondition reports whether a runFlow `when:`, at any depth of the
// commands, has a visible or notVisible selector that checks a control's
// state; guard bounds the walk, and a yamlwalk.NewOnce guard walks each node
// once.
func codeStateCondition(guard *yamlwalk.Guard, commands *yaml.Node) bool {
	var found func(*yaml.Node) bool
	found = func(node *yaml.Node) bool {
		node = codeResolve(node)
		if !guard.Enter(node) {
			return false
		}
		defer guard.Leave(node)
		if node.Kind == yaml.MappingNode {
			if !guard.Pay(node) {
				return false
			}
			if run := codeLookup(node, "runFlow"); run != nil && run.Kind == yaml.MappingNode {
				if when := codeLookup(run, "when"); when != nil && when.Kind == yaml.MappingNode {
					for _, key := range []string{"visible", "notVisible"} {
						selector := codeLookup(when, key)
						if selector != nil && selector.Kind == yaml.MappingNode &&
							slices.ContainsFunc(codeStateKeys, func(k string) bool {
								return codeLookup(selector, k) != nil
							}) {
							return true
						}
					}
				}
			}
		}
		return slices.ContainsFunc(node.Content, found)
	}
	return found(commands)
}

// fcafStartProblem refuses an action that does not stop the app first when
// the role's reference flow does.
func fcafStartProblem(role string) string {
	return "the reference flow of " + role + " starts by stopping the app; start the action " +
		"with stopApp, or launchApp without stopApp: false"
}

// fcafStart requires the first command to stop the app when the first command
// of the role's reference flow does.
func (v *codeValidator) fcafStart(commands *yaml.Node, role walletroles.Role) {
	if commands == nil {
		return
	}
	docs, err := codeDocuments(role.ReferenceCode)
	if err != nil || len(docs) != 2 || docs[1] == nil || docs[1].Kind != yaml.SequenceNode ||
		len(docs[1].Content) == 0 {
		return
	}
	if codeStopsApp(docs[1].Content[0]) && !codeStopsApp(commands.Content[0]) {
		v.add(fcafStartProblem(role.Name))
	}
}

// codeStopsApp reports whether a command stops the app: stopApp, or launchApp,
// which stops the app first unless its `stopApp` is the plain scalar `false`.
func codeStopsApp(item *yaml.Node) bool {
	name, arg, ok := codeCommand(item)
	switch {
	case !ok:
		return false
	case name == "stopApp":
		return true
	case name != "launchApp":
		return false
	case arg == nil || arg.Kind != yaml.MappingNode:
		return true
	}
	value, ok := codePlainScalar(codeLookup(arg, "stopApp"), "!!bool")
	return !ok || value != "false"
}

// fcafTapAnchorProblem refuses a tap whose screen is identified only by the
// control it taps: the wallet's no-match notice offers the same Share control
// as its consent screen, so only what the screen lists tells them apart.
func fcafTapAnchorProblem(text string) string {
	return "the screen before tapping \"" + text + "\" is identified only by \"" + text +
		"\" itself; assert what the screen shows (on the consent screen, the requested " +
		"data), as the reference flow does"
}

// fcafTapAnchors refuses, in a role that shares or must refuse a request
// (presents > 0 or strict-rejection, never a role that accepts an offer), a
// text tapOn whose screen is identified only by the tapped text (whenTaps), or
// whose strict anchors since the previous interaction (assertVisible,
// extendedWaitUntil visible, scrollUntilVisible) all list the text. Commands
// are read in run order with every runFlow, retry and repeat body inlined; an
// anchor not on a text is another anchor.
func (v *codeValidator) fcafTapAnchors(commands *yaml.Node, role walletroles.Role) {
	if role.IssuesCredential ||
		(role.Presents == 0 && role.Outcome != walletroles.OutcomeRejection) {
		return
	}
	v.whenTaps(newCodeTapScan(v.guard(yamlwalk.New())), commands)
	flat := codeFlattenInto(v.guard(yamlwalk.New()), commands,
		func(string, *yaml.Node) bool { return true })
	for i, item := range flat {
		name, arg, ok := codeCommand(item)
		if !ok {
			continue
		}
		text, ok := codeTapText(name, arg)
		if !ok {
			continue
		}
		only := false
		for j := i - 1; j >= 0; j-- {
			before, beforeArg, ok := codeCommand(flat[j])
			if !ok {
				continue
			}
			if selector := codeAnchor(before, beforeArg); selector != nil {
				anchored, isText := codeSelectorText(selector)
				if !isText || !codeAlternates(anchored, text) {
					only = false
					break
				}
				only = true
				continue
			}
			if codeInteractions[before] {
				break
			}
		}
		if only {
			v.add(fcafTapAnchorProblem(text))
		}
	}
}

// codeTapScan is the state of one whenTaps scan: guard bounds it, and since
// neither whenTaps on a list nor the decision of a nested command list
// (codeTapScan.decides) depends on how the list is reached, each list is
// scanned once and decided once, however many aliases reach it.
type codeTapScan struct {
	guard   *yamlwalk.Guard
	scanned map[*yaml.Node]bool
	decided map[*yaml.Node]codeDecision
}

// codeDecision is what codeTapScan.interactsBeforeAnchor found in a list.
type codeDecision struct {
	decided, interacts bool
}

func newCodeTapScan(guard *yamlwalk.Guard) *codeTapScan {
	return &codeTapScan{
		guard:   guard,
		scanned: map[*yaml.Node]bool{},
		decided: map[*yaml.Node]codeDecision{},
	}
}

// whenTaps runs whenTap on every runFlow of the commands, in run order, nested
// bodies included, each list once, within the scan's budget. One pass from
// the end of each list first finds, for each command, whether an interaction
// follows it before another strict anchor (codeTapScan.decides).
func (v *codeValidator) whenTaps(s *codeTapScan, commands *yaml.Node) {
	if commands == nil || commands.Kind != yaml.SequenceNode || s.scanned[commands] ||
		!s.guard.Enter(commands) {
		return
	}
	s.scanned[commands] = true
	defer s.guard.Leave(commands)
	items := commands.Content
	interactsAfter := make([]bool, len(items))
	interacts := false
	for j := len(items) - 1; j >= 0; j-- {
		interactsAfter[j] = interacts
		decided, itemInteracts := s.decides(items[j])
		if s.guard.Stopped() {
			return
		}
		if decided {
			interacts = itemInteracts
		}
	}
	for j, item := range items {
		name, arg, ok := codeCommand(item)
		if !ok || !codeNestedCommands[name] || arg == nil || arg.Kind != yaml.MappingNode {
			continue
		}
		if name == "runFlow" {
			v.whenTap(s.guard, arg, interactsAfter[j])
		}
		v.whenTaps(s, codeLookup(arg, "commands"))
		if s.guard.Stopped() {
			return
		}
	}
}

// whenTap refuses the taps of a runFlow whose `when: visible` is the tapped
// text or lists it among its `|` alternatives, unless the runFlow only
// dismisses the control: no `notVisible`, no interaction after the tap in its
// body, and none in the commands after it before another strict anchor
// (interactsAfter).
func (v *codeValidator) whenTap(guard *yamlwalk.Guard, arg *yaml.Node, interactsAfter bool) {
	when, inner := codeLookup(arg, "when"), codeLookup(arg, "commands")
	if when == nil || when.Kind != yaml.MappingNode || inner == nil ||
		inner.Kind != yaml.SequenceNode {
		return
	}
	visible, ok := codeSelectorText(codeLookup(when, "visible"))
	if !ok {
		return
	}
	alternatives := map[string]bool{}
	for _, alternative := range strings.Split(visible, "|") {
		alternatives[alternative] = true
	}
	for k, item := range inner.Content {
		if !guard.Pay(item) {
			return
		}
		name, tapArg, ok := codeCommand(item)
		if !ok {
			continue
		}
		text, ok := codeTapText(name, tapArg)
		if !ok || !alternatives[text] {
			continue
		}
		if codeLookup(when, "notVisible") != nil || interactsAfter ||
			codeInteracts(guard, inner.Content[k+1:]) {
			v.add(fcafTapAnchorProblem(text))
		}
	}
}

// decides reports whether a command decides interactsBeforeAnchor (it is a
// strict anchor or an interaction, or the body of a `retry` or of a `runFlow`
// without `when` holds one) and whether an interaction comes first. The scan
// pays for the command each time; a nested body is decided once and its
// decision reused.
func (s *codeTapScan) decides(item *yaml.Node) (bool, bool) {
	if !s.guard.Pay(item) {
		return false, false
	}
	name, arg, ok := codeCommand(item)
	switch {
	case !ok:
		return false, false
	case codeAnchor(name, arg) != nil:
		return true, false
	case codeInteractions[name]:
		return true, true
	case codeUnconditionalBody(name, arg):
		nested := codeLookup(arg, "commands")
		if nested == nil || nested.Kind != yaml.SequenceNode {
			return false, false
		}
		if d, ok := s.decided[nested]; ok {
			return d.decided, d.interacts
		}
		if !s.guard.Enter(nested) {
			return false, false
		}
		defer s.guard.Leave(nested)
		decided, interacts := s.interactsBeforeAnchor(nested.Content)
		if !s.guard.Stopped() {
			s.decided[nested] = codeDecision{decided: decided, interacts: interacts}
		}
		return decided, interacts
	}
	return false, false
}

// interactsBeforeAnchor scans the commands in run order, into the bodies of
// `retry` and of `runFlow` without `when`, and reports whether it decided
// (met a strict anchor or an interaction) and whether an interaction came
// first (decides).
func (s *codeTapScan) interactsBeforeAnchor(items []*yaml.Node) (bool, bool) {
	for _, item := range items {
		if decided, interacts := s.decides(item); decided || s.guard.Stopped() {
			return decided, interacts
		}
	}
	return false, false
}

// codeUnconditionalBody reports whether a command's body always runs and must
// pass: a `retry`, or a `runFlow` without `when`.
func codeUnconditionalBody(name string, arg *yaml.Node) bool {
	if arg == nil || arg.Kind != yaml.MappingNode {
		return false
	}
	return name == "retry" || (name == "runFlow" && codeLookup(arg, "when") == nil)
}

// codeInteracts reports whether any of the commands, nested bodies included,
// is an interaction; guard pays for each command and bounds the nested
// bodies, and a scan that spends it reports false.
func codeInteracts(guard *yamlwalk.Guard, items []*yaml.Node) bool {
	for _, item := range items {
		if !guard.Pay(item) {
			return false
		}
		name, arg, ok := codeCommand(item)
		if !ok {
			continue
		}
		if codeInteractions[name] {
			return true
		}
		if codeNestedCommands[name] && arg != nil && arg.Kind == yaml.MappingNode {
			nested := codeLookup(arg, "commands")
			if nested == nil || nested.Kind != yaml.SequenceNode || !guard.Enter(nested) {
				continue
			}
			interacts := codeInteracts(guard, nested.Content)
			guard.Leave(nested)
			if interacts {
				return true
			}
		}
	}
	return false
}

// codeTapText returns the text a tapOn targets: its string argument, else
// its string `text`.
func codeTapText(name string, arg *yaml.Node) (string, bool) {
	if name != "tapOn" {
		return "", false
	}
	return codeSelectorText(arg)
}

// codeSelectorText returns the text of a selector: a string, else the string
// `text` of a mapping.
func codeSelectorText(selector *yaml.Node) (string, bool) {
	if selector != nil && selector.Kind == yaml.MappingNode {
		selector = codeLookup(selector, "text")
	}
	if !codeIsString(selector) {
		return "", false
	}
	return selector.Value, true
}

// codeAlternates reports whether pattern is text or lists it among its `|`
// alternatives.
func codeAlternates(pattern, text string) bool {
	return slices.Contains(strings.Split(pattern, "|"), text)
}

// codeHolds reports whether a check is strict, as walletroles.ScreenshotConditions
// reads it: no options mapping, no `optional`, or `optional` the plain scalar
// `false`. Any other value (`true`, `"false"`, `yes`) counts as optional.
func codeHolds(options *yaml.Node) bool {
	if options == nil || options.Kind != yaml.MappingNode {
		return true
	}
	optional := codeLookup(options, "optional")
	if optional == nil {
		return true
	}
	value, ok := codePlainScalar(optional, "!!bool")
	return ok && value == "false"
}

// codeAnchor returns the selector a strict anchor checks: a non-optional
// assertVisible, extendedWaitUntil visible or scrollUntilVisible element;
// nil for any other command.
func codeAnchor(name string, arg *yaml.Node) *yaml.Node {
	switch name {
	case "assertVisible":
		if codeHolds(arg) {
			return arg
		}
	case "extendedWaitUntil", "scrollUntilVisible":
		key := "visible"
		if name == "scrollUntilVisible" {
			key = "element"
		}
		if arg != nil && arg.Kind == yaml.MappingNode && codeHolds(arg) {
			return codeLookup(arg, key)
		}
	}
	return nil
}

// fcafScreenshotPhrases says where each contract screenshot condition is taken.
var fcafScreenshotPhrases = map[walletroles.ScreenshotCondition]string{
	walletroles.ScreenshotGated: "after a check that proves %s: a non-optional assertion " +
		"before it, outside any runFlow when",
	walletroles.ScreenshotWhileScreen:   "inside runFlow when: visible, while %s is shown",
	walletroles.ScreenshotUnconditional: "at top level, before any non-optional check",
}

// fcafScreenshots checks the screenshots of an FCAF action against its role:
// a silent role takes none, another role stores at least one unless it
// waits, every contract screenshot is stored under its condition (a
// while-screen one under a runFlow when that names a screen), and the other
// names fit the role's diagnostic name budget. A walk that stops checks
// nothing: a screenshot it did not reach would read as missing.
func (v *codeValidator) fcafScreenshots(code string, commands *yaml.Node, role walletroles.Role) {
	guard := v.guard(yamlwalk.New())
	conditions, err := walletroles.ScreenshotConditions(guard, code)
	if err != nil || guard.Stopped() {
		return
	}
	if role.Silent {
		if len(conditions) > 0 {
			v.add(fmt.Sprintf("the FCAF role %s takes no screenshot", role.Name))
		}
		return
	}
	if role.Outcome != walletroles.OutcomeWait && len(conditions) == 0 {
		v.add(fmt.Sprintf(
			"the FCAF role %s must store at least one screenshot of the screen it reached",
			role.Name,
		))
	}
	anchors := map[string][]bool{}
	if slices.ContainsFunc(role.Screenshots, func(shot walletroles.Screenshot) bool {
		return shot.When == walletroles.ScreenshotWhileScreen
	}) {
		codeWhileScreenAnchors(v.guard(yamlwalk.New()), commands, false, false, anchors)
	}
	contract := make(map[string]bool, len(role.Screenshots))
	for _, shot := range role.Screenshots {
		contract[shot.Name] = true
		recorded, ok := conditions[shot.Name]
		if !ok {
			v.add(fmt.Sprintf("the FCAF role %s must store the screenshot %s (%s: %s)",
				role.Name, shot.Name, shot.When, shot.Screen))
			continue
		}
		switch {
		case slices.ContainsFunc(recorded, func(c walletroles.ScreenshotCondition) bool {
			return c != shot.When
		}):
			phrase := fcafScreenshotPhrases[shot.When]
			if strings.Contains(phrase, "%s") {
				phrase = fmt.Sprintf(phrase, shot.Screen)
			}
			v.add(fmt.Sprintf("screenshot %s must be taken %s", shot.Name, phrase))
		case shot.When == walletroles.ScreenshotWhileScreen &&
			(len(anchors[shot.Name]) == 0 || slices.Contains(anchors[shot.Name], false)):
			v.add(fcafLooseWhileScreenProblem(shot.Name))
		}
	}
	names := make([]string, 0, len(conditions))
	for name := range conditions {
		if !contract[name] {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	for _, name := range names {
		if utf8.RuneCountInString(name) > role.DiagnosticNameBudget {
			v.add(fmt.Sprintf(
				"screenshot %s is longer than %d characters, the room the FCAF pipeline step ids leave",
				name,
				role.DiagnosticNameBudget,
			))
		}
	}
}

// fcafLooseWhileScreenProblem refuses a while-screen contract screenshot not
// taken under a runFlow when that names a screen: its condition decides the
// verdict, so text on any screen must not satisfy it.
func fcafLooseWhileScreenProblem(name string) string {
	return "screenshot " + name + " decides the verdict while its screen is shown: take it inside " +
		"runFlow when: visible with that screen's own words or a literal id, not a pattern: each `|` " +
		"alternative a literal of at least 3 characters (5 between a leading and a trailing `.*`) " +
		"with ( ) [ ] { } . * + ? ^ $ | \\ escaped, at most a leading or trailing `.*`, matching no " +
		"unrelated text"
}

// codeLiteral is literal text: characters that are not regex syntax, or regex
// syntax escaped.
const codeLiteral = `(?:[^.^$*+?()\[\]{}|\\]|\\[.^$*+?()\[\]{}|\\])+`

// codeWrappedLiteralMin is how many non-space characters a literal between a
// leading and a trailing `.*` needs: such an alternative matches any text that
// contains it.
const codeWrappedLiteralMin = 5

var (
	codeLiteralText = regexp.MustCompile(`^(\.\*)?(` + codeLiteral + `)(\.\*)?$`)
	codeLiteralID   = regexp.MustCompile(`^` + codeLiteral + `$`)
	codeUnescape    = regexp.MustCompile(`\\(.)`)
	// codeAnyScreenProbes are texts and ids of unrelated screens: a condition
	// that fully matches one names no screen (Maestro matches text and id
	// selectors as case-insensitive full-string regexes).
	codeAnyScreenProbes = []string{
		"", " ", "x", "0", "zq", "Lorem ipsum 123", "\n", "android:id/content",
		"The information and settings are loading, please wait: https://example.com/notice",
	}
)

// codeAlternatives splits pattern at each unescaped `|`.
func codeAlternatives(pattern string) []string {
	var parts []string
	start := 0
	for i := 0; i < len(pattern); i++ {
		switch pattern[i] {
		case '\\':
			i++
		case '|':
			parts = append(parts, pattern[start:i])
			start = i + 1
		}
	}
	return append(parts, pattern[start:])
}

// codeNamesNoScreen reports whether a text (id: an id) selector names no
// particular screen. It must be literal words: each `|` alternative of a text
// a literal (with at most a leading and a trailing `.*`), an id one literal not
// of `android:`, each of at least 3 non-space characters once unescaped
// (codeWrappedLiteralMin between a leading and a trailing `.*`), and the whole
// pattern must fully match none of codeAnyScreenProbes.
func codeNamesNoScreen(pattern string, id bool) bool {
	parts := []string{pattern}
	if !id {
		parts = codeAlternatives(pattern)
	}
	for _, part := range parts {
		var literal string
		wrapped := false
		if id {
			literal = codeLiteralID.FindString(part)
		} else if m := codeLiteralText.FindStringSubmatch(part); m != nil {
			literal, wrapped = m[2], m[1] != "" && m[3] != ""
		}
		minimum := 3
		if wrapped {
			minimum = codeWrappedLiteralMin
		}
		unescaped := strings.ReplaceAll(codeUnescape.ReplaceAllString(literal, "$1"), " ", "")
		if utf8.RuneCountInString(unescaped) < minimum {
			return true
		}
	}
	if id && strings.HasPrefix(strings.ToLower(pattern), "android:") {
		return true
	}
	compiled, err := regexp.Compile(`(?is)^(?:` + pattern + `)$`)
	if err != nil {
		return true
	}
	return slices.ContainsFunc(codeAnyScreenProbes, compiled.MatchString)
}

// codeAnchorsScreen reports whether a runFlow when checks that a particular
// screen is shown: visible with a string text, or a string id, that names one.
func codeAnchorsScreen(when *yaml.Node) bool {
	if when == nil || when.Kind != yaml.MappingNode {
		return false
	}
	visible := codeLookup(when, "visible")
	if visible != nil && visible.Kind == yaml.MappingNode {
		if id := codeLookup(visible, "id"); codeIsString(id) {
			return !codeNamesNoScreen(id.Value, true)
		}
	}
	text, ok := codeSelectorText(visible)
	return ok && !codeNamesNoScreen(text, false)
}

// codeWhileScreenAnchors adds to found, for each takeScreenshot inside a
// runFlow with when (inWhen), whether one of its enclosing when conditions
// anchors a screen (codeAnchorsScreen), under the screenshot's name: its
// string argument, else its string path, else "". guard bounds the walk.
func codeWhileScreenAnchors(
	guard *yamlwalk.Guard,
	commands *yaml.Node,
	inWhen, anchored bool,
	found map[string][]bool,
) {
	commands = codeResolve(commands)
	if commands == nil || commands.Kind != yaml.SequenceNode || !guard.Enter(commands) {
		return
	}
	defer guard.Leave(commands)
	for _, item := range commands.Content {
		if !guard.Pay(item) {
			return
		}
		item = codeResolve(item)
		if item.Kind != yaml.MappingNode {
			continue
		}
		for i := 0; i+1 < len(item.Content); i += 2 {
			key, value := codeResolve(item.Content[i]), codeResolve(item.Content[i+1])
			if !codeIsString(key) {
				continue
			}
			var nested *yaml.Node
			if value != nil && value.Kind == yaml.MappingNode {
				nested = codeLookup(value, "commands")
			}
			switch key.Value {
			case "takeScreenshot":
				if !inWhen {
					continue
				}
				name := value
				if value != nil && value.Kind == yaml.MappingNode {
					name = codeLookup(value, "path")
				}
				if !codeIsString(name) {
					name = &yaml.Node{}
				}
				found[name.Value] = append(found[name.Value], anchored)
			case "runFlow":
				var when *yaml.Node
				if value != nil && value.Kind == yaml.MappingNode {
					when = codeLookup(value, "when")
				}
				if when == nil {
					codeWhileScreenAnchors(guard, nested, inWhen, anchored, found)
				} else {
					codeWhileScreenAnchors(
						guard,
						nested,
						true,
						anchored || codeAnchorsScreen(when),
						found,
					)
				}
			case "retry", "repeat":
				codeWhileScreenAnchors(guard, nested, inWhen, anchored, found)
			}
		}
	}
}

// codeIsDeliberateFailure reports whether an assertTrue argument always
// fails: the scalar false, or a mapping of condition "false" and an optional
// string label.
func codeIsDeliberateFailure(arg *yaml.Node) bool {
	if arg == nil {
		return false
	}
	if arg.Kind == yaml.ScalarNode {
		return arg.Value == "false"
	}
	if arg.Kind != yaml.MappingNode {
		return false
	}
	for i := 0; i+1 < len(arg.Content); i += 2 {
		key, value := codeResolve(arg.Content[i]), codeResolve(arg.Content[i+1])
		switch {
		case !codeIsString(key):
			return false
		case key.Value == "condition":
			if !codeIsString(value) || value.Value != "false" {
				return false
			}
		case key.Value == "label":
			if !codeIsString(value) {
				return false
			}
		default:
			return false
		}
	}
	return codeLookup(arg, "condition") != nil
}

// WalletCheckFailureMaestroText is what Maestro prints when an unlabelled wallet check
// (assertTrue: false) fails the flow.
const WalletCheckFailureMaestroText = "Assert that false is true"

// WalletCheckFailureCommands returns, in command order, what Maestro prints (a command's label
// when it has one, else its description) when one of the wallet checks of an action for a role
// whose outcome is outcome fails the flow. A wallet check fails only when the wallet does what
// the role forbids, never because the action is wrong:
//   - an assertTrue: false (or assertTrue: {condition: "false", label}) inside the commands of a
//     runFlow with `when:`, at any depth: that branch runs only on the forbidden screen;
//     unlabelled, it prints WalletCheckFailureMaestroText;
//   - a labelled assertion in such a branch, after the last interaction of its list, when its
//     list or an ancestor list within the branch holds such an assertTrue: false (such as an
//     assertNotVisible that the wallet did not complete the presentation);
//   - for a strict-rejection role, every non-optional assertNotVisible: it fails only when the
//     forbidden text is on screen; unlabelled, it prints codeNotVisibleText.
//
// A label used by more than one command is ignored: another command would print it too. Code
// that does not parse, or has no command list (the second document), has none, and so has code
// whose label count or check walk spends its yamlwalk budget: an unseen command could share a
// label, so no failure is read as a wallet check.
func WalletCheckFailureCommands(code string, outcome walletroles.Outcome) []string {
	docs, err := codeDocuments(code)
	if err != nil || len(docs) < 2 {
		return nil
	}
	counter := yamlwalk.NewOnce()
	labels := map[string]int{}
	codeCountLabels(counter, docs[1], labels)
	w := codeWalletChecks{outcome: outcome, guard: yamlwalk.New()}
	w.walk(docs[1], false, false)
	if counter.Stopped() || w.guard.Stopped() {
		return nil
	}
	var texts []string
	seen := map[string]bool{}
	for _, c := range w.checks {
		if (!c.labeled || labels[c.text] == 1) && !seen[c.text] {
			seen[c.text] = true
			texts = append(texts, c.text)
		}
	}
	return texts
}

// codeCountLabels counts, into labels, the label of every command of a
// command list and its nested bodies, each list once (yamlwalk.NewOnce).
func codeCountLabels(guard *yamlwalk.Guard, list *yaml.Node, labels map[string]int) {
	if list == nil || list.Kind != yaml.SequenceNode || !guard.Enter(list) {
		return
	}
	defer guard.Leave(list)
	for _, item := range list.Content {
		if !guard.Pay(item) {
			return
		}
		name, arg, ok := codeCommand(item)
		if !ok {
			continue
		}
		if label := codeCommandLabel(arg); label != "" {
			labels[label]++
		}
		if codeNestedCommands[name] && arg != nil && arg.Kind == yaml.MappingNode {
			codeCountLabels(guard, codeLookup(arg, "commands"), labels)
		}
	}
}

// codeWalletCheck is one wallet check's text, labeled when it is a label.
type codeWalletCheck struct {
	text    string
	labeled bool
}

// codeWalletChecks collects the wallet checks of one action
// (WalletCheckFailureCommands).
type codeWalletChecks struct {
	outcome walletroles.Outcome
	guard   *yamlwalk.Guard
	checks  []codeWalletCheck
}

// walk collects the wallet checks of a command list and its nested bodies.
// conditional: the list is inside the commands of a runFlow with `when:`;
// checked: an ancestor list within that runFlow holds a deliberate failure.
func (w *codeWalletChecks) walk(list *yaml.Node, conditional, checked bool) {
	if list == nil || list.Kind != yaml.SequenceNode || !w.guard.Enter(list) {
		return
	}
	defer w.guard.Leave(list)
	last := -1
	for i, item := range list.Content {
		if !w.guard.Pay(item) {
			return
		}
		name, arg, ok := codeCommand(item)
		if !ok {
			continue
		}
		if conditional && name == "assertTrue" && codeIsDeliberateFailure(arg) {
			checked = true
		}
		if codeInteractions[name] || name == "launchApp" ||
			codeNestedCommands[name] && codeInteracts(w.guard, []*yaml.Node{item}) {
			last = i
		}
	}
	if w.guard.Stopped() {
		return
	}
	for i, item := range list.Content {
		name, arg, ok := codeCommand(item)
		if !ok {
			continue
		}
		w.command(name, arg, conditional, checked && i > last)
		if codeNestedCommands[name] && arg != nil && arg.Kind == yaml.MappingNode {
			w.walk(codeLookup(arg, "commands"),
				conditional || name == "runFlow" && codeLookup(arg, "when") != nil, checked)
			if w.guard.Stopped() {
				return
			}
		}
	}
}

// command collects the command when it is a wallet check; settled: it sits
// after the last interaction of a list that holds, or has an ancestor within
// the conditional runFlow that holds, a deliberate failure.
func (w *codeWalletChecks) command(name string, arg *yaml.Node, conditional, settled bool) {
	label := codeCommandLabel(arg)
	switch {
	case name == "assertTrue" && codeIsDeliberateFailure(arg):
		if !conditional {
			return
		}
		if label == "" {
			w.checks = append(w.checks, codeWalletCheck{WalletCheckFailureMaestroText, false})
			return
		}
		w.checks = append(w.checks, codeWalletCheck{label, true})
	case name == "assertNotVisible" && w.outcome == walletroles.OutcomeRejection &&
		codeHolds(arg):
		if label != "" {
			w.checks = append(w.checks, codeWalletCheck{label, true})
		} else if text, ok := codeNotVisibleText(arg); ok {
			w.checks = append(w.checks, codeWalletCheck{text, false})
		}
	case label != "" && strings.HasPrefix(name, "assert") && settled:
		w.checks = append(w.checks, codeWalletCheck{label, true})
	}
}

// codeCommandLabel returns the trimmed string label of a command's mapping
// argument, "" when it has none.
func codeCommandLabel(arg *yaml.Node) string {
	if arg == nil || arg.Kind != yaml.MappingNode {
		return ""
	}
	if label := codeLookup(arg, "label"); codeIsString(label) {
		return strings.TrimSpace(label.Value)
	}
	return ""
}

// codeNotVisibleText returns what Maestro prints for an unlabelled
// assertNotVisible whose selector is a text, an id, or both: `Assert that
// "<text>", id: <id> is not visible`, text and id as written (a regex too).
// Maestro cli-2.13.0 builds it in AssertConditionCommand.originalDescription
// ("Assert that ${condition.description()}"), Condition.description()
// ("${it.description()} is not visible") and ElementSelector.description()
// ("\"$textRegex\"", "id: $idRegex", joined by ", "). Any other selector key
// has no text here.
func codeNotVisibleText(arg *yaml.Node) (string, bool) {
	var text, id *yaml.Node
	switch {
	case codeIsString(arg):
		text = arg
	case arg != nil && arg.Kind == yaml.MappingNode:
		for i := 0; i+1 < len(arg.Content); i += 2 {
			key, value := codeResolve(arg.Content[i]), codeResolve(arg.Content[i+1])
			switch {
			case !codeIsString(key):
				return "", false
			case key.Value == "text":
				text = value
			case key.Value == "id":
				id = value
			case key.Value != "label" && key.Value != "optional":
				return "", false
			}
		}
	default:
		return "", false
	}
	var parts []string
	if text != nil {
		if !codeIsString(text) {
			return "", false
		}
		parts = append(parts, "\""+text.Value+"\"")
	}
	if id != nil {
		if !codeIsString(id) {
			return "", false
		}
		parts = append(parts, "id: "+id.Value)
	}
	if len(parts) == 0 {
		return "", false
	}
	return "Assert that " + strings.Join(parts, ", ") + " is not visible", true
}

// codeKeepsState reports whether a launchApp clearState value keeps the app
// state: absent, or the plain scalar `false`. Any other value, YAML 1.1
// forms such as `yes` or `on` and quoted strings included, may clear it.
func codeKeepsState(node *yaml.Node) bool {
	if node == nil {
		return true
	}
	value, ok := codePlainScalar(node, "!!bool")
	return ok && value == "false"
}
