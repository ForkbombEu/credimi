// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package authorsession

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/forkbombeu/credimi/pkg/internal/actionauthor"
	"github.com/forkbombeu/credimi/pkg/workflowengine"
	"github.com/forkbombeu/credimi/pkg/workflowengine/activities"
	"github.com/forkbombeu/credimi/pkg/workflowengine/pipeline"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/workflow"
)

const (
	testDeviceID = "tenant/runner-1/device-1"
	testRunnerID = "tenant/runner-1"
	testVersion  = "tenant/wallet/v1"
	testPackage  = "eu.wallet"
	testWorkflow = "ActionAuthorSession-ticket-1"
)

// activityCall is one recorded activity execution.
type activityCall struct {
	name      string
	taskQueue string
	payload   any
}

// sessionHarness fakes the Credimi, runner and agent activities a session
// uses and records them in call order.
type sessionHarness struct {
	t   *testing.T
	env *testsuite.TestWorkflowEnvironment

	mu    sync.Mutex
	calls []activityCall

	deviceType    string
	installerPath string
	installErr    error
	// storeBuild resolves the selection as a wallet installed from the store.
	storeBuild bool

	releaseErr error

	childErr    error
	childBlocks bool
	childSilent bool
	childRuns   time.Duration
	// childReleases signals ReleaseDeviceSignal after ready, before running.
	childReleases bool
	// childEndCalls snapshots the recorded activity names when the child ends.
	childEndCalls  []string
	childRan       bool
	childTaskQueue string
	childTimeout   time.Duration
	childConfig    map[string]any
	childContext   *AuthoringContext

	logs warnLog
}

// warnLog records the warnings the session logs.
type warnLog struct {
	mu       sync.Mutex
	warnings []string
}

func (l *warnLog) Debug(string, ...any) {}
func (l *warnLog) Info(string, ...any)  {}
func (l *warnLog) Error(string, ...any) {}

func (l *warnLog) Warn(msg string, keyvals ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.warnings = append(l.warnings, fmt.Sprint(append([]any{msg}, keyvals...)...))
}

