// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package aggregate

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/forkbombeu/credimi/pkg/fcaf/catalog"
	"github.com/forkbombeu/credimi/pkg/fcaf/walletroles"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

const testSuite = "wallet_solution/relying_party"

// testFCAFRoot is the repository's FCAF templates root.
var testFCAFRoot = filepath.Join("..", "..", "..", "config_templates", "fcaf")

// buildComplete builds the relying-party complete pipeline of paths with
// the reference defaults changed by change.
func buildComplete(t *testing.T, paths []string, change func(*Options)) Result {
	t.Helper()
	opts := Options{
		Suite:   testSuite,
		Name:    "FCAF wallet relying-party complete validation",
		NoVideo: new(true),
	}
	if change != nil {
		change(&opts)
	}
	built, err := Build(testFCAFRoot, paths, opts)
	require.NoError(t, err)
	return built
}

func testScenarioPaths(t *testing.T) []string {
	t.Helper()
	paths, err := ScenarioPaths(testFCAFRoot, testSuite)
	require.NoError(t, err)
	return paths
}

func TestBuildWithDefaultsIsTheCommittedPipeline(t *testing.T) {
	built := buildComplete(t, testScenarioPaths(t), nil)
	committed, err := os.ReadFile(filepath.Join(
		testFCAFRoot,
		testSuite,
		"pipelines",
		"fcaf-wallet-solution-relying-party-complete-validation.yaml",
	))
	require.NoError(t, err)
	require.Equal(t, string(committed), string(built.YAML))
	require.Empty(t, built.Skipped)
	tests, err := catalog.LoadTests(filepath.Join(testFCAFRoot, testSuite, "tests"))
	require.NoError(t, err)
	require.ElementsMatch(t, slices.Collect(maps.Keys(tests)), built.TestIDs)
}

// TestBuildSetsTheRuntimeHeartbeatOnly pins the runtime's 2m heartbeat, which
// fails a step whose result is lost in 2 minutes, and that the generator adds no
// activity option to a wallet step: each option it has comes from its source
// scenario steps. A linked block retries as a whole, so the source steps of a
// wallet step are those of its whole block.
func TestBuildSetsTheRuntimeHeartbeatOnly(t *testing.T) {
	paths := testScenarioPaths(t)
	sourceOptions := map[string]map[string]any{}
	for _, path := range paths {
		scenario, err := walletroles.LoadScenario(path)
		require.NoError(t, err)
		prefix := ScenarioPrefix(testSuite, path)
		for _, step := range scenario.Steps {
			id, _ := step["id"].(string)
			options, _ := step["activity_options"].(map[string]any)
			sourceOptions[prefix+"-"+id] = options
		}
	}

	var definition struct {
		Runtime struct {
			Temporal struct {
				ActivityOptions map[string]any `yaml:"activity_options"`
			} `yaml:"temporal"`
		} `yaml:"runtime"`
		Steps []map[string]any `yaml:"steps"`
	}
	require.NoError(t, yaml.Unmarshal(buildComplete(t, paths, nil).YAML, &definition))
	require.Equal(t, "2m", definition.Runtime.Temporal.ActivityOptions["heartbeat_timeout"])
	linkedTo := map[string]string{}
	for _, step := range definition.Steps {
		if previous, ok := step["linked_to"].(string); ok {
			linkedTo[step["id"].(string)] = previous
		}
	}
	wallet := 0
	for _, step := range definition.Steps {
		if step["use"] != mobileAutomationTask {
			continue
		}
		wallet++
		id := step["id"].(string)
		options, _ := step["activity_options"].(map[string]any)
		for name := range options {
			fromSource := false
			for block := id; block != ""; block = linkedTo[block] {
				_, has := sourceOptions[block][name]
				fromSource = fromSource || has
			}
			require.True(t, fromSource, "%s gains activity option %s", id, name)
		}
	}
	require.Positive(t, wallet)
}

// testActionIDs maps every role of the contract to an action path made by
// path(role).
func testActionIDs(t *testing.T, path func(role string) string) map[string]string {
	t.Helper()
	contract, err := walletroles.Load(testFCAFRoot)
	require.NoError(t, err)
	actions := make(map[string]string, len(contract.Roles))
	for _, role := range contract.Roles {
		actions[role.Name] = path(role.Name)
	}
	return actions
}

