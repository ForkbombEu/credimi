// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package pipeline

import (
	"context"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/forkbombeu/credimi/pkg/internal/pipeline"
	"github.com/forkbombeu/credimi/pkg/workflowengine"
	"github.com/forkbombeu/credimi/pkg/workflowengine/activities"
	"github.com/forkbombeu/credimi/pkg/workflowengine/mobiledevice"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/converter"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/testsuite"
	"go.temporal.io/sdk/workflow"
	"gopkg.in/yaml.v3"
)

const (
	storeTestDeviceID = "tenant/runner-1/device-1"
	storeTestPackage  = "com.example.wallet"
)

func TestMobileDeviceRequestForReadsTheStorePackage(t *testing.T) {
	tests := []struct {
		name      string
		versionID string
		config    map[string]any
		want      mobiledevice.MobileDeviceRequest
	}{
		{
			name:      "external source with a store package",
			versionID: MobileExternalSourceVersionID,
			config:    map[string]any{MobileStorePackageConfigKey: storeTestPackage},
			want: mobiledevice.MobileDeviceRequest{
				VersionIdentifier: MobileExternalSourceVersionID,
				PackageID:         storeTestPackage,
				InstallFromStore:  true,
			},
		},
		{
			name:      "external source without a store package",
			versionID: MobileExternalSourceVersionID,
			want: mobiledevice.MobileDeviceRequest{
				VersionIdentifier: MobileExternalSourceVersionID,
			},
		},
		{
			name:      "installer build ignores a store package",
			versionID: "tenant/wallet/v1",
			config:    map[string]any{MobileStorePackageConfigKey: storeTestPackage},
			want:      mobiledevice.MobileDeviceRequest{VersionIdentifier: "tenant/wallet/v1"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			step := &pipeline.StepSpec{
				ID:  "prelude",
				Use: mobileAutomationStepUse,
				With: pipeline.StepInputs{
					Config: tt.config,
					Payload: map[string]any{
						"action_id":  "tenant/wallet/reset",
						"version_id": tt.versionID,
					},
				},
			}
			req, err := mobileDeviceRequestFor(step, storeTestDeviceID, nil, "tenant/run-1")
			require.NoError(t, err)
			tt.want.DeviceID = storeTestDeviceID
			tt.want.StepID = "prelude"
			tt.want.RunIdentifier = "tenant/run-1"
			require.Equal(t, tt.want, req)
		})
	}
}

// TestMobileDeviceRequestForRefusesABadStorePackage: the store package goes
// into the store install flow, so only an Android package identifier passes.
func TestMobileDeviceRequestForRefusesABadStorePackage(t *testing.T) {
	for _, value := range []any{"x\"\n- runScript: evil.js", "", "wallet", 42} {
		step := &pipeline.StepSpec{
			ID:  "prelude",
			Use: mobileAutomationStepUse,
			With: pipeline.StepInputs{
				Config: map[string]any{MobileStorePackageConfigKey: value},
				Payload: map[string]any{
					"action_id":  "tenant/wallet/reset",
					"version_id": MobileExternalSourceVersionID,
				},
			},
		}
		_, err := mobileDeviceRequestFor(step, storeTestDeviceID, nil, "tenant/run-1")
		require.Error(t, err, value)
		assert.Contains(t, err.Error(), "invalid with.config.store_package_id for step prelude")
		var appErr *temporal.ApplicationError
		require.ErrorAs(t, err, &appErr)
		assert.True(t, appErr.NonRetryable())
	}
}

// TestStoreInstallFlow: the agent's store install flow, whatever the package
// holds.
func TestStoreInstallFlow(t *testing.T) {
	documents := func(flow string) []any {
		decoder := yaml.NewDecoder(strings.NewReader(flow))
		var docs []any
		for {
			var doc any
			if err := decoder.Decode(&doc); err != nil {
				require.ErrorIs(t, err, io.EOF)
				return docs
			}
			docs = append(docs, doc)
		}
	}
	assert.Equal(t, documents(`appId: com.example.wallet
name: Install com.example.wallet from the store
---
- openLink:
    link: "market://details?id=com.example.wallet"
    autoVerify: false
- extendedWaitUntil:
    visible: "Install|Open|Update"
    timeout: 60000
- runFlow:
    when:
      visible: "Install"
    commands:
      - tapOn: "Install"
- extendedWaitUntil:
    notVisible: "Cancel"
    timeout: 300000
    optional: true
`), documents(storeInstallFlow(storeTestPackage)))

	injected := "x\"\n- runScript: evil.js"
	docs := documents(storeInstallFlow(injected))
	require.Len(t, docs, 2)
	assert.Equal(t, injected, docs[0].(map[string]any)["appId"])
	assert.Len(t, docs[1], 4)
}

