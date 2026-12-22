// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package activities

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/forkbombeu/credimi/pkg/fcaf/aggregate"
	"github.com/forkbombeu/credimi/pkg/fcaf/catalog"
	"github.com/forkbombeu/credimi/pkg/fcaf/engine"
	"github.com/forkbombeu/credimi/pkg/fcaf/evidence"
	"github.com/forkbombeu/credimi/pkg/fcaf/walletroles"
	"github.com/forkbombeu/credimi/pkg/internal/actionauthor"
	"github.com/forkbombeu/credimi/pkg/internal/errorcodes"
	pipelineinternal "github.com/forkbombeu/credimi/pkg/internal/pipeline"
	pipelineresults "github.com/forkbombeu/credimi/pkg/internal/pipeline_results"
	"github.com/forkbombeu/credimi/pkg/internal/pipelineexpr"
	"github.com/forkbombeu/credimi/pkg/internal/temporalclient"
	"github.com/forkbombeu/credimi/pkg/workflowengine"
	"github.com/forkbombeu/credimi/pkg/workflowengine/maestroflow"
	"github.com/forkbombeu/credimi/pkg/workflowengine/pipelinehistory"
	"github.com/pocketbase/pocketbase/core"
	"go.temporal.io/sdk/activity"
)

const (
	FCAFValidationActivityName = "Run FCAF validation"
	// DefaultFCAFValidationSuite is the suite of a validation step that names none.
	DefaultFCAFValidationSuite = "wallet_solution/relying_party"
	// fcafValidationTemplatesRoot holds one catalog per suite, at <root>/<sut>/<role>.
	fcafValidationTemplatesRoot = "config_templates/fcaf"
	// fcafValidationHeartbeatInterval keeps the validation alive under the
	// generated pipelines' 2m runtime heartbeat timeout; it runs for minutes.
	fcafValidationHeartbeatInterval = 10 * time.Second
)

// fcafValidationSuitePattern is the <sut>/<role> shape of a suite. The suite comes
// from pipeline YAML and names a catalog directory, so it may hold no other path.
var fcafValidationSuitePattern = regexp.MustCompile(`^[a-z0-9_]+/[a-z0-9_]+$`)

type FCAFValidationActivityInput struct {
	TestIDs  []string       `json:"test_ids,omitempty"         yaml:"test_ids,omitempty"`
	Suite    string         `json:"suite,omitempty"            yaml:"suite,omitempty"`
	Pipeline map[string]any `json:"pipeline_outputs,omitempty" yaml:"pipeline_outputs,omitempty"`
	Runtime  map[string]any `json:"runtime,omitempty"          yaml:"runtime,omitempty"`
}

// FCAFValidationActivityOutput is the compact report Temporal records. The full report,
// with evidence values, is stored on the pipeline result as the fcaf_report file.
type FCAFValidationActivityOutput struct {
	// Report is the public report with every evidence value removed.
	Report engine.Report `json:"report"`
	// ReportSHA256 is the sha256 of the stored fcaf_report file.
	ReportSHA256  string                  `json:"report_sha256"`
	EvidenceIndex []FCAFEvidenceReference `json:"evidence_index,omitempty"`
}

// FCAFEvidenceReference points from one pipeline_outputs leaf to the history event that
// recorded the step output it was resolved from.
type FCAFEvidenceReference struct {
	// Source is the pipeline_outputs key, e.g. "pipeline.pid.presentation.sdjwt.all-claims".
	Source string `json:"source"`
	// Path is the dotted path of the leaf inside Source, e.g. "output.pid_sdjwt".
	Path string `json:"path"`
	// Ref is the expression body, e.g. "obtain.outputs.body | optional".
	Ref string `json:"ref"`
	// StepID is the first segment of the expression's initial value.
	StepID string `json:"step_id"`
	// EventID is the history event that recorded StepID's output; 0 when none did. Steps run
	// inside a linked block are recorded at the block's completion or failure event.
	EventID int64 `json:"event_id"`
	// SHA256 is the hex sha256 of the JSON of the resolved leaf; empty when it is nil.
	SHA256 string `json:"sha256"`
}

type FCAFValidationActivity struct {
	workflowengine.BaseActivity
	app            core.App
	catalogLoader  func(root string) (*catalog.Catalog, error)
	outputKind     pipelinehistory.OutputKindFunc
	heartbeatEvery time.Duration
}