// TestBuildMovesEveryWalletActionToTheWalletsAction pins that ActionIDs
// replaces every reference wallet action id, injected resets and issuances
// included, with the wallet's action of the role, whatever its path, and
// changes no other string; VersionID and DeviceID set the prelude version
// and the device.
func TestBuildMovesEveryWalletActionToTheWalletsAction(t *testing.T) {
	paths := testScenarioPaths(t)
	roles := testWalletRoles(t)
	// A caller's action on another organization's wallet may carry a suffix.
	actions := testActionIDs(t, func(role string) string {
		return "owner/acme-wallet/" + role + "-1"
	})
	reference := buildComplete(t, paths, nil)
	moved := buildComplete(t, paths, func(o *Options) { o.ActionIDs = actions })
	require.Equal(t, reference.TestIDs, moved.TestIDs)

	var want, got map[string]any
	require.NoError(t, yaml.Unmarshal(reference.YAML, &want))
	require.NoError(t, yaml.Unmarshal(moved.YAML, &got))
	changed := 0
	var walk func(path string, want, got any)
	walk = func(path string, want, got any) {
		switch typed := want.(type) {
		case map[string]any:
			other, ok := got.(map[string]any)
			require.True(t, ok, path)
			require.ElementsMatch(
				t,
				slices.Collect(maps.Keys(typed)),
				slices.Collect(maps.Keys(other)),
				path,
			)
			for key, value := range typed {
				walk(path+"."+key, value, other[key])
			}
		case []any:
			other, ok := got.([]any)
			require.True(t, ok, path)
			require.Len(t, other, len(typed), path)
			for index, value := range typed {
				walk(fmt.Sprintf("%s[%d]", path, index), value, other[index])
			}
		case string:
			if typed == got {
				return
			}
			require.True(
				t,
				strings.HasSuffix(path, ".with.action_id") ||
					regexp.MustCompile(`\.with\.actions\[\d+\]\.id$`).MatchString(path),
				"%s changed from %q to %q",
				path, typed, got,
			)
			require.Equal(t, actions[strings.TrimPrefix(typed, roles.prefix)], got, path)
			changed++
		default:
			require.Equal(t, typed, got, path)
		}
	}
	walk("", want, got)
	require.Positive(t, changed)

	var definition walletroles.Scenario
	require.NoError(t, yaml.Unmarshal(moved.YAML, &definition))
	for _, step := range definition.Steps {
		for _, id := range walletActionIDs(step) {
			require.True(t, slices.Contains(slices.Collect(maps.Values(actions)), id),
				"step %v runs %s", step["id"], id)
		}
	}

	placed := buildComplete(t, paths, func(o *Options) {
		o.ActionIDs = actions
		o.VersionID = "acme/acme-wallet/1-0"
		o.DeviceID = "acme/runner/pixel"
	})
	var placedDefinition walletroles.Scenario
	require.NoError(t, yaml.Unmarshal(placed.YAML, &placedDefinition))
	require.Equal(t, "acme/runner/pixel", placedDefinition.Runtime["global_device_id"])
	prelude, _ := placedDefinition.Steps[0]["with"].(map[string]any)
	require.Equal(t, PreludeStepID, placedDefinition.Steps[0]["id"])
	require.Equal(t, "acme/acme-wallet/1-0", prelude["version_id"])
	require.Equal(t, actions["fcaf-reset-and-onboard"], prelude["action_id"])
}

