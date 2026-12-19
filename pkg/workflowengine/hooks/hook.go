// SPDX-FileCopyrightText: 2025 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package hooks provides functionality to manage and run Temporal workers
// for executing workflows and activities in a distributed system. It includes
// functions to start workers, register workflows and activities, and handle
// workflow execution.
package hooks

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"reflect"
	"sync"
	"time"

	"github.com/forkbombeu/credimi/pkg/internal/apis/handlers"
	"github.com/forkbombeu/credimi/pkg/internal/mobilerunner"
	"github.com/forkbombeu/credimi/pkg/internal/temporalclient"
	"github.com/forkbombeu/credimi/pkg/workflowengine"
	"github.com/forkbombeu/credimi/pkg/workflowengine/activities"
	"github.com/forkbombeu/credimi/pkg/workflowengine/authorsession"
	"github.com/forkbombeu/credimi/pkg/workflowengine/mobiledevice"
	"github.com/forkbombeu/credimi/pkg/workflowengine/pipeline"
	"github.com/forkbombeu/credimi/pkg/workflowengine/registry"
	"github.com/forkbombeu/credimi/pkg/workflowengine/workflows"
	"github.com/pocketbase/pocketbase"
	"github.com/pocketbase/pocketbase/core"
	nexuspb "go.temporal.io/api/nexus/v1"
	"go.temporal.io/api/operatorservice/v1"
	"go.temporal.io/api/serviceerror"
	"go.temporal.io/api/workflowservice/v1"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"
	"google.golang.org/protobuf/types/known/durationpb"
)

// WorkersHook sets up a hook for the PocketBase application to
// create the namespaces for already existing orgs and starts the workers
// when the server starts. It binds a function to the OnServe event, which logs
// a message indicating that workers are starting and then asynchronously starts
// all workers by calling StartAllWorkers in a separate goroutine.
//
// Parameters:
//   - app: The PocketBase application instance to which the hook is attached.
func WorkersHook(app *pocketbase.PocketBase) {
	app.OnServe().BindFunc(func(se *core.ServeEvent) error {
		if TemporalWorkersDisabled() {
			log.Printf(
				"[WorkersHook] Skipping namespaces and workers (%s is set)",
				TemporalWorkersDisabledEnv,
			)
			return se.Next()
		}

		namespaces, err := fetchNamespacesFn(app)
		if err != nil {
			log.Fatalf("Failed to fetch namespaces: %v", err)
		}

		log.Printf("[WorkersHook] Ensuring %d namespace(s) are ready...", len(namespaces))

		for _, ns := range namespaces {
			if err := ensureNamespaceReadyFn(ns); err != nil {
				log.Fatalf("[WorkersHook] Failed to connect to namespace %q: %v", ns, err)
			}
			log.Printf("[WorkersHook] Starting workers for namespace %q", ns)
			go startAllWorkersByNamespace(se.App, ns)
		}

		runnerIDs, err := runnerNamespaceIDsFn(app)
		if err != nil {
			log.Printf("[WorkersHook] Failed to list enabled runners: %v", err)
		}
		// Before serving: a heartbeat answered meanwhile would lack the
		// namespace of a runner not marked ready yet.
		prepareRunnerNamespaces(se.App, runnerIDs)

		log.Printf("[WorkersHook] All namespaces ready, workers started")
		return se.Next()
	})
	app.OnTerminate().BindFunc(func(te *core.TerminateEvent) error {
		StopAllWorkers()
		shutdownTemporalClientsFn()
		return te.Next()
	})
}

type workerConfig struct {
	TaskQueue  string
	Workflows  []workflowengine.Workflow
	Activities []workflowengine.ExecutableActivity
}