func NewFCAFValidationActivity(
	app core.App,
	outputKind pipelinehistory.OutputKindFunc,
) *FCAFValidationActivity {
	return &FCAFValidationActivity{
		BaseActivity:   workflowengine.BaseActivity{Name: FCAFValidationActivityName},
		app:            app,
		catalogLoader:  catalog.Load,
		outputKind:     outputKind,
		heartbeatEvery: fcafValidationHeartbeatInterval,
	}
}

func (a *FCAFValidationActivity) Name() string {
	return a.BaseActivity.Name
}

// Execute resolves pipeline_outputs against the step outputs recorded in the run's own
// history, runs the FCAF engine, stores the full report on the pipeline result and returns
// a compact report that references the evidence instead of copying it. It heartbeats
// until it returns.
func (a *FCAFValidationActivity) Execute(
	ctx context.Context,
	input workflowengine.ActivityInput,
) (workflowengine.ActivityResult, error) {
	defer workflowengine.StartHeartbeat(ctx, a.heartbeatEvery, "validating")()
	payload, err := workflowengine.DecodePayload[FCAFValidationActivityInput](input.Payload)
	if err != nil {
		return workflowengine.ActivityResult{}, a.NewMissingOrInvalidPayloadError(err)
	}
	testIDs := normalizeValidationTestIDs(payload)
	if len(testIDs) == 0 {
		return workflowengine.ActivityResult{}, a.NewMissingOrInvalidPayloadError(
			fmt.Errorf("test_ids is required"),
		)
	}
	if len(payload.Pipeline) == 0 {
		return workflowengine.ActivityResult{}, a.NewMissingOrInvalidPayloadError(
			fmt.Errorf("pipeline_outputs is required"),
		)
	}
	leaves := collectFCAFEvidenceLeaves(payload.Pipeline)
	dataCtx := map[string]any{}
	eventIDs := map[string]int64{}
	var run *pipelinehistory.Run
	if len(leaves) > 0 {
		var err error
		run, err = a.loadRun(ctx)
		if err != nil {
			errCode := errorcodes.Codes[errorcodes.PipelineExecutionError]
			return workflowengine.ActivityResult{}, a.NewActivityError(workflowengine.ActivityError{
				Code:    errCode.Code,
				Summary: errCode.Description,
				Message: fmt.Sprintf("load pipeline history: %v", err),
			})
		}
		dataCtx = run.DataContext()
		eventIDs = run.EventIDs
	}
	resolvedValue, err := pipelineinternal.ResolveExpressions(payload.Pipeline, dataCtx)
	if err != nil {
		errCode := errorcodes.Codes[errorcodes.PipelineInputError]
		return workflowengine.ActivityResult{}, a.NewActivityError(workflowengine.ActivityError{
			Code:    errCode.Code,
			Summary: errCode.Description,
			Message: fmt.Sprintf("resolve pipeline_outputs: %v", err),
		})
	}
	resolved, _ := resolvedValue.(map[string]any)

	suite := payload.Suite
	if suite == "" {
		suite = DefaultFCAFValidationSuite
	}
	if !fcafValidationSuitePattern.MatchString(suite) {
		return workflowengine.ActivityResult{}, a.NewMissingOrInvalidPayloadError(
			fmt.Errorf("suite %q is not a <sut>/<role> FCAF suite", suite),
		)
	}
	catalogRoot := fcafValidationCatalogRoot(suite)
	loader := a.catalogLoader
	if loader == nil {
		loader = catalog.Load
	}
	cat, err := loader(catalogRoot)
	if err != nil {
		return workflowengine.ActivityResult{}, a.NewActivityError(workflowengine.ActivityError{
			Code:    errorcodes.Codes[errorcodes.MissingOrInvalidPayload].Code,
			Summary: errorcodes.Codes[errorcodes.MissingOrInvalidPayload].Description,
			Message: err.Error(),
		})
	}
	fcafEngine, err := engine.New(nil)
	if err != nil {
		return workflowengine.ActivityResult{}, a.NewActivityError(workflowengine.ActivityError{
			Code:    errorcodes.Codes[errorcodes.PipelineExecutionError].Code,
			Summary: errorcodes.Codes[errorcodes.PipelineExecutionError].Description,
			Message: fmt.Sprintf("create fcaf engine: %v", err),
		})
	}
	roleOutcomes, err := fcafRoleOutcomes(a.app, run, suite)
	if err != nil {
		return workflowengine.ActivityResult{}, a.NewCodedError(
			errorcodes.MissingOrInvalidConfig,
			false,
			err,
		)
	}
	bundle := evidence.Bundle{PipelineOutputs: resolved, Runtime: payload.Runtime}
	report, err := fcafEngine.ExecuteCatalogWithOptions(
		ctx,
		cat,
		testIDs,
		suite,
		payload.Runtime,
		bundle,
		engine.Options{
			UnreachedEvidence: fcafUnreachedEvidence(leaves, run, roleOutcomes),
			ReadScreenshot:    a.screenshotReader(input.Config),
		},
	)
	if err != nil {
		return workflowengine.ActivityResult{}, a.NewActivityError(workflowengine.ActivityError{
			Code:    errorcodes.Codes[errorcodes.PipelineExecutionError].Code,
			Summary: errorcodes.Codes[errorcodes.PipelineExecutionError].Description,
			Message: fmt.Sprintf("execute fcaf engine: %v", err),
		})
	}
	setFCAFReportCredentialIssuer(&report, payload.Runtime)
	report.PopulateDerivedViews()
	full := report.PublicReport()

	reportSHA256, err := a.storeReport(ctx, input.Config, storedFCAFReport{
		Report:       full,
		RoleOutcomes: roleOutcomes,
	})
	if err != nil {
		return workflowengine.ActivityResult{}, fcafReportStoreError(&a.BaseActivity, err)
	}

	return workflowengine.ActivityResult{
		Output: FCAFValidationActivityOutput{
			Report:        compactFCAFReport(full),
			ReportSHA256:  reportSHA256,
			EvidenceIndex: buildFCAFEvidenceIndex(leaves, resolved, eventIDs),
		},
	}, nil
}