// TestBuildNamesTheStorePackageOnThePreludeOnly pins that a store build's
// package reaches the prelude's config, which Prepare reads to install the
// wallet from the Play Store, and no other step; without it the prelude has
// no config.
func TestBuildNamesTheStorePackageOnThePreludeOnly(t *testing.T) {
	paths := testScenarioPaths(t)
	steps := func(change func(*Options)) []map[string]any {
		var definition walletroles.Scenario
		require.NoError(t, yaml.Unmarshal(buildComplete(t, paths, change).YAML, &definition))
		require.Equal(t, PreludeStepID, definition.Steps[0]["id"])
		return definition.Steps
	}

	store := steps(func(o *Options) {
		o.VersionID = "installed_from_external_source"
		o.StorePackageID = "com.example.wallet"
	})
	prelude, _ := store[0]["with"].(map[string]any)
	require.Equal(t, map[string]any{"store_package_id": "com.example.wallet"}, prelude["config"])
	for _, step := range store[1:] {
		with, _ := step["with"].(map[string]any)
		config, _ := with["config"].(map[string]any)
		require.NotContains(t, config, "store_package_id", "step %v", step["id"])
	}

	installer, _ := steps(nil)[0]["with"].(map[string]any)
	require.NotContains(t, installer, "config")
}

// TestBuildLeavesOutTheScenariosOfAMissingRole pins that a scenario needing
// a role the wallet lacks is left out whole, with its tests, and listed:
// the pipeline is the one of the other scenarios alone.
func TestBuildLeavesOutTheScenariosOfAMissingRole(t *testing.T) {
	paths := testScenarioPaths(t)
	roles := testWalletRoles(t)

	usedBy := map[string][]string{}
	for _, path := range paths {
		scenario, err := walletroles.LoadScenario(path)
		require.NoError(t, err)
		for _, step := range scenario.Steps {
			for _, id := range walletActionIDs(step) {
				name := strings.TrimPrefix(id, roles.prefix)
				if !slices.Contains(usedBy[name], path) {
					usedBy[name] = append(usedBy[name], path)
				}
			}
		}
	}
	// The role run by the fewest scenarios that still run another one.
	missing := ""
	for name, users := range usedBy {
		// Injected roles also run where the scenarios do not name them.
		if roles.prefix+name == roles.resetActionID ||
			roles.prefix+name == roles.issuanceActionID || len(users) == len(paths) {
			continue
		}
		if missing == "" || len(users) < len(usedBy[missing]) ||
			len(users) == len(usedBy[missing]) && name < missing {
			missing = name
		}
	}
	require.NotEmpty(t, missing)
	// The wallet's actions are the reference ones, so the pipeline of the
	// other scenarios is the reference one.
	have := testActionIDs(t, func(role string) string { return roles.prefix + role })
	delete(have, missing)

	built := buildComplete(t, paths, func(o *Options) { o.ActionIDs = have })
	skipped := make([]SkippedScenario, 0, len(usedBy[missing]))
	kept := make([]string, 0, len(paths))
	for _, path := range paths {
		if slices.Contains(usedBy[missing], path) {
			skipped = append(skipped, SkippedScenario{
				Scenario:     filepath.Base(path),
				MissingRoles: []string{missing},
			})
			continue
		}
		kept = append(kept, path)
	}
	require.Equal(t, skipped, built.Skipped)
	alone := buildComplete(t, kept, nil)
	require.Equal(t, string(alone.YAML), string(built.YAML))
	require.Equal(t, alone.TestIDs, built.TestIDs)

	// A wallet's build filters its tests by evidence: with every role it
	// still has every test.
	every := testActionIDs(t, func(role string) string { return roles.prefix + role })
	filtered := buildComplete(t, paths, func(o *Options) {
		o.ActionIDs, o.FilterTestsByEvidence = every, true
	})
	require.Empty(t, filtered.Skipped)
	require.Equal(t, buildComplete(t, paths, nil).TestIDs, filtered.TestIDs)
	require.Less(t, len(built.TestIDs), len(filtered.TestIDs))

	// Without the engagement role, no kept test reads evidence of a skipped
	// scenario.
	withoutEngagement := maps.Clone(every)
	delete(withoutEngagement, "fcaf-engagement-haip-vp")
	partial := buildComplete(t, paths, func(o *Options) {
		o.ActionIDs, o.FilterTestsByEvidence = withoutEngagement, true
	})
	require.NotEmpty(t, partial.Skipped)
	skippedPrefixes := make([]string, 0, len(partial.Skipped))
	for _, scenario := range partial.Skipped {
		skippedPrefixes = append(skippedPrefixes, ScenarioPrefix(testSuite, scenario.Scenario)+"-")
	}
	definitions, err := catalog.LoadTests(filepath.Join(testFCAFRoot, testSuite, "tests"))
	require.NoError(t, err)
	for _, id := range partial.TestIDs {
		for name, binding := range definitions[id].Evidence {
			source, _, _ := strings.Cut(binding.From, ".outputs.")
			for _, prefix := range skippedPrefixes {
				require.Falsef(
					t,
					strings.HasPrefix(source, prefix),
					"test %s reads evidence %s of the skipped step %s",
					id,
					name,
					source,
				)
			}
		}
	}
	require.Less(t, len(partial.TestIDs), len(filtered.TestIDs))

	// Without the reset role no scenario driving the wallet can run.
	delete(have, strings.TrimPrefix(roles.resetActionID, roles.prefix))
	_, err = Build(testFCAFRoot, usedBy[missing][:1], Options{Suite: testSuite, ActionIDs: have})
	require.ErrorIs(t, err, ErrNothingToRun)
}

