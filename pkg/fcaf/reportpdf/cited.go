// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package reportpdf

import (
	"sort"
	"strings"

	"github.com/forkbombeu/credimi/pkg/fcaf/dsl"
	"github.com/forkbombeu/credimi/pkg/fcaf/engine"
	"github.com/forkbombeu/credimi/pkg/fcaf/validators"
	"github.com/pocketbase/pocketbase/tools/inflector"
)

// CitedScreenshots returns, per executed test, the stored screenshot filenames its assertions
// check, in stored order. Each assertion cites only screenshots of its own input evidence:
// screenshot_named cites the first of them whose filename contains the snake-cased name (the
// file the validator names), non_empty on screenshot evidence cites the last of them, and
// minimum_items on screenshot evidence cites the last min_items of them. stored is the
// pipeline result's screenshot filenames in stored order.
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

		citedIndexes := map[int]struct{}{}
		for _, check := range execution.Assertions {
			assertion, found := assertions[check.ID]
			if !found {
				continue
			}
			for _, index := range citedScreenshots(
				report,
				execution,
				assertion,
				stored,
				storedIndex,
			) {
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

// citedScreenshots returns the stored indexes of the screenshots the assertion
// checks, taken only from the screenshots its own input evidence references.
func citedScreenshots(
	report engine.Report,
	execution engine.ExecutedTest,
	assertion dsl.AssertionDefinition,
	stored []string,
	storedIndex map[string]int,
) []int {
	name, ok := strings.CutPrefix(assertion.Input, "evidence.")
	if !ok {
		return nil
	}
	switch assertion.Validator {
	case "evidence.screenshot_named", "evidence.screenshot_shows",
		"evidence.non_empty", "evidence.minimum_items":
		if !engine.ScreenshotEvidenceInput(assertion.Validator, name) {
			return nil
		}
	default:
		return nil
	}
	key, found := execution.EvidenceRecordKey(name)
	if !found {
		return nil
	}
	references := storedReferences(report.Evidence[key].Value, storedIndex)
	if len(references) == 0 {
		return nil
	}

	switch assertion.Validator {
	case "evidence.screenshot_named", "evidence.screenshot_shows":
		params, err := validators.DecodeParams[struct {
			Name string `json:"name"`
		}](assertion.Params)
		if err != nil || strings.TrimSpace(params.Name) == "" {
			return nil
		}
		want := inflector.Snakecase(params.Name)
		for _, index := range references {
			if strings.Contains(stored[index], want) {
				return []int{index}
			}
		}
		return nil
	case "evidence.minimum_items":
		params, err := validators.DecodeParams[struct {
			MinItems int `json:"min_items"`
		}](assertion.Params)
		count := params.MinItems
		if err != nil || count < 1 {
			count = 1
		}
		return references[max(len(references)-count, 0):]
	default:
		return references[len(references)-1:]
	}
}

// storedReferences returns the stored indexes of the screenshots the evidence
// value references, in the value's order.
func storedReferences(value any, storedIndex map[string]int) []int {
	references := orderedStrings(value, nil)
	indexes := make([]int, 0, len(references))
	for _, reference := range references {
		if index, stored := storedIndex[ReferenceFilename(reference)]; stored {
			indexes = append(indexes, index)
		}
	}
	return indexes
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