// storePrepareEnv registers Prepare on a physical Android phone with every
// activity it may run, and returns the names of the activities it started,
// in order. installedAfter is how many installed-apps checks miss the package
// before one lists it (-1: none lists it); flowErr fails the store flow.
func storePrepareEnv(
	t *testing.T,
	installedAfter int,
	flowErr error,
) (*testsuite.TestWorkflowEnvironment, *[]string) {
	t.Helper()
	suite := testsuite.WorkflowTestSuite{}
	env := suite.NewTestWorkflowEnvironment()
	env.RegisterWorkflowWithOptions(
		PrepareDeviceWorkflow,
		workflow.RegisterOptions{Name: mobiledevice.PrepareWorkflowName},
	)
	registerStubActivity(env, activities.GetMobileDeviceActivityName)
	runnerHTTPActivity := registerMobileRunnerHTTPActivity(env)
	for _, name := range []string{
		activities.NewSetupMobileDeviceActivity().Name(),
		activities.NewPreparePhysicalAndroidAppsActivity().Name(),
		activities.NewListInstalledAppsActivity().Name(),
		activities.NewRunMobileFlowActivity().Name(),
		activities.NewDisableAndroidPlayStoreActivity().Name(),
		activities.NewStartAndroidDeviceLogActivity().Name(),
		activities.NewCleanupDeviceActivity().Name(),
		androidPlatformActivities.Install,
		androidPlatformActivities.PostInstall,
	} {
		registerStubActivity(env, name)
	}
	onGetMobileDevice(env, storeTestDeviceID, map[string]any{
		"runner_id":  "tenant/runner-1",
		"runner_url": "https://runner.example",
		"type":       "physical",
		"serial":     "serial-1",
	})
	env.OnActivity(activities.NewSetupMobileDeviceActivity().Name(), mock.Anything, mock.Anything).
		Return(workflowengine.ActivityResult{Output: map[string]any{
			"screen_prepared":     true,
			"original_stay_awake": "0",
		}}, nil)
	env.OnActivity(
		activities.NewPreparePhysicalAndroidAppsActivity().Name(),
		mock.Anything,
		mock.Anything,
	).Return(workflowengine.ActivityResult{Output: []string{"com.android.settings"}}, nil)
	env.OnActivity(
		activities.NewRunMobileFlowActivity().Name(),
		mock.Anything,
		mock.MatchedBy(func(input workflowengine.ActivityInput) bool {
			payload := workflowengine.AsMap(input.Payload)
			return payload["yaml"] == storeInstallFlow(storeTestPackage) &&
				payload["serial"] == "serial-1" &&
				payload["device_id"] == storeTestDeviceID &&
				payload["type"] == "android_phone"
		}),
	).Return(workflowengine.ActivityResult{Output: map[string]any{"output": "ok"}}, flowErr)
	env.OnActivity(
		activities.NewRunMobileFlowActivity().Name(),
		mock.Anything,
		mock.MatchedBy(func(input workflowengine.ActivityInput) bool {
			return workflowengine.AsMap(input.Payload)["yaml"] == storeStopFlow()
		}),
	).Return(workflowengine.ActivityResult{Output: map[string]any{"output": "ok"}}, nil).Maybe()
	listApps := activities.NewListInstalledAppsActivity().Name()
	missing := workflowengine.ActivityResult{Output: []string{"com.android.settings"}}
	if installedAfter >= 0 {
		if installedAfter > 0 {
			env.OnActivity(listApps, mock.Anything, mock.Anything).
				Return(missing, nil).Times(installedAfter)
		}
		env.OnActivity(listApps, mock.Anything, mock.Anything).
			Return(workflowengine.ActivityResult{
				Output: []string{"com.android.settings", storeTestPackage},
			}, nil)
	} else {
		env.OnActivity(listApps, mock.Anything, mock.Anything).Return(missing, nil)
	}
	env.OnActivity(runnerHTTPActivity.Name(), mock.Anything, mock.Anything).
		Return(workflowengine.ActivityResult{Output: map[string]any{
			"body": map[string]any{
				"installer_path": "/tmp/app.apk",
				"version_id":     "tenant/wallet/v1",
			},
		}}, nil).Maybe()
	installed := workflowengine.ActivityResult{Output: map[string]any{"package_id": "pkg-1"}}
	env.OnActivity(androidPlatformActivities.Install, mock.Anything, mock.Anything).
		Return(installed, nil).Maybe()
	env.OnActivity(androidPlatformActivities.PostInstall, mock.Anything, mock.Anything).
		Return(installed, nil).Maybe()
	env.OnActivity(
		activities.NewDisableAndroidPlayStoreActivity().Name(),
		mock.Anything,
		mock.Anything,
	).Return(workflowengine.ActivityResult{Output: map[string]any{"message": "disabled"}}, nil).
		Maybe()
	env.OnActivity(
		activities.NewStartAndroidDeviceLogActivity().Name(),
		mock.Anything,
		mock.Anything,
	).Return(workflowengine.ActivityResult{Output: map[string]any{
		"log_path":        "/tmp/log.txt",
		"log_process_pid": float64(13),
	}}, nil).Maybe()
	env.OnActivity(activities.NewCleanupDeviceActivity().Name(), mock.Anything, mock.Anything).
		Return(workflowengine.ActivityResult{Output: "cleaned"}, nil).Maybe()

	started := &[]string{}
	env.SetOnActivityStartedListener(
		func(info *activity.Info, _ context.Context, args converter.EncodedValues) {
			name := info.ActivityType.Name
			if name == activities.NewRunMobileFlowActivity().Name() {
				assert.Equal(t, mobileRunnerTaskQueue("tenant/runner-1"), info.TaskQueue)
				var input workflowengine.ActivityInput
				require.NoError(t, args.Get(&input))
				name = flowStarted(workflowengine.AsMap(input.Payload)["step_id"].(string))
			}
			*started = append(*started, name)
		},
	)
	return env, started
}

