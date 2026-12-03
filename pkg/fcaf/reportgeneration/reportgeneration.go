// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package reportgeneration prepares presentation data and PDFs for stored FCAF reports.
package reportgeneration

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/forkbombeu/credimi/pkg/fcaf/engine"
	"github.com/forkbombeu/credimi/pkg/fcaf/reportpdf"
	"github.com/forkbombeu/credimi/pkg/internal/canonify"
	"github.com/forkbombeu/credimi/pkg/internal/pipeline"
	pipelineresults "github.com/forkbombeu/credimi/pkg/internal/pipeline_results"
	"github.com/pocketbase/pocketbase/core"
)

const maximumFCAFImageReadBytes = 50 << 20

// AttachPresentation builds presentation data using the screenshots stored on record.
func AttachPresentation(app core.App, record *core.Record, report *engine.Report) {
	if report == nil {
		return
	}
	report.AttachPresentation(pipelineresults.ComputeMaestroScreenshotURLs(app, record))
}

// EnrichReportJSON attaches presentation and FCAF source links while preserving
// unknown JSON fields.
func EnrichReportJSON(
	app core.App,
	record *core.Record,
	rawJSON []byte,
) ([]byte, *engine.Report, error) {
	var root map[string]any
	if err := json.Unmarshal(rawJSON, &root); err != nil {
		return nil, nil, fmt.Errorf("decode FCAF report object: %w", err)
	}
	if root == nil {
		return nil, nil, fmt.Errorf("decode FCAF report object: root must be a JSON object")
	}
	var report engine.Report
	if err := json.Unmarshal(rawJSON, &report); err != nil {
		return nil, nil, fmt.Errorf("decode FCAF report: %w", err)
	}
	AttachPresentation(app, record, &report)
	root["presentation"] = report.Presentation
	attachSourceURLs(root, &report)
	enriched, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return nil, nil, fmt.Errorf("encode FCAF report: %w", err)
	}
	return enriched, &report, nil
}

// attachSourceURLs sets each executed test's link to its FCAF source test, built
// from the source heading as the PDF does, on both the typed report and the raw
// JSON root, whose executed_tests entries are in the same order.
func attachSourceURLs(root map[string]any, report *engine.Report) {
	rawTests, _ := root["executed_tests"].([]any)
	if len(rawTests) == 0 || len(rawTests) != len(report.ExecutedTests) {
		return
	}
	testIDs := make([]string, 0, len(report.ExecutedTests))
	for _, test := range report.ExecutedTests {
		testIDs = append(testIDs, test.TestID)
	}
	_, sources, _ := reportpdf.LoadMaterials(report.Suite, testIDs)
	for index := range report.ExecutedTests {
		test := &report.ExecutedTests[index]
		sourceURL := reportpdf.SourceURL(report.Suite, sources[test.TestID].Title)
		rawTest, ok := rawTests[index].(map[string]any)
		if sourceURL == "" || !ok {
			continue
		}
		test.SourceURL = sourceURL
		rawTest["source_url"] = sourceURL
	}
}

// RefreshScoreboardLatestExecutionArtifacts rewrites scoreboard cache artifact URLs after
// an in-place FCAF report file replacement.
func RefreshScoreboardLatestExecutionArtifacts(app core.App, pipelineResultID string) (int, error) {
	return pipelineresults.RefreshScoreboardLatestExecutionArtifacts(app, pipelineResultID)
}