func newSessionHarness(t *testing.T, deviceType string) *sessionHarness {
	t.Helper()
	h := &sessionHarness{
		t:             t,
		deviceType:    deviceType,
		installerPath: "/runner/wallet.apk",
	}
	suite := &testsuite.WorkflowTestSuite{}
	suite.SetLogger(&h.logs)
	h.env = suite.NewTestWorkflowEnvironment()
	if deviceType == deviceTypeIOSSimulator {
		h.installerPath = "/runner/wallet.app"
	}
	h.env.SetStartWorkflowOptions(client.StartWorkflowOptions{ID: testWorkflow})
	session := New()
	h.env.RegisterWorkflowWithOptions(
		session.Workflow,
		workflow.RegisterOptions{Name: WorkflowName},
	)
	h.env.RegisterWorkflowWithOptions(h.child, workflow.RegisterOptions{Name: AuthorWorkflowType})

	h.register(activities.ResolveActionAuthorBuildActivityName, func(any) (any, error) {
		if h.storeBuild {
			return actionauthor.Build{
				WalletID:          "wallet-1",
				VersionIdentifier: testStoreWallet,
				OwnerNamespace:    "tenant",
				Platform:          h.platform(),
				Source:            actionauthor.SourceStore,
				PackageID:         testStorePackage,
				StoreURL:          testStoreURL,
			}, nil
		}
		return actionauthor.Build{
			WalletID:          "wallet-1",
			VersionID:         "version-1",
			VersionIdentifier: testVersion,
			OwnerNamespace:    "tenant",
			Platform:          h.platform(),
			InstallerSHA256:   "digest",
			Source:            actionauthor.SourceInstaller,
		}, nil
	})
	h.register(activities.GetMobileDeviceActivityName, func(any) (any, error) {
		return map[string]any{
			"device_id":  testDeviceID,
			"runner_id":  testRunnerID,
			"runner_url": "https://runner.example",
			"type":       h.deviceType,
		}, nil
	})
	startDevice := func(any) (any, error) {
		return map[string]any{"name": "device-clone", "serial": h.serial()}, nil
	}
	h.register(activities.NewSetupMobileDeviceActivity().Name(), startDevice)
	h.register(activities.NewStartIOSSimulatorActivity().Name(), startDevice)
	h.register(activities.NewListInstalledAppsActivity().Name(), func(any) (any, error) {
		return []string{}, nil
	})
	h.register(activities.NewMobileRunnerHTTPActivity(nil).Name(), func(any) (any, error) {
		return map[string]any{"body": map[string]any{
			"installer_path": h.installerPath,
			"version_id":     testVersion,
		}}, nil
	})
	install := func(any) (any, error) {
		if h.installErr != nil {
			return nil, h.installErr
		}
		return map[string]any{"package_id": testPackage}, nil
	}
	for _, name := range []string{
		activities.NewApkInstallActivity().Name(),
		activities.NewApkPostInstallChecksActivity().Name(),
		activities.NewInstallIOSAppActivity().Name(),
		activities.NewIOSPostInstallChecksActivity().Name(),
	} {
		h.register(name, install)
	}
	h.register(activities.NewCleanupDeviceActivity().Name(), func(any) (any, error) {
		return nil, nil
	})
	h.register(
		activities.NewReportMobileDeviceSemaphoreDoneActivity(nil).Name(),
		func(any) (any, error) {
			return nil, nil
		},
	)
	h.env.RegisterActivityWithOptions(
		func(ctx context.Context, payload map[string]any) error {
			h.record(ReleaseDeviceActivityName, activity.GetInfo(ctx).TaskQueue, payload)
			return h.releaseErr
		},
		activity.RegisterOptions{Name: ReleaseDeviceActivityName},
	)
	return h
}
func (h *sessionHarness) platform() string {
	if h.deviceType == deviceTypeIOSSimulator {
		return actionauthor.PlatformIOS
	}
	return actionauthor.PlatformAndroid
}

func (h *sessionHarness) serial() string {
	if h.deviceType == deviceTypeIOSSimulator {
		return "UDID-S"
	}
	return "emulator-5554"
}

func (h *sessionHarness) register(name string, fn func(any) (any, error)) {
	h.env.RegisterActivityWithOptions(
		func(ctx context.Context, input workflowengine.ActivityInput) (workflowengine.ActivityResult, error) {
			h.record(name, activity.GetInfo(ctx).TaskQueue, input.Payload)
			output, err := fn(input.Payload)
			return workflowengine.ActivityResult{Output: output}, err
		},
		activity.RegisterOptions{Name: name},
	)
}

func (h *sessionHarness) record(name, taskQueue string, payload any) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.calls = append(h.calls, activityCall{name: name, taskQueue: taskQueue, payload: payload})
}

func (h *sessionHarness) child(
	ctx workflow.Context,
	config map[string]any,
	authoring AuthoringContext,
) error {
	info := workflow.GetInfo(ctx)
	h.childTaskQueue = info.TaskQueueName
	h.childTimeout = info.WorkflowExecutionTimeout
	h.childConfig = config
	h.childContext = &authoring
	if !h.childSilent {
		parent := info.ParentWorkflowExecution
		if err := workflow.SignalExternalWorkflow(
			ctx, parent.ID, parent.RunID, authorReadySignal, nil,
		).Get(ctx, nil); err != nil {
			return err
		}
	}
	if h.childReleases {
		parent := info.ParentWorkflowExecution
		if err := workflow.SignalExternalWorkflow(
			ctx, parent.ID, parent.RunID, ReleaseDeviceSignal, nil,
		).Get(ctx, nil); err != nil {
			return err
		}
	}
	if h.childRuns > 0 {
		if err := workflow.Sleep(ctx, h.childRuns); err != nil {
			return err
		}
		h.childRan = true
		h.childEndCalls = h.names()
	}
	if h.childBlocks {
		// The agent runs until the session cancels it.
		return workflow.Await(ctx, func() bool { return false })
	}
	return h.childErr
}