func orgWorkers(app core.App) []workerConfig {
	return []workerConfig{
		{
			TaskQueue: workflows.OpenID4VPWalletTaskQueue,
			Workflows: []workflowengine.Workflow{
				workflows.NewOpenID4VPWalletWorkflow(),
				workflows.NewOpenID4VPWalletLogsWorkflow(),
			},
			Activities: append([]workflowengine.ExecutableActivity{
				activities.NewStepCIWorkflowActivity(),
				activities.NewSendMailActivity(),
				activities.NewHTTPActivity(),
				activities.NewOpenIDNetLogsActivity(),
			}, activities.CredimiActivities(app)...),
		},
		{
			TaskQueue: workflows.OpenID4VCIIssuerTaskQueue,
			Workflows: []workflowengine.Workflow{
				workflows.NewOpenID4VCIIssuerWorkflow(),
			},
			Activities: append([]workflowengine.ExecutableActivity{
				activities.NewStepCIWorkflowActivity(),
				activities.NewHTTPActivity(),
				activities.NewOpenIDNetLogsActivity(),
			}, activities.CredimiActivities(app)...),
		},
		{
			TaskQueue: workflows.OpenID4VPVerifierTaskQueue,
			Workflows: []workflowengine.Workflow{
				workflows.NewOpenID4VPVerifierWorkflow(),
			},
			Activities: append([]workflowengine.ExecutableActivity{
				activities.NewStepCIWorkflowActivity(),
				activities.NewHTTPActivity(),
				activities.NewOpenIDNetLogsActivity(),
			}, activities.CredimiActivities(app)...),
		},
		{
			TaskQueue: workflows.EWCTaskQueue,
			Workflows: []workflowengine.Workflow{
				workflows.NewEWCWorkflow(),
				workflows.NewWebuildWorkflow(),
			},
			Activities: append([]workflowengine.ExecutableActivity{
				activities.NewStepCIWorkflowActivity(),
				activities.NewSendMailActivity(),
				activities.NewHTTPActivity(),
				activities.NewOpenIDNetLogsActivity(),
			}, activities.CredimiActivities(app)...),
		},
		{
			TaskQueue: workflows.EudiwTaskQueue,
			Workflows: []workflowengine.Workflow{
				workflows.NewEudiwWorkflow(),
			},
			Activities: append([]workflowengine.ExecutableActivity{
				activities.NewStepCIWorkflowActivity(),
				activities.NewSendMailActivity(),
				activities.NewHTTPActivity(),
				activities.NewOpenIDNetLogsActivity(),
			}, activities.CredimiActivities(app)...),
		},
		{
			TaskQueue: workflows.CredentialsTaskQueue,
			Workflows: []workflowengine.Workflow{
				workflows.NewCredentialsIssuersWorkflow(),
			},
			Activities: append([]workflowengine.ExecutableActivity{
				activities.NewCheckCredentialsIssuerActivity(),
				activities.NewJSONActivity(
					map[string]reflect.Type{
						"map": reflect.TypeOf(
							map[string]any{},
						),
					},
				),
				activities.NewSchemaValidationActivity(),
				activities.NewHTTPActivity(),
				activities.NewOpenIDNetLogsActivity(),
			}, activities.CredimiActivities(app)...),
		},
		{
			TaskQueue: workflows.WalletTaskQueue,
			Workflows: []workflowengine.Workflow{
				workflows.NewWalletWorkflow(),
			},
			Activities: []workflowengine.ExecutableActivity{
				activities.NewParseWalletURLActivity(),
				activities.NewDockerActivity(),
				activities.NewJSONActivity(
					map[string]reflect.Type{
						"map": reflect.TypeOf(
							map[string]any{},
						),
					},
				),
				activities.NewHTTPActivity(),
				activities.NewOpenIDNetLogsActivity(),
			},
		},
		{
			TaskQueue: workflows.CustomCheckTaskQueue,
			Workflows: []workflowengine.Workflow{
				workflows.NewCustomCheckWorkflow(),
			},
			Activities: append([]workflowengine.ExecutableActivity{
				activities.NewStepCIWorkflowActivity(),
			}, activities.CredimiActivities(app)...),
		},
		{
			TaskQueue: workflows.FidesCredentialIssuersTaskQueue,
			Workflows: []workflowengine.Workflow{
				workflows.NewFidesCredentialIssuersWorkflow(),
			},
			Activities: append([]workflowengine.ExecutableActivity{
				activities.NewHTTPActivity(),
				activities.NewOpenIDNetLogsActivity(),
				activities.NewParseFidesCredentialIssuersActivity(),
				activities.NewCheckCredentialsIssuerActivity(),
				activities.NewJSONActivity(
					map[string]reflect.Type{
						"map": reflect.TypeOf(
							map[string]any{},
						),
					},
				),
				activities.NewSchemaValidationActivity(),
			}, activities.CredimiActivities(app)...),
		},
	}
}

func defaultWorkers(app core.App) []workerConfig {
	return []workerConfig{
		{
			TaskQueue: workflows.CustomCheckTaskQueue,
			Workflows: []workflowengine.Workflow{
				workflows.NewCustomCheckWorkflow(),
			},
			Activities: append([]workflowengine.ExecutableActivity{
				activities.NewStepCIWorkflowActivity(),
			}, activities.CredimiActivities(app)...),
		},
		{
			TaskQueue: workflows.ConformanceCheckTaskQueue,
			Workflows: []workflowengine.Workflow{
				workflows.NewStartCheckWorkflow(),
				workflows.NewEWCStatusWorkflow(),
				workflows.NewWebuildStatusWorkflow(),
			},
			Activities: append([]workflowengine.ExecutableActivity{
				activities.NewStepCIWorkflowActivity(),
				activities.NewHTTPActivity(),
				activities.NewOpenIDNetLogsActivity(),
			}, activities.CredimiActivities(app)...),
		},
		{
			TaskQueue: workflows.MobileDeviceSemaphoreTaskQueue,
			Workflows: []workflowengine.Workflow{
				workflows.NewMobileDeviceSemaphoreWorkflow(),
				workflows.NewGitHubPRCommentWorkflow(),
			},
			Activities: []workflowengine.ExecutableActivity{
				activities.NewStartQueuedPipelineActivity(app),
				activities.NewCheckWorkflowClosedActivity(),
				activities.NewSignalWorkflowActivity(),
				activities.NewCancelWorkflowActivity(),
				activities.NewCleanupMobileDeviceSemaphoreResourcesActivity(app),
				activities.NewQueryMobileDeviceSemaphoreRunStatusActivity(),
				activities.NewUpdateGitHubPRCommentActivity(),
				activities.NewPatchGitHubPRCommentActivity(),
				activities.NewNotifyPipelineStartFailureActivity(app),
			},
		},
		{
			TaskQueue: workflows.AggregateScoreboardTaskQueue,
			Workflows: []workflowengine.Workflow{
				workflows.NewAggregateScoreboardWorkflow(),
			},
			Activities: []workflowengine.ExecutableActivity{
				handlers.NewListScoreboardNamespacesActivity(app),
				handlers.NewGetNamespaceScoreboardActivity(app),
				handlers.NewGetScoreboardExecutionDetailsActivity(),
				handlers.NewSaveScoreboardResultsActivity(app),
			},
		},
		{
			TaskQueue: workflows.PipelineRetentionTaskQueue,
			Workflows: []workflowengine.Workflow{
				workflows.NewPipelineRetentionWorkflow(),
			},
			Activities: activities.CredimiActivities(app),
		},
	}
}