// flowStarted is how storePrepareEnv lists a started Maestro flow.
func flowStarted(stepID string) string {
	return activities.NewRunMobileFlowActivity().Name() + " " + stepID
}

// storeRequest is a request of the store build's pipeline: the prelude
// carries the store package, the later wallet steps do not.
func storeRequest(stepID string, prelude bool) mobiledevice.MobileDeviceRequest {
	req := mobiledevice.MobileDeviceRequest{
		DeviceID:          storeTestDeviceID,
		VersionIdentifier: MobileExternalSourceVersionID,
		StepID:            stepID,
		RunIdentifier:     "tenant/pipeline-run",
	}
	if prelude {
		req.PackageID = storeTestPackage
		req.InstallFromStore = true
	}
	return req
}

func storePrepareInput(requests ...mobiledevice.MobileDeviceRequest) mobiledevice.PrepareInput {
	return mobiledevice.PrepareInput{
		WorkflowID:       mobiledevice.PrepareWorkflowID("pipeline-1", storeTestDeviceID),
		DeviceID:         storeTestDeviceID,
		Requests:         requests,
		RunIdentifier:    "tenant/pipeline-run",
		DisablePlayStore: true,
		NoVideo:          true,
		Pipeline:         testPipelineRun,
		Workflow:         deviceWorkflowInput(),
	}
}

// TestPrepareDeviceWorkflowInstallsTheStoreWallet: the store build is
// installed after the baseline cleanup and the screen setup, once per device
// however many steps name it, and before the Play Store is disabled and the
// device log starts; cleanup finds it as the device's external-source app.
func TestPrepareDeviceWorkflowInstallsTheStoreWallet(t *testing.T) {
	env, started := storePrepareEnv(t, 2, nil)

	env.ExecuteWorkflow(mobiledevice.PrepareWorkflowName, storePrepareInput(
		storeRequest("prelude", true),
		storeRequest("again", true),
		storeRequest("reset", false),
	))
	require.NoError(t, env.GetWorkflowError())
	var result mobiledevice.PrepareResult
	require.NoError(t, env.GetWorkflowResult(&result))

	listApps := activities.NewListInstalledAppsActivity().Name()
	assert.Equal(t, []string{
		activities.GetMobileDeviceActivityName,
		activities.NewPreparePhysicalAndroidAppsActivity().Name(),
		activities.NewSetupMobileDeviceActivity().Name(),
		flowStarted(storeInstallStepID),
		listApps,
		listApps,
		listApps,
		activities.NewDisableAndroidPlayStoreActivity().Name(),
		activities.NewStartAndroidDeviceLogActivity().Name(),
	}, *started)
	for _, stepID := range []string{"prelude", "again", "reset"} {
		assert.Equal(t, storeTestPackage, result.Steps[stepID].PackageID, stepID)
	}
	assert.Equal(t, map[string]any{
		MobileExternalSourceVersionID: storeTestPackage,
	}, result.Device["installed"])
}

