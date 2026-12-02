// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package reportpdf

import (
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"time"

	"github.com/forkbombeu/credimi/pkg/fcaf/dsl"
	"github.com/forkbombeu/credimi/pkg/fcaf/engine"
)

type Metadata struct {
	PipelineName       string
	PipelineIdentifier string
	OrganizationName   string
	WorkflowID         string
	RunID              string
	GeneratedAt        time.Time
	JSONFilename       string
	Runner             RunnerInfo
}

type RunnerInfo struct {
	Name   string
	Type   string
	Serial string
}

type ImageAsset struct {
	EvidenceKey string
	Filename    string
	Data        []byte
}

type Input struct {
	Report      engine.Report
	RawJSON     []byte
	Metadata    Metadata
	Definitions map[string]dsl.TestDefinition
	Sources     map[string]SourceDetails
	Images      []ImageAsset
	// Cited holds, per test ID, the filenames of the screenshots its assertions
	// check (see CitedScreenshots), in the order the test shows them.
	Cited    map[string][]string
	Warnings []string
}

type Document struct {
	Report        engine.Report
	Metadata      Metadata
	JSONSHA256    string
	Categories    []Category
	Warnings      []string
	SelectedCount int
}

type Category struct {
	Code   string
	Name   string
	Color  [3]int
	Groups []TestGroup
}

type TestGroup struct {
	Name  string
	Tests []TestEntry
}

type TestEntry struct {
	Execution  engine.ExecutedTest
	Definition dsl.TestDefinition
	Source     SourceDetails
	Images     []ImageAsset
}

func BuildDocument(input Input) Document {
	document := Document{
		Report:        input.Report,
		Metadata:      input.Metadata,
		Warnings:      append([]string(nil), input.Warnings...),
		SelectedCount: len(input.Report.ExecutedTests),
	}
	if len(input.RawJSON) > 0 {
		digest := sha256.Sum256(input.RawJSON)
		document.JSONSHA256 = hex.EncodeToString(digest[:])
	}
	imagesByFilename := make(map[string]ImageAsset, len(input.Images))
	for _, image := range input.Images {
		if _, found := imagesByFilename[image.Filename]; !found {
			imagesByFilename[image.Filename] = image
		}
	}

	categoryGroups := map[string]map[string]*TestGroup{}
	for _, execution := range input.Report.ExecutedTests {
		code, subgroup, label := parseTestID(execution.TestID)
		groups, ok := categoryGroups[code]
		if !ok {
			groups = map[string]*TestGroup{}
			categoryGroups[code] = groups
		}
		group, ok := groups[subgroup]
		if !ok {
			group = &TestGroup{Name: label}
			groups[subgroup] = group
		}

		entry := TestEntry{
			Execution:  execution,
			Definition: input.Definitions[execution.TestID],
			Source:     input.Sources[execution.TestID],
		}
		for _, key := range execution.EvidenceRecordKeys() {
			if _, found := input.Report.Evidence[key]; !found {
				document.Warnings = append(
					document.Warnings,
					"test "+execution.TestID+" references missing evidence key "+key,
				)
			}
		}
		for _, filename := range input.Cited[execution.TestID] {
			if image, found := imagesByFilename[filename]; found {
				entry.Images = append(entry.Images, image)
			}
		}
		group.Tests = append(group.Tests, entry)
	}

	for _, code := range categoryOrder {
		groups, ok := categoryGroups[code]
		if !ok {
			continue
		}
		keys := make([]string, 0, len(groups))
		for key := range groups {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		meta := categoryByCode[code]
		category := Category{Code: code, Name: meta.name, Color: meta.color}
		for _, key := range keys {
			category.Groups = append(category.Groups, *groups[key])
		}
		document.Categories = append(document.Categories, category)
	}

	return document
}