var (
	getTemporalClient                        = temporalclient.GetTemporalClientWithNamespace
	newNamespaceClientFn                     = temporalclient.NewNamespaceClient
	newWorkerFn                              = worker.New
	sleepFn                                  = time.Sleep
	sleepWithContextFn                       = sleepWithContext
	nowFn                                    = time.Now
	startWorkerFn                            = startWorker
	startPipelineWorkerFn                    = startPipelineWorker
	startRunnerNamespaceWorkerFn appWorkerFn = startRunnerNamespaceWorker
	ensureRunnerNexusEndpointFn              = ensureRunnerNexusEndpoint
	fetchNamespacesFn                        = FetchNamespaces
	runnerNamespaceIDsFn                     = RunnerNamespaceIDs
	ensureRunnerNamespace                    = EnsureRunnerNamespace
	ensureNamespaceReadyFn                   = EnsureNamespaceReady
	addSearchAttributesFn                    = addSearchAttributes
	startAllWorkersByNamespace               = StartAllWorkersByNamespace
	shutdownTemporalClientsFn                = temporalclient.ShutdownClients
)

// runnerNamespacePrepareTimeout bounds how long startup waits for one runner
// namespace, as EnsureNamespaceReady bounds its own retries.
var runnerNamespacePrepareTimeout = 90 * time.Second

const (
	// mobileAutomationRegistryKey is the registry entry of mobile steps,
	// which organization-namespace pipeline workers do not register.
	mobileAutomationRegistryKey = "mobile-automation"
	// runnerNamespacePrepareConcurrency bounds the runner namespaces
	// prepared at once at startup.
	runnerNamespacePrepareConcurrency = 8
	workerStartInitialBackoff         = time.Second
	workerStartMaxBackoff             = 30 * time.Second
	// workerStopTimeout lets in-flight activities finish when a worker stops.
	workerStopTimeout = 20 * time.Second
	// workerStopWait bounds how long a stop waits for a namespace's workers.
	workerStopWait = 30 * time.Second
)

func startWorker(ctx context.Context, c client.Client, config workerConfig, wg *sync.WaitGroup) {
	defer wg.Done()
	runWorkerWithRetry(ctx, config.TaskQueue, func() worker.Worker {
		w := newWorkerFn(c, config.TaskQueue, worker.Options{WorkerStopTimeout: workerStopTimeout})

		for _, wf := range config.Workflows {
			w.RegisterWorkflowWithOptions(wf.Workflow, workflow.RegisterOptions{Name: wf.Name()})
		}

		for _, act := range config.Activities {
			w.RegisterActivityWithOptions(act.Execute, activity.RegisterOptions{Name: act.Name()})
		}

		return w
	})
}

// appWorkerFn starts one worker of a namespace's worker set with the
// namespace's client; it calls wg.Done when the worker stops.
type appWorkerFn func(ctx context.Context, app core.App, c client.Client, wg *sync.WaitGroup)

// runnerNamespaceActivityNames are the only activities registered in a runner
// namespace: the ones the device workflows and the action author session
// schedule on PipelineTaskQueue. Each of them either checks that its device
// or runner belongs to the namespace, or accepts only the action author
// session's own workflows as callers.
var runnerNamespaceActivityNames = []string{
	activities.GetMobileDeviceActivityName,
	activities.MobileRunnerHTTPActivityName,
	activities.ReportMobileDeviceSemaphoreDoneActivityName,
	activities.ResolveActionAuthorBuildActivityName,
	activities.SaveAuthoredWalletActionActivityName,
	activities.GenerateActionAuthorParametersActivityName,
	activities.CheckActionAuthorProtocolOutcomeActivityName,
	activities.ListActionAuthorWalletActionsActivityName,
	activities.CheckActionAuthorPlanActivityName,
	activities.CheckActionAuthorCodeActivityName,
	activities.ReadActionAuthorPipelineRunActivityName,
	activities.ResolveActionAuthorReferenceActivityName,
	activities.ListActionAuthorFCAFRolesActivityName,
	activities.DescribeActionAuthorFCAFRoleActivityName,
	activities.CheckActionAuthorFCAFEvidenceActivityName,
	activities.CheckActionAuthorFCAFProfileActivityName,
	activities.ReadActionAuthorCaptureSessionActivityName,
	activities.NotifyActionAuthorCampaignActivityName,
	activities.RecordActionAuthorFCAFNoteActivityName,
}

