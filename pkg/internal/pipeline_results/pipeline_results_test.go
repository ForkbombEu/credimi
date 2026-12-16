// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package pipelineresults

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"
	"github.com/stretchr/testify/require"
)

const testDataDir = "../../../test_pb_data/"

func TestHandlePipelineResultsEnrichSetsArtifacts(t *testing.T) {
	app, err := tests.NewTestApp(testDataDir)
	require.NoError(t, err)
	defer app.Cleanup()

	RegisterPipelineResultsHooks(app)
	app.Settings().Meta.AppURL = "https://app.test"
	ensurePipelineResultReportField(t, app)

	coll, err := app.FindCollectionByNameOrId("pipeline_results")
	require.NoError(t, err)

	record := createPipelineResultRecord(t, app, coll)
	require.NoError(t, app.Save(record))
	setPipelineResultFiles(
		t,
		app,
		record.Id,
		[]string{"abc_result_video_main.mp4"},
		[]string{"abc_screenshot_main.png"},
		[]string{"abc_logfile_main.zip"},
	)
	setPipelineResultReport(t, app, record.Id, "run_report.md")

	record, err = app.FindRecordById(coll.Id, record.Id)
	require.NoError(t, err)

	event := &core.RecordEnrichEvent{App: app}
	event.Record = record
	require.NoError(t, app.OnRecordEnrich().Trigger(event, func(e *core.RecordEnrichEvent) error {
		return e.Next()
	}))

	var artifacts map[string]any
	switch got := record.Get("artifacts").(type) {
	case map[string]any:
		artifacts = got
	case PipelineExecutionArtifacts:
		raw, err := json.Marshal(got)
		require.NoError(t, err)
		require.NoError(t, json.Unmarshal(raw, &artifacts))
	default:
		require.Failf(t, "artifacts field missing", "got type %T", record.Get("artifacts"))
	}

	results, ok := artifacts["results"].([]any)
	require.True(t, ok)
	require.NotEmpty(t, results)
	require.Contains(t, artifacts["report"], "run_report.md")
}

func TestResolvePipelineExecutionArtifacts(t *testing.T) {
	app, err := tests.NewTestApp(testDataDir)
	require.NoError(t, err)
	defer app.Cleanup()

	app.Settings().Meta.AppURL = "https://app.test"
	ensurePipelineResultReportField(t, app)
	coll, err := app.FindCollectionByNameOrId("pipeline_results")
	require.NoError(t, err)
	record := createPipelineResultRecord(t, app, coll)
	record.Set("workflow_id", "workflow-resolve")
	record.Set("run_id", "run-resolve")
	require.NoError(t, app.Save(record))

	owner, err := app.FindRecordById("organizations", record.GetString("owner"))
	require.NoError(t, err)
	artifacts := ResolvePipelineExecutionArtifacts(
		app,
		owner.GetString("canonified_name"),
		"workflow-resolve",
		"run-resolve",
	)
	require.NotNil(t, artifacts.Results)

	missing := ResolvePipelineExecutionArtifacts(app, "missing", "workflow", "run")
	require.Empty(t, missing.Results)
}

