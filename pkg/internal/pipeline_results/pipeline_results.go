// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package pipelineresults

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/forkbombeu/credimi/pkg/internal/canonify"
	"github.com/forkbombeu/credimi/pkg/utils"
	"github.com/pocketbase/pocketbase/core"
)

type PipelineResults struct {
	Video      string `json:"video,omitempty"`
	Screenshot string `json:"screenshot,omitempty"`
	Log        string `json:"log,omitempty"`
	Timeline   string `json:"timeline,omitempty"`
}

type PipelineExecutionArtifacts struct {
	Results            []PipelineResults `json:"results"`
	MaestroScreenshots []string          `json:"maestro_screenshots,omitempty"`
	Report             string            `json:"report,omitempty"`
	FCAFReport         string            `json:"fcaf_report,omitempty"`
	FCAFReportPDF      string            `json:"fcaf_report_pdf,omitempty"`
	HeadlessWalletLog  string            `json:"headless_wallet_log,omitempty"`
}

func RegisterPipelineResultsHooks(app core.App) {
	app.OnRecordEnrich("pipeline_results").BindFunc(HandlePipelineResultsEnrich)
}

func HandlePipelineResultsEnrich(e *core.RecordEnrichEvent) error {
	artifacts := BuildPipelineExecutionArtifacts(e.App, e.Record)
	e.Record.WithCustomData(true)
	e.Record.Set("artifacts", artifacts)
	return e.Next()
}

func BuildPipelineExecutionArtifacts(app core.App, record *core.Record) PipelineExecutionArtifacts {
	results := ComputePipelineResultsFromRecord(app, record)
	if results == nil {
		results = []PipelineResults{}
	}

	return PipelineExecutionArtifacts{
		Results:            results,
		MaestroScreenshots: ComputeMaestroScreenshotURLs(app, record),
		Report:             ComputePipelineReportURLFromRecord(app, record),
		FCAFReport:         ComputePipelineFCAFReportURLFromRecord(app, record),
		FCAFReportPDF:      ComputePipelineFCAFReportPDFURLFromRecord(app, record),
		HeadlessWalletLog:  computePipelineResultFileURL(app, record, "headless_wallet_log"),
	}
}

func ComputeMaestroScreenshotURLs(app core.App, record *core.Record) []string {
	if app == nil || record == nil {
		return nil
	}
	names := record.GetStringSlice("maestro_screenshots")
	urls := make([]string, 0, len(names))
	for _, name := range names {
		if strings.TrimSpace(name) == "" {
			continue
		}
		urls = append(urls, utils.JoinURL(
			app.Settings().Meta.AppURL,
			"api", "files", "pipeline_results", record.Id, name,
		))
	}
	return urls
}

func ResolvePipelineExecutionArtifacts(
	app core.App,
	owner string,
	workflowID string,
	runID string,
) PipelineExecutionArtifacts {
	identifier := fmt.Sprintf(
		"%s/%s-%s",
		owner,
		canonify.CanonifyPlain(workflowID),
		canonify.CanonifyPlain(runID),
	)
	record, _ := canonify.Resolve(app, identifier)
	if record == nil {
		return PipelineExecutionArtifacts{Results: []PipelineResults{}}
	}

	return BuildPipelineExecutionArtifacts(app, record)
}

// ComputePipelineResultsFromRecord pairs the per-device artifacts of a run by
// device key. A device has a result when it stored a video, a screenshot or a
// log: no_video runs store only the screenshot and the log.
func ComputePipelineResultsFromRecord(app core.App, record *core.Record) []PipelineResults {
	if app == nil || record == nil {
		return nil
	}

	fileURL := func(field, name string) string {
		return utils.JoinURL(
			app.Settings().Meta.AppURL,
			"api", "files", "pipeline_results",
			record.Id,
			record.GetString(field),
			name,
		)
	}

	var keys []string
	byKey := make(map[string]*PipelineResults)
	result := func(key string) *PipelineResults {
		if r, ok := byKey[key]; ok {
			return r
		}
		r := &PipelineResults{}
		byKey[key] = r
		keys = append(keys, key)
		return r
	}

	for _, name := range record.GetStringSlice("video_results") {
		if key, ok := baseArtifactKey(name, "_result_video_"); ok {
			result(key).Video = fileURL("video_results", name)
		}
	}
	for _, name := range record.GetStringSlice("screenshots") {
		if key, ok := baseArtifactKey(name, "_screenshot_"); ok {
			result(key).Screenshot = fileURL("screenshots", name)
		}
	}
	for _, field := range []string{"logcats", "ios_logstreams"} {
		for _, name := range record.GetStringSlice(field) {
			if key, ok := baseArtifactKey(name, "_logfile_"); ok {
				result(key).Log = fileURL(field, name)
			}
		}
	}
	// A timeline only belongs to a video; it never makes a result on its own.
	for _, name := range record.GetStringSlice("maestro_timelines") {
		if key, ok := baseArtifactKey(name, "_timeline_"); ok {
			if r, found := byKey[key]; found && r.Video != "" {
				r.Timeline = fileURL("maestro_timelines", name)
			}
		}
	}

	if len(keys) == 0 {
		return nil
	}
	results := make([]PipelineResults, 0, len(keys))
	for _, key := range keys {
		results = append(results, *byKey[key])
	}
	return results
}