// runnerNamespaceActivities returns the activities named in
// runnerNamespaceActivityNames.
func runnerNamespaceActivities(app core.App) []workflowengine.ExecutableActivity {
	return []workflowengine.ExecutableActivity{
		activities.NewGetMobileDeviceActivity(app),
		activities.NewMobileRunnerHTTPActivity(app),
		activities.NewReportMobileDeviceSemaphoreDoneActivity(app),
		activities.NewResolveActionAuthorBuildActivity(app),
		activities.NewSaveAuthoredWalletActionActivity(app),
		activities.NewGenerateActionAuthorParametersActivity(app),
		activities.NewCheckActionAuthorProtocolOutcomeActivity(app),
		activities.NewListActionAuthorWalletActionsActivity(app),
		activities.NewCheckActionAuthorPlanActivity(app),
		activities.NewCheckActionAuthorCodeActivity(app),
		activities.NewReadActionAuthorPipelineRunActivity(app),
		activities.NewResolveActionAuthorReferenceActivity(app),
		activities.NewListActionAuthorFCAFRolesActivity(app),
		activities.NewDescribeActionAuthorFCAFRoleActivity(app),
		activities.NewCheckActionAuthorFCAFEvidenceActivity(app),
		activities.NewCheckActionAuthorFCAFProfileActivity(app),
		activities.NewReadActionAuthorCaptureSessionActivity(app),
		activities.NewNotifyActionAuthorCampaignActivity(app),
		activities.NewRecordActionAuthorFCAFNoteActivity(app),
	}
}

// registerRunnerNamespaceWorker registers on w everything a runner namespace
// serves, and nothing else.
func registerRunnerNamespaceWorker(w worker.Registry, app core.App) {
	w.RegisterWorkflowWithOptions(
		pipeline.PrepareDeviceWorkflow,
		workflow.RegisterOptions{Name: mobiledevice.PrepareWorkflowName},
	)
	w.RegisterWorkflowWithOptions(
		pipeline.CleanUpDeviceWorkflow,
		workflow.RegisterOptions{Name: mobiledevice.CleanUpWorkflowName},
	)
	for _, wf := range []workflowengine.Workflow{
		workflows.NewMobileAutomationWorkflow(),
		authorsession.New(),
	} {
		w.RegisterWorkflowWithOptions(wf.Workflow, workflow.RegisterOptions{Name: wf.Name()})
	}
	w.RegisterNexusService(pipeline.NewMobileDeviceService(app))
	for _, act := range runnerNamespaceActivities(app) {
		w.RegisterActivityWithOptions(act.Execute, activity.RegisterOptions{Name: act.Name()})
	}
}

// startRunnerNamespaceWorker runs the only worker of a runner namespace.
func startRunnerNamespaceWorker(
	ctx context.Context,
	app core.App,
	c client.Client,
	wg *sync.WaitGroup,
) {
	defer wg.Done()
	runWorkerWithRetry(ctx, pipeline.PipelineTaskQueue, func() worker.Worker {
		w := newWorkerFn(
			c,
			pipeline.PipelineTaskQueue,
			worker.Options{WorkerStopTimeout: workerStopTimeout},
		)
		registerRunnerNamespaceWorker(w, app)
		return w
	})
}

