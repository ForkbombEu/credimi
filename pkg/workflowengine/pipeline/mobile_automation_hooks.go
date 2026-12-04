// SPDX-FileCopyrightText: 2025 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package pipeline

import (
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/forkbombeu/credimi/pkg/internal/actionauthor"
	"github.com/forkbombeu/credimi/pkg/internal/canonify"
	"github.com/forkbombeu/credimi/pkg/internal/errorcodes"
	"github.com/forkbombeu/credimi/pkg/internal/pipeline"
	"github.com/forkbombeu/credimi/pkg/temporalid"
	"github.com/forkbombeu/credimi/pkg/workflowengine"
	"github.com/forkbombeu/credimi/pkg/workflowengine/activities"
	"github.com/forkbombeu/credimi/pkg/workflowengine/mobiledevice"
	"github.com/forkbombeu/credimi/pkg/workflowengine/workflows"
	"go.temporal.io/sdk/log"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"
)

const (
	mobileAutomationStepUse                = "mobile-automation"
	mobileDeviceSemaphoreTicketIDConfigKey = "mobile_device_semaphore_ticket_id"
	mobileDeviceSemaphoreDeviceIDsKey      = "mobile_device_semaphore_device_ids"
	mobileDisableAndroidPlayStoreConfigKey = "disable_android_play_store"
	mobileNoVideoConfigKey                 = "no_video"
	mobilePlatformAndroid                  = "android"
	mobilePlatformIOS                      = "ios"
	mobileExternalInstallConfigKey         = "detect_external_install"
	walletActionCategoryInstallApp         = "install-app"
)

// MobileExternalSourceVersionID is the version_id of a wallet installed outside
// Credimi, for example from the Play Store, instead of from an uploaded installer.
const MobileExternalSourceVersionID = "installed_from_external_source"

// MobileStorePackageConfigKey is the step config key naming the Play Store
// package of a wallet installed from an external source: Prepare installs it
// from the store. The FCAF pipeline generator writes it on the prelude of a
// store build's pipeline.
const MobileStorePackageConfigKey = "store_package_id"

type mobileDeviceType string

const (
	deviceTypeAndroidEmulator mobileDeviceType = "android_emulator"
	deviceTypeAndroidPhone    mobileDeviceType = "android_phone"
	deviceTypeIOSSimulator    mobileDeviceType = "ios_simulator"
	deviceTypeIOSPhone        mobileDeviceType = "ios_phone"
	deviceTypeRedroid         mobileDeviceType = "redroid"
)

type platformActivities struct {
	Start             string
	Install           string
	PostInstall       string
	StartRecording    string
	StopRecording     string
	StartDeviceLog    string
	StopDeviceLog     string
	InstallAssetField string
}

var (
	androidPlatformActivities = platformActivities{
		Start:             activities.NewSetupMobileDeviceActivity().Name(),
		Install:           activities.NewApkInstallActivity().Name(),
		PostInstall:       activities.NewApkPostInstallChecksActivity().Name(),
		StartRecording:    activities.NewStartRecordingActivity().Name(),
		StopRecording:     activities.NewStopRecordingActivity().Name(),
		StartDeviceLog:    activities.NewStartAndroidDeviceLogActivity().Name(),
		StopDeviceLog:     activities.NewStopAndroidDeviceLogActivity().Name(),
		InstallAssetField: "apk",
	}
	iosPlatformActivities = platformActivities{
		Start:             activities.NewStartIOSSimulatorActivity().Name(),
		Install:           activities.NewInstallIOSAppActivity().Name(),
		PostInstall:       activities.NewIOSPostInstallChecksActivity().Name(),
		StartRecording:    activities.NewStartIOSRecordingActivity().Name(),
		StopRecording:     activities.NewStopIOSRecordingActivity().Name(),
		StartDeviceLog:    activities.NewStartIOSDeviceLogActivity().Name(),
		StopDeviceLog:     activities.NewStopIOSDeviceLogActivity().Name(),
		InstallAssetField: "app",
	}
)

type fetchAndInstallAPKInput struct {
	ctx           workflow.Context
	mobileCtx     workflow.Context
	step          *pipeline.StepSpec
	payload       *workflows.MobileAutomationWorkflowPipelinePayload
	deviceMap     map[string]any
	deviceType    mobileDeviceType
	activities    platformActivities
	runnerID      string
	serial        string
	skipInstaller bool
}

type getOrCreateDeviceMapInput struct {
	ctx           workflow.Context
	mobileCtx     workflow.Context
	ao            *workflow.ActivityOptions
	payload       *workflows.MobileAutomationWorkflowPipelinePayload
	settedDevices map[string]any
	stepID        string
}

type setupNewDeviceInput struct {
	ctx       workflow.Context
	mobileCtx workflow.Context
	ao        *workflow.ActivityOptions
	payload   *workflows.MobileAutomationWorkflowPipelinePayload
	deviceMap map[string]any
	stepID    string
}

type fetchRunnerInfoInput struct {
	ctx     workflow.Context
	payload *workflows.MobileAutomationWorkflowPipelinePayload
	stepID  string
}

type startManagedDeviceInput struct {
	ctx        workflow.Context
	mobileCtx  workflow.Context
	payload    *workflows.MobileAutomationWorkflowPipelinePayload
	deviceType mobileDeviceType
	activities platformActivities
	stepID     string
}

type installAppIfNeededInput struct {
	mobileCtx  workflow.Context
	deviceID   string
	deviceMap  map[string]any
	appPath    string
	versionID  string
	serial     string
	stepID     string
	deviceType mobileDeviceType
	activities platformActivities
}

// deviceCaptureInput starts a capture (device log or screen recording) on
// every device reserved by the run.
type deviceCaptureInput struct {
	ctx           workflow.Context
	settedDevices map[string]any
	ao            *workflow.ActivityOptions
	runIdentifier string
}

type disablePlayStoreForDevicesInput struct {
	ctx           workflow.Context
	settedDevices map[string]any
	ao            *workflow.ActivityOptions
}

type startRecordingForDeviceInput struct {
	ctx           workflow.Context
	deviceID      string
	deviceMap     map[string]any
	ao            *workflow.ActivityOptions
	runIdentifier string
}

type cleanupDeviceInput struct {
	ctx           workflow.Context
	deviceID      string
	raw           any
	mobileAo      *workflow.ActivityOptions
	runIdentifier string
	output        *map[string]any
	cleanupErrs   *[]error
	logger        log.Logger
}

type cleanupDeviceCapturesInput struct {
	ctx         workflow.Context
	mobileCtx   workflow.Context
	deviceID    string
	deviceInfo  map[string]any
	runID       string
	output      *map[string]any
	cleanupErrs *[]error
}

type storeRecordingResultsInput struct {
	ctx             workflow.Context
	runnerID        string
	videoPath       string
	lastFrame       string
	logPath         string
	maestroTimeline string
	deviceType      mobileDeviceType
	runID           string
	deviceID        string
	output          *map[string]any
	logger          log.Logger
}

func MobileAutomationSetupHook(
	ctx workflow.Context,
	wfDef *pipeline.WorkflowDefinition,
	config map[string]any,
	runData *map[string]any,
	_ *map[string]any,
	_ log.Logger,
) error {
	steps := &wfDef.Steps
	ao := PrepareWorkflowOptions(wfDef.Runtime).ActivityOptions
	ctx = workflow.WithActivityOptions(ctx, ao)

	// Validate device_id configuration.
	globalDeviceID, _ := config["global_device_id"].(string)
	globalDeviceID = canonify.NormalizePath(globalDeviceID)
	if err := validateMobileDeviceIDConfiguration(*steps, globalDeviceID); err != nil {
		errCode := errorcodes.Codes[errorcodes.MissingOrInvalidConfig]
		return workflowengine.NewAppError(
			workflowengine.WorkflowError{
				Code:    errCode.Code,
				Summary: errCode.Description,
				Message: err.Error(),
			},
		)
	}
	semaphoreManaged := isSemaphoreManagedRun(config)
	if err := resolveStoredMobileActions(ctx, steps, config); err != nil {
		return err
	}

	deviceIDs, err := collectMobileDeviceIDs(*steps, globalDeviceID)
	if err != nil {
		return err
	}
	if len(deviceIDs) > 0 && !semaphoreManaged {
		errCode := errorcodes.Codes[errorcodes.MissingOrInvalidConfig]
		return workflowengine.NewAppError(
			workflowengine.WorkflowError{
				Code:    errCode.Code,
				Summary: errCode.Description,
				Message: "mobile-runner pipelines must be started via queue/semaphore",
			},
		)
	}
	if err := validateTicketCoversDevices(config, deviceIDs); err != nil {
		return err
	}

	settedDevices := getOrCreateSettedDevices(runData)
	runIdentifier := workflowengine.AsString((*runData)["run_identifier"])
	pipelineRun := currentPipelineRun(ctx)
	executionTimeout := PrepareWorkflowOptions(wfDef.Runtime).Options.WorkflowExecutionTimeout

	var deviceOrder []string
	requests := map[string][]mobiledevice.MobileDeviceRequest{}
	deviceSteps := map[string][]*pipeline.StepSpec{}
	if err := walkMutableStepSpecs(*steps, func(step *pipeline.StepSpec) error {
		if step.Use != mobileAutomationStepUse {
			return nil
		}
		req, err := mobileDeviceRequestFor(step, globalDeviceID, config, runIdentifier)
		if err != nil {
			return err
		}
		if _, ok := requests[req.DeviceID]; !ok {
			deviceOrder = append(deviceOrder, req.DeviceID)
		}
		requests[req.DeviceID] = append(requests[req.DeviceID], req)
		deviceSteps[req.DeviceID] = append(deviceSteps[req.DeviceID], step)
		return nil
	}); err != nil {
		return err
	}

	// A child pipeline reuses the devices its parent prepared.
	parentDevices, _ := (*runData)[parentDevicesRunDataKey].(map[string]any)
	for _, deviceID := range deviceOrder {
		parentEntry, _ := parentDevices[deviceID].(map[string]any)
		runnerNamespace, err := deviceRunnerNamespace(ctx, deviceID)
		if err != nil {
			return err
		}
		// A Prepare that fails cleans its own device; the devices prepared
		// before it are cleaned by MobileDevicesCleanupHook.
		var prepared mobiledevice.PrepareResult
		if err := workflow.NewNexusClient(runnerNamespace, mobiledevice.ServiceName).
			ExecuteOperation(
				ctx,
				mobiledevice.PrepareOperationName,
				mobiledevice.PrepareInput{
					WorkflowID:    mobiledevice.PrepareWorkflowID(pipelineRun.WorkflowID, deviceID),
					DeviceID:      deviceID,
					Requests:      requests[deviceID],
					Device:        parentEntry,
					RunIdentifier: runIdentifier,
					DisablePlayStore: workflowengine.AsBool(
						config[mobileDisableAndroidPlayStoreConfigKey],
					),
					NoVideo:          workflowengine.AsBool(config[mobileNoVideoConfigKey]),
					ExecutionTimeout: executionTimeout,
					Pipeline:         pipelineRun,
					Workflow: workflowengine.WorkflowInput{
						ActivityOptions: &ao,
					},
				},
				workflow.NexusOperationOptions{
					ScheduleToCloseTimeout: executionTimeout,
					ScheduleToStartTimeout: deviceOperationScheduleToStart,
					Summary:                mobiledevice.PrepareSummary(deviceID),
				},
			).Get(ctx, &prepared); err != nil {
			return err
		}
		device := prepared.Device
		if device == nil {
			device = map[string]any{}
		}
		device[runnerNamespaceConfigKey] = runnerNamespace
		if parentEntry != nil {
			device[parentDeviceKey] = true
		} else {
			delete(device, parentDeviceKey)
		}
		settedDevices[deviceID] = device
		SetRunDataValue(runData, "setted_devices", settedDevices)

		for _, step := range deviceSteps[deviceID] {
			applyPreparedDevice(
				step,
				prepared.Steps[step.ID],
				runIdentifier,
				runnerNamespace,
				pipelineRun,
				executionTimeout,
			)
		}
	}

	SetRunDataValue(runData, "setted_devices", settedDevices)

	return nil
}