func ComputePipelineReportURLFromRecord(app core.App, record *core.Record) string {
	if app == nil || record == nil {
		return ""
	}

	filename := record.GetString("report")
	if filename == "" {
		if reports := record.GetStringSlice("report"); len(reports) > 0 {
			filename = reports[0]
		}
	}
	if filename == "" {
		return ""
	}

	return utils.JoinURL(
		app.Settings().Meta.AppURL,
		"api", "files", "pipeline_results",
		record.Id,
		filename,
	)
}

func ComputePipelineFCAFReportURLFromRecord(app core.App, record *core.Record) string {
	return computePipelineResultFileURL(app, record, "fcaf_report")
}

func ComputePipelineFCAFReportPDFURLFromRecord(app core.App, record *core.Record) string {
	return computePipelineResultFileURL(app, record, "fcaf_report_pdf")
}

// RefreshScoreboardLatestExecutionArtifacts rewrites scoreboard cache artifact URLs for
// rows whose latest_execution points at the given pipeline_results record. Call this after
// in-place file replacements (e.g. FCAF presentation backfill) so persisted absolute URLs
// match the current AppURL and filenames.
func RefreshScoreboardLatestExecutionArtifacts(app core.App, pipelineResultID string) (int, error) {
	if app == nil || strings.TrimSpace(pipelineResultID) == "" {
		return 0, nil
	}

	latest, err := app.FindRecordById("pipeline_results", pipelineResultID)
	if err != nil {
		return 0, fmt.Errorf("find pipeline result %q: %w", pipelineResultID, err)
	}

	caches, err := app.FindRecordsByFilter(
		"pipeline_scoreboard_cache",
		"latest_execution = {:id}",
		"",
		-1,
		0,
		map[string]any{"id": pipelineResultID},
	)
	if err != nil {
		return 0, fmt.Errorf("find scoreboard caches for %q: %w", pipelineResultID, err)
	}
	if len(caches) == 0 {
		return 0, nil
	}

	snapshot := scoreboardLatestExecutionSnapshot{
		Created:   latest.GetString("created"),
		Artifacts: BuildPipelineExecutionArtifacts(app, latest),
	}

	updated := 0
	for _, cache := range caches {
		expanded, err := decodeScoreboardExpandedData(cache)
		if err != nil {
			return updated, fmt.Errorf(
				"decode scoreboard expanded_data for %q: %w",
				cache.Id,
				err,
			)
		}
		expanded["latest_execution"] = snapshot
		cache.Set("expanded_data", expanded)
		if err := app.Save(cache); err != nil {
			return updated, fmt.Errorf("save scoreboard cache %q: %w", cache.Id, err)
		}
		updated++
	}
	return updated, nil
}

type scoreboardLatestExecutionSnapshot struct {
	Created   string                     `json:"created"`
	Artifacts PipelineExecutionArtifacts `json:"artifacts"`
}

func decodeScoreboardExpandedData(record *core.Record) (map[string]any, error) {
	expanded := map[string]any{}
	if record == nil {
		return expanded, nil
	}
	raw := record.Get("expanded_data")
	if raw == nil {
		return expanded, nil
	}
	if s, ok := raw.(string); ok && strings.TrimSpace(s) == "" {
		return expanded, nil
	}
	if b, ok := raw.([]byte); ok && len(b) == 0 {
		return expanded, nil
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		return nil, err
	}
	if len(encoded) == 0 || string(encoded) == "null" {
		return expanded, nil
	}
	if err := json.Unmarshal(encoded, &expanded); err != nil {
		return nil, err
	}
	return expanded, nil
}

func computePipelineResultFileURL(app core.App, record *core.Record, field string) string {
	if app == nil || record == nil {
		return ""
	}
	filename := record.GetString(field)
	if filename == "" {
		if files := record.GetStringSlice(field); len(files) > 0 {
			filename = files[0]
		}
	}
	if filename == "" {
		return ""
	}
	return utils.JoinURL(
		app.Settings().Meta.AppURL,
		"api", "files", "pipeline_results",
		record.Id,
		filename,
	)
}

func baseArtifactKey(filename, marker string) (string, bool) {
	name := strings.TrimSuffix(filename, filepath.Ext(filename))

	idx := strings.LastIndex(name, marker)
	if idx == -1 {
		return "", false
	}

	return name[:idx], true
}