func startPipelineWorker(ctx context.Context, app core.App, c client.Client, wg *sync.WaitGroup) {
	defer wg.Done()
	runWorkerWithRetry(ctx, pipeline.PipelineTaskQueue, func() worker.Worker {
		w := newWorkerFn(
			c,
			pipeline.PipelineTaskQueue,
			worker.Options{WorkerStopTimeout: workerStopTimeout},
		)

		pipelineWf := pipeline.NewPipelineWorkflow()
		w.RegisterWorkflowWithOptions(
			pipelineWf.Workflow,
			workflow.RegisterOptions{Name: pipelineWf.Name()},
		)
		authorSessionWf := authorsession.New()
		w.RegisterWorkflowWithOptions(
			authorSessionWf.Workflow,
			workflow.RegisterOptions{Name: authorSessionWf.Name()},
		)
		linkedStepsWf := pipeline.NewLinkedStepsWorkflow()
		w.RegisterWorkflowWithOptions(
			linkedStepsWf.Workflow,
			workflow.RegisterOptions{Name: linkedStepsWf.Name()},
		)
		debugAct := pipeline.NewDebugActivity()
		w.RegisterActivityWithOptions(
			debugAct.Execute,
			activity.RegisterOptions{Name: debugAct.Name()},
		)
		conformanceTemplateAct := pipeline.NewConformanceTemplateActivity()
		w.RegisterActivityWithOptions(
			conformanceTemplateAct.Execute,
			activity.RegisterOptions{Name: conformanceTemplateAct.Name()},
		)
		githubPRCommentAct := activities.NewUpdateGitHubPRCommentActivity()
		w.RegisterActivityWithOptions(
			githubPRCommentAct.Execute,
			activity.RegisterOptions{Name: githubPRCommentAct.Name()},
		)

		for key, step := range registry.Registry {
			// Mobile steps run in runner namespaces only, whose worker
			// registers their workflow (registerRunnerNamespaceWorker).
			if key == mobileAutomationRegistryKey {
				continue
			}
			switch step.Kind {
			case registry.TaskActivity:
				act := step.NewFunc(app).(workflowengine.ExecutableActivity)
				w.RegisterActivityWithOptions(
					act.Execute,
					activity.RegisterOptions{Name: act.Name()},
				)
			case registry.TaskWorkflow:
				wf := step.NewFunc(app).(workflowengine.Workflow)
				w.RegisterWorkflowWithOptions(
					wf.Workflow,
					workflow.RegisterOptions{Name: wf.Name()},
				)
			}
		}

		for _, step := range registry.PipelineInternalRegistry {
			switch step.Kind {
			case registry.TaskActivity:
				act := step.NewFunc(app).(workflowengine.ExecutableActivity)
				w.RegisterActivityWithOptions(
					act.Execute,
					activity.RegisterOptions{Name: act.Name()},
				)
			case registry.TaskWorkflow:
				wf := step.NewFunc(app).(workflowengine.Workflow)
				w.RegisterWorkflowWithOptions(
					wf.Workflow,
					workflow.RegisterOptions{Name: wf.Name()},
				)
			}
		}

		for _, act := range activities.CredimiActivities(app) {
			w.RegisterActivityWithOptions(act.Execute, activity.RegisterOptions{Name: act.Name()})
		}

		return w
	})
}

func runWorkerWithRetry(ctx context.Context, taskQueue string, build func() worker.Worker) {
	backoff := workerStartInitialBackoff

	for {
		if ctx.Err() != nil {
			return
		}

		w := build()
		attemptCtx, cancelAttempt := context.WithCancel(ctx)
		shutdownCh := make(chan interface{})
		go func() {
			<-attemptCtx.Done()
			close(shutdownCh)
		}()

		err := w.Run(shutdownCh)
		cancelAttempt()

		if err == nil || ctx.Err() != nil {
			return
		}
		if !shouldRetryWorkerStartError(err) {
			log.Printf("Worker for %s stopped with non-retryable error: %v", taskQueue, err)
			return
		}

		log.Printf(
			"Worker for %s stopped with retryable error: %v (retrying in %s)",
			taskQueue,
			err,
			backoff,
		)
		if !sleepWithContextFn(ctx, backoff) {
			return
		}
		backoff = growBackoff(backoff, workerStartMaxBackoff)
	}
}

func shouldRetryWorkerStartError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) {
		return false
	}

	var namespaceNotFound *serviceerror.NamespaceNotFound
	var invalidArgument *serviceerror.InvalidArgument
	var permissionDenied *serviceerror.PermissionDenied
	var unimplemented *serviceerror.Unimplemented
	if errors.As(err, &namespaceNotFound) ||
		errors.As(err, &invalidArgument) ||
		errors.As(err, &permissionDenied) ||
		errors.As(err, &unimplemented) {
		return false
	}

	return true
}

func sleepWithContext(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func growBackoff(current, maxDuration time.Duration) time.Duration {
	next := current * 2
	if next > maxDuration {
		return maxDuration
	}
	return next
}

// namespaceWorkers is the running worker set of one namespace: cancel stops
// it and done closes once every worker of the set has returned.
type namespaceWorkers struct {
	cancel context.CancelFunc
	done   chan struct{}
}

var workerSets sync.Map // map[string]*namespaceWorkers

func StartAllWorkersByNamespace(app core.App, namespace string) {
	if TemporalWorkersDisabled() {
		log.Printf(
			"Skipping workers for namespace %s (%s is set)",
			namespace,
			TemporalWorkersDisabledEnv,
		)
		return
	}

	workers := orgWorkers(app)
	if namespace == "default" {
		workers = defaultWorkers(app)
	}
	if err := startNamespaceWorkerSet(app, namespace, workers, startPipelineWorkerFn); err != nil {
		log.Print(err)
	}
}

// startNamespaceWorkerSet replaces the namespace's worker set with workers
// plus appWorkers, each started with the namespace's client.
func startNamespaceWorkerSet(
	app core.App,
	namespace string,
	workers []workerConfig,
	appWorkers ...appWorkerFn,
) error {
	if _, ok := workerSets.Load(namespace); ok {
		StopAllWorkersByNamespace(namespace)
	}

	ctx, cancel := context.WithCancel(context.Background())

	c, err := getTemporalClient(namespace)
	if err != nil {
		cancel()
		return fmt.Errorf("failed to connect to Temporal for namespace %s: %w", namespace, err)
	}

	set := &namespaceWorkers{cancel: cancel, done: make(chan struct{})}
	workerSets.Store(namespace, set)

	var wg sync.WaitGroup

	for _, config := range workers {
		wg.Add(1)
		go startWorkerFn(ctx, c, config, &wg)
	}

	for _, start := range appWorkers {
		wg.Add(1)
		go start(ctx, app, c, &wg)
	}

	go func() {
		wg.Wait()
		close(set.done)
		log.Printf("Workers for namespace %s stopped", namespace)
	}()
	return nil
}

// RunnerNamespaceIDs lists the record IDs of the runners that are not
// disabled.
func RunnerNamespaceIDs(app core.App) ([]string, error) {
	runners, err := app.FindRecordsByFilter(
		"mobile_runners",
		"disabled = false",
		"",
		0,
		0,
	)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(runners))
	for _, r := range runners {
		ids = append(ids, r.Id)
	}
	return ids, nil
}