// GeneratePipelineFCAFReportPDF renders an FCAF report PDF for a pipeline result.
func GeneratePipelineFCAFReportPDF(
	ctx context.Context,
	app core.App,
	record *core.Record,
	rawJSON []byte,
) ([]byte, error) {
	var report engine.Report
	if err := json.Unmarshal(rawJSON, &report); err != nil {
		return nil, fmt.Errorf("decode FCAF report: %w", err)
	}
	if len(report.ExecutedTests) == 0 {
		return nil, fmt.Errorf("decode FCAF report: executed_tests is empty")
	}

	testIDs := make([]string, 0, len(report.ExecutedTests))
	for _, test := range report.ExecutedTests {
		if strings.TrimSpace(test.TestID) != "" {
			testIDs = append(testIDs, test.TestID)
		}
	}
	definitions, sources, warnings := reportpdf.LoadMaterials(report.Suite, testIDs)
	cited := reportpdf.CitedScreenshots(report, definitions, StoredScreenshotNames(record))
	needed := map[string]bool{}
	for _, filenames := range cited {
		for _, filename := range filenames {
			needed[filename] = true
		}
	}
	images, imageWarnings, err := LoadPipelineFCAFReportImages(app, record, report, needed)
	if err != nil {
		return nil, err
	}
	warnings = append(warnings, imageWarnings...)

	metadata, metadataWarnings := pipelineFCAFReportMetadata(app, record)
	warnings = append(warnings, metadataWarnings...)
	metadata.JSONFilename = record.GetString("fcaf_report")

	document := reportpdf.BuildDocument(reportpdf.Input{
		Report:      report,
		RawJSON:     rawJSON,
		Metadata:    metadata,
		Definitions: definitions,
		Sources:     sources,
		Images:      images,
		Cited:       cited,
		Warnings:    warnings,
	})
	pdf, err := reportpdf.Render(ctx, document)
	if err != nil {
		return nil, fmt.Errorf("render FCAF report PDF: %w", err)
	}
	return pdf, nil
}

// StoredScreenshotNames returns the screenshot filenames stored on a pipeline
// result, maestro_screenshots then screenshots, trimmed and de-duplicated, in
// stored order.
func StoredScreenshotNames(record *core.Record) []string {
	if record == nil {
		return nil
	}
	storedFilenames := make([]string, 0)
	storedSet := map[string]struct{}{}
	for _, field := range []string{"maestro_screenshots", "screenshots"} {
		for _, filename := range record.GetStringSlice(field) {
			filename = strings.TrimSpace(filename)
			if filename == "" {
				continue
			}
			if _, found := storedSet[filename]; found {
				continue
			}
			storedSet[filename] = struct{}{}
			storedFilenames = append(storedFilenames, filename)
		}
	}
	return storedFilenames
}

// LoadPipelineFCAFReportImages loads the needed report screenshots stored on a
// pipeline result.
func LoadPipelineFCAFReportImages(
	app core.App,
	record *core.Record,
	report engine.Report,
	needed map[string]bool,
) ([]reportpdf.ImageAsset, []string, error) {
	if app == nil || record == nil {
		return nil, nil, fmt.Errorf("load FCAF report images: app and record are required")
	}

	storedFilenames := StoredScreenshotNames(record)
	storedSet := make(map[string]struct{}, len(storedFilenames))
	for _, filename := range storedFilenames {
		storedSet[filename] = struct{}{}
	}
	if len(storedFilenames) == 0 && len(report.ExecutedTests) == 0 {
		return nil, nil, nil
	}

	warnings := []string{}
	seenWarnings := map[string]struct{}{}
	for _, execution := range report.ExecutedTests {
		for _, item := range execution.Evidence {
			for _, reference := range item.Visual {
				filename := reportpdf.ReferenceFilename(reference)
				if filename == "" {
					continue
				}
				if _, found := storedSet[filename]; found {
					continue
				}
				if _, warned := seenWarnings[filename]; warned {
					continue
				}
				seenWarnings[filename] = struct{}{}
				warnings = append(warnings, fmt.Sprintf(
					"visual evidence %s was not stored on this pipeline result",
					filename,
				))
			}
		}
	}

	if len(needed) == 0 {
		return nil, warnings, nil
	}
	fileSystem, err := app.NewFilesystem()
	if err != nil {
		return nil, warnings, fmt.Errorf("open PocketBase filesystem: %w", err)
	}
	defer fileSystem.Close()

	images := make([]reportpdf.ImageAsset, 0, len(needed))
	for _, filename := range storedFilenames {
		if !needed[filename] {
			continue
		}
		reader, err := fileSystem.GetReader(record.BaseFilesPath() + "/" + filename)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("read visual evidence %s: %v", filename, err))
			continue
		}
		data, readErr := io.ReadAll(io.LimitReader(reader, maximumFCAFImageReadBytes+1))
		closeErr := reader.Close()
		if readErr != nil {
			warnings = append(
				warnings,
				fmt.Sprintf("read visual evidence %s: %v", filename, readErr),
			)
			continue
		}
		if closeErr != nil {
			warnings = append(
				warnings,
				fmt.Sprintf("close visual evidence %s: %v", filename, closeErr),
			)
			continue
		}
		prepared, err := reportpdf.PrepareImage(data)
		if err != nil {
			warnings = append(
				warnings,
				fmt.Sprintf("prepare visual evidence %s: %v", filename, err),
			)
			continue
		}

		images = append(images, reportpdf.ImageAsset{Filename: filename, Data: prepared})
	}

	return images, warnings, nil
}