// TestAggregateHoldsACredentialForEveryPresentation guards the reference
// wallet's single-use credential instances and the per-scenario wallet reset:
// every wallet action runs after its own scenario's reset, a presentation that
// can reach Share is preceded by an unspent issuance of the format it requests
// from the same scenario, and a presentation the wallet refuses still finds a
// PID of that format, so the refusal is not just an empty wallet. An absence
// probe is the exception: it checks that the wallet holds nothing matching a
// credential it had to refuse, so no PID may be issued for it. A step's
// `actions` run in order, so each entry counts as a wallet step of its own.
func TestAggregateHoldsACredentialForEveryPresentation(t *testing.T) {
	root := filepath.Join(testFCAFRoot, "wallet_solution", "relying_party")
	roles, err := loadWalletRoles(testFCAFRoot)
	require.NoError(t, err)
	injectedFor := regexp.MustCompile(`^(.+)-issue-pid(?:-[0-9]+)?$`)
	pidSession := regexp.MustCompile(`^(.+)-issue-pid(?:-[0-9]+)?-session$`)
	scenarioOf := regexp.MustCompile(`^(.+?-[0-9a-f]{8})-`)

	for _, pipeline := range []string{
		"fcaf-wallet-solution-relying-party-complete-validation.yaml",
		"fcaf-wallet-solution-relying-party-happy-flow-validation.yaml",
		"fcaf-wallet-solution-relying-party-demo-validation.yaml",
	} {
		data, err := os.ReadFile(filepath.Join(root, "pipelines", pipeline))
		require.NoError(t, err)
		var definition walletroles.Scenario
		require.NoError(t, yaml.Unmarshal(data, &definition))

		available := map[credentialFormat]int{}
		earlier := map[string]map[string]any{}
		// The first step resets the wallet for the first scenario that drives
		// it; afterPrelude marks that this scenario is not known yet.
		const afterPrelude = "*"
		scenario := ""
		previousActionResets := false
		resets := 0
		shares := 0
		injected := 0
		absenceProbes := 0
		for index, step := range definition.Steps {
			id, _ := step["id"].(string)
			if use, _ := step["use"].(string); use != mobileAutomationTask {
				earlier[id] = step
				continue
			}
			for _, action := range walletStepActions(t, step) {
				source := deeplinkSourceStep(action, earlier)
				with, _ := action["with"].(map[string]any)
				actionID, _ := with["action_id"].(string)
				if actionID == roles.resetActionID {
					require.Falsef(
						t,
						previousActionResets,
						"%s: %q resets a wallet that nothing used since the last reset",
						pipeline,
						id,
					)
					previousActionResets = true
					scenario = afterPrelude
					if id != "onboard-reference-wallet" {
						match := scenarioOf.FindStringSubmatch(id)
						require.NotNilf(
							t,
							match,
							"%s: step %q has no scenario prefix",
							pipeline,
							id,
						)
						scenario = match[1]
					}
					available = map[credentialFormat]int{}
					resets++
					continue
				}
				previousActionResets = false
				if scenario == afterPrelude {
					match := scenarioOf.FindStringSubmatch(id)
					require.NotNilf(t, match, "%s: step %q has no scenario prefix", pipeline, id)
					scenario = match[1]
				}
				require.Truef(
					t,
					scenario != "" && strings.HasPrefix(id, scenario+"-"),
					"%s: wallet step %q runs without its scenario's wallet reset",
					pipeline,
					id,
				)
				if issuesCredential(action, roles) {
					available[issuedCredentialFormat(source)]++
					if actionID != roles.issuanceActionID {
						continue
					}
					// An injected issuance accepts the offer of an issuer
					// session created for its presentation, and runs in that
					// presentation's step or, for a presentation driving
					// another app, in its own step right before it.
					injected++
					sessionID, _ := source["id"].(string)
					match := pidSession.FindStringSubmatch(sessionID)
					require.NotNilf(
						t,
						match,
						"%s: %q issues a PID from %q, not an injected issuer session",
						pipeline,
						id,
						sessionID,
					)
					if presentation := match[1]; presentation != id {
						own := injectedFor.FindStringSubmatch(id)
						require.Truef(
							t,
							own != nil && own[1] == presentation &&
								slices.ContainsFunc(
									definition.Steps[index+1:],
									func(later map[string]any) bool { return later["id"] == presentation },
								),
							"%s: injected issuance %q is not followed by its presentation %q",
							pipeline,
							id,
							presentation,
						)
					}
					continue
				}
				consumed, err := credentialInstancesConsumed(action, roles)
				require.NoError(t, err)
				shares += consumed
				// A scenario-authored issuance may deliberately stay unspent, for
				// example to prove a held credential does not match the request,
				// but every Share must find an unspent instance of the requested
				// format.
				for _, format := range presentedCredentialFormats(source, consumed, available) {
					require.GreaterOrEqualf(
						t,
						available[format],
						consumed,
						"%s: presentation %q shares %d %s instances with %d unspent",
						pipeline,
						id,
						consumed,
						format,
						available[format],
					)
					available[format] -= consumed
				}
				// A multiple: true query returns, and so spends, every instance
				// of its format the wallet holds.
				if consumed > 0 {
					for _, format := range formatsSpentEntirely(source, available) {
						available[format] = 0
					}
				}
				if consumed == 0 && opensPresentationRequest(action, source) {
					if probesAbsence(action, roles) {
						require.Falsef(
							t,
							slices.ContainsFunc(definition.Steps, func(other map[string]any) bool {
								return other["id"] == id+"-issue-pid-session"
							}),
							"%s: absence probe %q gets an injected PID",
							pipeline,
							id,
						)
						absenceProbes++
						continue
					}
					for _, format := range presentedCredentialFormats(source, 1, available) {
						require.Positivef(
							t,
							available[format],
							"%s: presentation %q runs on a wallet holding no %s PID",
							pipeline,
							id,
							format,
						)
					}
				}
			}
			earlier[id] = step
		}
		require.Positivef(t, resets, "%s: no scenario resets the wallet", pipeline)
		require.Positivef(t, shares, "%s: no presentation shares a credential", pipeline)
		t.Logf(
			"%s: %d resets, %d shares, %d injected issuances, %d absence probes",
			pipeline,
			resets,
			shares,
			injected,
			absenceProbes,
		)
	}
}