func (h *sessionHarness) run(session SessionInput) error {
	h.env.ExecuteWorkflow(WorkflowName, workflowengine.WorkflowInput{
		Payload: session,
		Config: map[string]any{
			"mobile_device_semaphore_ticket_id":        "ticket-1",
			"mobile_device_semaphore_device_ids":       []string{testDeviceID},
			"mobile_device_semaphore_leader_device_id": testDeviceID,
			"mobile_device_semaphore_owner_namespace":  "tenant",
		},
	})
	require.True(h.t, h.env.IsWorkflowCompleted())
	return h.env.GetWorkflowError()
}

func (h *sessionHarness) names() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	names := make([]string, 0, len(h.calls))
	for _, call := range h.calls {
		names = append(names, call.name)
	}
	return names
}

func (h *sessionHarness) call(name string) (activityCall, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, call := range h.calls {
		if call.name == name {
			return call, true
		}
	}
	return activityCall{}, false
}

func (h *sessionHarness) requireReleasedAfter(previous string, result string) {
	h.t.Helper()
	names := h.names()
	cleanup := indexOf(names, activities.NewCleanupDeviceActivity().Name())
	report := indexOf(names, activities.NewReportMobileDeviceSemaphoreDoneActivity(nil).Name())
	require.GreaterOrEqual(h.t, cleanup, 0, "cleanup must run: %v", names)
	require.Greater(h.t, report, cleanup, "RunDone must follow cleanup: %v", names)
	if previous != "" {
		require.Greater(h.t, cleanup, indexOf(names, previous), "%v", names)
	}
	reportCall, _ := h.call(activities.NewReportMobileDeviceSemaphoreDoneActivity(nil).Name())
	reported, err := workflowengine.DecodePayload[activities.ReportMobileDeviceSemaphoreDoneInput](
		reportCall.payload,
	)
	require.NoError(h.t, err)
	require.Equal(h.t, activities.ReportMobileDeviceSemaphoreDoneInput{
		OwnerNamespace: "tenant",
		LeaderDeviceID: testDeviceID,
		TicketID:       "ticket-1",
		WorkflowID:     testWorkflow,
		RunID:          reported.RunID,
		WorkflowResult: result,
	}, reported)
}

func indexOf(values []string, target string) int {
	for i, value := range values {
		if value == target {
			return i
		}
	}
	return -1
}

func sessionInput(platform string) SessionInput {
	return SessionInput{
		DeviceID:                testDeviceID,
		Platform:                platform,
		WalletVersionIdentifier: testVersion,
		ActorID:                 "user-1",
	}
}