// prepareRunnerNamespaces prepares the namespaces of runnerIDs,
// runnerNamespacePrepareConcurrency at a time, waiting at most
// runnerNamespacePrepareTimeout for each. A preparation still running then goes
// on in the background; a failed one is logged and retried on the runner's
// next update.
func prepareRunnerNamespaces(app core.App, runnerIDs []string) {
	ensure, timeout := ensureRunnerNamespace, runnerNamespacePrepareTimeout
	slots := make(chan struct{}, runnerNamespacePrepareConcurrency)
	var wg sync.WaitGroup
	for _, runnerID := range runnerIDs {
		slots <- struct{}{}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			done := make(chan struct{})
			go func() {
				defer close(done)
				ensure(app, runnerID)
			}()
			timer := time.NewTimer(timeout)
			defer timer.Stop()
			select {
			case <-done:
			case <-timer.C:
				log.Printf(
					"[WorkersHook] runner namespace %s still preparing after %s, continuing in background",
					mobilerunner.RunnerNamespace(runnerID),
					timeout,
				)
			}
		}()
	}
	wg.Wait()
}

// runnerLocks serializes the preparation and the stop of each runner's
// namespace, so an enable and a disable of the same runner can't
// interleave. The entry of a runner found deleted is removed while held.
var runnerLocks sync.Map // runner record ID -> *sync.Mutex

// ensuringRunnerNamespaces holds the IDs of the runners whose namespace
// preparation is queued or running, so repeated triggers (every
// heartbeat saves the runner) don't pile up behind a slow or failing one.
var ensuringRunnerNamespaces sync.Map // runner record ID -> struct{}

// lockRunner locks the runner's namespace and returns the held
// mutex. A mutex removed from runnerLocks while waiting for it is
// dropped for the current one.
func lockRunner(runnerID string) *sync.Mutex {
	for {
		value, _ := runnerLocks.LoadOrStore(runnerID, &sync.Mutex{})
		mu := value.(*sync.Mutex)
		mu.Lock()
		if current, ok := runnerLocks.Load(runnerID); ok && current == mu {
			return mu
		}
		mu.Unlock()
	}
}

// namespaceEnabledRunner reads the runner with record ID runnerID and reports
// whether it is not disabled (mobilerunner.NamespaceEnabled). A runner that
// can't be read counts as off; one that no longer exists also gets its entry
// in runnerLocks, whose mutex mu the caller holds, removed.
func namespaceEnabledRunner(app core.App, runnerID string, mu *sync.Mutex) (*core.Record, bool) {
	runner, err := app.FindRecordById("mobile_runners", runnerID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			runnerLocks.CompareAndDelete(runnerID, mu)
		} else {
			log.Printf("[WorkersHook] failed to read runner %s: %v", runnerID, err)
		}
		return nil, false
	}
	return runner, mobilerunner.NamespaceEnabled(runner)
}

// StartRunnerNamespaceWorkers starts the worker set of a runner namespace:
// one worker on PipelineTaskQueue that hosts the workflows of the runner's
// devices (Prepare a mobile device, Clean up a mobile device, the mobile
// automation step workflow and the action author session), the
// mobiledevice Nexus service the pipeline calls them through, and the
// activities those workflows schedule on PipelineTaskQueue.
func StartRunnerNamespaceWorkers(app core.App, namespace string) error {
	return startNamespaceWorkerSet(app, namespace, nil, startRunnerNamespaceWorkerFn)
}

