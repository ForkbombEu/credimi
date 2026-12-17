// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package walletroles

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/forkbombeu/credimi/pkg/fcaf/catalog"
	"github.com/forkbombeu/credimi/pkg/fcaf/dsl"
	"github.com/forkbombeu/credimi/pkg/internal/yamlwalk"
	"github.com/pocketbase/pocketbase/tools/inflector"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

const (
	repositoryRoot       = "../../../config_templates/fcaf"
	referenceNamespace   = "fcaf-1/eudiw-beta-wallet/"
	mobileAutomationTask = "mobile-automation"
	// screenshotStemBudget is PocketBase's 100-character cap on the snake-cased
	// `<step id>-<name>` stem, less the separator.
	screenshotStemBudget = 99
)

// shareTap counts the consent screen's Share action, which is the point at
// which the wallet spends a credential instance. A flow that shares twice, such
// as a scenario exercising two valid presentations in one step, spends two.
// A Share reached only through a `when: visible "Requested data"` guard counts
// too: the negative actions share whenever a tolerant Wallet shows the consent
// screen, and an instance that is spent but modelled as unspent would leave a
// later presentation of the same scenario running on an empty Wallet, whose
// refusal or no-match evidence would then prove nothing.
var shareTap = regexp.MustCompile(
	`tapOn:\s*(?:"Share"|\{[^}\n]*text:\s*"Share"|\n\s*text:\s*"Share")`,
)