func TestSessionStartsAuthorOnRunnerQueueWithAuthoringContext(t *testing.T) {
	h := newSessionHarness(t, "android_emulator")

	require.NoError(t, h.run(sessionInput(actionauthor.PlatformAndroid)))

	require.Equal(t, testRunnerID+"-ActionAuthor", h.childTaskQueue)
	require.Equal(t, 2*time.Hour, h.childTimeout)
	// A chat waits for the user's first message.
	require.Empty(t, h.childConfig)
	require.NotNil(t, h.childContext)
	require.Equal(t, AuthoringContext{
		WalletVersionIdentifier: testVersion,
		ActorID:                 "user-1",
		Platform:                actionauthor.PlatformAndroid,
		Build: AuthoringBuild{
			WalletID:          "wallet-1",
			VersionID:         "version-1",
			VersionIdentifier: testVersion,
			OwnerNamespace:    "tenant",
			Platform:          actionauthor.PlatformAndroid,
			InstallerSHA256:   "digest",
			Source:            actionauthor.SourceInstaller,
		},
		Device: AuthoringDevice{
			DeviceID:      testDeviceID,
			RunnerID:      testRunnerID,
			Serial:        "emulator-5554",
			Type:          "android_emulator",
			PackageID:     testPackage,
			InstallerPath: "/runner/wallet.apk",
		},
	}, *h.childContext)

	resolveCall, ok := h.call(activities.ResolveActionAuthorBuildActivityName)
	require.True(t, ok)
	request, err := workflowengine.DecodePayload[actionauthor.BuildRequest](resolveCall.payload)
	require.NoError(t, err)
	require.Equal(t, actionauthor.BuildRequest{
		Actor:                   actionauthor.Actor{ActorID: "user-1"},
		WalletVersionIdentifier: testVersion,
		Platform:                actionauthor.PlatformAndroid,
	}, request)

	release, ok := h.call(ReleaseDeviceActivityName)
	require.True(t, ok, "%v", h.names())
	require.Equal(t, testRunnerID+"-ActionAuthor", release.taskQueue)
	require.Equal(t, map[string]any{"platform": "android", "template": "emulator-5554"},
		release.payload)
	h.requireReleasedAfter(ReleaseDeviceActivityName, "success")
	cleanupCall, _ := h.call(activities.NewCleanupDeviceActivity().Name())
	require.Equal(t, testRunnerID+"-TaskQueue", cleanupCall.taskQueue)
}

func TestSessionReleaseFailureOnAndroidStillCleansAndReleases(t *testing.T) {
	h := newSessionHarness(t, "android_emulator")
	h.releaseErr = temporal.NewTimeoutError(enumspb.TIMEOUT_TYPE_SCHEDULE_TO_START, nil)

	require.NoError(t, h.run(sessionInput(actionauthor.PlatformAndroid)))

	require.Contains(t, h.names(), ReleaseDeviceActivityName)
	h.requireReleasedAfter(ReleaseDeviceActivityName, "success")
}

const (
	testStoreWallet  = "tenant/store-wallet"
	testStorePackage = "com.credenco.wallet"
	testStoreURL     = "https://play.google.com/store/apps/details?id=com.credenco.wallet"
)

func TestSessionPreparesStoreBuildWithoutInstaller(t *testing.T) {
	for _, deviceType := range []string{"android_emulator", deviceTypeIOSSimulator} {
		t.Run(deviceType, func(t *testing.T) {
			h := newSessionHarness(t, deviceType)
			h.storeBuild = true
			session := sessionInput(h.platform())
			session.WalletVersionIdentifier = testStoreWallet

			require.NoError(t, h.run(session))

			require.NotNil(t, h.childContext)
			require.Equal(t, AuthoringBuild{
				WalletID:          "wallet-1",
				VersionIdentifier: testStoreWallet,
				OwnerNamespace:    "tenant",
				Platform:          h.platform(),
				InstallerSHA256:   "",
				Source:            "store",
				PackageID:         testStorePackage,
				StoreURL:          testStoreURL,
			}, h.childContext.Build)
			require.Equal(t, testStorePackage, h.childContext.Device.PackageID)
			require.Empty(t, h.childContext.Device.InstallerPath)
			// The device is prepared as an external install: no installer is
			// fetched or installed, and cleanup uninstalls the store package.
			names := h.names()
			for _, name := range []string{
				activities.NewMobileRunnerHTTPActivity(nil).Name(),
				activities.NewApkInstallActivity().Name(),
				activities.NewInstallIOSAppActivity().Name(),
			} {
				require.NotContains(t, names, name)
			}
			cleanupCall, ok := h.call(activities.NewCleanupDeviceActivity().Name())
			require.True(t, ok)
			require.Contains(t, fmt.Sprint(cleanupCall.payload), testStorePackage)
			h.requireReleasedAfter("", "success")
		})
	}
}