// EnsureRunnerNamespace prepares the namespace of the runner with record ID
// runnerID while it is not disabled: registers it with Credimi's search
// attributes and starts its workers, then, if the stored runner is still not
// disabled, marks it served by this process and ready on the record
// (mobilerunner.MarkRunnerNamespaceReady); otherwise it stops the workers
// again. A namespace already served only gets its record flag restored. Calls
// for one runner run one at a time, with StopRunnerNamespaceWorkers; a call
// while another for the same runner is queued or running returns at once.
func EnsureRunnerNamespace(app core.App, runnerID string) {
	if TemporalWorkersDisabled() {
		return
	}
	if _, ensuring := ensuringRunnerNamespaces.LoadOrStore(runnerID, struct{}{}); ensuring {
		return
	}
	defer ensuringRunnerNamespaces.Delete(runnerID)
	mu := lockRunner(runnerID)
	defer mu.Unlock()

	runner, enabled := namespaceEnabledRunner(app, runnerID, mu)
	if !enabled {
		return
	}
	if mobilerunner.RunnerNamespaceServed(runnerID) {
		// A save of a runner read before the namespace was marked ready
		// writes the flag back to false.
		if !runner.GetBool(mobilerunner.RunnerNamespaceReadyField) {
			if err := mobilerunner.MarkRunnerNamespaceReady(app, runnerID); err != nil {
				log.Printf("[WorkersHook] %v", err)
			}
		}
		return
	}

	namespace := mobilerunner.RunnerNamespace(runnerID)
	if err := ensureNamespaceReadyFn(namespace); err != nil {
		log.Printf("[WorkersHook] runner namespace %s not ready: %v", namespace, err)
		return
	}
	if err := ensureRunnerNexusEndpointFn(namespace); err != nil {
		log.Printf("[WorkersHook] runner namespace %s not ready: %v", namespace, err)
		return
	}
	if err := StartRunnerNamespaceWorkers(app, namespace); err != nil {
		log.Printf("[WorkersHook] runner namespace %s not ready: %v", namespace, err)
		return
	}
	if _, enabled := namespaceEnabledRunner(app, runnerID, mu); !enabled {
		log.Printf(
			"[WorkersHook] runner namespace %s turned off while preparing it",
			namespace,
		)
		StopAllWorkersByNamespace(namespace)
		return
	}
	mobilerunner.SetRunnerNamespaceServed(runnerID, true)
	if err := mobilerunner.MarkRunnerNamespaceReady(app, runnerID); err != nil {
		log.Printf("[WorkersHook] %v", err)
	}
}

// StopRunnerNamespaceWorkers stops the workers of the namespace of the runner
// with record ID runnerID unless the stored runner is enabled again. The
// record update that disabled the runner already cleared its readiness. The
// namespace stays in Temporal; its histories expire by retention. Calls for
// one runner run one at a time, with EnsureRunnerNamespace, and are never
// skipped.
func StopRunnerNamespaceWorkers(app core.App, runnerID string) {
	mu := lockRunner(runnerID)
	defer mu.Unlock()

	if _, enabled := namespaceEnabledRunner(app, runnerID, mu); enabled {
		return
	}
	mobilerunner.SetRunnerNamespaceServed(runnerID, false)
	StopAllWorkersByNamespace(mobilerunner.RunnerNamespace(runnerID))
}

// StopAllWorkersByNamespace cancels the namespace's workers and waits up to
// workerStopWait for them to drain.
func StopAllWorkersByNamespace(namespace string) {
	value, ok := workerSets.LoadAndDelete(namespace)
	if !ok {
		return
	}
	set := value.(*namespaceWorkers)
	set.cancel()

	timer := time.NewTimer(workerStopWait)
	defer timer.Stop()
	select {
	case <-set.done:
		log.Printf("Stopped workers for namespace %s", namespace)
	case <-timer.C:
		log.Printf(
			"Timed out after %s waiting for workers of namespace %s to stop",
			workerStopWait,
			namespace,
		)
	}
}

// StopAllWorkers stops the workers of every namespace concurrently and waits
// for them to drain.
func StopAllWorkers() {
	var wg sync.WaitGroup
	workerSets.Range(func(key, _ any) bool {
		namespace := key.(string)
		wg.Add(1)
		go func() {
			defer wg.Done()
			StopAllWorkersByNamespace(namespace)
		}()
		return true
	})
	wg.Wait()
}

func FetchNamespaces(app core.App) ([]string, error) {
	collection, err := app.FindCollectionByNameOrId("organizations")
	if err != nil {
		return nil, err
	}

	records, err := app.FindRecordsByFilter(collection, "", "-created", 0, 0)
	if err != nil {
		return nil, err
	}

	namespaces := make([]string, 0, len(records)+1)
	namespaces = append(namespaces, "default")
	for _, r := range records {
		namespaces = append(namespaces, r.GetString("canonified_name"))
	}
	return namespaces, nil
}

const namespaceRetention = 365 * 24 * time.Hour

