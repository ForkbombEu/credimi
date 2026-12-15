// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package catalog

import (
	"encoding/csv"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// The Test ID cell is =HYPERLINK("<upstream page>", "<label>"). Rows join the
// catalog on that page: a test's source path names its upstream page, whose file
// name differs from the test ID for tests that kept their identifier when the
// upstream baseline renamed its pages.
var inventoryHyperlink = regexp.MustCompile(`^=HYPERLINK\("([^"]+)","[^"]*"\)$`)

func TestImplementationInventoryMatchesCatalog(t *testing.T) {
	suites, err := filepath.Glob("../../../config_templates/fcaf/wallet_solution/*/tests")
	require.NoError(t, err)
	require.NotEmpty(t, suites)
	implemented := map[string]bool{}
	for _, dir := range suites {
		tests, err := LoadTests(dir)
		require.NoError(t, err)
		for id, test := range tests {
			require.NotEmpty(t, test.Source.Path, "test %s names no upstream page", id)
			page := strings.TrimSuffix(path.Base(test.Source.Path), ".md")
			require.False(t, implemented[page], "two tests share the upstream page %s", page)
			implemented[page] = true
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

	rowsByID := map[string]int{}
	var problems []string
	for _, record := range records[1:] {
		id := inventoryTestID(record[column])
		rowsByID[id]++
		if !implemented[id] {
			problems = append(problems, "row names no catalog test: "+id)
		}
	}
	for id, count := range rowsByID {
		if count > 1 {
			problems = append(problems, "test has more than one row: "+id)
		}
	}
	for id := range implemented {
		if rowsByID[id] == 0 {
			problems = append(problems, "catalog test has no row: "+id)
		}
	}
	sort.Strings(problems)
	require.Empty(t, problems, strings.Join(problems, "\n"))
}

func inventoryTestID(cell string) string {
	match := inventoryHyperlink.FindStringSubmatch(cell)
	if match == nil {
		return cell
	}
	return strings.TrimSuffix(path.Base(match[1]), ".md")
}
