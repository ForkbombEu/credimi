// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package reportpdf

import (
	"fmt"
	"sort"
	"strings"

	"github.com/forkbombeu/credimi/pkg/fcaf/dsl"
	"github.com/forkbombeu/credimi/pkg/fcaf/engine"
	"github.com/forkbombeu/credimi/pkg/fcaf/validators"
	"github.com/pocketbase/pocketbase/tools/inflector"
)

// CitedScreenshots returns, per executed test, the stored screenshot filenames its assertions
// check, in stored order: a screenshot_named assertion cites the last stored screenshot whose
// stem contains the snake-cased name; a non_empty assertion on screenshot evidence cites the
// last screenshot of that evidence's value. stored is the pipeline result's screenshot
// filenames in stored order.
func CitedScreenshots(
	report engine.Report,
	definitions map[string]dsl.TestDefinition,
	stored []string,
) map[string][]string {
	storedIndex := make(map[string]int, len(stored))
	for index, filename := range stored {
		storedIndex[filename] = index
	}

	cited := map[string][]string{}
	for _, execution := range report.ExecutedTests {
		definition, found := definitions[execution.TestID]
		if !found {
			continue
		}
		assertions := make(map[string]dsl.AssertionDefinition, len(definition.Assertions))
		for _, assertion := range definition.Assertions {
			assertions[assertion.ID] = assertion
		}
		candidates := testScreenshotCandidates(report, execution, storedIndex)

		citedIndexes := map[int]struct{}{}
		for _, check := range execution.Assertions {
			assertion, found := assertions[check.ID]
			if !found {
				continue
			}
			if index, ok := citedScreenshot(
				report,
				execution,
				assertion,
				candidates,
				stored,
				storedIndex,
			); ok {
				citedIndexes[index] = struct{}{}
			}
		}
		if len(citedIndexes) == 0 {
			continue
		}
		indexes := make([]int, 0, len(citedIndexes))
		for index := range citedIndexes {
			indexes = append(indexes, index)
		}
		sort.Ints(indexes)
		filenames := make([]string, 0, len(indexes))
		for _, index := range indexes {
			filenames = append(filenames, stored[index])
		}
		cited[execution.TestID] = filenames
	}
	return cited
}

// citedScreenshot returns the stored index of the screenshot the assertion
// checks, if it checks one.
func citedScreenshot(
	report engine.Report,
	execution engine.ExecutedTest,
	assertion dsl.AssertionDefinition,
	candidates []int,
	stored []string,
	storedIndex map[string]int,
) (int, bool) {
	switch assertion.Validator {
	case "evidence.screenshot_named":
		want := inflector.Snakecase(fmt.Sprint(assertion.Params["name"]))
		return lastCandidate(candidates, func(index int) bool {
			stem, ok := validators.ScreenshotStoredStem(stored[index])
			return ok && strings.Contains(stem, want)
		})
	case "evidence.non_empty":
		name, ok := strings.CutPrefix(assertion.Input, "evidence.")
		if !ok || !engine.ScreenshotEvidenceInput(assertion.Validator, name) {
			return 0, false
		}
		if key, found := execution.EvidenceRecordKey(name); found {
			references := orderedStrings(report.Evidence[key].Value, nil)
			for position := len(references) - 1; position >= 0; position-- {
				if index, stored := storedIndex[ReferenceFilename(references[position])]; stored {
					return index, true
				}
			}
		}
		return lastCandidate(candidates, func(int) bool { return true })
	default:
		return 0, false
	}
}

// testScreenshotCandidates returns the stored indexes of the screenshots
// attached to the test: its evidence's visual references and the presentation
// screenshots listing it.
func testScreenshotCandidates(
	report engine.Report,
	execution engine.ExecutedTest,
	storedIndex map[string]int,
) []int {
	candidates := []int{}
	add := func(reference string) {
		if index, stored := storedIndex[ReferenceFilename(reference)]; stored {
			candidates = append(candidates, index)
		}
	}
	for _, item := range execution.Evidence {
		for _, reference := range item.Visual {
			add(reference)
		}
	}
	if report.Presentation != nil {
		for _, screenshot := range report.Presentation.Screenshots {
			for _, testID := range screenshot.TestIDs {
				if testID == execution.TestID {
					add(screenshot.URL)
					break
				}
			}
		}
	}
	return candidates
}

// lastCandidate returns the highest stored index among the candidates that
// match.
func lastCandidate(candidates []int, matches func(int) bool) (int, bool) {
	best, found := -1, false
	for _, index := range candidates {
		if index > best && matches(index) {
			best, found = index, true
		}
	}
	return best, found
}

// orderedStrings appends every string inside value, depth-first in original
// order; map entries are walked by sorted key.
func orderedStrings(value any, out []string) []string {
	switch typed := value.(type) {
	case string:
		out = append(out, typed)
	case []string:
		out = append(out, typed...)
	case []any:
		for _, child := range typed {
			out = orderedStrings(child, out)
		}
	case map[string]any:
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			out = orderedStrings(typed[key], out)
		}
	}
	return out
}