func TestSessionCleansAndReleasesOnEveryAuthorOutcome(t *testing.T) {
	outcomes := map[string]error{
		"failed":     temporal.NewApplicationError("agent crashed", "test"),
		"timed out":  temporal.NewTimeoutError(enumspb.TIMEOUT_TYPE_START_TO_CLOSE, nil),
		"terminated": &temporal.TerminatedError{},
	}
	for name, childErr := range outcomes {
		t.Run(name, func(t *testing.T) {
			h := newSessionHarness(t, "android_emulator")
			h.childErr = childErr

			require.NoError(t, h.run(sessionInput(actionauthor.PlatformAndroid)))

			h.requireReleasedAfter("", "success")
		})
	}
}

func TestSessionCleansDeviceWhenSetupFailsAfterDeviceIsKnown(t *testing.T) {
	h := newSessionHarness(t, "android_emulator")
	h.installErr = temporal.NewNonRetryableApplicationError("install failed", "test", nil)

	err := h.run(sessionInput(actionauthor.PlatformAndroid))

	require.ErrorContains(t, err, "install failed")
	require.Nil(t, h.childContext)
	h.requireReleasedAfter(activities.NewApkInstallActivity().Name(), "failed")
	cleanupCall, _ := h.call(activities.NewCleanupDeviceActivity().Name())
	cleanupPayload, ok := cleanupCall.payload.(map[string]any)
	require.True(t, ok)
	require.Equal(t, "emulator-5554", cleanupPayload["serial"])
}

func TestSessionReleasesSimulatorClonesBeforeCleanup(t *testing.T) {
	outcomes := map[string]error{
		"completed":  nil,
		"terminated": &temporal.TerminatedError{},
	}
	for name, childErr := range outcomes {
		t.Run(name, func(t *testing.T) {
			h := newSessionHarness(t, deviceTypeIOSSimulator)
			h.childErr = childErr

			require.NoError(t, h.run(sessionInput(actionauthor.PlatformIOS)))

			require.Equal(t, "UDID-S", h.childContext.Device.Serial)
			require.Equal(t, "/runner/wallet.app", h.childContext.Device.InstallerPath)
			release, ok := h.call(ReleaseDeviceActivityName)
			require.True(t, ok, "%v", h.names())
			require.Equal(t, testRunnerID+"-ActionAuthor", release.taskQueue)
			require.Equal(
				t,
				map[string]any{"platform": "ios", "template": "UDID-S"},
				release.payload,
			)
			h.requireReleasedAfter(ReleaseDeviceActivityName, "success")
		})
	}
}

func TestSessionSkipsSimulatorReleaseWhenDeviceWasNotPrepared(t *testing.T) {
	h := newSessionHarness(t, deviceTypeIOSSimulator)
	h.installErr = temporal.NewNonRetryableApplicationError("install failed", "test", nil)

	require.Error(t, h.run(sessionInput(actionauthor.PlatformIOS)))

	require.NotContains(t, h.names(), ReleaseDeviceActivityName)
	h.requireReleasedAfter("", "failed")
}

func TestSessionRejectsInvalidInputAndStillReleasesTicket(t *testing.T) {
	h := newSessionHarness(t, "android_emulator")

	err := h.run(SessionInput{ActorID: "user-1"})

	require.ErrorContains(t, err, "device_id, platform and wallet_version_identifier are required")
	require.NotContains(t, h.names(), activities.NewCleanupDeviceActivity().Name())
	require.Contains(
		t,
		h.names(),
		activities.NewReportMobileDeviceSemaphoreDoneActivity(nil).Name(),
	)
}

func TestSessionFailsOnInvalidBuild(t *testing.T) {
	h := newSessionHarness(t, "android_emulator")
	h.env.OnActivity(activities.ResolveActionAuthorBuildActivityName, mock.Anything, mock.Anything).
		Return(workflowengine.ActivityResult{Output: "not a build"}, nil)

	err := h.run(sessionInput(actionauthor.PlatformAndroid))

	require.ErrorContains(t, err, "invalid action author build")
}

