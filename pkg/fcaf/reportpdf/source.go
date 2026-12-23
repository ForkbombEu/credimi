// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package reportpdf

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/forkbombeu/credimi/pkg/fcaf/catalog"
	"github.com/forkbombeu/credimi/pkg/fcaf/dsl"
	"github.com/forkbombeu/credimi/pkg/fcaf/engine"
)

const (
	// DefaultSuite is the suite of a report that names none.
	DefaultSuite       = "wallet_solution/relying_party"
	catalogTemplates   = "config_templates/fcaf"
	sourceTemplates    = "config_templates/fcaf_sources"
	previousRevision   = "0ed4ab1184851160cbbc3e76322b516ab3508d56"
	upstreamBlob       = "https://github.com/eu-digital-identity-wallet/eudi-doc-functional-conformance-assessment/blob/"
	suiteFormatMessage = "FCAF report suite %q is not a <sut>/<role> suite"
)

// suitePattern is the <sut>/<role> shape of a suite. The suite comes from the
// stored report and names catalog and source directories, so it may hold no
// other path.
var suitePattern = regexp.MustCompile(`^[a-z0-9_]+/[a-z0-9_]+$`)

// revisionPattern is the shape of a source revision, which names a directory.
var revisionPattern = regexp.MustCompile(`^[0-9a-f]{40}$`)

// reportSuite returns suite, or DefaultSuite when it is empty, and whether it
// is a valid <sut>/<role> suite.
func reportSuite(suite string) (string, bool) {
	if suite == "" {
		suite = DefaultSuite
	}
	return suite, suitePattern.MatchString(suite)
}

type SourceDetails struct {
	URL             string
	Title           string
	Objective       string
	References      string
	Applicability   string
	WalletRelevancy string
	Preconditions   string
	Scenario        string
	ExpectedResults string
}

// LoadMaterials reads the catalog definition and the FCAF source Markdown of
// each test of a report of the given suite (DefaultSuite when empty).
func LoadMaterials(suite, revision string, testIDs []string) (
	map[string]dsl.TestDefinition,
	map[string]SourceDetails,
	[]string,
) {
	definitions := map[string]dsl.TestDefinition{}
	sources := map[string]SourceDetails{}
	warnings := []string{}

	suite, valid := reportSuite(suite)
	if !valid {
		return definitions, sources, []string{fmt.Sprintf(suiteFormatMessage, suite)}
	}
	catalogRoot, found := resolveProjectPath(filepath.Join(catalogTemplates, suite))
	if !found {
		warnings = append(warnings, "FCAF catalog root was not found")
	} else {
		loaded, err := catalog.LoadTests(filepath.Join(catalogRoot, "tests"))
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("load FCAF catalog: %v", err))
		} else {
			// Reports can name withdrawn tests even when they carry the current source revision.
			var archived map[string]dsl.TestDefinition
			for _, id := range testIDs {
				definition, ok := loaded[id]
				if !ok && archived == nil {
					archived, err = catalog.LoadTests(filepath.Join(catalogRoot, "archive"))
					if err != nil {
						warnings = append(
							warnings,
							fmt.Sprintf("load archived FCAF definitions: %v", err),
						)
					}
				}
				if !ok {
					definition, ok = archived[id]
				}
				if !ok {
					warnings = append(warnings, "FCAF catalog definition was not found for "+id)
					continue
				}
				definitions[id] = definition
			}
		}
	}

	sourceRoot, found := resolveProjectPath(sourceTemplates)
	if !found {
		warnings = append(warnings, "FCAF source root was not found")
		return definitions, sources, warnings
	}
	// A revision newer than the first refresh and no longer current is known by
	// its archive, which holds the sources that changed or went away since.
	superseded := revision != "" && revision != previousRevision &&
		revision != engine.SourceRevision
	if superseded {
		info, err := os.Stat(filepath.Join(sourceRoot, "archive", revision))
		if !revisionPattern.MatchString(revision) || err != nil || !info.IsDir() {
			return definitions, sources, append(warnings, "unknown FCAF source revision: "+revision)
		}
	}
	for _, id := range testIDs {
		definition, ok := definitions[id]
		if !ok {
			continue
		}
		source := definition.Source
		if !superseded && revision != engine.SourceRevision && source.PreviousPath != "" {
			source.Path = source.PreviousPath
			source.Archived = true
		}
		sourcePath := filepath.Clean(source.Path)
		if sourcePath == "." || !filepath.IsLocal(sourcePath) {
			warnings = append(warnings, fmt.Sprintf("FCAF source path for %s is invalid", id))
			continue
		}
		root, pinned := sourceRoot, ""
		if source.Archived {
			pinned = previousRevision
			root = filepath.Join(sourceRoot, "archive", pinned)
		}
		if superseded {
			pinned = revision
			archived := filepath.Join(sourceRoot, "archive", revision)
			if _, err := os.Stat(filepath.Join(archived, suite, sourcePath)); err == nil {
				root = archived
			}
		}
		data, err := os.ReadFile(filepath.Join(root, suite, sourcePath))
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("load FCAF source for %s: %v", id, err))
			continue
		}
		details := ParseSourceMarkdown(string(data))
		if pinned != "" {
			details.URL = upstreamBlob + pinned + "/docs/fcaf/suts/" + suite + "/" + filepath.ToSlash(
				sourcePath,
			)
		} else {
			details.URL = SourceURL(suite, details.Title)
		}
		sources[id] = details
	}

	return definitions, sources, warnings
}

func ParseSourceMarkdown(markdown string) SourceDetails {
	markdown = strings.ReplaceAll(markdown, "\r\n", "\n")
	sections := map[string][]string{}
	current := "title"
	for _, line := range strings.Split(markdown, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "## ") {
			current = strings.TrimSpace(strings.TrimPrefix(trimmed, "## "))
			continue
		}
		if strings.HasPrefix(trimmed, "# ") && current == "title" {
			sections[current] = append(
				sections[current],
				strings.TrimSpace(strings.TrimPrefix(trimmed, "# ")),
			)
			continue
		}
		sections[current] = append(sections[current], line)
	}

	return SourceDetails{
		Title:           sectionText(sections, "title"),
		Objective:       sectionText(sections, "Objective"),
		References:      sectionText(sections, "References"),
		Applicability:   sectionText(sections, "Profile applicability"),
		WalletRelevancy: sectionText(sections, "EUDI-wallet relevancy"),
		Preconditions:   sectionText(sections, "Preconditions"),
		Scenario:        sectionText(sections, "Test Scenario"),
		ExpectedResults: sectionText(sections, "Expected results"),
	}
}

func sectionText(sections map[string][]string, key string) string {
	lines := sections[key]
	for len(lines) > 0 && strings.TrimSpace(lines[0]) == "" {
		lines = lines[1:]
	}
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

func resolveProjectPath(relative string) (string, bool) {
	workingDirectory, err := os.Getwd()
	if err != nil {
		return relative, false
	}
	for directory := workingDirectory; ; directory = filepath.Dir(directory) {
		candidate := filepath.Join(directory, relative)
		if info, statErr := os.Stat(candidate); statErr == nil && info.IsDir() {
			return candidate, true
		}
		parent := filepath.Dir(directory)
		if parent == directory {
			break
		}
	}
	return relative, false
}