func TestComputePipelineResultsPairsMaestroTimeline(t *testing.T) {
	for _, tc := range []struct {
		name      string
		timelines []string
		want      string
	}{
		{
			name:      "with timeline",
			timelines: []string{"org-runner-dev_timeline_abc.jsonl", "org-runner-other_timeline_abc.jsonl"},
			want:      "/org-runner-dev_timeline_abc.jsonl",
		},
		{name: "without timeline"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app, err := tests.NewTestApp(testDataDir)
			require.NoError(t, err)
			defer app.Cleanup()

			app.Settings().Meta.AppURL = "https://app.test"
			coll, err := app.FindCollectionByNameOrId("pipeline_results")
			require.NoError(t, err)
			record := createPipelineResultRecord(t, app, coll)
			require.NoError(t, app.Save(record))
			setPipelineResultFiles(
				t, app, record.Id,
				[]string{"org-runner-dev_result_video_abc.mp4"},
				[]string{"org-runner-dev_screenshot_abc.png"},
				nil,
			)
			setPipelineResultFileField(t, app, record.Id, "maestro_timelines", tc.timelines)
			record, err = app.FindRecordById(coll.Id, record.Id)
			require.NoError(t, err)

			results := ComputePipelineResultsFromRecord(app, record)
			require.Len(t, results, 1)
			if tc.want == "" {
				require.Empty(t, results[0].Timeline)
				return
			}
			require.Equal(
				t,
				"https://app.test/api/files/pipeline_results/"+record.Id+tc.want,
				results[0].Timeline,
			)
		})
	}
}

func ensurePipelineResultReportField(t testing.TB, app *tests.TestApp) {
	t.Helper()

	collection, err := app.FindCollectionByNameOrId("pipeline_results")
	require.NoError(t, err)
	if collection.Fields.GetByName("report") == nil {
		collection.Fields.Add(&core.FileField{Name: "report", MaxSelect: 1})
	}
	require.NoError(t, app.Save(collection))
}

func createPipelineResultRecord(
	t testing.TB,
	app *tests.TestApp,
	coll *core.Collection,
) *core.Record {
	t.Helper()

	orgRecord, err := app.FindFirstRecordByFilter(
		"organizations",
		"name = {:name}",
		dbx.Params{"name": "userA's organization"},
	)
	require.NoError(t, err)

	pipelineColl, err := app.FindCollectionByNameOrId("pipelines")
	require.NoError(t, err)
	pipelineRecord := core.NewRecord(pipelineColl)
	pipelineRecord.Set("owner", orgRecord.Id)
	pipelineName := "pipeline-artifacts-" + testRandString()
	pipelineRecord.Set("name", pipelineName)
	pipelineRecord.Set("canonified_name", pipelineName)
	pipelineRecord.Set("description", "artifacts enrich test")
	pipelineRecord.Set("yaml", "name: t\nsteps: []")
	require.NoError(t, app.Save(pipelineRecord))

	record := core.NewRecord(coll)
	record.Set("owner", orgRecord.Id)
	record.Set("pipeline", pipelineRecord.Id)
	record.Set("workflow_id", "wf-"+testRandString())
	record.Set("run_id", "run-"+testRandString())

	return record
}

func setPipelineResultFiles(
	t testing.TB,
	app *tests.TestApp,
	recordID string,
	videoResults []string,
	screenshots []string,
	logcats []string,
) {
	t.Helper()

	setPipelineResultFileField(t, app, recordID, "video_results", videoResults)
	setPipelineResultFileField(t, app, recordID, "screenshots", screenshots)
	setPipelineResultFileField(t, app, recordID, "logcats", logcats)
}

func setPipelineResultReport(t testing.TB, app *tests.TestApp, recordID string, report string) {
	t.Helper()

	setPipelineResultFileField(t, app, recordID, "report", []string{report})
}

// setPipelineResultFileField writes file names straight into the table,
// bypassing the file upload pipeline.
func setPipelineResultFileField(
	t testing.TB,
	app *tests.TestApp,
	recordID string,
	field string,
	values []string,
) {
	t.Helper()

	_, err := app.DB().Update(
		"pipeline_results",
		dbx.Params{field: mustMarshalJSONStringArray(t, values)},
		dbx.HashExp{"id": recordID},
	).Execute()
	require.NoError(t, err)
}

func mustMarshalJSONStringArray(t testing.TB, values []string) string {
	t.Helper()

	if values == nil {
		values = []string{}
	}

	data, err := json.Marshal(values)
	require.NoError(t, err)

	return string(data)
}

func testRandString() string {
	return fmt.Sprintf("%d", time.Now().UTC().UnixNano())
}