func TestPrepareDeviceWorkflowFailsAStoreInstall(t *testing.T) {
	tests := []struct {
		name           string
		flowErr        error
		wantMessage    string
		wantListChecks int
	}{
		{
			name: "the package never shows",
			wantMessage: "the store did not finish installing com.example.wallet within 5 minutes " +
				"(the Play Store may show it as Pending: check the network and pending updates)",
			// One check at once, then one every 5 seconds for 5 minutes.
			wantListChecks: 61,
		},
		{
			name: "the flow fails",
			flowErr: workflowengine.NewNonRetryableAppError(workflowengine.WorkflowError{
				Code:    "CRE301",
				Summary: "Command execution failed",
				Message: "Maestro flow failed.",
				Details: map[string]any{
					"stdout": "Open market://details?id=com.example.wallet... COMPLETED\n" +
						"Assert that \"Install|Open|Update\" is visible... FAILED\n",
					"flow_report": map[string]any{
						"failed_command": `Assert that "Install|Open|Update" is visible`,
					},
				},
			}),
			wantMessage: "the store could not install com.example.wallet: " +
				"Assert that \"Install|Open|Update\" is visible; last output lines:\n" +
				"Open market://details?id=com.example.wallet... COMPLETED\n" +
				"Assert that \"Install|Open|Update\" is visible... FAILED",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env, started := storePrepareEnv(t, -1, tt.flowErr)

			env.ExecuteWorkflow(
				mobiledevice.PrepareWorkflowName,
				storePrepareInput(storeRequest("prelude", true)),
			)
			err := env.GetWorkflowError()
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.wantMessage)
			assert.Equal(t, 1, countOf(*started, flowStarted(storeInstallStepID)))
			assert.Equal(
				t,
				tt.wantListChecks,
				countOf(*started, activities.NewListInstalledAppsActivity().Name()),
			)
			assert.Zero(
				t,
				countOf(*started, activities.NewDisableAndroidPlayStoreActivity().Name()),
			)
			// The Play Store is stopped, then Prepare's failure path cleans
			// the device.
			assert.Equal(t, 1, countOf(*started, flowStarted(storeStopStepID)))
			cleanup := slices.Index(*started, activities.NewCleanupDeviceActivity().Name())
			assert.Greater(t, cleanup, slices.Index(*started, flowStarted(storeStopStepID)))
		})
	}
}

// TestPrepareDeviceWorkflowRefusesAnotherStoreWallet: a device holds one
// store wallet per run; a step naming another one fails Prepare.
func TestPrepareDeviceWorkflowRefusesAnotherStoreWallet(t *testing.T) {
	env, started := storePrepareEnv(t, 0, nil)
	other := storeRequest("other", true)
	other.PackageID = "com.example.other"

	env.ExecuteWorkflow(mobiledevice.PrepareWorkflowName, storePrepareInput(
		storeRequest("prelude", true),
		other,
	))
	err := env.GetWorkflowError()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "device "+storeTestDeviceID+
		" already holds store wallet com.example.wallet, step asks for com.example.other")
	var appErr *temporal.ApplicationError
	require.ErrorAs(t, err, &appErr)
	assert.True(t, appErr.NonRetryable())
	assert.Equal(t, 1, countOf(*started, flowStarted(storeInstallStepID)))
}

func countOf(started []string, name string) int {
	n := 0
	for _, s := range started {
		if s == name {
			n++
		}
	}
	return n
}

// TestPrepareDeviceWorkflowLeavesOtherBuildsToTheirInstall: installer builds,
// and an external-source app without InstallFromStore (the action author
// session, which installs the store app itself), run no store install.
func TestPrepareDeviceWorkflowLeavesOtherBuildsToTheirInstall(t *testing.T) {
	sessionRequest := storeRequest("session", false)
	sessionRequest.PackageID = storeTestPackage
	tests := []struct {
		name    string
		request mobiledevice.MobileDeviceRequest
	}{
		{
			name: "installer build",
			request: mobiledevice.MobileDeviceRequest{
				DeviceID:          storeTestDeviceID,
				VersionIdentifier: "tenant/wallet/v1",
				StepID:            "prelude",
				RunIdentifier:     "tenant/pipeline-run",
			},
		},
		{name: "external source without install_from_store", request: sessionRequest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env, started := storePrepareEnv(t, 0, nil)

			env.ExecuteWorkflow(mobiledevice.PrepareWorkflowName, storePrepareInput(tt.request))
			require.NoError(t, env.GetWorkflowError())
			assert.NotContains(t, *started, flowStarted(storeInstallStepID))
			assert.NotContains(t, *started, activities.NewListInstalledAppsActivity().Name())
		})
	}
}