// TestBuildReadsBackEveryWalletSession pins that every Capture session a
// wallet step opens is read back after that step, so the run records what the
// wallet did with it: the injected PID issuer sessions and the scenario
// sessions no scenario step reads back itself.
func TestBuildReadsBackEveryWalletSession(t *testing.T) {
	built := buildComplete(t, testScenarioPaths(t), nil)
	var definition walletroles.Scenario
	require.NoError(t, yaml.Unmarshal(built.YAML, &definition))
	stepIndex := make(map[string]int, len(definition.Steps))
	for index, step := range definition.Steps {
		id, _ := step["id"].(string)
		stepIndex[id] = index
	}
	field := func(step map[string]any, key string) string {
		with, _ := step["with"].(map[string]any)
		value, _ := with[key].(string)
		return value
	}
	readBacks := func(createID string) []int {
		var found []int
		for index, step := range definition.Steps {
			if step["use"] == "http-request" &&
				walletroles.IsSessionFetch(field(step, "method"), field(step, "url"), createID) {
				found = append(found, index)
			}
		}
		return found
	}

	pidSession := regexp.MustCompile(`-issue-pid(?:-[0-9]+)?-session$`)
	pidSessions := 0
	for _, step := range definition.Steps {
		id, _ := step["id"].(string)
		if !pidSession.MatchString(id) {
			continue
		}
		pidSessions++
		fetchID := strings.TrimSuffix(id, "-session") + "-fetch"
		index, ok := stepIndex[fetchID]
		require.Truef(t, ok, "PID issuer session %q has no read-back %q", id, fetchID)
		fetch := definition.Steps[index]
		require.Equal(t, "http-request", fetch["use"], fetchID)
		require.Equal(t, true, fetch["continue_on_error"], fetchID)
		require.Equal(t, "GET", field(fetch, "method"), fetchID)
		require.Equal(
			t,
			field(step, "url")+"/${{ "+id+".outputs.body.session_id }}",
			field(fetch, "url"),
			fetchID,
		)
	}
	require.Positive(t, pidSessions)

	added := []string{}
	for index, step := range definition.Steps {
		if step["use"] != mobileAutomationTask {
			continue
		}
		for _, action := range walletStepActions(t, step) {
			with, _ := action["with"].(map[string]any)
			parameters, _ := with["parameters"].(map[string]any)
			createID := walletroles.SessionCreateStep(parameters)
			createIndex, created := stepIndex[createID]
			if !created {
				continue
			}
			create := definition.Steps[createIndex]
			if create["use"] != "http-request" || field(create, "method") != "POST" ||
				!strings.HasSuffix(field(create, "url"), "/sessions") {
				continue
			}
			fetches := readBacks(createID)
			require.Truef(
				t,
				slices.ContainsFunc(fetches, func(fetch int) bool { return fetch > index }),
				"session %q opened by %q is not read back after it",
				createID,
				step["id"],
			)
			if !pidSession.MatchString(createID) &&
				slices.Contains(fetches, stepIndex[createID+"-fetch"]) {
				added = append(added, createID+"-fetch")
			}
		}
	}
	require.ElementsMatch(t, []string{
		"credential-status-list-13040d21-create-status-sdjwt-issuance-session-fetch",
		"credential-status-list-13040d21-create-status-mdoc-issuance-session-fetch",
		"dcql-credential-formats-3cfeac03-credential-formats-035-create-pid-person-b-issuance-fetch",
		"dcql-degree-array-index-4bda57a0-create-degree-issuance-session-fetch",
		"dcql-degree-array-selector-5794d6e6-create-degree-issuance-session-fetch",
		"dcql-degree-index-selector-9bbb109a-create-degree-issuance-session-fetch",
		"interaction-degree-sdjwt-d51c1dad-create-degree-issuance-session-fetch",
		"interaction-degree-sdjwt-d51c1dad-create-degree-issuance-for-all-degrees-fetch",
		"interaction-degree-sdjwt-d51c1dad-create-degree-issuance-for-first-degree-fetch",
		"interaction-degree-sdjwt-d51c1dad-create-degree-issuance-for-last-degree-fetch",
		"interaction-degree-sdjwt-d51c1dad-create-degree-issuance-for-address-property-fetch",
		"interaction-pid-sdjwt-ec048f5c-create-pid-issuance-session-fetch",
		"mdoc-two-device-responses-1607eac2-create-baseline-mdoc-issuance-fetch",
		"mdoc-two-device-responses-1607eac2-create-second-identity-mdoc-issuance-fetch",
	}, added, "the scenario sessions no scenario step reads back get a generated read-back")
}