func (a *FCAFValidationActivity) loadRun(ctx context.Context) (*pipelinehistory.Run, error) {
	info := activity.GetInfo(ctx)
	c, err := temporalclient.GetTemporalClientWithNamespace(info.Namespace)
	if err != nil {
		return nil, err
	}
	return pipelinehistory.Load(
		ctx,
		c,
		info.WorkflowExecution.ID,
		info.WorkflowExecution.RunID,
		a.outputKind,
	)
}

// storedFCAFReport is the stored fcaf_report: the full report and how each
// action of the pipeline's wallet did in the run (nil without one).
type storedFCAFReport struct {
	engine.Report
	RoleOutcomes *actionauthor.FCAFRoleOutcomes `json:"role_outcomes,omitempty"`
}

// fcafRoleOutcomes reads how each wallet action of the run did from its
// definition and its steps' ends, naming each action's role from its saved
// fcaf_role; nil without a run. It fails when the suite's scenarios do not
// load.
func fcafRoleOutcomes(
	app core.App,
	run *pipelinehistory.Run,
	suite string,
) (*actionauthor.FCAFRoleOutcomes, error) {
	if run == nil {
		return nil, nil
	}
	paths, err := aggregate.ScenarioPaths(fcafTemplatesRoot(), suite)
	if err != nil {
		return nil, fmt.Errorf("read FCAF scenarios of %s: %w", suite, err)
	}
	scenarioFiles := make(map[string]string, len(paths))
	for _, path := range paths {
		scenarioFiles[aggregate.ScenarioPrefix(suite, path)] = filepath.Base(path)
	}
	return fcafRoleOutcomesWith(app, run, scenarioFiles), nil
}

// fcafRoleOutcomesWith is fcafRoleOutcomes with the scenario files of the
// suite.
func fcafRoleOutcomesWith(
	app core.App,
	run *pipelinehistory.Run,
	scenarioFiles map[string]string,
) *actionauthor.FCAFRoleOutcomes {
	return actionauthor.FCAFRoleOutcomesOf(
		run.Definition,
		fcafStepResults(run),
		scenarioFiles,
		actionauthor.FCAFActionRoles(app),
	)
}

// fcafStepResults is how each main step of a run ended: completed with its
// output (and the Maestro flow report of a mobile step), or failed with its
// code and flow report.
func fcafStepResults(run *pipelinehistory.Run) map[string]actionauthor.FCAFStepResult {
	results := make(map[string]actionauthor.FCAFStepResult, len(run.Outputs))
	for id, output := range run.Outputs {
		results[id] = actionauthor.FCAFStepResult{
			Completed: true,
			Output:    output,
			Flow:      maestroflow.Decode(mobileStepField(output, maestroflow.ReportKey)),
		}
	}
	for id, failure := range run.Failures {
		results[id] = actionauthor.FCAFStepResult{
			Failed: true,
			Code:   failure.Code,
			Flow:   maestroflow.Decode(failure.Details[maestroflow.ReportKey]),
		}
	}
	return results
}