// EnsureNamespaceReady registers the namespace when missing, waits until Temporal
// describes it and registers Credimi's custom search attributes on it. It retries
// with backoff for up to 90 seconds.
func EnsureNamespaceReady(namespace string) error {
	log.Printf("[WorkersHook] Ensuring Temporal namespace %q", namespace)

	deadline := nowFn().Add(90 * time.Second)
	attempt := 0

	nc, err := newNamespaceClientFn()
	if err != nil {
		return err
	}
	defer nc.Close()

	for {
		attempt++
		start := time.Now()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		_, err = nc.Describe(ctx, namespace)
		cancel()

		if err == nil {
			saCtx, saCancel := context.WithTimeout(context.Background(), 10*time.Second)
			err = addSearchAttributesFn(saCtx, namespace)
			saCancel()
			if err == nil {
				log.Printf(
					"[WorkersHook] Namespace %q ready after %d attempt(s) in %v",
					namespace,
					attempt,
					time.Since(start),
				)
				return nil
			}
			err = fmt.Errorf("add search attributes: %w", err)
		} else {
			var notFound *serviceerror.NamespaceNotFound
			if errors.As(err, &notFound) {
				regCtx, regCancel := context.WithTimeout(context.Background(), 10*time.Second)
				err = nc.Register(regCtx, &workflowservice.RegisterNamespaceRequest{
					Namespace:                        namespace,
					WorkflowExecutionRetentionPeriod: durationpb.New(namespaceRetention),
				})
				regCancel()
				if err == nil {
					log.Printf("[WorkersHook] Created namespace %s", namespace)
					continue
				}
				log.Printf("[WorkersHook] Unable to create namespace %s: %v", namespace, err)
			}
		}

		log.Printf(
			"[WorkersHook] Attempt %d failed in %v: namespace=%s err=%v",
			attempt,
			time.Since(start),
			namespace,
			err,
		)

		if nowFn().After(deadline) {
			return err
		}

		backoff := time.Duration(attempt) * time.Second
		if backoff > 5*time.Second {
			backoff = 5 * time.Second
		}
		log.Printf("[WorkersHook] Sleeping %v before retry...", backoff)
		sleepFn(backoff)
	}
}

func addSearchAttributes(ctx context.Context, namespace string) error {
	c, err := getTemporalClient(namespace)
	if err != nil {
		return err
	}
	_, err = c.OperatorService().
		AddSearchAttributes(ctx, &operatorservice.AddSearchAttributesRequest{
			Namespace:        namespace,
			SearchAttributes: workflowengine.CustomSearchAttributeTypes(),
		})
	return err
}

// findNexusEndpoint returns the Nexus endpoint named name, or nil.
func findNexusEndpoint(
	ctx context.Context,
	operator operatorservice.OperatorServiceClient,
	name string,
) (*nexuspb.Endpoint, error) {
	resp, err := operator.ListNexusEndpoints(ctx, &operatorservice.ListNexusEndpointsRequest{
		Name: name,
	})
	if err != nil {
		return nil, fmt.Errorf("list Nexus endpoint %s: %w", name, err)
	}
	for _, endpoint := range resp.GetEndpoints() {
		if endpoint.GetSpec().GetName() == name {
			return endpoint, nil
		}
	}
	return nil, nil
}

// runnerNexusEndpointSpec is the Nexus endpoint of a runner namespace: named
// after the namespace, it targets the namespace's PipelineTaskQueue.
func runnerNexusEndpointSpec(namespace string) *nexuspb.EndpointSpec {
	return &nexuspb.EndpointSpec{
		Name: namespace,
		Target: &nexuspb.EndpointTarget{
			Variant: &nexuspb.EndpointTarget_Worker_{
				Worker: &nexuspb.EndpointTarget_Worker{
					Namespace: namespace,
					TaskQueue: pipeline.PipelineTaskQueue,
				},
			},
		},
	}
}

// ensureRunnerNexusEndpoint creates the Nexus endpoint of the runner
// namespace, or points an existing one with another target back at it.
func ensureRunnerNexusEndpoint(namespace string) error {
	c, err := getTemporalClient(namespace)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	operator := c.OperatorService()
	spec := runnerNexusEndpointSpec(namespace)
	existing, err := findNexusEndpoint(ctx, operator, namespace)
	if err != nil {
		return err
	}
	if existing == nil {
		if _, err := operator.CreateNexusEndpoint(ctx, &operatorservice.CreateNexusEndpointRequest{
			Spec: spec,
		}); err != nil {
			return fmt.Errorf("create Nexus endpoint %s: %w", namespace, err)
		}
		return nil
	}
	worker := existing.GetSpec().GetTarget().GetWorker()
	if worker.GetNamespace() == namespace && worker.GetTaskQueue() == pipeline.PipelineTaskQueue {
		return nil
	}
	if _, err := operator.UpdateNexusEndpoint(ctx, &operatorservice.UpdateNexusEndpointRequest{
		Id:      existing.GetId(),
		Version: existing.GetVersion(),
		Spec:    spec,
	}); err != nil {
		return fmt.Errorf("update Nexus endpoint %s: %w", namespace, err)
	}
	return nil
}

// DeleteRunnerNexusEndpoint deletes the Nexus endpoint of the runner with
// record ID runnerID. An endpoint that does not exist is not an error.
func DeleteRunnerNexusEndpoint(runnerID string) error {
	namespace := mobilerunner.RunnerNamespace(runnerID)
	c, err := getTemporalClient(namespace)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	operator := c.OperatorService()
	existing, err := findNexusEndpoint(ctx, operator, namespace)
	if err != nil || existing == nil {
		return err
	}
	_, err = operator.DeleteNexusEndpoint(ctx, &operatorservice.DeleteNexusEndpointRequest{
		Id:      existing.GetId(),
		Version: existing.GetVersion(),
	})
	var notFound *serviceerror.NotFound
	if err != nil && !errors.As(err, &notFound) {
		return fmt.Errorf("delete Nexus endpoint %s: %w", namespace, err)
	}
	return nil
}
