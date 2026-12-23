// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package catalog

import (
	"encoding/csv"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// The Test ID cell links to the source file; catalog IDs may differ from
// source filenames after an upstream rename.
var inventoryHyperlink = regexp.MustCompile(`^=HYPERLINK\("([^"]+)","[^"]*"\)$`)

func TestImplementationInventoryMatchesCatalog(t *testing.T) {
	suites, err := filepath.Glob("../../../config_templates/fcaf/wallet_solution/*/tests")
	require.NoError(t, err)
	require.NotEmpty(t, suites)
	implemented := map[string]string{}
	for _, dir := range suites {
		tests, err := LoadTests(dir)
		require.NoError(t, err)
		for id, test := range tests {
			source := filepath.ToSlash(
				filepath.Join(
					"wallet_solution",
					filepath.Base(filepath.Dir(dir)),
					test.Source.Path,
				),
			)
			require.NotContains(t, implemented, source, "duplicate catalog source")
			implemented[source] = id
		}
	}

	file, err := os.Open("../implementation-inventory.csv")
	require.NoError(t, err)
	defer file.Close()
	records, err := csv.NewReader(file).ReadAll()
	require.NoError(t, err)
	require.NotEmpty(t, records)
	column := -1
	for i, name := range records[0] {
		if name == "Test ID" {
			column = i
		}
	}
	require.GreaterOrEqual(t, column, 0, "inventory has no Test ID column")

	rowsBySource := map[string]int{}
	var problems []string
	for _, record := range records[1:] {
		source := inventorySourcePath(record[column])
		rowsBySource[source]++
		if _, ok := implemented[source]; !ok {
			problems = append(problems, "row names no catalog source: "+source)
		}
	}
	for source, count := range rowsBySource {
		if count > 1 {
			problems = append(problems, "source has more than one row: "+source)
		}
	}
	for source, id := range implemented {
		if rowsBySource[source] == 0 {
			problems = append(problems, "catalog test has no row: "+id)
		}
	}
	sort.Strings(problems)
	require.Empty(t, problems, strings.Join(problems, "\n"))
}

func inventorySourcePath(cell string) string {
	match := inventoryHyperlink.FindStringSubmatch(cell)
	if match == nil {
		return cell
	}
	_, source, found := strings.Cut(match[1], "/wallet_solution/")
	if !found {
		return cell
	}
	return "wallet_solution/" + source
}