// currentPipelineRun names the running pipeline workflow.
func currentPipelineRun(ctx workflow.Context) mobiledevice.PipelineRun {
	info := workflow.GetInfo(ctx)
	return mobiledevice.PipelineRun{
		Namespace:  info.Namespace,
		WorkflowID: info.WorkflowExecution.ID,
		RunID:      info.WorkflowExecution.RunID,
	}
}

// deviceRunnerNamespace returns the runner namespace of the device's runner.
func deviceRunnerNamespace(ctx workflow.Context, deviceID string) (string, error) {
	var res workflowengine.ActivityResult
	if err := workflow.ExecuteActivity(
		ctx,
		activities.GetMobileDeviceActivityName,
		workflowengine.ActivityInput{
			Payload: activities.GetMobileDeviceInput{DeviceIdentifier: deviceID},
		},
	).Get(ctx, &res); err != nil {
		return "", err
	}
	device, err := workflowengine.DecodePayload[activities.MobileDeviceInfo](res.Output)
	if err != nil || device.RunnerNamespace == "" {
		errCode := errorcodes.Codes[errorcodes.UnexpectedActivityOutput]
		return "", workflowengine.NewAppError(workflowengine.WorkflowError{
			Code:    errCode.Code,
			Summary: errCode.Description,
			Message: fmt.Sprintf("missing runner namespace for device %s", deviceID),
			Details: map[string]any{"payload": res.Output},
		})
	}
	return device.RunnerNamespace, nil
}

// resolveStoredMobileActions loads the code of every stored wallet action
// (`action_id` without `action_code`) once, on behalf of the run's
// organization, and marks external-source install actions. A step listing
// `actions` gets them composed into one flow instead. Runners receive the
// resolved code and never look actions up themselves.
func resolveStoredMobileActions(
	ctx workflow.Context,
	steps *[]pipeline.StepDefinition,
	config map[string]any,
) error {
	ownerNamespace, _ := config["namespace"].(string)
	actionRecords := map[string]map[string]any{}

	return walkMutableStepSpecs(*steps, func(step *pipeline.StepSpec) error {
		if step.Use != mobileAutomationStepUse {
			return nil
		}
		if _, ok := step.With.Payload[mobileActionsPayloadKey]; ok {
			return composeStepActions(ctx, step, ownerNamespace, actionRecords)
		}
		return resolveStoredMobileAction(ctx, step, ownerNamespace)
	})
}

func resolveStoredMobileAction(
	ctx workflow.Context,
	step *pipeline.StepSpec,
	ownerNamespace string,
) error {
	actionID, _ := step.With.Payload["action_id"].(string)
	actionCode, _ := step.With.Payload["action_code"].(string)
	if strings.TrimSpace(actionID) == "" || actionCode != "" {
		// Inline action_code steps have no stored action to resolve.
		return nil
	}

	action, err := fetchMobileAction(ctx, ownerNamespace, actionID)
	if err != nil {
		return err
	}
	code := workflowengine.AsString(action["code"])
	if code == "" {
		errCode := errorcodes.Codes[errorcodes.UnexpectedActivityOutput]
		return workflowengine.NewAppError(
			workflowengine.WorkflowError{
				Code:    errCode.Code,
				Summary: errCode.Description,
				Message: fmt.Sprintf(
					"%s: wallet action %s has no code for step %s",
					errCode.Description,
					actionID,
					step.ID,
				),
			},
		)
	}
	SetPayloadValue(&step.With.Payload, "action_code", code)
	SetPayloadValue(&step.With.Payload, "stored_action_code", true)
	markExternalInstall(step, action)
	return nil
}

// markExternalInstall enables external-install detection for a step that runs
// an install-app action on a wallet installed from an external source.
func markExternalInstall(step *pipeline.StepSpec, action map[string]any) {
	if workflowengine.AsString(
		step.With.Payload["version_id"],
	) == MobileExternalSourceVersionID &&
		strings.TrimSpace(workflowengine.AsString(action["category"])) ==
			walletActionCategoryInstallApp {
		SetConfigValue(&step.With.Config, mobileExternalInstallConfigKey, true)
	}
}

// fetchMobileAction resolves the wallet action on behalf of the run's
// organization: the response is stored in Temporal history, which that
// organization can read.
func fetchMobileAction(
	ctx workflow.Context,
	ownerNamespace, actionID string,
) (map[string]any, error) {
	var result workflowengine.ActivityResult
	if err := workflow.ExecuteActivity(ctx, activities.ResolveRecordActivityName, workflowengine.ActivityInput{
		Payload: activities.ResolveRecordInput{
			CanonifiedName: actionID,
			Collection:     "wallet_actions",
			OwnerNamespace: ownerNamespace,
		},
	}).
		Get(ctx, &result); err != nil {
		return nil, err
	}

	return workflowengine.AsMap(result.Output), nil
}

func getOrCreateSettedDevices(runData *map[string]any) map[string]any {
	settedDevices := make(map[string]any)
	if alreadyStartedDevices, ok := (*runData)["setted_devices"].(map[string]any); ok {
		settedDevices = alreadyStartedDevices
	}
	return settedDevices
}