// mobileStepField is the value of key in the flow a completed mobile step returned
// (its flow_output, or its mobile_flow after a post-install check); nil for
// any other output.
func mobileStepField(output any, key string) any {
	flow, _ := workflowengine.AsMap(output)["flow_output"].(map[string]any)
	if nested, ok := flow["mobile_flow"].(map[string]any); ok {
		flow = nested
	}
	return flow[key]
}

// fcafUnreachedEvidence maps every evidence binding
// ("<source>.outputs.<name>") whose pipeline_outputs value references a step
// of actionauthor.FCAFUnreachedSteps to that step's wallet step; empty
// without a run.
func fcafUnreachedEvidence(
	leaves []fcafEvidenceLeaf,
	run *pipelinehistory.Run,
	outcomes *actionauthor.FCAFRoleOutcomes,
) map[string]string {
	bindings := map[string]string{}
	if run == nil {
		return bindings
	}
	unreached := actionauthor.FCAFUnreachedSteps(run.Definition, outcomes)
	if len(unreached) == 0 {
		return bindings
	}
	for _, leaf := range leaves {
		// A binding names pipeline_outputs.<source>.output.<name>.
		if len(leaf.path) < 2 || leaf.path[0] != "output" {
			continue
		}
		name, _ := leaf.path[1].(string)
		binding := leaf.source + ".outputs." + name
		if name == "" || bindings[binding] != "" {
			continue
		}
		for _, ref := range leaf.refs {
			if step := unreached[refStepID(ref)]; step != "" {
				bindings[binding] = step
				break
			}
		}
	}
	return bindings
}

// storeReport stores the full report on the top-level run's pipeline result and returns
// the sha256 of the stored file. A child pipeline stores it on its root run, which owns the
// pipeline_results row.
func (a *FCAFValidationActivity) storeReport(
	ctx context.Context,
	config map[string]string,
	report storedFCAFReport,
) (string, error) {
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return "", fmt.Errorf("%w: %w", errFCAFReportEncode, err)
	}
	workflowID, runID := fcafResultRun(ctx, config)
	return storeFCAFReport(ctx, a.app, workflowID, runID, data)
}

// fcafResultRun is the run that owns the pipeline_results row: the root run of
// a child pipeline.
func fcafResultRun(ctx context.Context, config map[string]string) (string, string) {
	workflowID := config[workflowengine.TelemetryRootWorkflowIDKey]
	runID := config[workflowengine.TelemetryRootRunIDKey]
	if workflowID != "" && runID != "" {
		return workflowID, runID
	}
	info := activity.GetInfo(ctx)
	return info.WorkflowExecution.ID, info.WorkflowExecution.RunID
}

// screenshotReader reads the run's own stored screenshots from PocketBase. The
// evidence URL only selects one by file name: it is pipeline input, so it is
// never fetched.
func (a *FCAFValidationActivity) screenshotReader(
	config map[string]string,
) func(context.Context, string) ([]byte, error) {
	return func(ctx context.Context, url string) ([]byte, error) {
		workflowID, runID := fcafResultRun(ctx, config)
		record, err := pipelineresults.FindByWorkflowRun(a.app, workflowID, runID)
		if err != nil {
			return nil, err
		}
		name, _, _ := strings.Cut(url[strings.LastIndexByte(url, '/')+1:], "?")
		if !slices.Contains(record.GetStringSlice("maestro_screenshots"), name) &&
			!slices.Contains(record.GetStringSlice("screenshots"), name) {
			return nil, fmt.Errorf("%q is not a screenshot of this run", name)
		}
		files, err := a.app.NewFilesystem()
		if err != nil {
			return nil, err
		}
		defer files.Close()
		reader, err := files.GetReader(record.BaseFilesPath() + "/" + name)
		if err != nil {
			return nil, err
		}
		defer reader.Close()
		return io.ReadAll(reader)
	}
}

// compactFCAFReport returns report with every evidence value removed.
func compactFCAFReport(report engine.Report) engine.Report {
	if report.Evidence == nil {
		return report
	}
	compact := make(engine.EvidenceMap, len(report.Evidence))
	for name, record := range report.Evidence {
		record.Value = nil
		compact[name] = record
	}
	report.Evidence = compact
	return report
}

// fcafEvidenceLeaf is a pipeline_outputs string that contains expressions.
type fcafEvidenceLeaf struct {
	source string
	path   []any // map keys (string) and slice indexes (int) below source
	refs   []string
}