func pipelineFCAFReportMetadata(
	app core.App,
	record *core.Record,
) (reportpdf.Metadata, []string) {
	metadata := reportpdf.Metadata{
		WorkflowID:  record.GetString("workflow_id"),
		RunID:       record.GetString("run_id"),
		GeneratedAt: record.GetDateTime("created").Time().UTC(),
	}
	warnings := []string{}
	if metadata.GeneratedAt.IsZero() {
		metadata.GeneratedAt = time.Now().UTC()
	}

	pipelineID := record.GetString("pipeline")
	if pipelineID != "" {
		pipelineRecord, err := app.FindRecordById("pipelines", pipelineID)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("load pipeline metadata: %v", err))
		} else {
			metadata.PipelineName = resolvePipelineNameFromRecord(pipelineRecord, pipelineID)
			identifier, err := canonify.BuildPath(
				app,
				pipelineRecord,
				canonify.CanonifyPaths["pipelines"],
				"",
			)
			if err != nil {
				warnings = append(warnings, fmt.Sprintf("build pipeline identifier: %v", err))
			} else {
				metadata.PipelineIdentifier = strings.Trim(identifier, "/")
			}
			metadata.Runner = resolvePipelineRunner(app, pipelineRecord)
		}
	}

	ownerID := record.GetString("owner")
	if ownerID != "" {
		owner, err := app.FindRecordById("organizations", ownerID)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("load organization metadata: %v", err))
		} else {
			metadata.OrganizationName = firstNonBlank(
				owner.GetString("name"),
				owner.GetString("canonified_name"),
			)
		}
	}
	return metadata, warnings
}

func firstNonBlank(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func resolvePipelineRunner(app core.App, pipelineRecord *core.Record) reportpdf.RunnerInfo {
	wf, err := pipeline.ParseWorkflow(pipelineRecord.GetString("yaml"))
	if err != nil || wf.Runtime.GlobalDeviceID == "" {
		return reportpdf.RunnerInfo{}
	}
	deviceRecord, err := canonify.Resolve(app, canonify.NormalizePath(wf.Runtime.GlobalDeviceID))
	if err != nil {
		return reportpdf.RunnerInfo{}
	}
	return reportpdf.RunnerInfo{
		Name:   deviceRecord.GetString("name"),
		Type:   humanizeRunnerType(deviceRecord.GetString("type")),
		Serial: deviceRecord.GetString("serial"),
	}
}

func humanizeRunnerType(runnerType string) string {
	switch runnerType {
	case "android_emulator":
		return "Android emulator"
	case "android_phone":
		return "Android phone"
	case "ios_emulator", "ios_simulator":
		return "iOS simulator"
	case "ios_phone":
		return "iOS phone"
	default:
		return runnerType
	}
}

func resolvePipelineNameFromRecord(record *core.Record, fallback string) string {
	fallback = strings.TrimSpace(fallback)
	if fallback == "" {
		fallback = "pipeline-run"
	}

	if record == nil {
		return fallback
	}

	yaml := record.GetString("yaml")
	if yaml != "" {
		wfDef, err := pipeline.ParseWorkflow(yaml)
		if err == nil {
			if name := strings.TrimSpace(wfDef.Name); name != "" {
				return name
			}
		}
	}

	if name := strings.TrimSpace(record.GetString("name")); name != "" {
		return name
	}

	return fallback
}