func collectMobileDeviceIDs(steps []pipeline.StepDefinition, globalID string) ([]string, error) {
	uniqueDeviceIDs := make(map[string]struct{})

	globalID = canonify.NormalizePath(globalID)
	foundMobileStep := false

	err := walkMutableStepSpecs(steps, func(step *pipeline.StepSpec) error {
		if step.Use != mobileAutomationStepUse {
			return nil
		}
		foundMobileStep = true
		if globalID != "" {
			return nil
		}

		payload, err := decodeAndValidatePayload(step)
		if err != nil {
			return err
		}
		deviceID := canonify.NormalizePath(payload.DeviceID)
		if deviceID != "" {
			uniqueDeviceIDs[deviceID] = struct{}{}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if !foundMobileStep {
		return nil, nil
	}
	if globalID != "" {
		return []string{globalID}, nil
	}

	if len(uniqueDeviceIDs) == 0 {
		return nil, nil
	}

	deviceIDs := make([]string, 0, len(uniqueDeviceIDs))
	for deviceID := range uniqueDeviceIDs {
		deviceIDs = append(deviceIDs, deviceID)
	}
	sort.Strings(deviceIDs)

	return deviceIDs, nil
}

// mobileDeviceRequestFor resolves the device of a mobile-automation step and
// the wallet version to install on it.
func mobileDeviceRequestFor(
	step *pipeline.StepSpec,
	globalDeviceID string,
	config map[string]any,
	runIdentifier string,
) (mobiledevice.MobileDeviceRequest, error) {
	SetConfigValue(&step.With.Config, "app_url", config["app_url"])
	payload, err := decodeAndValidatePayload(step)
	if err != nil {
		return mobiledevice.MobileDeviceRequest{}, err
	}

	// Use global_device_id if step-level device_id is not set.
	payload.DeviceID = canonify.NormalizePath(payload.DeviceID)
	if payload.DeviceID == "" && globalDeviceID != "" {
		payload.DeviceID = globalDeviceID
	}
	SetPayloadValue(&step.With.Payload, "device_id", payload.DeviceID)
	req := mobiledevice.MobileDeviceRequest{
		DeviceID:          payload.DeviceID,
		VersionIdentifier: payload.VersionID,
		StepID:            step.ID,
		RunIdentifier:     runIdentifier,
	}
	if payload.VersionID == MobileExternalSourceVersionID {
		if value, ok := step.With.Config[MobileStorePackageConfigKey]; ok {
			pkg, _ := value.(string)
			if !actionauthor.AppIDPattern.MatchString(pkg) {
				errCode := errorcodes.Codes[errorcodes.MissingOrInvalidPayload]
				return mobiledevice.MobileDeviceRequest{}, workflowengine.NewNonRetryableAppError(
					workflowengine.WorkflowError{
						Code:    errCode.Code,
						Summary: errCode.Description,
						Message: fmt.Sprintf(
							"invalid with.config.%s for step %s: expected an Android package identifier",
							MobileStorePackageConfigKey,
							step.ID,
						),
					},
				)
			}
			req.PackageID = pkg
			req.InstallFromStore = true
		}
	}
	return req, nil
}

// applyPreparedDevice points a mobile-automation step at its prepared device,
// in the runner namespace its workflow runs in.
func applyPreparedDevice(
	step *pipeline.StepSpec,
	prepared mobiledevice.PreparedMobileDevice,
	runIdentifier string,
	runnerNamespace string,
	pipelineRun mobiledevice.PipelineRun,
	executionTimeout time.Duration,
) {
	SetConfigValue(&step.With.Config, "taskqueue", mobileRunnerTaskQueue(prepared.RunnerID))
	SetPayloadValue(&step.With.Payload, "serial", prepared.Serial)
	if prepared.Type != "" {
		SetPayloadValue(&step.With.Payload, "type", prepared.Type)
	}
	SetConfigValue(&step.With.Config, "runner_id", prepared.RunnerID)
	SetConfigValue(&step.With.Config, workflowengine.StepIDConfigKey, step.ID)
	SetConfigValue(&step.With.Config, "run_identifier", runIdentifier)
	SetConfigValue(&step.With.Config, runnerNamespaceConfigKey, runnerNamespace)
	SetConfigValue(&step.With.Config, pipelineRunConfigKey, map[string]any{
		"namespace":   pipelineRun.Namespace,
		"workflow_id": pipelineRun.WorkflowID,
		"run_id":      pipelineRun.RunID,
	})
	SetConfigValue(
		&step.With.Config,
		pipelineExecutionTimeoutConfigKey,
		executionTimeout.String(),
	)
}

// PrepareMobileDevice sets up one device and installs a wallet version on it
// with the same sequence a mobile-automation step uses. The device is recorded
// in settedDevices before any runner activity, so MobileAutomationCleanupHook
// cleans it whatever fails afterwards.
func PrepareMobileDevice(
	ctx workflow.Context,
	ao workflow.ActivityOptions,
	settedDevices map[string]any,
	req mobiledevice.MobileDeviceRequest,
) (mobiledevice.PreparedMobileDevice, error) {
	// Device lookups run on ctx itself, as in the Prepare a mobile device workflow.
	ctx = workflow.WithActivityOptions(ctx, ao)
	prepared, err := prepareMobileDevice(ctx, &ao, settedDevices, req)
	if err != nil {
		return mobiledevice.PreparedMobileDevice{}, err
	}
	errCode := errorcodes.Codes[errorcodes.UnexpectedActivityOutput]
	if prepared.PackageID == "" {
		return mobiledevice.PreparedMobileDevice{}, workflowengine.NewAppError(
			workflowengine.WorkflowError{
				Code:    errCode.Code,
				Summary: errCode.Description,
				Message: fmt.Sprintf("missing installed package for %s", req.VersionIdentifier),
			},
		)
	}
	// The iOS reset reinstalls the app from this path; an app installed
	// outside Credimi has none.
	if normalizeDeviceType(prepared.Type) == deviceTypeIOSSimulator &&
		prepared.InstallerPath == "" && req.PackageID == "" {
		return mobiledevice.PreparedMobileDevice{}, workflowengine.NewAppError(
			workflowengine.WorkflowError{
				Code:    errCode.Code,
				Summary: errCode.Description,
				Message: fmt.Sprintf("missing installer path for %s", req.VersionIdentifier),
			},
		)
	}
	return prepared, nil
}

// prepareMobileDevice is the device sequence shared by the Prepare a mobile
// device workflow and PrepareMobileDevice. The device's runner, type and serial
// are recorded in settedDevices before anything on the device can fail, so
// cleanup still reaches it.
func prepareMobileDevice(
	ctx workflow.Context,
	ao *workflow.ActivityOptions,
	settedDevices map[string]any,
	req mobiledevice.MobileDeviceRequest,
) (mobiledevice.PreparedMobileDevice, error) {
	payload := &workflows.MobileAutomationWorkflowPipelinePayload{
		DeviceID:  req.DeviceID,
		VersionID: req.VersionIdentifier,
	}
	step := &pipeline.StepSpec{ID: req.StepID}
	mobileCtx := workflow.WithActivityOptions(ctx, *ao)

	deviceMap, err := getOrCreateDeviceMap(getOrCreateDeviceMapInput{
		ctx:           ctx,
		mobileCtx:     mobileCtx,
		ao:            ao,
		payload:       payload,
		settedDevices: settedDevices,
		stepID:        req.StepID,
	})
	if err != nil {
		return mobiledevice.PreparedMobileDevice{}, err
	}
	hostRunnerID, ok := deviceMap["runner_id"].(string)
	if !ok || canonify.NormalizePath(hostRunnerID) == "" {
		errCode := errorcodes.Codes[errorcodes.UnexpectedActivityOutput]
		return mobiledevice.PreparedMobileDevice{}, workflowengine.NewAppError(
			workflowengine.WorkflowError{
				Code:    errCode.Code,
				Summary: errCode.Description,
				Message: fmt.Sprintf(
					"missing or invalid host runner_id for step %s",
					req.StepID,
				),
				Details: map[string]any{"payload": deviceMap},
			},
		)
	}
	mobileAo := mobileRunnerActivityOptions(ao, hostRunnerID)
	mobileCtx = workflow.WithActivityOptions(ctx, mobileAo)

	deviceType := deviceTypeFromMap(deviceMap)
	deviceActivities := activitiesForDeviceType(deviceType)

	serial, ok := deviceMap["serial"].(string)
	if !ok {
		serial = ""
	}
	if err := ensureInitialInstalledAppsTracked(
		mobileCtx,
		req.DeviceID,
		deviceMap,
		serial,
		deviceType,
	); err != nil {
		return mobiledevice.PreparedMobileDevice{}, err
	}

	runnerID := canonify.NormalizePath(hostRunnerID)
	if deviceType == deviceTypeAndroidPhone {
		if err := preparePhysicalAndroidDeviceIfNeeded(
			ctx,
			mobileCtx,
			req.DeviceID,
			serial,
			deviceMap,
		); err != nil {
			return mobiledevice.PreparedMobileDevice{}, err
		}
	}

	installerPath, err := fetchAndInstallAPK(fetchAndInstallAPKInput{
		ctx:           ctx,
		mobileCtx:     mobileCtx,
		step:          step,
		payload:       payload,
		deviceMap:     deviceMap,
		deviceType:    deviceType,
		activities:    deviceActivities,
		runnerID:      runnerID,
		serial:        serial,
		skipInstaller: req.VersionIdentifier == MobileExternalSourceVersionID,
	})
	if err != nil {
		return mobiledevice.PreparedMobileDevice{}, err
	}

	installed, _ := deviceMap["installed"].(map[string]string)
	if req.VersionIdentifier == MobileExternalSourceVersionID && req.PackageID != "" {
		// Once per device: after the baseline cleanup, which would remove the
		// app, and before the Play Store is disabled.
		if req.InstallFromStore && !deviceType.IsIOS() {
			switch held := installed[MobileExternalSourceVersionID]; held {
			case "":
				if err := installFromStore(ctx, mobileCtx, req, serial, deviceType); err != nil {
					return mobiledevice.PreparedMobileDevice{}, err
				}
			case req.PackageID: // installed for an earlier step
			default:
				errCode := errorcodes.Codes[errorcodes.MissingOrInvalidPayload]
				return mobiledevice.PreparedMobileDevice{}, workflowengine.NewNonRetryableAppError(
					workflowengine.WorkflowError{
						Code:    errCode.Code,
						Summary: errCode.Description,
						Message: fmt.Sprintf(
							"device %s already holds store wallet %s, step asks for %s",
							req.DeviceID,
							held,
							req.PackageID,
						),
					},
				)
			}
		}
		if installed == nil {
			installed = make(map[string]string)
			deviceMap["installed"] = installed
		}
		installed[MobileExternalSourceVersionID] = req.PackageID
	}
	return mobiledevice.PreparedMobileDevice{
		RunnerID:      runnerID,
		Serial:        serial,
		Type:          deviceType.String(),
		PackageID:     installed[req.VersionIdentifier],
		InstallerPath: installerPath,
	}, nil
}

func preparePhysicalAndroidDeviceIfNeeded(
	ctx workflow.Context,
	mobileCtx workflow.Context,
	deviceID string,
	serial string,
	deviceMap map[string]any,
) error {
	if workflowengine.AsBool(deviceMap["screen_prepared"]) {
		return nil
	}

	setupActivity := activities.NewSetupMobileDeviceActivity()
	var setupResult workflowengine.ActivityResult
	if err := workflow.ExecuteActivity(
		mobileCtx,
		setupActivity.Name(),
		workflowengine.ActivityInput{
			Payload: map[string]any{
				"device_id":   deviceID,
				"device_name": deviceID,
				"type":        deviceTypeAndroidPhone.String(),
				"serial":      serial,
			},
			Config: workflowengine.ActivityTelemetryConfig(mobileCtx, nil),
		},
	).Get(ctx, &setupResult); err != nil {
		return err
	}

	output, ok := setupResult.Output.(map[string]any)
	if !ok {
		return unexpectedPhysicalDeviceSetupOutput(deviceID, setupResult.Output)
	}
	originalStayAwake, ok := output["original_stay_awake"].(string)
	if !ok || strings.TrimSpace(originalStayAwake) == "" ||
		!workflowengine.AsBool(output["screen_prepared"]) {
		return unexpectedPhysicalDeviceSetupOutput(deviceID, setupResult.Output)
	}

	deviceMap["screen_prepared"] = true
	deviceMap["original_stay_awake"] = originalStayAwake
	// Optional: the runner raises the screen timeout for the run when it can
	// and reports the value to restore at cleanup.
	if originalScreenOffTimeout, ok := output["original_screen_off_timeout"].(string); ok &&
		strings.TrimSpace(originalScreenOffTimeout) != "" {
		deviceMap["original_screen_off_timeout"] = originalScreenOffTimeout
	}
	return nil
}

func unexpectedPhysicalDeviceSetupOutput(runnerID string, output any) error {
	errCode := errorcodes.Codes[errorcodes.UnexpectedActivityOutput]
	return workflowengine.NewAppError(
		workflowengine.WorkflowError{
			Code:    errCode.Code,
			Summary: errCode.Description,
			Message: fmt.Sprintf("invalid physical device setup response for runner %s", runnerID),
			Details: map[string]any{"payload": output},
		},
	)
}

func decodeAndValidatePayload(
	step *pipeline.StepSpec,
) (*workflows.MobileAutomationWorkflowPipelinePayload, error) {
	errCode := errorcodes.Codes[errorcodes.MissingOrInvalidPayload]
	if len(step.With.Payload) == 0 {
		return nil, workflowengine.NewAppError(
			workflowengine.WorkflowError{
				Code:    errCode.Code,
				Summary: errCode.Description,
				Message: fmt.Sprintf(
					"missing payload for step %s: expected with.action_id or with.payload.action_id",
					step.ID,
				),
			},
		)
	}
	payload, err := workflowengine.DecodePayload[workflows.MobileAutomationWorkflowPipelinePayload](
		step.With.Payload,
	)
	if err != nil {
		return nil, workflowengine.NewAppError(
			workflowengine.WorkflowError{
				Code:    errCode.Code,
				Summary: errCode.Description,
				Message: fmt.Sprintf(
					"error decoding payload for step %s: %s",
					step.ID,
					err.Error(),
				),
			},
		)
	}

	normalizeMobileAutomationPayloadIDs(step, &payload)

	if payload.VersionID == "" {
		return nil, workflowengine.NewAppError(
			workflowengine.WorkflowError{
				Code:    errCode.Code,
				Summary: errCode.Description,
				Message: fmt.Sprintf("missing or invalid version_id for step %s", step.ID),
			},
		)
	}
	// If action_code is NOT present -> action_id is REQUIRED
	if payload.ActionCode == "" {
		if payload.ActionID == "" {
			return nil, workflowengine.NewAppError(
				workflowengine.WorkflowError{
					Code:    errCode.Code,
					Summary: errCode.Description,
					Message: fmt.Sprintf("missing or invalid action_id for step %s", step.ID),
				},
			)
		}
	}

	return &payload, nil
}

func normalizeMobileAutomationPayloadIDs(
	step *pipeline.StepSpec,
	payload *workflows.MobileAutomationWorkflowPipelinePayload,
) {
	if payload.ActionID != "" {
		payload.ActionID = canonify.NormalizePath(payload.ActionID)
		SetPayloadValue(&step.With.Payload, "action_id", payload.ActionID)
	}
	if payload.VersionID != "" {
		payload.VersionID = canonify.NormalizePath(payload.VersionID)
		SetPayloadValue(&step.With.Payload, "version_id", payload.VersionID)
	}
}

func getOrCreateDeviceMap(
	input getOrCreateDeviceMapInput,
) (map[string]any, error) {
	deviceInfo, exists := input.settedDevices[input.payload.DeviceID]
	var deviceMap map[string]any
	if exists {
		deviceMap = deviceInfo.(map[string]any)
		return deviceMap, nil
	}

	deviceMap = map[string]any{
		"installed": make(map[string]string),
		"recording": false,
	}
	input.settedDevices[input.payload.DeviceID] = deviceMap

	if err := setupNewDevice(setupNewDeviceInput{
		ctx:       input.ctx,
		mobileCtx: input.mobileCtx,
		ao:        input.ao,
		payload:   input.payload,
		deviceMap: deviceMap,
		stepID:    input.stepID,
	}); err != nil {
		return nil, err
	}

	return deviceMap, nil
}

func setupNewDevice(
	input setupNewDeviceInput,
) error {
	runnerID, deviceType, serial, err := fetchRunnerInfo(fetchRunnerInfoInput{
		ctx:     input.ctx,
		payload: input.payload,
		stepID:  input.stepID,
	})
	if err != nil {
		return err
	}
	mobileCtx := workflow.WithActivityOptions(
		input.ctx,
		// Setup runs on the selected runner queue, but must retain the pipeline's
		// activity retry policy. Passing nil here silently dropped that policy,
		// causing Temporal's unlimited default retries for setup failures.
		mobileRunnerActivityOptions(input.ao, runnerID),
	)

	input.deviceMap["type"] = deviceType.String()
	input.deviceMap["runner_id"] = runnerID
	input.deviceMap["serial"] = serial

	deviceActivities := activitiesForDeviceType(deviceType)
	if deviceType.IsManagedEmulator() {
		name, newSerial, err := startManagedDevice(startManagedDeviceInput{
			ctx:        input.ctx,
			mobileCtx:  mobileCtx,
			deviceType: deviceType,
			activities: deviceActivities,
			payload:    input.payload,
			stepID:     input.stepID,
		})
		if err != nil {
			return err
		}
		if newSerial != "" {
			serial = newSerial
		}
		input.deviceMap["name"] = name
	}

	input.deviceMap["type"] = deviceType.String()
	input.deviceMap["runner_id"] = runnerID
	input.deviceMap["serial"] = serial

	var initialInstalledApps []string
	if deviceType == deviceTypeAndroidPhone {
		initialInstalledApps, err = preparePhysicalAndroidAppsOnRunner(
			mobileCtx,
			input.payload.DeviceID,
			serial,
		)
	} else {
		initialInstalledApps, err = listInstalledAppsOnRunner(
			mobileCtx,
			input.payload.DeviceID,
			serial,
			deviceType.String(),
		)
	}
	if err != nil {
		return err
	}
	input.deviceMap["initial_installed_apps"] = initialInstalledApps

	return nil
}

func fetchRunnerInfo(
	input fetchRunnerInfoInput,
) (string, mobileDeviceType, string, error) {
	errCode := errorcodes.Codes[errorcodes.UnexpectedActivityOutput]

	runnerReq := workflowengine.ActivityInput{
		Payload: activities.GetMobileDeviceInput{
			DeviceIdentifier: input.payload.DeviceID,
		},
	}

	var runnerRes workflowengine.ActivityResult
	if err := workflow.ExecuteActivity(input.ctx, activities.GetMobileDeviceActivityName, runnerReq).
		Get(input.ctx, &runnerRes); err != nil {
		return "", "", "", err
	}

	device, err := workflowengine.DecodePayload[activities.MobileDeviceInfo](runnerRes.Output)
	if err != nil {
		return "", "", "", workflowengine.NewAppError(
			workflowengine.WorkflowError{
				Code:    errCode.Code,
				Summary: errCode.Description,
				Message: fmt.Sprintf(
					"invalid mobile device output for step %s: %v",
					input.stepID,
					err,
				),
				Details: map[string]any{"payload": runnerRes.Output},
			},
		)
	}

	// The address is only checked here, so a misconfigured runner fails the
	// step before any device work; runner calls resolve it from the record.
	if device.RunnerURL == "" {
		return "", "", "", workflowengine.NewAppError(
			workflowengine.WorkflowError{
				Code:    errCode.Code,
				Summary: errCode.Description,
				Message: fmt.Sprintf("missing or invalid runner_url for step %s", input.stepID),
				Details: map[string]any{"payload": device},
			},
		)
	}
	if err := validateRunnerURL(device.RunnerURL, input.stepID, device); err != nil {
		return "", "", "", err
	}

	deviceType := normalizeDeviceType(device.Type)
	if deviceType == "" {
		return "", "", "", workflowengine.NewAppError(
			workflowengine.WorkflowError{
				Code:    errCode.Code,
				Summary: errCode.Description,
				Message: fmt.Sprintf("missing or invalid device type for step %s", input.stepID),
				Details: map[string]any{"payload": device},
			},
		)
	}

	runnerID := canonify.NormalizePath(device.RunnerID)
	if runnerID == "" {
		return "", "", "", workflowengine.NewAppError(
			workflowengine.WorkflowError{
				Code:    errCode.Code,
				Summary: errCode.Description,
				Message: fmt.Sprintf("missing or invalid host runner_id for step %s", input.stepID),
				Details: map[string]any{"payload": device},
			},
		)
	}

	return runnerID, deviceType, device.Serial, nil
}

func validateRunnerURL(runnerURL string, stepID string, details any) error {
	parsedURL, err := url.Parse(runnerURL)
	if err == nil && parsedURL != nil &&
		(parsedURL.Scheme == "http" || parsedURL.Scheme == "https") &&
		parsedURL.Host != "" {
		return nil
	}

	errCode := errorcodes.Codes[errorcodes.UnexpectedActivityOutput]
	return workflowengine.NewAppError(
		workflowengine.WorkflowError{
			Code:    errCode.Code,
			Summary: errCode.Description,
			Message: fmt.Sprintf("missing or invalid runner_url for step %s", stepID),
			Details: map[string]any{"payload": details},
		},
	)
}

func startManagedDevice(
	input startManagedDeviceInput,
) (string, string, error) {
	errCode := errorcodes.Codes[errorcodes.UnexpectedActivityOutput]

	startResult := workflowengine.ActivityResult{}
	startInput := workflowengine.ActivityInput{
		Payload: map[string]any{
			"device_id":   input.payload.DeviceID,
			"device_name": input.payload.DeviceID,
			"type":        input.deviceType.String(),
		},
		Config: workflowengine.ActivityTelemetryConfig(input.mobileCtx, nil),
	}
	err := workflow.ExecuteActivity(input.mobileCtx, input.activities.Start, startInput).
		Get(input.ctx, &startResult)
	if err != nil {
		return "", "", err
	}

	var serial string

	body, ok := startResult.Output.(map[string]any)
	if !ok {
		return "", "", workflowengine.NewAppError(
			workflowengine.WorkflowError{
				Code:    errCode.Code,
				Summary: errCode.Description,
				Message: fmt.Sprintf(
					"%s: invalid response format for step %s",
					errCode.Description,
					input.stepID,
				),
				Details: map[string]any{"payload": startResult.Output},
			},
		)
	}

	if serialValue, exists := body["serial"]; exists && serialValue != nil {
		serial, ok = serialValue.(string)
		if !ok {
			return "", "", workflowengine.NewAppError(
				workflowengine.WorkflowError{
					Code:    errCode.Code,
					Summary: errCode.Description,
					Message: fmt.Sprintf(
						"%s: invalid serial in response for step %s",
						errCode.Description,
						input.stepID,
					),
					Details: map[string]any{"payload": startResult.Output},
				},
			)
		}
	}

	name, ok := body["name"].(string)
	if !ok {
		return "", "", workflowengine.NewAppError(
			workflowengine.WorkflowError{
				Code:    errCode.Code,
				Summary: errCode.Description,
				Message: fmt.Sprintf(
					"%s: missing name in response for step %s",
					errCode.Description,
					input.stepID,
				),
				Details: map[string]any{"payload": startResult.Output},
			},
		)
	}

	return name, serial, nil
}

func listInstalledAppsOnRunner(
	mobileCtx workflow.Context,
	deviceID string,
	serial string,
	deviceType string,
) ([]string, error) {
	var result workflowengine.ActivityResult
	if err := workflow.ExecuteActivity(
		mobileCtx,
		activities.NewListInstalledAppsActivity().Name(),
		workflowengine.ActivityInput{
			Payload: map[string]any{
				"device_id": deviceID,
				"serial":    serial,
				"type":      deviceType,
			},
		},
	).Get(mobileCtx, &result); err != nil {
		return nil, err
	}
	return workflowengine.AsSliceOfStrings(result.Output), nil
}

func preparePhysicalAndroidAppsOnRunner(
	mobileCtx workflow.Context,
	deviceID, serial string,
) ([]string, error) {
	var result workflowengine.ActivityResult
	if err := workflow.ExecuteActivity(
		mobileCtx,
		activities.NewPreparePhysicalAndroidAppsActivity().Name(),
		workflowengine.ActivityInput{
			Payload: map[string]any{"device_id": deviceID, "serial": serial},
		},
	).Get(mobileCtx, &result); err != nil {
		return nil, err
	}
	return workflowengine.AsSliceOfStrings(result.Output), nil
}

func ensureInitialInstalledAppsTracked(
	mobileCtx workflow.Context,
	deviceID string,
	deviceMap map[string]any,
	serial string,
	deviceType mobileDeviceType,
) error {
	if _, ok := deviceMap["initial_installed_apps"]; ok {
		return nil
	}

	var initialInstalledApps []string
	var err error
	if deviceType == deviceTypeAndroidPhone {
		initialInstalledApps, err = preparePhysicalAndroidAppsOnRunner(mobileCtx, deviceID, serial)
	} else {
		initialInstalledApps, err = listInstalledAppsOnRunner(
			mobileCtx,
			deviceID,
			serial,
			deviceType.String(),
		)
	}
	if err != nil {
		return err
	}
	deviceMap["initial_installed_apps"] = initialInstalledApps

	return nil
}

// fetchAndInstallAPK asks the runner for the installer of the step's wallet
// version and installs it, returning the installer's runner-host path (empty
// when the installer is skipped). The action code is already in the payload,
// resolved by resolveStoredMobileActions or written inline.
func fetchAndInstallAPK(
	input fetchAndInstallAPKInput,
) (string, error) {
	if input.skipInstaller {
		return "", nil
	}
	body := map[string]any{
		"version_identifier": input.payload.VersionID,
		"platform":           installerPlatformForDeviceType(input.deviceType),
		"device_identifier":  input.payload.DeviceID,
	}

	req := workflowengine.ActivityInput{
		Payload: activities.MobileRunnerHTTPActivityPayload{
			Method:   http.MethodPost,
			RunnerID: input.runnerID,
			Path:     "/credimi/installer-action",
			Headers: map[string]string{
				workflowengine.HTTPHeaderContentType: workflowengine.MIMEApplicationJSON,
			},
			Body:           body,
			Timeout:        "300",
			ExpectedStatus: 200,
		},
	}

	var res workflowengine.ActivityResult
	runnerHTTPActivity := activities.NewMobileRunnerHTTPActivity(nil)
	if err := workflow.ExecuteActivity(input.ctx, runnerHTTPActivity.Name(), req).
		Get(input.ctx, &res); err != nil {
		return "", err
	}

	responseBody, err := parseInstallerActionResponseBody(res, input.step)
	if err != nil {
		return "", err
	}
	apkPath, versionIdentifier, err := parseInstallerResponse(responseBody, input.step)
	if err != nil {
		return "", err
	}

	if err := installAppIfNeeded(installAppIfNeededInput{
		mobileCtx:  input.mobileCtx,
		deviceID:   input.payload.DeviceID,
		deviceMap:  input.deviceMap,
		appPath:    apkPath,
		versionID:  versionIdentifier,
		serial:     input.serial,
		stepID:     input.step.ID,
		deviceType: input.deviceType,
		activities: input.activities,
	}); err != nil {
		return "", err
	}

	return apkPath, nil
}

func parseInstallerActionResponseBody(
	res workflowengine.ActivityResult,
	step *pipeline.StepSpec,
) (map[string]any, error) {
	errCode := errorcodes.Codes[errorcodes.UnexpectedActivityOutput]

	body, ok := res.Output.(map[string]any)["body"].(map[string]any)
	if !ok {
		return nil, workflowengine.NewAppError(
			workflowengine.WorkflowError{
				Code:    errCode.Code,
				Summary: errCode.Description,
				Message: fmt.Sprintf("invalid HTTP response format for step %s", step.ID),
				Details: map[string]any{"payload": res.Output},
			},
		)
	}

	return body, nil
}

func parseInstallerResponse(
	body map[string]any,
	step *pipeline.StepSpec,
) (string, string, error) {
	errCode := errorcodes.Codes[errorcodes.UnexpectedActivityOutput]

	apkPath, ok := body["installer_path"].(string)
	if !ok {
		return "", "", workflowengine.NewAppError(
			workflowengine.WorkflowError{
				Code:    errCode.Code,
				Summary: errCode.Description,
				Message: fmt.Sprintf(
					"%s: missing installer_path in response for step %s",
					errCode.Description,
					step.ID,
				),
				Details: map[string]any{"payload": body},
			},
		)
	}

	versionIdentifier, ok := body["version_id"].(string)
	if !ok {
		return "", "", workflowengine.NewAppError(
			workflowengine.WorkflowError{
				Code:    errCode.Code,
				Summary: errCode.Description,
				Message: fmt.Sprintf(
					"%s: missing version_id in response for step %s",
					errCode.Description,
					step.ID,
				),
				Details: map[string]any{"payload": body},
			},
		)
	}
	return apkPath, versionIdentifier, nil
}

func installAppIfNeeded(
	input installAppIfNeededInput,
) error {
	installed, ok := input.deviceMap["installed"].(map[string]string)
	if !ok {
		installed = make(map[string]string)
	}

	if _, ok := installed[input.versionID]; !ok {
		installPayload := map[string]any{
			"device_id":                        input.deviceID,
			input.activities.InstallAssetField: input.appPath,
			"serial":                           input.serial,
			"type":                             input.deviceType.String(),
		}
		installInput := workflowengine.ActivityInput{
			Payload: installPayload,
			Config:  workflowengine.ActivityTelemetryConfig(input.mobileCtx, nil),
		}
		installOutput := workflowengine.ActivityResult{}
		installCtx := workflow.WithActivityOptions(
			input.mobileCtx,
			withDeviceRebootBudget(workflow.GetActivityOptions(input.mobileCtx)),
		)
		if err := workflow.ExecuteActivity(installCtx, input.activities.Install, installInput).
			Get(input.mobileCtx, &installOutput); err != nil {
			return err
		}
		finalOutput := installOutput
		if input.activities.PostInstall != "" {
			postInstallOutput := workflowengine.ActivityResult{}
			if err := workflow.ExecuteActivity(input.mobileCtx, input.activities.PostInstall, installInput).
				Get(input.mobileCtx, &postInstallOutput); err != nil {
				return err
			}
			finalOutput = postInstallOutput
		}

		packageID, ok := finalOutput.Output.(map[string]any)["package_id"].(string)
		if !ok {
			errCode := errorcodes.Codes[errorcodes.UnexpectedActivityOutput]
			return workflowengine.NewAppError(
				workflowengine.WorkflowError{
					Code:    errCode.Code,
					Summary: errCode.Description,
					Message: fmt.Sprintf(
						"%s: missing package_id in response for step %s",
						errCode.Description,
						input.stepID,
					),
					Details: map[string]any{"payload": finalOutput.Output},
				},
			)
		}
		installed[input.versionID] = packageID
		input.deviceMap["installed"] = installed
	}

	return nil
}

func startDeviceLogForDevices(input deviceCaptureInput) error {
	for deviceID, dev := range input.settedDevices {
		deviceMap := dev.(map[string]any)
		if workflowengine.AsBool(deviceMap["device_log"]) {
			continue
		}

		result, err := startDeviceCapture(startRecordingForDeviceInput{
			ctx:           input.ctx,
			deviceID:      deviceID,
			deviceMap:     deviceMap,
			ao:            input.ao,
			runIdentifier: input.runIdentifier,
		}, activitiesForDeviceType(deviceTypeFromMap(deviceMap)).StartDeviceLog)
		if err != nil {
			return err
		}
		if err := extractAndStoreDeviceLogInfo(result, deviceMap, deviceID); err != nil {
			return err
		}
	}
	return nil
}

func startRecordingForDevices(input deviceCaptureInput) error {
	for deviceID, dev := range input.settedDevices {
		deviceMap := dev.(map[string]any)
		if workflowengine.AsBool(deviceMap["recording"]) {
			continue
		}

		if err := startRecordingForDevice(startRecordingForDeviceInput{
			ctx:           input.ctx,
			deviceID:      deviceID,
			deviceMap:     deviceMap,
			ao:            input.ao,
			runIdentifier: input.runIdentifier,
		}); err != nil {
			return err
		}
	}
	return nil
}

func disablePlayStoreForDevices(
	input disablePlayStoreForDevicesInput,
) error {
	for deviceID, dev := range input.settedDevices {
		deviceMap := dev.(map[string]any)
		if wasPlayStoreDisabled(deviceMap) {
			continue
		}

		deviceType := deviceTypeFromMap(deviceMap)
		if deviceType.IsIOS() {
			continue
		}

		serial, ok := deviceMap["serial"].(string)
		if !ok || serial == "" {
			errCode := errorcodes.Codes[errorcodes.MissingOrInvalidPayload]
			return workflowengine.NewAppError(
				workflowengine.WorkflowError{
					Code:    errCode.Code,
					Summary: errCode.Description,
					Message: fmt.Sprintf("missing serial for device %s", deviceID),
				},
			)
		}

		hostRunnerID, ok := mobileDeviceHostRunnerID(deviceMap)
		if !ok {
			return missingDeviceHostRunnerID(deviceID, deviceMap)
		}
		mobileAO := mobileRunnerActivityOptions(input.ao, hostRunnerID)
		mobileCtx := workflow.WithActivityOptions(input.ctx, mobileAO)

		if err := workflow.ExecuteActivity(
			mobileCtx,
			activities.NewDisableAndroidPlayStoreActivity().Name(),
			workflowengine.ActivityInput{
				Payload: map[string]any{
					"device_id": deviceID,
					"serial":    serial,
				},
			},
		).Get(mobileCtx, nil); err != nil {
			return err
		}

		deviceMap["play_store_disabled"] = true
	}

	return nil
}

func startRecordingForDevice(
	input startRecordingForDeviceInput,
) error {
	deviceActivities := activitiesForDeviceType(deviceTypeFromMap(input.deviceMap))
	recordResult, err := startDeviceCapture(input, deviceActivities.StartRecording)
	if err != nil {
		return err
	}

	return extractAndStoreRecordingInfo(recordResult, input.deviceMap, input.deviceID)
}

// startDeviceCapture runs a capture start activity on the runner hosting the device.
func startDeviceCapture(
	input startRecordingForDeviceInput,
	activityName string,
) (workflowengine.ActivityResult, error) {
	errCode := errorcodes.Codes[errorcodes.MissingOrInvalidPayload]

	serial, ok := input.deviceMap["serial"].(string)
	if !ok || serial == "" {
		return workflowengine.ActivityResult{}, workflowengine.NewAppError(
			workflowengine.WorkflowError{
				Code:    errCode.Code,
				Summary: errCode.Description,
				Message: fmt.Sprintf("missing serial for device %s", input.deviceID),
			},
		)
	}

	hostRunnerID, ok := mobileDeviceHostRunnerID(input.deviceMap)
	if !ok {
		return workflowengine.ActivityResult{}, missingDeviceHostRunnerID(
			input.deviceID,
			input.deviceMap,
		)
	}
	mobileAO := mobileRunnerActivityOptions(input.ao, hostRunnerID)
	mobileCtx := workflow.WithActivityOptions(input.ctx, mobileAO)

	var result workflowengine.ActivityResult
	err := workflow.ExecuteActivity(
		mobileCtx,
		activityName,
		workflowengine.ActivityInput{
			Payload: map[string]any{
				"device_id":   input.deviceID,
				"serial":      serial,
				"workflow_id": recordingWorkspaceID(mobileCtx, input.runIdentifier),
			},
			Config: workflowengine.ActivityTelemetryConfig(mobileCtx, nil),
		},
	).Get(mobileCtx, &result)
	return result, err
}

func extractAndStoreDeviceLogInfo(
	result workflowengine.ActivityResult,
	deviceMap map[string]any,
	deviceID string,
) error {
	output, _ := result.Output.(map[string]any)
	logPath, _ := output["log_path"].(string)
	logPID, _ := output["log_process_pid"].(float64)
	if logPath == "" || logPID == 0 {
		errCode := errorcodes.Codes[errorcodes.MissingOrInvalidPayload]
		return workflowengine.NewAppError(
			workflowengine.WorkflowError{
				Code:    errCode.Code,
				Summary: errCode.Description,
				Message: fmt.Sprintf(
					"%s: missing log_path or log_process_pid in start device log response for device %s",
					errCode.Description,
					deviceID,
				),
				Details: map[string]any{"payload": result.Output},
			},
		)
	}

	deviceMap["device_log"] = true
	deviceMap["log_path"] = logPath
	deviceMap["device_log_pid"] = int(logPID)
	return nil
}

func recordingWorkspaceID(ctx workflow.Context, runIdentifier string) string {
	if runIdentifier = strings.TrimSpace(runIdentifier); runIdentifier != "" {
		return runIdentifier
	}
	return workflow.GetInfo(ctx).WorkflowExecution.ID
}

func extractAndStoreRecordingInfo(
	recordResult workflowengine.ActivityResult,
	deviceMap map[string]any,
	deviceID string,
) error {
	errCode := errorcodes.Codes[errorcodes.MissingOrInvalidPayload]
	deviceType := deviceTypeFromMap(deviceMap)
	output, ok := recordResult.Output.(map[string]any)
	if !ok {
		return workflowengine.NewAppError(
			workflowengine.WorkflowError{
				Code:    errCode.Code,
				Summary: errCode.Description,
				Message: fmt.Sprintf(
					"%s: invalid start record video response for device %s",
					errCode.Description,
					deviceID,
				),
				Details: map[string]any{"payload": recordResult.Output},
			},
		)
	}

	recordingProcessPID, ok := output["recording_process_pid"].(float64)
	if !ok {
		return workflowengine.NewAppError(
			workflowengine.WorkflowError{
				Code:    errCode.Code,
				Summary: errCode.Description,
				Message: fmt.Sprintf(
					"%s: missing recording_process in start record video response for device %s",
					errCode.Description,
					deviceID,
				),
				Details: map[string]any{"payload": recordResult.Output},
			},
		)
	}

	ffmpegPID := float64(0)
	if !deviceType.IsIOS() {
		ffmpegPID, ok = output["ffmpeg_process_pid"].(float64)
		if !ok {
			return workflowengine.NewAppError(
				workflowengine.WorkflowError{
					Code:    errCode.Code,
					Summary: errCode.Description,
					Message: fmt.Sprintf(
						"%s: missing ffmpeg_process in start record video response for device %s",
						errCode.Description,
						deviceID,
					),
					Details: map[string]any{"payload": recordResult.Output},
				},
			)
		}
	}

	videoPath, ok := output["video_path"].(string)
	if !ok {
		return workflowengine.NewAppError(
			workflowengine.WorkflowError{
				Code:    errCode.Code,
				Summary: errCode.Description,
				Message: fmt.Sprintf(
					"%s: missing video_path in start record video response for device %s",
					errCode.Description,
					deviceID,
				),
				Details: map[string]any{"payload": recordResult.Output},
			},
		)
	}

	deviceMap["recording_process_pid"] = int(recordingProcessPID)
	deviceMap["recording_ffmpeg_pid"] = int(ffmpegPID)
	deviceMap["recording"] = true
	deviceMap["video_path"] = videoPath

	return nil
}

func MobileAutomationCleanupHook(
	ctx workflow.Context,
	_ *pipeline.WorkflowDefinition,
	ao *workflow.ActivityOptions,
	config map[string]any,
	runData map[string]any,
	output *map[string]any,
) error {
	ctx, _ = workflow.NewDisconnectedContext(ctx)
	logger := workflow.GetLogger(ctx)
	mobileAo := *ao

	var cleanupErrs []error

	devices, _ := runData["setted_devices"].(map[string]any)

	runIdentifier, ok := runData["run_identifier"].(string)
	if !ok || runIdentifier == "" {
		cleanupErrs = append(
			cleanupErrs,
			workflowengine.NewAppError(
				workflowengine.WorkflowError{
					Code:    errorcodes.Codes[errorcodes.MissingOrInvalidPayload].Code,
					Summary: errorcodes.Codes[errorcodes.MissingOrInvalidPayload].Description,
					Message: "missing run_identifier in run data",
				},
			),
		)
	}

	for deviceID, raw := range devices {
		if shouldSkipDeviceCleanup(runData, deviceID) {
			appendCleanupWarning(
				output,
				fmt.Sprintf(
					"device cleanup skipped for %s because pipeline cancellation policy requested it",
					deviceID,
				),
			)
			continue
		}
		if err := cleanupDevice(cleanupDeviceInput{
			ctx:           ctx,
			deviceID:      deviceID,
			raw:           raw,
			mobileAo:      &mobileAo,
			runIdentifier: runIdentifier,
			output:        output,
			cleanupErrs:   &cleanupErrs,
			logger:        logger,
		}); err != nil {
			cleanupErrs = append(cleanupErrs, err)
		}
	}

	if len(cleanupErrs) > 0 {
		errCode := errorcodes.Codes[errorcodes.PipelineExecutionError]
		return workflowengine.NewAppError(
			workflowengine.WorkflowError{
				Code:    errCode.Code,
				Summary: errCode.Description,
				Message: "one or more errors occurred during mobile automation cleanup",
				Details: map[string]any{"payload": cleanupErrs},
			},
		)
	}

	return nil
}

func isSemaphoreManagedRun(config map[string]any) bool {
	if config == nil {
		return false
	}
	ticketID, ok := config[mobileDeviceSemaphoreTicketIDConfigKey].(string)
	return ok && ticketID != ""
}

// validateTicketCoversDevices refuses any device the run's queue ticket did not
// lock. The queue access-checks and locks only the devices of the pipeline it
// starts, so a child pipeline, which inherits the parent's ticket, may use only
// devices its parent lists. A missing list covers no device.
func validateTicketCoversDevices(config map[string]any, deviceIDs []string) error {
	covered := make(map[string]struct{})
	for _, id := range workflowengine.AsSliceOfStrings(config[mobileDeviceSemaphoreDeviceIDsKey]) {
		covered[canonify.NormalizePath(id)] = struct{}{}
	}
	for _, deviceID := range deviceIDs {
		deviceID = canonify.NormalizePath(deviceID)
		if _, ok := covered[deviceID]; ok {
			continue
		}
		errCode := errorcodes.Codes[errorcodes.MissingOrInvalidConfig]
		return workflowengine.NewNonRetryableAppError(
			workflowengine.WorkflowError{
				Code:    errCode.Code,
				Summary: errCode.Description,
				Message: fmt.Sprintf(
					"device %s is not covered by the run's queue ticket: "+
						"a child pipeline may use only devices its parent pipeline lists",
					deviceID,
				),
			},
		)
	}
	return nil
}

func mobileRunnerActivityOptions(
	input *workflow.ActivityOptions,
	hostRunnerID string,
) workflow.ActivityOptions {
	var options workflow.ActivityOptions
	if input != nil {
		options = *input
	}
	if options.HeartbeatTimeout == 0 {
		options.HeartbeatTimeout = parseDurationOrDefault("", DefaultActivityHeartbeatTimeout)
	}
	if options.StartToCloseTimeout == 0 && options.ScheduleToCloseTimeout == 0 {
		options.StartToCloseTimeout = parseDurationOrDefault("", DefaultActivityStartTimeout)
	}
	if options.ScheduleToStartTimeout == 0 {
		options.ScheduleToStartTimeout = 30 * time.Second
	}
	options.TaskQueue = mobileRunnerTaskQueue(hostRunnerID)
	return options
}

// deviceRebootAttemptTimeout is the minimum time per attempt for runner
// activities that may reboot an Android device to free its exhausted app UIDs
// (APK install and device cleanup). A reboot and the wait until the device is
// usable again take a few minutes; the runner bounds the wait at 4 minutes.
// Only USB phones are rebooted: Wi-Fi phones would lose wireless debugging.
const deviceRebootAttemptTimeout = 10 * time.Minute

// withDeviceRebootBudget raises the timeouts of options so one attempt can
// reboot the device and a retry still fits in the schedule-to-close budget.
func withDeviceRebootBudget(options workflow.ActivityOptions) workflow.ActivityOptions {
	if options.StartToCloseTimeout != 0 &&
		options.StartToCloseTimeout < deviceRebootAttemptTimeout {
		options.StartToCloseTimeout = deviceRebootAttemptTimeout
	}
	if options.ScheduleToCloseTimeout != 0 &&
		options.ScheduleToCloseTimeout < 2*deviceRebootAttemptTimeout {
		options.ScheduleToCloseTimeout = 2 * deviceRebootAttemptTimeout
	}
	return options
}

func shouldSkipDeviceCleanup(runData map[string]any, deviceID string) bool {
	rawPolicy, ok := runData[pipelineCancellationPolicyRunDataKey]
	if !ok {
		return false
	}

	policy, ok := rawPolicy.(pipeline.PipelineCancellationPolicy)
	if !ok || !policy.SkipDeviceCleanup {
		return false
	}

	if len(policy.SkipDeviceCleanupIDs) == 0 {
		return true
	}

	for _, skipDeviceID := range policy.SkipDeviceCleanupIDs {
		if skipDeviceID == deviceID {
			return true
		}
	}

	return false
}

func cleanupDevice(
	input cleanupDeviceInput,
) error {
	deviceMap, err := parseDeviceMap(input.deviceID, input.raw)
	if err != nil {
		*input.cleanupErrs = append(*input.cleanupErrs, err)
	}
	if name, _ := deviceMap["name"].(string); name == "" &&
		deviceTypeFromMap(deviceMap).IsManagedEmulator() {
		// Only devices tracked from the start of setup get here: the emulator
		// never started, so there is no clone to delete.
		appendCleanupWarning(
			input.output,
			fmt.Sprintf("device cleanup skipped for %s because it never started", input.deviceID),
		)
		return nil
	}

	deviceType, serial, name, packages, err := extractDeviceInfo(input.deviceID, deviceMap)
	if err != nil {
		*input.cleanupErrs = append(*input.cleanupErrs, err)
	}
	initialInstalledApps, trackInstalledApps := extractInitialInstalledApps(deviceMap)
	reenablePlayStore := wasPlayStoreDisabled(deviceMap)
	if !shouldRunDeviceCleanup(
		deviceType,
		packages,
		initialInstalledApps,
		trackInstalledApps,
		reenablePlayStore,
		deviceMap,
	) {
		deviceMap["cleaned"] = true
		return nil
	}

	hostRunnerID, ok := mobileDeviceHostRunnerID(deviceMap)
	if !ok {
		return missingDeviceHostRunnerID(input.deviceID, deviceMap)
	}
	mobileAo := withDeviceRebootBudget(mobileRunnerActivityOptions(input.mobileAo, hostRunnerID))
	mobileCtx := workflow.WithActivityOptions(input.ctx, mobileAo)

	cleanupDeviceCaptures(cleanupDeviceCapturesInput{
		ctx:         input.ctx,
		mobileCtx:   mobileCtx,
		deviceID:    input.deviceID,
		deviceInfo:  deviceMap,
		runID:       input.runIdentifier,
		output:      input.output,
		cleanupErrs: input.cleanupErrs,
	})
	// Absent when setup could not read or raise the screen timeout, or ran on
	// a runner that does not manage it: send "" so the runner restores nothing.
	originalScreenOffTimeout, _ := deviceMap["original_screen_off_timeout"].(string)
	cleanupPayload := map[string]any{
		"device_id":                   input.deviceID,
		"serial":                      serial,
		"type":                        deviceType,
		"name":                        name,
		"apk_packages":                packages,
		"initial_installed_apps":      initialInstalledApps,
		"track_installed_apps":        trackInstalledApps,
		"reenable_play_store":         reenablePlayStore,
		"manage_screen":               workflowengine.AsBool(deviceMap["screen_prepared"]),
		"original_stay_awake":         workflowengine.AsString(deviceMap["original_stay_awake"]),
		"original_screen_off_timeout": originalScreenOffTimeout,
	}

	if err := workflow.ExecuteActivity(
		mobileCtx,
		activities.NewCleanupDeviceActivity().Name(),
		workflowengine.ActivityInput{
			Payload: cleanupPayload,
			Config:  workflowengine.ActivityTelemetryConfig(mobileCtx, nil),
		},
	).Get(input.ctx, nil); err != nil {
		input.logger.Error(
			"failed ",
			"mobile device cleanup",
			input.deviceID,
			"error",
			err,
		)
		return err
	}

	deviceMap["cleaned"] = true

	return nil
}

func mobileRunnerTaskQueue(hostRunnerID string) string {
	return temporalid.RunnerTaskQueue(canonify.NormalizePath(hostRunnerID))
}

func mobileDeviceHostRunnerID(deviceMap map[string]any) (string, bool) {
	hostRunnerID, ok := deviceMap["runner_id"].(string)
	hostRunnerID = canonify.NormalizePath(hostRunnerID)
	return hostRunnerID, ok && hostRunnerID != ""
}

func missingDeviceHostRunnerID(deviceID string, deviceMap map[string]any) error {
	errCode := errorcodes.Codes[errorcodes.UnexpectedActivityOutput]
	return workflowengine.NewAppError(workflowengine.WorkflowError{
		Code:    errCode.Code,
		Summary: errCode.Description,
		Message: fmt.Sprintf("missing or invalid host runner_id for device %s", deviceID),
		Details: map[string]any{"payload": deviceMap},
	})
}

func normalizeDeviceType(raw string) mobileDeviceType {
	switch strings.TrimSpace(strings.ToLower(raw)) {
	case "emulator", string(deviceTypeAndroidEmulator):
		return deviceTypeAndroidEmulator
	case "physical", string(deviceTypeAndroidPhone):
		return deviceTypeAndroidPhone
	case mobilePlatformIOS, string(deviceTypeIOSSimulator):
		return deviceTypeIOSSimulator
	case string(deviceTypeIOSPhone):
		return deviceTypeIOSPhone
	case string(deviceTypeRedroid):
		return deviceTypeRedroid
	default:
		return mobileDeviceType(strings.TrimSpace(strings.ToLower(raw)))
	}
}

func installerPlatformForDeviceType(deviceType mobileDeviceType) string {
	if deviceType.IsIOS() {
		return mobilePlatformIOS
	}

	return mobilePlatformAndroid
}

func (d mobileDeviceType) String() string {
	return string(d)
}

func (d mobileDeviceType) IsIOS() bool {
	switch d {
	case deviceTypeIOSSimulator, deviceTypeIOSPhone:
		return true
	default:
		return false
	}
}

func (d mobileDeviceType) IsManagedEmulator() bool {
	switch d {
	case deviceTypeAndroidEmulator, deviceTypeRedroid, deviceTypeIOSSimulator:
		return true
	default:
		return false
	}
}

func activitiesForDeviceType(deviceType mobileDeviceType) platformActivities {
	if deviceType.IsIOS() {
		return iosPlatformActivities
	}
	return androidPlatformActivities
}

func deviceTypeFromMap(deviceMap map[string]any) mobileDeviceType {
	return normalizeDeviceType(workflowengine.AsString(deviceMap["type"]))
}

func parseDeviceMap(
	runnerID string,
	raw any,
) (map[string]any, error) {
	errCode := errorcodes.Codes[errorcodes.MissingOrInvalidPayload]
	deviceMap, ok := raw.(map[string]any)
	if !ok {
		return nil, workflowengine.NewAppError(
			workflowengine.WorkflowError{
				Code:    errCode.Code,
				Summary: errCode.Description,
				Message: "error decoding payload for device " + runnerID,
				Details: map[string]any{"payload": raw},
			},
		)
	}
	return deviceMap, nil
}

func extractDeviceInfo(
	runnerID string,
	deviceMap map[string]any,
) (string, string, string, []string, error) {
	errCode := errorcodes.Codes[errorcodes.MissingOrInvalidPayload]

	deviceType, ok := deviceMap["type"].(string)
	if !ok || deviceType == "" {
		return "", "", "", nil, workflowengine.NewAppError(
			workflowengine.WorkflowError{
				Code:    errCode.Code,
				Summary: errCode.Description,
				Message: "error decoding payload for device " + runnerID,
				Details: map[string]any{"payload": deviceMap},
			},
		)
	}

	serial, ok := deviceMap["serial"].(string)
	if !ok || serial == "" {
		return "", "", "", nil, workflowengine.NewAppError(
			workflowengine.WorkflowError{
				Code:    errCode.Code,
				Summary: errCode.Description,
				Message: "error decoding payload for device " + runnerID,
				Details: map[string]any{"payload": deviceMap},
			},
		)
	}

	name, _ := deviceMap["name"].(string)

	var packages []string

	if installed, ok := deviceMap["installed"].(map[string]string); ok {
		for _, pkg := range installed {
			if pkg != "" {
				packages = append(packages, pkg)
			}
		}
	} else {
		return "", "", "", nil, workflowengine.NewAppError(
			workflowengine.WorkflowError{
				Code:    errCode.Code,
				Summary: errCode.Description,
				Message: "error decoding payload for device " + runnerID,
				Details: map[string]any{"payload": deviceMap},
			},
		)
	}

	return deviceType, serial, name, packages, nil
}

func extractInitialInstalledApps(deviceMap map[string]any) ([]string, bool) {
	raw, ok := deviceMap["initial_installed_apps"]
	if !ok {
		return nil, false
	}
	return workflowengine.AsSliceOfStrings(raw), true
}

func wasPlayStoreDisabled(deviceMap map[string]any) bool {
	return workflowengine.AsBool(deviceMap["play_store_disabled"])
}

func shouldRunDeviceCleanup(
	deviceType string,
	packages []string,
	initialInstalledApps []string,
	trackInstalledApps bool,
	reenablePlayStore bool,
	deviceMap map[string]any,
) bool {
	if normalizeDeviceType(deviceType).IsManagedEmulator() {
		return true
	}
	if reenablePlayStore || len(packages) > 0 || trackInstalledApps ||
		len(initialInstalledApps) > 0 {
		return true
	}
	if workflowengine.AsBool(deviceMap["screen_prepared"]) {
		return true
	}
	return workflowengine.AsBool(deviceMap["recording"]) ||
		workflowengine.AsBool(deviceMap["device_log"])
}

// cleanupDeviceCaptures stops the screen recording and the device log of a
// device and stores what they produced. Each capture is best effort: a failed
// one is reported and the other is still stored. Without a video the last
// frame is a screenshot taken when the device log stops.
func cleanupDeviceCaptures(
	input cleanupDeviceCapturesInput,
) {
	recording := workflowengine.AsBool(input.deviceInfo["recording"])
	logging := workflowengine.AsBool(input.deviceInfo["device_log"])
	if !recording && !logging {
		return
	}

	logger := workflow.GetLogger(input.ctx)
	appendErr := func(err error) { *input.cleanupErrs = append(*input.cleanupErrs, err) }

	runnerID, ok := input.deviceInfo["runner_id"].(string)
	if !ok || canonify.NormalizePath(runnerID) == "" {
		appendErr(workflowengine.NewAppError(
			workflowengine.WorkflowError{
				Code:    errorcodes.Codes[errorcodes.MissingOrInvalidPayload].Code,
				Summary: errorcodes.Codes[errorcodes.MissingOrInvalidPayload].Description,
				Message: "missing runner_id for device " + input.deviceID,
			},
		))
		return
	}

	var videoPath, lastFrame, timeline string
	if recording {
		info, err := extractRecordingInfo(input.deviceID, input.deviceInfo)
		if err != nil {
			appendErr(err)
		} else if stopped, err := stopRecording(input.mobileCtx, input.deviceID, info, logger); err != nil {
			appendErr(err)
		} else {
			videoPath = info.videoPath
			lastFrame = stopped.lastFramePath
			timeline = stopped.maestroTimelinePath
		}
	}

	var logPath string
	if logging {
		// The log file is stored even when stopping its process failed.
		logPath, _ = input.deviceInfo["log_path"].(string)
		stopped, err := stopDeviceLog(
			input.mobileCtx,
			input.deviceID,
			input.deviceInfo,
			lastFrame == "",
		)
		if err != nil {
			logger.Error("cleanup: stop device log failed", "error", err)
			appendErr(err)
		} else if lastFrame == "" {
			lastFrame = stopped.lastFramePath
		}
	}

	if videoPath == "" && lastFrame == "" && logPath == "" {
		return
	}
	if err := storeRecordingResults(storeRecordingResultsInput{
		ctx:             input.ctx,
		runnerID:        canonify.NormalizePath(runnerID),
		videoPath:       videoPath,
		lastFrame:       lastFrame,
		logPath:         logPath,
		maestroTimeline: timeline,
		deviceType:      deviceTypeFromMap(input.deviceInfo),
		runID:           input.runID,
		deviceID:        input.deviceID,
		output:          input.output,
		logger:          logger,
	}); err != nil {
		appendErr(err)
	}
}

type deviceLogStopOutput struct {
	lastFramePath string
}

// stopDeviceLog stops the device log capture; with captureLastFrame the runner
// also takes a screenshot to store as the run's last frame.
func stopDeviceLog(
	ctx workflow.Context,
	deviceID string,
	deviceInfo map[string]any,
	captureLastFrame bool,
) (deviceLogStopOutput, error) {
	logPID, _ := deviceInfo["device_log_pid"].(int)
	logPath, _ := deviceInfo["log_path"].(string)
	serial, _ := deviceInfo["serial"].(string)
	if logPID == 0 || logPath == "" || serial == "" {
		errCode := errorcodes.Codes[errorcodes.MissingOrInvalidPayload]
		return deviceLogStopOutput{}, workflowengine.NewAppError(
			workflowengine.WorkflowError{
				Code:    errCode.Code,
				Summary: errCode.Description,
				Message: "missing device_log_pid, log_path or serial for device " + deviceID,
			},
		)
	}

	stopCtx := heartbeatAwareCleanupContext(ctx)
	var stopResult workflowengine.ActivityResult
	if err := workflow.ExecuteActivity(
		stopCtx,
		activitiesForDeviceType(deviceTypeFromMap(deviceInfo)).StopDeviceLog,
		workflowengine.ActivityInput{
			Payload: map[string]any{
				"device_id":          deviceID,
				"serial":             serial,
				"log_process_pid":    logPID,
				"log_path":           logPath,
				"capture_last_frame": captureLastFrame,
			},
			Config: workflowengine.ActivityTelemetryConfig(stopCtx, nil),
		},
	).Get(stopCtx, &stopResult); err != nil {
		return deviceLogStopOutput{}, err
	}

	output, _ := stopResult.Output.(map[string]any)
	lastFramePath, _ := output["last_frame_path"].(string)
	return deviceLogStopOutput{lastFramePath: lastFramePath}, nil
}

type recordingInfo struct {
	deviceType   mobileDeviceType
	activities   platformActivities
	videoPath    string
	recordingPid int
	ffmpegPid    int
}

func extractRecordingInfo(
	deviceID string,
	deviceInfo map[string]any,
) (*recordingInfo, error) {
	errCode := errorcodes.Codes[errorcodes.MissingOrInvalidPayload]
	deviceType := deviceTypeFromMap(deviceInfo)

	videoPath, ok := deviceInfo["video_path"].(string)
	if !ok || videoPath == "" {
		return nil, workflowengine.NewAppError(
			workflowengine.WorkflowError{
				Code:    errCode.Code,
				Summary: errCode.Description,
				Message: "missing video_path for device " + deviceID,
			},
		)
	}

	recordingPid, ok := deviceInfo["recording_process_pid"].(int)
	if !ok || recordingPid == 0 {
		return nil, workflowengine.NewAppError(
			workflowengine.WorkflowError{
				Code:    errCode.Code,
				Summary: errCode.Description,
				Message: "missing recording_process_pid for device " + deviceID,
			},
		)
	}

	if deviceType.IsIOS() {
		return &recordingInfo{
			deviceType:   deviceType,
			activities:   activitiesForDeviceType(deviceType),
			videoPath:    videoPath,
			recordingPid: recordingPid,
		}, nil
	}

	recordingFfmpegPid, ok := deviceInfo["recording_ffmpeg_pid"].(int)
	if !ok || recordingFfmpegPid == 0 {
		return nil, workflowengine.NewAppError(
			workflowengine.WorkflowError{
				Code:    errCode.Code,
				Summary: errCode.Description,
				Message: "missing recording_ffmpeg_pid for device " + deviceID,
			},
		)
	}

	return &recordingInfo{
		deviceType:   deviceType,
		activities:   activitiesForDeviceType(deviceType),
		videoPath:    videoPath,
		recordingPid: recordingPid,
		ffmpegPid:    recordingFfmpegPid,
	}, nil
}

// recordingStopOutput is what the runner reports about a stopped recording.
// maestroTimelinePath is empty when no flow ran while recording.
type recordingStopOutput struct {
	lastFramePath       string
	maestroTimelinePath string
}

func stopRecording(
	ctx workflow.Context,
	deviceID string,
	info *recordingInfo,
	logger log.Logger,
) (recordingStopOutput, error) {
	var stopResult workflowengine.ActivityResult
	stopCtx := heartbeatAwareCleanupContext(ctx)

	stopPayload := map[string]any{
		"device_id":             deviceID,
		"video_path":            info.videoPath,
		"recording_process_pid": info.recordingPid,
		"ffmpeg_process_pid":    info.ffmpegPid,
	}
	stopActivityName := info.activities.StopRecording
	if stopActivityName == "" {
		stopActivityName = activitiesForDeviceType(info.deviceType).StopRecording
	}
	if info.deviceType.IsIOS() {
		stopPayload = map[string]any{
			"device_id":             deviceID,
			"recording_process_pid": info.recordingPid,
			"video_path":            info.videoPath,
		}
	}

	if err := workflow.ExecuteActivity(
		stopCtx,
		stopActivityName,
		workflowengine.ActivityInput{
			Payload: stopPayload,
			Config:  workflowengine.ActivityTelemetryConfig(stopCtx, nil),
		},
	).Get(stopCtx, &stopResult); err != nil {
		logger.Error("cleanup: stop recording failed", "error", err)
		return recordingStopOutput{}, err
	}

	output, _ := stopResult.Output.(map[string]any)
	lastFramePath, ok := output["last_frame_path"].(string)
	if !ok || lastFramePath == "" {
		err := workflowengine.NewAppError(
			workflowengine.WorkflowError{
				Code:    errorcodes.Codes[errorcodes.UnexpectedActivityOutput].Code,
				Summary: errorcodes.Codes[errorcodes.UnexpectedActivityOutput].Description,
				Message: "missing last_frame_path in stop recording result",
				Details: map[string]any{"payload": stopResult.Output},
			},
		)

		return recordingStopOutput{}, err
	}
	timelinePath, _ := output["maestro_timeline_path"].(string)

	return recordingStopOutput{lastFramePath: lastFramePath, maestroTimelinePath: timelinePath}, nil
}

func heartbeatAwareCleanupContext(ctx workflow.Context) workflow.Context {
	ao := workflow.GetActivityOptions(ctx)
	if ao.HeartbeatTimeout > 0 {
		return ctx
	}

	return workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		ScheduleToCloseTimeout: 2 * time.Minute,
		StartToCloseTimeout:    60 * time.Second,
		HeartbeatTimeout:       30 * time.Second,
		RetryPolicy:            &temporal.RetryPolicy{MaximumAttempts: 1},
	})
}

func storeRecordingResults(
	input storeRecordingResultsInput,
) error {
	httpActivity := activities.NewMobileRunnerHTTPActivity(nil)
	var storeResult workflowengine.ActivityResult
	body := map[string]any{
		"run_identifier":    input.runID,
		"device_identifier": input.deviceID,
		"platform":          installerPlatformForDeviceType(input.deviceType),
	}
	// Every artifact is optional: no_video runs and failed captures send only
	// what was produced.
	for key, value := range map[string]string{
		"video_path":            input.videoPath,
		"last_frame_path":       input.lastFrame,
		"log_path":              input.logPath,
		"maestro_timeline_path": input.maestroTimeline,
	} {
		if value != "" {
			body[key] = value
		}
	}

	if err := workflow.ExecuteActivity(
		input.ctx,
		httpActivity.Name(),
		workflowengine.ActivityInput{
			Payload: activities.MobileRunnerHTTPActivityPayload{
				Method:   http.MethodPost,
				RunnerID: input.runnerID,
				Path:     "/credimi/pipeline-result",
				Headers: map[string]string{
					workflowengine.HTTPHeaderContentType: workflowengine.MIMEApplicationJSON,
				},
				Body:           body,
				Timeout:        "300",
				ExpectedStatus: 200,
			},
		},
	).Get(input.ctx, &storeResult); err != nil {
		input.logger.Error("cleanup: store result failed", "error", err)
		return err
	}

	if err := extractAndStoreURLs(
		storeResult,
		input.output,
		input.videoPath != "",
		input.lastFrame != "",
	); err != nil {
		return err
	}

	return nil
}

// extractAndStoreURLs adds the stored video and screenshot URLs to output.
// wantVideo and wantFrame say which of them the upload carried, and so must
// come back.
func extractAndStoreURLs(
	storeResult workflowengine.ActivityResult,
	output *map[string]any,
	wantVideo bool,
	wantFrame bool,
) error {
	body, ok := storeResult.Output.(map[string]any)["body"].(map[string]any)
	if !ok {
		err := workflowengine.NewAppError(
			workflowengine.WorkflowError{
				Code:    errorcodes.Codes[errorcodes.UnexpectedActivityOutput].Code,
				Summary: errorcodes.Codes[errorcodes.UnexpectedActivityOutput].Description,
				Message: "missing body in store result",
				Details: map[string]any{"payload": storeResult.Output},
			},
		)

		return err
	}

	resultURLs := workflowengine.AsSliceOfStrings(body["result_urls"])
	frameURLs := workflowengine.AsSliceOfStrings(body["screenshot_urls"])

	if (wantVideo && len(resultURLs) == 0) || (wantFrame && len(frameURLs) == 0) {
		err := workflowengine.NewAppError(
			workflowengine.WorkflowError{
				Code:    errorcodes.Codes[errorcodes.UnexpectedActivityOutput].Code,
				Summary: errorcodes.Codes[errorcodes.UnexpectedActivityOutput].Description,
				Message: "missing result or screenshot URLs",
				Details: map[string]any{"payload": storeResult.Output},
			},
		)

		return err
	}

	if *output == nil {
		*output = make(map[string]any)
	}

	existingResultURLs := workflowengine.AsSliceOfStrings((*output)["result_video_urls"])
	existingFrameURLs := workflowengine.AsSliceOfStrings((*output)["screenshot_urls"])

	(*output)["result_video_urls"] = appendUniqueStrings(existingResultURLs, resultURLs...)
	(*output)["screenshot_urls"] = appendUniqueStrings(existingFrameURLs, frameURLs...)

	return nil
}

func appendUniqueStrings(existing []string, values ...string) []string {
	seen := make(map[string]struct{}, len(existing)+len(values))
	result := make([]string, 0, len(existing)+len(values))
	for _, value := range append(existing, values...) {
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}