func collectFCAFEvidenceLeaves(pipelineOutputs map[string]any) []fcafEvidenceLeaf {
	var leaves []fcafEvidenceLeaf
	var walk func(source string, path []any, value any)
	walk = func(source string, path []any, value any) {
		switch typed := value.(type) {
		case string:
			if refs := pipelineexpr.ExpressionRefs(typed); len(refs) > 0 {
				leaves = append(leaves, fcafEvidenceLeaf{
					source: source,
					path:   slices.Clone(path),
					refs:   refs,
				})
			}
		case map[string]any:
			for _, key := range slices.Sorted(maps.Keys(typed)) {
				walk(source, append(path, key), typed[key])
			}
		case []any:
			for index, item := range typed {
				walk(source, append(path, index), item)
			}
		}
	}
	for _, source := range slices.Sorted(maps.Keys(pipelineOutputs)) {
		walk(source, nil, pipelineOutputs[source])
	}
	return leaves
}

func buildFCAFEvidenceIndex(
	leaves []fcafEvidenceLeaf,
	resolved map[string]any,
	eventIDs map[string]int64,
) []FCAFEvidenceReference {
	index := make([]FCAFEvidenceReference, 0, len(leaves))
	for _, leaf := range leaves {
		value := valueAtPath(resolved[leaf.source], leaf.path)
		digest := ""
		if value != nil {
			if data, err := json.Marshal(value); err == nil {
				sum := sha256.Sum256(data)
				digest = hex.EncodeToString(sum[:])
			}
		}
		for _, ref := range leaf.refs {
			stepID := refStepID(ref)
			index = append(index, FCAFEvidenceReference{
				Source:  leaf.source,
				Path:    formatLeafPath(leaf.path),
				Ref:     ref,
				StepID:  stepID,
				EventID: eventIDs[stepID],
				SHA256:  digest,
			})
		}
	}
	return index
}

func valueAtPath(value any, path []any) any {
	for _, segment := range path {
		switch key := segment.(type) {
		case string:
			m, ok := value.(map[string]any)
			if !ok {
				return nil
			}
			value = m[key]
		case int:
			items, ok := value.([]any)
			if !ok || key >= len(items) {
				return nil
			}
			value = items[key]
		}
	}
	return value
}

func formatLeafPath(path []any) string {
	var b strings.Builder
	for _, segment := range path {
		switch key := segment.(type) {
		case string:
			if b.Len() > 0 {
				b.WriteByte('.')
			}
			b.WriteString(key)
		case int:
			b.WriteString("[" + strconv.Itoa(key) + "]")
		}
	}
	return b.String()
}

// refStepID returns the first dotted segment of an expression's initial value.
func refStepID(ref string) string {
	initial, _, err := pipelineinternal.ParsePipeline(ref)
	if err != nil {
		return ""
	}
	first, _, _ := strings.Cut(initial, ".")
	first, _, _ = strings.Cut(first, "[")
	return first
}

func normalizeValidationTestIDs(payload FCAFValidationActivityInput) []string {
	ids := make([]string, 0, len(payload.TestIDs))
	seen := make(map[string]struct{}, len(payload.TestIDs))
	for _, id := range payload.TestIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	return ids
}

// fcafValidationCatalogRoot returns the suite's catalog directory.
func fcafValidationCatalogRoot(suite string) string {
	return findTemplatesPath(filepath.Join(fcafValidationTemplatesRoot, filepath.FromSlash(suite)))
}

// fcafTemplatesRoot returns the FCAF templates root, which holds the role
// contract and one catalog per suite.
func fcafTemplatesRoot() string {
	return findTemplatesPath(fcafValidationTemplatesRoot)
}

// findTemplatesPath returns relative, looked up from the working directory
// and each of its parents so tests run from a package directory find the
// repository templates.
func findTemplatesPath(relative string) string {
	if _, err := os.Stat(relative); err == nil {
		return relative
	}
	wd, err := os.Getwd()
	if err != nil {
		return relative
	}
	for dir := wd; ; dir = filepath.Dir(dir) {
		candidate := filepath.Join(dir, relative)
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
	}
	return relative
}

// setFCAFReportCredentialIssuer records on the report how the run issued its
// credentials, from the validation step's runtime: credential_issuer and, for
// a jwt-proof run only, the scenarios that kept key attestation
// (aggregate.Options.CredentialTwins).
func setFCAFReportCredentialIssuer(report *engine.Report, runtime map[string]any) {
	report.CredentialIssuer, _ = runtime[engine.RuntimeCredentialIssuer].(string)
	if report.CredentialIssuer != walletroles.CredentialIssuerJWTProof {
		return
	}
	scenarios, _ := runtime["key_attestation_scenarios"].([]any)
	for _, scenario := range scenarios {
		if name, ok := scenario.(string); ok {
			report.KeyAttestationScenarios = append(report.KeyAttestationScenarios, name)
		}
	}
}