// TestBuildReadsBackAPIDIssuanceOutsideItsPresentationBlock pins that a PID
// issuance run as its own step (a DC API presentation drives the browser)
// stays in its presentation's linked block, so a failed issuance stops the
// presentation, and is read back after it, outside any linked block, so the
// read-back runs even when the issuance fails.
func TestBuildReadsBackAPIDIssuanceOutsideItsPresentationBlock(t *testing.T) {
	built := buildComplete(t, testScenarioPaths(t), nil)
	var definition walletroles.Scenario
	require.NoError(t, yaml.Unmarshal(built.YAML, &definition))
	pidStep := regexp.MustCompile(`-issue-pid(?:-[0-9]+)?$`)
	pidFetch := regexp.MustCompile(`-issue-pid(?:-[0-9]+)?-fetch$`)
	separate, fetches := 0, 0
	for index, step := range definition.Steps {
		id, _ := step["id"].(string)
		switch {
		case pidStep.MatchString(id):
			separate++
			require.NotNil(t, step["linked_to"], "%s is outside its presentation's block", id)
			next := definition.Steps[index+1]
			require.Equal(t, id, next["linked_to"], "%s does not gate the next step", id)
		case pidFetch.MatchString(id):
			fetches++
			require.Nil(t, step["linked_to"], id)
			for _, later := range definition.Steps[index+1:] {
				require.NotEqual(t, id, later["linked_to"], "%s is linked to %s", later["id"], id)
			}
		}
	}
	require.Positive(t, separate)
	require.Positive(t, fetches)
}