func TestReleaseDeviceOptionsBoundWaitForAgentWorker(t *testing.T) {
	options := releaseDeviceOptions(testRunnerID)

	require.Equal(t, testRunnerID+"-ActionAuthor", options.TaskQueue)
	require.Equal(t, 30*time.Second, options.ScheduleToStartTimeout)
	require.Equal(t, 2*time.Minute, options.StartToCloseTimeout)
	require.Equal(t, int32(3), options.RetryPolicy.MaximumAttempts)
}

func TestSessionCleansAndReleasesWhenNoAgentWorkerReleasesClones(t *testing.T) {
	h := newSessionHarness(t, deviceTypeIOSSimulator)
	h.releaseErr = temporal.NewTimeoutError(enumspb.TIMEOUT_TYPE_SCHEDULE_TO_START, nil)

	require.NoError(t, h.run(sessionInput(actionauthor.PlatformIOS)))

	require.Contains(t, h.names(), ReleaseDeviceActivityName)
	h.requireReleasedAfter(ReleaseDeviceActivityName, "success")
}

func TestSessionCanceledWhileAuthorRunsReleasesDevice(t *testing.T) {
	h := newSessionHarness(t, deviceTypeIOSSimulator)
	h.childBlocks = true
	h.env.RegisterDelayedCallback(h.env.CancelWorkflow, time.Minute)

	err := h.run(sessionInput(actionauthor.PlatformIOS))

	var canceled *temporal.CanceledError
	require.ErrorAs(t, err, &canceled)
	require.NotNil(t, h.childContext)
	release, ok := h.call(ReleaseDeviceActivityName)
	require.True(t, ok, "%v", h.names())
	require.Equal(t, map[string]any{"platform": "ios", "template": "UDID-S"}, release.payload)
	h.requireReleasedAfter(ReleaseDeviceActivityName, "canceled")
}

func TestSessionAnswersTheLiveViewDevicesQuery(t *testing.T) {
	h := newSessionHarness(t, "android_emulator")
	h.childBlocks = true
	var devices map[string]any
	var queryErr error
	h.env.RegisterDelayedCallback(func() {
		value, err := h.env.QueryWorkflow(pipeline.PipelineMobileDevicesQuery)
		if err == nil {
			err = value.Get(&devices)
		}
		queryErr = err
		h.env.CancelWorkflow()
	}, time.Minute)

	err := h.run(sessionInput(actionauthor.PlatformAndroid))

	var canceled *temporal.CanceledError
	require.ErrorAs(t, err, &canceled)
	require.NoError(t, queryErr)
	require.Contains(t, devices, testDeviceID)
}

func TestSessionFailsAndReleasesDeviceWhenAgentNeverStarts(t *testing.T) {
	h := newSessionHarness(t, "android_emulator")
	h.childSilent = true
	h.childBlocks = true

	err := h.run(sessionInput(actionauthor.PlatformAndroid))

	var appErr *temporal.ApplicationError
	require.ErrorAs(t, err, &appErr)
	require.Equal(t, "CRE314", appErr.Type())
	require.ErrorContains(t, err, "action author agent did not start within 3m0s")
	require.ErrorContains(t, err, testRunnerID+"-ActionAuthor")
	h.requireReleasedAfter("", "failed")
}

func TestSessionWaitsForReadyAgentBeyondReadyTimeout(t *testing.T) {
	h := newSessionHarness(t, "android_emulator")
	h.childRuns = 30 * time.Minute

	require.NoError(t, h.run(sessionInput(actionauthor.PlatformAndroid)))

	require.True(t, h.childRan, "the session must wait for the ready agent to end")
	h.requireReleasedAfter("", "success")
}