var (
	flowParameter  = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}`)
	screenshotStep = regexp.MustCompile(
		`\$\{\{\s*([A-Za-z0-9_.-]+?)\.outputs\.flow_output\.maestro_screenshot_urls`,
	)
)

// suitePipeline is a suite's generated complete pipeline, with the roles each
// of its mobile steps runs.
type suitePipeline struct {
	suite           string
	steps           []map[string]any
	stepRoles       map[string][]string
	pipelineOutputs map[string]any
	tests           map[string]dsl.TestDefinition
}

func loadSuitePipeline(t *testing.T, suite string) suitePipeline {
	t.Helper()
	slug := strings.ReplaceAll(suite, "_", "-")
	slug = strings.ReplaceAll(slug, "/", "-")
	path := filepath.Join(
		repositoryRoot,
		suite,
		"pipelines",
		"fcaf-"+slug+"-complete-validation.yaml",
	)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	var definition struct {
		Steps []map[string]any `yaml:"steps"`
	}
	require.NoError(t, yaml.Unmarshal(data, &definition), path)
	tests, err := catalog.LoadTests(filepath.Join(repositoryRoot, suite, "tests"))
	require.NoError(t, err)

	pipeline := suitePipeline{
		suite:     suite,
		steps:     definition.Steps,
		stepRoles: map[string][]string{},
		tests:     tests,
	}
	for _, step := range definition.Steps {
		id, _ := step["id"].(string)
		with, _ := step["with"].(map[string]any)
		switch use, _ := step["use"].(string); use {
		case mobileAutomationTask:
			pipeline.stepRoles[id] = stepRoles(t, id, with)
		case "fcaf-validation":
			pipeline.pipelineOutputs, _ = with["pipeline_outputs"].(map[string]any)
		}
	}
	require.NotEmpty(t, pipeline.pipelineOutputs, "%s has no fcaf-validation outputs", path)
	return pipeline
}

// stepRoles returns the roles a mobile step runs, in order; its own is last.
func stepRoles(t *testing.T, id string, with map[string]any) []string {
	t.Helper()
	var actionIDs []string
	if actionID, ok := with["action_id"].(string); ok {
		actionIDs = append(actionIDs, actionID)
	}
	entries, _ := with["actions"].([]any)
	for _, raw := range entries {
		entry, _ := raw.(map[string]any)
		actionID, _ := entry["id"].(string)
		actionIDs = append(actionIDs, actionID)
	}
	require.NotEmpty(t, actionIDs, "mobile step %q runs no stored action", id)
	roles := make([]string, 0, len(actionIDs))
	for _, actionID := range actionIDs {
		role, found := strings.CutPrefix(actionID, referenceNamespace)
		require.Truef(t, found, "mobile step %q runs %q, not a reference action", id, actionID)
		roles = append(roles, role)
	}
	return roles
}

// TestRepositoryContract pins fcaf-roles.yaml to the reference flows, the
// generated complete pipelines and the FCAF tests that read their screenshots.
func TestRepositoryContract(t *testing.T) {
	contract, err := Load(repositoryRoot)
	require.NoError(t, err)
	pipelines := []suitePipeline{
		loadSuitePipeline(t, "wallet_solution/relying_party"),
		loadSuitePipeline(t, "wallet_solution/attestation_provider"),
	}

	referenced := map[string][]string{}
	budgets := map[string]int{}
	for _, pipeline := range pipelines {
		for stepID, roles := range pipeline.stepRoles {
			budget := screenshotStemBudget - len(inflector.Snakecase(stepID))
			for _, role := range roles {
				if !slices.Contains(referenced[role], pipeline.suite) {
					referenced[role] = append(referenced[role], pipeline.suite)
				}
				if current, seen := budgets[role]; !seen || budget < current {
					budgets[role] = budget
				}
			}
		}
	}

	t.Run("role set", func(t *testing.T) {
		names := make([]string, 0, len(contract.Roles))
		for _, role := range contract.Roles {
			names = append(names, role.Name)
		}
		sort.Strings(names)
		assert.Equal(t, slices.Sorted(maps.Keys(referenced)), names)
	})

	t.Run("suites", func(t *testing.T) {
		for _, role := range contract.Roles {
			want := slices.Sorted(slices.Values(referenced[role.Name]))
			assert.Equalf(t, want, slices.Sorted(slices.Values(role.Suites)), "role %q", role.Name)
		}
	})

	t.Run("diagnostic budget", func(t *testing.T) {
		for _, role := range contract.Roles {
			assert.Equalf(
				t,
				budgets[role.Name],
				role.DiagnosticNameBudget,
				"role %q",
				role.Name,
			)
		}
	})

	t.Run("verdict bindings", func(t *testing.T) {
		owned := map[string]map[string]struct{}{}
		for _, pipeline := range pipelines {
			for _, binding := range verdictBindings(t, pipeline) {
				roles, mobile := pipeline.stepRoles[binding.stepID]
				require.Truef(
					t,
					mobile,
					"test %s reads %q from %q, not a mobile step",
					binding.testID,
					binding.name,
					binding.stepID,
				)
				role := roles[len(roles)-1]
				if owned[role] == nil {
					owned[role] = map[string]struct{}{}
				}
				owned[role][binding.name] = struct{}{}
				assert.LessOrEqualf(
					t,
					len(inflector.Snakecase(binding.name)),
					screenshotStemBudget-len(inflector.Snakecase(binding.stepID)),
					"test %s reads %q from step %q, whose stem PocketBase truncates",
					binding.testID,
					binding.name,
					binding.stepID,
				)
			}
		}
		for _, role := range contract.Roles {
			want := slices.Collect(maps.Keys(owned[role.Name]))
			got := make([]string, 0, len(role.Screenshots))
			for _, shot := range role.Screenshots {
				got = append(got, shot.Name)
			}
			assert.ElementsMatchf(t, want, got, "verdict screenshots of role %q", role.Name)
		}
	})

	t.Run("reference code", func(t *testing.T) {
		apps := map[string]App{}
		for app, packageID := range contract.Reference.AppIDs {
			apps[packageID] = app
		}
		for _, role := range contract.Roles {
			t.Run(role.Name, func(t *testing.T) {
				requireReferenceMatches(t, role, apps)
			})
		}
	})

	t.Run("injected roles", func(t *testing.T) {
		reset := referenceNamespace + contract.Injected(InjectedReset).Name
		for _, pipeline := range pipelines {
			prelude := pipeline.steps[0]
			require.Equal(t, "onboard-reference-wallet", prelude["id"], pipeline.suite)
			with, _ := prelude["with"].(map[string]any)
			assert.Equal(t, reset, with["action_id"], pipeline.suite)
		}
	})

	t.Run("authoring set", func(t *testing.T) {
		for _, role := range contract.Roles {
			for _, suite := range role.Suites {
				requireAuthoringSet(t, contract, role, suite)
			}
		}
	})
}

// requireAuthoringSet checks the role's authoring set in suite. Its primary and
// pins must be fixtures of the suite their scenario belongs to, so a typo in an
// ID aimed at another of the role's suites fails here too.
func requireAuthoringSet(t *testing.T, contract *Contract, role Role, suite string) {
	t.Helper()
	fixtures, err := contract.Fixtures(repositoryRoot, suite, role.Name)
	require.NoError(t, err, role.Name)
	names, err := contract.ScenarioNames(repositoryRoot, suite)
	require.NoError(t, err, suite)
	ownSuite := func(id string) bool {
		scenario, _, _ := strings.Cut(id, "#")
		_, ok := names[scenario]
		return ok
	}
	ids := slices.Clone(role.AuthoringFixtures)
	if role.AuthoringPrimary != "" {
		ids = append(ids, role.AuthoringPrimary)
	}
	for _, id := range ids {
		home, homeFixtures := suite, fixtures
		if !ownSuite(id) {
			home, homeFixtures = authoringIDSuite(t, contract, role, id)
		}
		assert.Truef(t, slices.ContainsFunc(homeFixtures, func(f Fixture) bool {
			return f.ID == id
		}), "role %q names %q, which is not one of its fixtures in %s", role.Name, id, home)
	}
	set, err := contract.AuthoringSet(repositoryRoot, suite, role.Name)
	require.NoError(t, err, role.Name)
	if role.Injected == InjectedIssuance || len(fixtures) == 0 {
		return
	}
	require.NotEmptyf(t, set, "role %q has fixtures in %s but no authoring set", role.Name, suite)
	assert.LessOrEqualf(t, len(set), 1+len(role.AuthoringFixtures),
		"role %q in %s: one authoring fixture plus its pins", role.Name, suite)
	switch {
	case role.AuthoringPrimary != "" && ownSuite(role.AuthoringPrimary):
		assert.Equalf(t, role.AuthoringPrimary, set[0].ID,
			"role %q in %s: its authoring fixture is its primary", role.Name, suite)
	case slices.ContainsFunc(fixtures, func(f Fixture) bool { return len(f.TestIDs) > 0 }):
		assert.NotEmptyf(t, set[0].TestIDs,
			"role %q in %s: its authoring fixture %s has no tests", role.Name, suite, set[0].ID)
	}
	for _, fixture := range fixtures {
		assert.NotEmptyf(t, fixture.Class, "fixture %s", fixture.ID)
	}
}

// authoringIDSuite returns the suite of the role whose scenarios hold the
// scenario of id, and the role's fixtures there; the test fails when none does.
func authoringIDSuite(t *testing.T, contract *Contract, role Role, id string) (string, []Fixture) {
	t.Helper()
	scenario, _, _ := strings.Cut(id, "#")
	for _, suite := range role.Suites {
		names, err := contract.ScenarioNames(repositoryRoot, suite)
		require.NoError(t, err, suite)
		if _, ok := names[scenario]; ok {
			fixtures, err := contract.Fixtures(repositoryRoot, suite, role.Name)
			require.NoError(t, err, role.Name)
			return suite, fixtures
		}
	}
	t.Fatalf("role %q names %q, whose scenario is in none of its suites", role.Name, id)
	return "", nil
}

type verdictBinding struct {
	testID string
	name   string
	stepID string
}

// verdictBindings returns every screenshot name a selected test of the suite
// reads, with the step that must store it.
func verdictBindings(t *testing.T, pipeline suitePipeline) []verdictBinding {
	t.Helper()
	var bindings []verdictBinding
	for _, testID := range slices.Sorted(maps.Keys(pipeline.tests)) {
		test := pipeline.tests[testID]
		for _, assertion := range test.Assertions {
			names := verdictNames(assertion)
			if len(names) == 0 {
				continue
			}
			evidence := strings.TrimPrefix(assertion.Input, "evidence.")
			binding, declared := test.Evidence[evidence]
			require.Truef(t, declared, "test %s has no evidence %q", testID, evidence)
			source, output, found := strings.Cut(binding.From, ".outputs.")
			require.Truef(t, found, "test %s evidence %q from %q", testID, evidence, binding.From)
			sourceDefinition, _ := pipeline.pipelineOutputs[source].(map[string]any)
			outputs, _ := sourceDefinition["output"].(map[string]any)
			value, selected := outputs[output]
			if !selected {
				continue
			}
			// A list of fixtures binds one issuance step per entry; each must
			// store the screenshot.
			encoded, err := yaml.Marshal(value)
			require.NoError(t, err)
			matches := screenshotStep.FindAllStringSubmatch(string(encoded), -1)
			require.NotEmptyf(
				t,
				matches,
				"test %s reads screenshots %v from %v, not a step's maestro_screenshot_urls",
				testID,
				names,
				value,
			)
			for _, match := range matches {
				for _, name := range names {
					bindings = append(
						bindings,
						verdictBinding{testID: testID, name: name, stepID: match[1]},
					)
				}
			}
		}
	}
	return bindings
}

// verdictNames returns the screenshot names an assertion reads.
func verdictNames(assertion dsl.AssertionDefinition) []string {
	param := func(key string, fallback string) string {
		if value, _ := assertion.Params[key].(string); value != "" {
			return value
		}
		return fallback
	}
	var names []string
	switch assertion.Validator {
	case "evidence.screenshot_named", "evidence.custom_scheme_invoked":
		names = append(names, param("name", ""))
	case "oid4vci.fixtures_stored":
		names = append(names, param("stored_screenshot", ""))
	case "oid4vci.issued_credential_presented":
		names = append(names, param("informed_screenshot", ""))
	case "oid4vci.offer_engagement":
		names = append(
			names,
			param("invoked_screenshot", "wallet-invoked"),
			param("not_invoked_screenshot", "wallet-not-invoked"),
		)
	}
	return slices.DeleteFunc(names, func(name string) bool { return name == "" })
}

func requireReferenceMatches(t *testing.T, role Role, apps map[string]App) {
	t.Helper()
	assert.NotEmpty(t, role.Category)

	var parameters []string
	for _, match := range flowParameter.FindAllStringSubmatch(role.ReferenceCode, -1) {
		if !slices.Contains(parameters, match[1]) {
			parameters = append(parameters, match[1])
		}
	}
	assert.ElementsMatch(t, role.Parameters, parameters, "parameters")

	var header struct {
		AppID string `yaml:"appId"`
	}
	require.NoError(t, yaml.NewDecoder(strings.NewReader(role.ReferenceCode)).Decode(&header))
	headerApp, known := apps[header.AppID]
	require.Truef(t, known, "header appId %q is not a reference app", header.AppID)
	assert.Equal(t, role.HeaderApp, headerApp, "header_app")

	commands, err := flowCommands(role.ReferenceCode)
	require.NoError(t, err)
	launched := map[App]struct{}{}
	for _, packageID := range launchedApps(commands, header.AppID) {
		app, known := apps[packageID]
		require.Truef(t, known, "launchApp %q is not a reference app", packageID)
		launched[app] = struct{}{}
	}
	assert.Equal(
		t,
		slices.Sorted(slices.Values(role.LaunchApps)),
		slices.Sorted(maps.Keys(launched)),
		"launch_apps",
	)

	assert.Equal(t, role.Presents, len(shareTap.FindAllString(role.ReferenceCode, -1)), "presents")

	guard := yamlwalk.New()
	conditions, err := ScreenshotConditions(guard, role.ReferenceCode)
	require.False(t, guard.Stopped(), "the reference flow fits the walk budget")
	require.NoError(t, err)
	if role.Silent {
		assert.Empty(t, conditions, "a silent role takes no screenshot")
	}
	for _, shot := range role.Screenshots {
		recorded, taken := conditions[shot.Name]
		if !assert.Truef(t, taken, "screenshot %q is never taken", shot.Name) {
			continue
		}
		for _, condition := range recorded {
			assert.Equalf(t, shot.When, condition.Condition, "screenshot %q", shot.Name)
			if shot.When == ScreenshotWhileScreen {
				assert.Truef(t, condition.NamesScreen,
					"screenshot %q is taken under a when that names no screen", shot.Name)
			}
		}
	}

	if role.Outcome == OutcomeWait {
		last := lastCommand(commands)
		wait, _ := last["extendedWaitUntil"].(map[string]any)
		require.NotNil(t, wait, "a wait role ends with extendedWaitUntil")
		assert.Equal(t, true, wait["optional"], "the final wait is optional")
		assert.Equal(t, role.WaitSeconds*1000, wait["timeout"], "the final wait lasts wait_seconds")
	}
}

// launchedApps returns the package of every launchApp at any depth; a launchApp
// without appId launches the header app.
func launchedApps(commands []any, headerApp string) []string {
	var packages []string
	for _, raw := range commands {
		switch command := raw.(type) {
		case string:
			if command == "launchApp" {
				packages = append(packages, headerApp)
			}
		case map[string]any:
			for key, value := range command {
				switch key {
				case "launchApp":
					packageID := headerApp
					switch options := value.(type) {
					case string:
						packageID = options
					case map[string]any:
						if appID, _ := options["appId"].(string); appID != "" {
							packageID = appID
						}
					}
					packages = append(packages, packageID)
				case "runFlow", "retry", "repeat":
					options, _ := value.(map[string]any)
					nested, _ := options["commands"].([]any)
					packages = append(packages, launchedApps(nested, headerApp)...)
				}
			}
		}
	}
	return packages
}

// lastCommand returns the last top-level command other than takeScreenshot.
func lastCommand(commands []any) map[string]any {
	for index := len(commands) - 1; index >= 0; index-- {
		command, _ := commands[index].(map[string]any)
		if _, screenshot := command["takeScreenshot"]; screenshot {
			continue
		}
		return command
	}
	return nil
}

// flowCommands returns the command list of a Maestro flow: the second YAML
// document, after the header.
func flowCommands(code string) ([]any, error) {
	list, err := flowCommandList(code)
	if err != nil {
		return nil, err
	}
	var commands []any
	if err := list.Decode(&commands); err != nil {
		return nil, fmt.Errorf("parse Maestro flow: %w", err)
	}
	return commands, nil
}

// pinnedRoleHashes are the role hashes saved actions record as
// fcaf_role_sha256. A changed hash marks every wallet's action for that role
// stale, so it must come from a change to what the action must do.
var pinnedRoleHashes = map[string]string{
	"getcredential-generic-credential-without-authentication": "6ff0c134e55a85d43a3733548c4042836e13c64aa3b39bc2650b7751a5ed6fd4",
	"fcaf-issue-pid":                                "072af61cdf1420898ab4fad74700c51d3b6e3dfb15b23a736b7cbb5813cc047c",
	"fcaf-expect-credential-rejected":               "9b2af95885407a8ea397415952ab0076ca1b17fe3d6c4531cbdf76b8085502c0",
	"fcaf-reset-and-onboard":                        "53dda283961723181d113c1722dee444f213601ed37d1a1944cb98dd90a29857",
	"fcaf-engagement-haip-vp":                       "bfe89d1c2c13c8fdbac04908e6cd25e91cafce078cbfd485b6afeb85c41f9a76",
	"fcaf-expect-request-rejected":                  "049f6bd287c5d4ad9a8731ab67611ee44e16b79eb46a40b7ed2e4ababe3e1067",
	"fcaf-observe-request":                          "c7346d93cb22e795ba0ffc405ac7f60edd88204e951762218264cc92591babea",
	"fcaf-expect-no-matching-document":              "5812270faec630ea4bd143c495cd2f4b85f9fe0d1d13c4159fec31917fd9215b",
	"fcaf-expect-credential-absent":                 "d6b3522f7c6dba0a3cc3538ab190edbea44962fe7e4d1df3917821c18b6a90e4",
	"fcaf-dc-api-present":                           "e0f64adbdbd217d6fc290a5f960dbffd05282523ee84f6fd4ca4067a3b5316fc",
	"fcaf-dc-api-expect-rejected":                   "8c7a201a5f81821dfaba4ed482dca422f4160682d81a9d18a16dc9c663d4f8a7",
	"fcaf-submit-request-object-by-value":           "204028a47280899213be1ae71da1d9cd5fd4fa95302bf50cb10b702a98a12889",
	"fcaf-engagement-eu-eaap":                       "42c7d966b533d84d4c091b5521ee027594f68b50e6df5ef201536580895b40ef",
	"fcaf-engage-credential-offer":                  "c405baa93d3f8042a7bdd0bd65d863d3ecf57554fb651239bd0e455403662eed",
	"fcaf-observe-wallet":                           "ece6d8383430d4c7fd91092891640c68fcd754e593e1c31ad8ee0596ecac9b51",
	"fcaf-present-all-credentials":                  "1504a596fa69b07226724b1fba6ebc94ece08e30644ea2072b8b150992dc42ab",
	"fcaf-present-allowed-claim-path-components":    "0abd6b65ae3ee866310e2460b90bc72ce2ee9e1b6167628dccfa2f3f81173c38",
	"fcaf-present-claims-union":                     "1e4ac71b065d5d47f04bc650b513a032ffc7f25e953e18052e8b356c62402e18",
	"fcaf-present-two-credentials":                  "87597589a6a5461017cc64902afc524e090979b777549f27afc2bee03117f658",
	"fcaf-present-same-credential-multiple-queries": "ff901d3a6852c4e3874a8a8abb234617e6ae23d2f7c2453c93b9674f651cdf13",
	"fcaf-present-unchecked-claim":                  "0a76370bed46186975eac26d6ccbd91f916c5461169b47efc7154748965712bc",
	"fcaf-user-authentication-failed":               "0868868eb7c4bdf131e7382817fcf55627d3e7fa8eaad794fe9492780e64a443",
	"fcaf-user-denied-consent":                      "51c55b03cf69b772073b254f0c13cba95a543a0cd5d67fa2a5a8c74ca8f41a35",
	"fcaf-select-and-share-candidate":               "9c6baf3d905199ed20085f06c27ccc624117b28508181c83516d62f2632c9bb9",
	"fcaf-wait-past-status-list-expiry":             "c568540ff5eefb64de1ccf2ef90613b48def02e024b83c9784741af4abef3819",
	"fcaf-submit-and-follow-redirect":               "d8213f1c598578b86dec1912d5fdaad91b92410c96a87cfbbffd9a9395d86791",
	"fcaf-exercise-wallet-redirect":                 "99660242b1a02725ca1fd03757dad5c0caad989baf11a7a3e01beee5c7ff17fe",
	"fcaf-exercise-wallet-error":                    "8e90ff93e0ae83c499f780b363c8d40388102a763ef01ca696994ef4169a6421",
	"fcaf-exercise-http-error-redirect-response":    "61240346e174f46dada51f148b494be76d1e8dfc3e7fe18aa9d924a8a637af6c",
}

func TestReferenceFlowsKeepTheirRoleHashes(t *testing.T) {
	contract, err := Load(repositoryRoot)
	require.NoError(t, err)

	names := make([]string, 0, len(contract.Roles))
	for _, role := range contract.Roles {
		names = append(names, role.Name)
		pinned, ok := pinnedRoleHashes[role.Name]
		if !assert.Truef(
			t,
			ok,
			"role %s has no pinned hash: add it to pinnedRoleHashes",
			role.Name,
		) {
			continue
		}
		assert.Equalf(t, pinned, role.SHA256(),
			"role %s changed its hash, which marks every wallet's action for it stale. "+
				"Only a change to what the action must do may: a contract field or the "+
				"role's revision, never prose, suites or the reference flow's text. "+
				"Update pinnedRoleHashes", role.Name)
	}
	assert.ElementsMatch(t, names, slices.Collect(maps.Keys(pinnedRoleHashes)),
		"pinnedRoleHashes must list exactly the contract's roles")
}