// walletStepActions returns a wallet step's actions, in run order, each as a
// single-action step carrying the step's id: an `actions` entry gets the
// step's parameters, overridden by its own.
func walletStepActions(t *testing.T, step map[string]any) []map[string]any {
	t.Helper()
	with, _ := step["with"].(map[string]any)
	entries, listed := with["actions"].([]any)
	if !listed {
		return []map[string]any{step}
	}
	require.NotContains(t, with, "action_id", "step %v", step["id"])
	require.NotContains(t, with, "action_code", "step %v", step["id"])
	shared, _ := with["parameters"].(map[string]any)
	single := make([]map[string]any, 0, len(entries))
	for _, raw := range entries {
		entry, _ := raw.(map[string]any)
		action := map[string]any{}
		if id, ok := entry["id"]; ok {
			action["action_id"] = id
		}
		require.NotContains(t, entry, "code", "step %v", step["id"])
		parameters := maps.Clone(shared)
		if parameters == nil {
			parameters = map[string]any{}
		}
		own, _ := entry["parameters"].(map[string]any)
		maps.Copy(parameters, own)
		action["parameters"] = parameters
		single = append(single, map[string]any{
			"id":   step["id"],
			"use":  step["use"],
			"with": action,
		})
	}
	return single
}

// testCaptureTwinsJSON is the shape of Capture's /fcaf answer.
const testCaptureTwinsJSON = `[{"issuer_configuration_id":"eu-pid-device-bound","credential_configuration_ids":[` +
	`"urn:eu.europa.ec.eudi:pid:1.sd-jwt.key-attestation-required",` +
	`"urn:eu.europa.ec.eudi:pid:1.mdoc.key-attestation-required",` +
	`"urn:credimi:degree:1.sd-jwt.key-attestation-required",` +
	`"urn:credimi:numeric-claims:1.sd-jwt.key-attestation-required",` +
	`"urn:eudi:pid:xx:1.sd-jwt.key-attestation-required",` +
	`"urn:eudi:pid:xx:1.mdoc.key-attestation-required"]},` +
	`{"issuer_configuration_id":"eu-pid-jwt-proof-only","credential_configuration_ids":[` +
	`"urn:eu.europa.ec.eudi:pid:1.sd-jwt.jwt-proof",` +
	`"urn:eu.europa.ec.eudi:pid:1.mdoc.jwt-proof",` +
	`"urn:credimi:degree:1.sd-jwt.jwt-proof",` +
	`"urn:credimi:numeric-claims:1.sd-jwt.jwt-proof",` +
	`"urn:eudi:pid:xx:1.sd-jwt.jwt-proof",` +
	`"urn:eudi:pid:xx:1.mdoc.jwt-proof"]}]`

func testCredentialTwins(t *testing.T) *walletroles.CredentialTwins {
	t.Helper()
	twins, err := walletroles.ParseCredentialTwins([]byte(testCaptureTwinsJSON))
	require.NoError(t, err)
	return &twins
}