func TestSessionCancelsReadyTimerOnceAgentSignals(t *testing.T) {
	h := newSessionHarness(t, "android_emulator")
	h.childRuns = 30 * time.Minute
	var readyTimer string
	var fired []string
	h.env.SetOnTimerScheduledListener(func(timerID string, duration time.Duration) {
		if duration == agentReadyTimeout {
			readyTimer = timerID
		}
	})
	h.env.SetOnTimerFiredListener(func(timerID string) { fired = append(fired, timerID) })

	require.NoError(t, h.run(sessionInput(actionauthor.PlatformAndroid)))

	require.NotEmpty(t, readyTimer)
	require.NotContains(
		t,
		fired,
		readyTimer,
		"the ready timer must not fire once the agent is ready",
	)
}

func TestSessionAcceptsAgentThatEndsBeforeSignaling(t *testing.T) {
	h := newSessionHarness(t, "android_emulator")
	h.childSilent = true
	h.childErr = temporal.NewApplicationError("agent crashed", "test")

	require.NoError(t, h.run(sessionInput(actionauthor.PlatformAndroid)))

	h.requireReleasedAfter("", "success")
}

// The start activity signals the session Credimi's run grant, which the
// session drains: it is read from the history only.
func TestSessionDrainsTheRunGrantSignal(t *testing.T) {
	h := newSessionHarness(t, "android_emulator")
	h.childRuns = time.Hour
	h.env.RegisterDelayedCallback(func() {
		h.env.SignalWorkflow(activities.ActionAuthorRunGrantSignal, "token")
	}, time.Minute)

	require.NoError(t, h.run(sessionInput(actionauthor.PlatformAndroid)))

	require.True(t, h.childRan)
	h.logs.mu.Lock()
	defer h.logs.mu.Unlock()
	for _, warning := range h.logs.warnings {
		require.NotContains(t, warning, "unhandled signals")
	}
}

// fcafSessionInput is an FCAF session of the relying-party suite on Android.
func fcafSessionInput() SessionInput {
	session := sessionInput(actionauthor.PlatformAndroid)
	session.Mode = actionauthor.SessionModeFCAF
	session.FCAFSuite = actionauthor.FCAFRelyingPartySuite
	return session
}

func TestFCAFSessionStartsFromItsInitialMessage(t *testing.T) {
	for _, tc := range []struct {
		name     string
		guidance string
		want     string
	}{
		{name: "without guidance", want: fcafDefaultMessage},
		{
			name:     "with guidance",
			guidance: "Double tap the PIN pad",
			want:     "Double tap the PIN pad",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newSessionHarness(t, "android_emulator")
			session := fcafSessionInput()
			session.FCAFGuidance = tc.guidance

			require.NoError(t, h.run(session))

			require.Equal(t, map[string]any{
				"initial_message": map[string]any{
					"type":    "ask",
					"payload": map[string]any{"text": tc.want},
				},
			}, h.childConfig)
		})
	}
}

func TestSessionReleasesDeviceOnSignalWhileAgentRuns(t *testing.T) {
	h := newSessionHarness(t, "android_emulator")
	h.childReleases = true
	h.childRuns = time.Hour
	var devices map[string]any
	var queryErr error
	h.env.RegisterDelayedCallback(func() {
		// A second signal is a no-op.
		h.env.SignalWorkflow(ReleaseDeviceSignal, nil)
		value, err := h.env.QueryWorkflow(pipeline.PipelineMobileDevicesQuery)
		if err == nil {
			err = value.Get(&devices)
		}
		queryErr = err
	}, 30*time.Minute)

	require.NoError(t, h.run(fcafSessionInput()))

	require.True(t, h.childRan)
	require.NoError(t, queryErr)
	require.Empty(t, devices)
	cleanup := activities.NewCleanupDeviceActivity().Name()
	done := activities.NewReportMobileDeviceSemaphoreDoneActivity(nil).Name()
	for _, name := range []string{cleanup, done, ReleaseDeviceActivityName} {
		count := 0
		for _, called := range h.names() {
			if called == name {
				count++
			}
		}
		require.Equal(t, 1, count, "%s must run once: %v", name, h.names())
		require.Contains(t, h.childEndCalls, name, "%s must run before the agent ends", name)
	}
	h.requireReleasedAfter(ReleaseDeviceActivityName, "success")
}