// validationRuntime returns the runtime of a built pipeline's validation step.
func validationRuntime(t *testing.T, built Result) map[string]any {
	t.Helper()
	var definition struct {
		Steps []map[string]any `yaml:"steps"`
	}
	require.NoError(t, yaml.Unmarshal(built.YAML, &definition))
	last := definition.Steps[len(definition.Steps)-1]
	require.Equal(t, ValidationStepID, last["id"])
	with, _ := last["with"].(map[string]any)
	runtime, _ := with["runtime"].(map[string]any)
	return runtime
}

func TestBuildWithCredentialTwinsIssuesEveryCredentialWithJWTProof(t *testing.T) {
	built := buildComplete(t, testScenarioPaths(t), func(opts *Options) {
		opts.CredentialTwins = testCredentialTwins(t)
	})
	yamlText := string(built.YAML)
	require.NotContains(t, yamlText, "key-attestation-required")
	require.NotContains(t, yamlText, "eu-pid-device-bound")
	require.Contains(t, yamlText, "eu-pid-jwt-proof-only")
	require.Contains(
		t,
		yamlText,
		"/fcaf-1/misc-issuer-integration-demo/capture-issuer-pid-mdoc-jwt-proof",
	)
	require.Equal(t, map[string]any{
		"credential_issuer":         walletroles.CredentialIssuerJWTProof,
		"key_attestation_scenarios": []any{},
	}, validationRuntime(t, built))
	original := buildComplete(t, testScenarioPaths(t), nil)
	require.Equal(t, original.TestIDs, built.TestIDs)

	// Without twins the validation step carries no runtime.
	require.Nil(t, validationRuntime(t, original))
}

func TestBuildWithCredentialTwinsKeepsKeyAttestationScenarios(t *testing.T) {
	const suite = "wallet_solution/attestation_provider"
	paths, err := ScenarioPaths(testFCAFRoot, suite)
	require.NoError(t, err)
	built, err := Build(testFCAFRoot, paths, Options{
		Suite:           suite,
		Name:            "FCAF wallet attestation-provider complete validation",
		CredentialTwins: testCredentialTwins(t),
	})
	require.NoError(t, err)
	const keyAttestation = "fcaf-wallet-solution-attestation-provider-jwt-key-attestation-issuance"
	// Scenarios that name an issuer configuration Capture's /fcaf does not list
	// (eu-pid-no-request-encryption, eu-pid-attestation-only, ...) keep it, so
	// they are key-attestation scenarios too.
	keptScenarios := []string{
		"fcaf-wallet-solution-attestation-provider-issuer-configurations",
		"fcaf-wallet-solution-attestation-provider-proof-type-policies",
	}
	require.Equal(t, map[string]any{
		"credential_issuer": walletroles.CredentialIssuerJWTProof,
		"key_attestation_scenarios": []any{
			keptScenarios[0],
			keyAttestation,
			keptScenarios[1],
		},
	}, validationRuntime(t, built))

	var definition struct {
		Steps []map[string]any `yaml:"steps"`
	}
	require.NoError(t, yaml.Unmarshal(built.YAML, &definition))
	kept, twinned := false, false
	for _, step := range definition.Steps {
		encoded, err := yaml.Marshal(step)
		require.NoError(t, err)
		id, _ := step["id"].(string)
		if strings.HasPrefix(id, ScenarioPrefix(suite, keyAttestation+".yaml")) {
			kept = kept || strings.Contains(string(encoded), "eu-pid-jwt-key-attestation")
			continue
		}
		if slices.ContainsFunc(keptScenarios, func(name string) bool {
			return strings.HasPrefix(id, ScenarioPrefix(suite, name+".yaml"))
		}) {
			continue
		}
		require.NotContains(t, string(encoded), "eu-pid-device-bound", id)
		twinned = twinned || strings.Contains(string(encoded), "eu-pid-jwt-proof-only")
	}
	require.True(t, kept, "the key-attestation scenario keeps its issuer")
	require.True(t, twinned, "the other scenarios issue with JWT proof")
}