// A chat session drains ReleaseDeviceSignal and keeps its device until the
// agent ends.
func TestSessionChatIgnoresReleaseSignal(t *testing.T) {
	h := newSessionHarness(t, "android_emulator")
	h.childReleases = true
	h.childRuns = time.Hour
	var devices map[string]any
	var queryErr error
	h.env.RegisterDelayedCallback(func() {
		value, err := h.env.QueryWorkflow(pipeline.PipelineMobileDevicesQuery)
		if err == nil {
			err = value.Get(&devices)
		}
		queryErr = err
	}, 30*time.Minute)

	require.NoError(t, h.run(sessionInput(actionauthor.PlatformAndroid)))

	require.True(t, h.childRan)
	require.NoError(t, queryErr)
	require.NotEmpty(t, devices)
	for _, name := range []string{
		activities.NewCleanupDeviceActivity().Name(),
		ReleaseDeviceActivityName,
	} {
		require.NotContains(t, h.childEndCalls, name, "%s must wait for the agent", name)
	}
	h.requireReleasedAfter("", "success")
	h.logs.mu.Lock()
	defer h.logs.mu.Unlock()
	for _, warning := range h.logs.warnings {
		require.NotContains(t, warning, "unhandled signals")
	}
}

func TestSessionFCAFModeUsesLongerAgentTimeout(t *testing.T) {
	h := newSessionHarness(t, "android_emulator")

	require.NoError(t, h.run(fcafSessionInput()))

	require.Equal(t, 8*time.Hour, h.childTimeout)
	require.NotNil(t, h.childContext)
	require.Equal(t, actionauthor.SessionModeFCAF, h.childContext.Mode)
	require.Equal(t, actionauthor.FCAFRelyingPartySuite, h.childContext.FCAFSuite)
}

func TestSessionFixModeReachesTheAgent(t *testing.T) {
	h := newSessionHarness(t, "android_emulator")
	session := fcafSessionInput()
	session.FCAFFixRoles = []string{"fcaf-expect-request-rejected"}

	require.NoError(t, h.run(session))

	require.NotNil(t, h.childContext)
	require.Equal(t, []string{"fcaf-expect-request-rejected"}, h.childContext.FCAFFixRoles)
}

func TestSessionRejectsInvalidMode(t *testing.T) {
	tests := []struct {
		name     string
		platform string
		mode     string
		suite    string
		fix      []string
		guidance string
		want     string
	}{
		{
			name:     "unknown mode",
			platform: actionauthor.PlatformAndroid,
			mode:     "chat",
			want:     "mode must be fcaf or empty",
		},
		{
			name:     "fcaf without suite",
			platform: actionauthor.PlatformAndroid,
			mode:     actionauthor.SessionModeFCAF,
			want:     "FCAF sessions run the relying-party suite on Android",
		},
		{
			name:     "fcaf on ios",
			platform: actionauthor.PlatformIOS,
			mode:     actionauthor.SessionModeFCAF,
			suite:    actionauthor.FCAFRelyingPartySuite,
			want:     "FCAF sessions run the relying-party suite on Android",
		},
		{
			name:     "fix in a chat",
			platform: actionauthor.PlatformAndroid,
			fix:      []string{"fcaf-expect-request-rejected"},
			want:     "fcaf_fix_roles needs mode fcaf",
		},
		{
			name:     "guidance without fcaf",
			platform: actionauthor.PlatformAndroid,
			guidance: "Double tap the PIN pad",
			want:     "fcaf_guidance needs mode fcaf",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			h := newSessionHarness(t, "android_emulator")
			session := sessionInput(tc.platform)
			session.Mode = tc.mode
			session.FCAFSuite = tc.suite
			session.FCAFFixRoles = tc.fix
			session.FCAFGuidance = tc.guidance

			require.ErrorContains(t, h.run(session), tc.want)
			require.Nil(t, h.childContext)
		})
	}
}
