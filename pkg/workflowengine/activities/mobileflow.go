//go:build credimi_extra

// SPDX-FileCopyrightText: 2025 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later
package activities

import (
	"context"

	"github.com/forkbombeu/credimi-extra/mobile"
	"github.com/forkbombeu/credimi/pkg/internal/errorcodes"
	"github.com/forkbombeu/credimi/pkg/workflowengine"
	"github.com/forkbombeu/credimi/pkg/workflowengine/maestroflow"
)

type SetupMobileDeviceActivity struct {
	workflowengine.BaseActivity
}

func NewSetupMobileDeviceActivity() *SetupMobileDeviceActivity {
	return &SetupMobileDeviceActivity{
		BaseActivity: workflowengine.BaseActivity{
			Name: "Setup mobile device",
		},
	}
}

func (a *SetupMobileDeviceActivity) Name() string {
	return a.BaseActivity.Name
}

func (a *SetupMobileDeviceActivity) Execute(
	ctx context.Context,
	input workflowengine.ActivityInput,
) (workflowengine.ActivityResult, error) {
	ctx = mobile.WithTelemetryContext(ctx, input.Config)
	runInput := buildMobileInput(
		ctx,
		input.Payload,
		a.NewActivityError,
		nil,
		true,
	)

	res, err := mobile.SetupMobileDevice(ctx, runInput)
	if err != nil {
		return workflowengine.ActivityResult{}, err
	}

	return workflowengine.ActivityResult{Output: res}, nil
}

type ApkInstallActivity struct {
	workflowengine.BaseActivity
}

func NewApkInstallActivity() *ApkInstallActivity {
	return &ApkInstallActivity{
		BaseActivity: workflowengine.BaseActivity{
			Name: "Install APK on device",
		},
	}
}

func (a *ApkInstallActivity) Name() string {
	return a.BaseActivity.Name
}

func (a *ApkInstallActivity) Execute(
	ctx context.Context,
	input workflowengine.ActivityInput,
) (workflowengine.ActivityResult, error) {
	ctx = mobile.WithTelemetryContext(ctx, input.Config)
	runInput := buildMobileInput(
		ctx,
		input.Payload,
		a.NewActivityError,
		nil,
		true,
	)

	res, err := mobile.ApkInstall(ctx, runInput)
	if err != nil {
		return workflowengine.ActivityResult{}, err
	}

	return workflowengine.ActivityResult{Output: res}, nil
}

type ApkPostInstallChecksActivity struct {
	workflowengine.BaseActivity
}

func NewApkPostInstallChecksActivity() *ApkPostInstallChecksActivity {
	return &ApkPostInstallChecksActivity{
		BaseActivity: workflowengine.BaseActivity{
			Name: "Run APK post-install checks",
		},
	}
}

func (a *ApkPostInstallChecksActivity) Name() string {
	return a.BaseActivity.Name
}

func (a *ApkPostInstallChecksActivity) Execute(
	ctx context.Context,
	input workflowengine.ActivityInput,
) (workflowengine.ActivityResult, error) {
	runInput := buildMobileInput(
		ctx,
		input.Payload,
		a.NewActivityError,
		map[string]mobile.ErrorCode{
			"TempFileCreationFailed": {
				Code:        errorcodes.Codes[errorcodes.TempFileCreationFailed].Code,
				Description: errorcodes.Codes[errorcodes.TempFileCreationFailed].Description,
			},
		},
		true,
	)

	res, err := mobile.ApkPostInstallChecks(ctx, runInput)
	if err != nil {
		return workflowengine.ActivityResult{}, err
	}

	return workflowengine.ActivityResult{Output: res}, nil
}

type StartIOSSimulatorActivity struct {
	workflowengine.BaseActivity
}

func NewStartIOSSimulatorActivity() *StartIOSSimulatorActivity {
	return &StartIOSSimulatorActivity{
		BaseActivity: workflowengine.BaseActivity{
			Name: "Setup iOS simulator",
		},
	}
}

func (a *StartIOSSimulatorActivity) Name() string {
	return a.BaseActivity.Name
}

func (a *StartIOSSimulatorActivity) Execute(
	ctx context.Context,
	input workflowengine.ActivityInput,
) (workflowengine.ActivityResult, error) {
	ctx = mobile.WithTelemetryContext(ctx, input.Config)
	runInput := buildMobileInput(
		ctx,
		input.Payload,
		a.NewActivityError,
		nil,
		false,
	)

	res, err := mobile.StartIOSSimulator(ctx, runInput)
	if err != nil {
		return workflowengine.ActivityResult{}, err
	}

	return workflowengine.ActivityResult{Output: res}, nil
}

type InstallIOSAppActivity struct {
	workflowengine.BaseActivity
}

func NewInstallIOSAppActivity() *InstallIOSAppActivity {
	return &InstallIOSAppActivity{
		BaseActivity: workflowengine.BaseActivity{
			Name: "Install iOS app on device",
		},
	}
}

func (a *InstallIOSAppActivity) Name() string {
	return a.BaseActivity.Name
}

func (a *InstallIOSAppActivity) Execute(
	ctx context.Context,
	input workflowengine.ActivityInput,
) (workflowengine.ActivityResult, error) {
	ctx = mobile.WithTelemetryContext(ctx, input.Config)
	runInput := buildMobileInput(
		ctx,
		input.Payload,
		a.NewActivityError,
		nil,
		true,
	)

	res, err := mobile.InstallIOSApp(ctx, runInput)
	if err != nil {
		return workflowengine.ActivityResult{}, err
	}

	return workflowengine.ActivityResult{Output: res}, nil
}

type IOSPostInstallChecksActivity struct {
	workflowengine.BaseActivity
}

func NewIOSPostInstallChecksActivity() *IOSPostInstallChecksActivity {
	return &IOSPostInstallChecksActivity{
		BaseActivity: workflowengine.BaseActivity{
			Name: "Run iOS post-install checks",
		},
	}
}

func (a *IOSPostInstallChecksActivity) Name() string {
	return a.BaseActivity.Name
}

func (a *IOSPostInstallChecksActivity) Execute(
	ctx context.Context,
	input workflowengine.ActivityInput,
) (workflowengine.ActivityResult, error) {
	runInput := buildMobileInput(
		ctx,
		input.Payload,
		a.NewActivityError,
		map[string]mobile.ErrorCode{
			"TempFileCreationFailed": {
				Code:        errorcodes.Codes[errorcodes.TempFileCreationFailed].Code,
				Description: errorcodes.Codes[errorcodes.TempFileCreationFailed].Description,
			},
		},
		true,
	)

	res, err := mobile.IOSAppPostInstallChecks(ctx, runInput)
	if err != nil {
		return workflowengine.ActivityResult{}, err
	}

	return workflowengine.ActivityResult{Output: res}, nil
}

type CleanupDeviceActivity struct {
	workflowengine.BaseActivity
}

func NewCleanupDeviceActivity() *CleanupDeviceActivity {
	return &CleanupDeviceActivity{
		BaseActivity: workflowengine.BaseActivity{
			Name: "Cleanup mobile device",
		},
	}
}

func (a *CleanupDeviceActivity) Name() string {
	return a.BaseActivity.Name
}

func (a *CleanupDeviceActivity) Execute(
	ctx context.Context,
	input workflowengine.ActivityInput,
) (workflowengine.ActivityResult, error) {
	ctx = mobile.WithTelemetryContext(ctx, input.Config)
	runInput := buildMobileInput(
		ctx,
		input.Payload,
		a.NewActivityError,
		nil,
		true,
	)

	res, err := mobile.CleanupDevice(ctx, runInput)
	if err != nil {
		return workflowengine.ActivityResult{}, err
	}

	return workflowengine.ActivityResult{Output: res}, nil
}

type ListInstalledAppsActivity struct {
	workflowengine.BaseActivity
}

func NewListInstalledAppsActivity() *ListInstalledAppsActivity {
	return &ListInstalledAppsActivity{
		BaseActivity: workflowengine.BaseActivity{
			Name: "List installed mobile apps",
		},
	}
}

func (a *ListInstalledAppsActivity) Name() string {
	return a.BaseActivity.Name
}

func (a *ListInstalledAppsActivity) Execute(
	ctx context.Context,
	input workflowengine.ActivityInput,
) (workflowengine.ActivityResult, error) {
	runInput := buildMobileInput(
		ctx,
		input.Payload,
		a.NewActivityError,
		nil,
		true,
	)

	res, err := mobile.ListInstalledApps(ctx, runInput)
	if err != nil {
		return workflowengine.ActivityResult{}, err
	}

	return workflowengine.ActivityResult{Output: res}, nil
}

type PreparePhysicalAndroidAppsActivity struct {
	workflowengine.BaseActivity
}

func NewPreparePhysicalAndroidAppsActivity() *PreparePhysicalAndroidAppsActivity {
	return &PreparePhysicalAndroidAppsActivity{
		BaseActivity: workflowengine.BaseActivity{Name: "Prepare physical Android apps"},
	}
}

func (a *PreparePhysicalAndroidAppsActivity) Name() string { return a.BaseActivity.Name }

func (a *PreparePhysicalAndroidAppsActivity) Execute(
	ctx context.Context,
	input workflowengine.ActivityInput,
) (workflowengine.ActivityResult, error) {
	runInput := buildMobileInput(ctx, input.Payload, a.NewActivityError, nil, true)
	apps, err := mobile.PreparePhysicalAndroidApps(ctx, runInput)
	if err != nil {
		return workflowengine.ActivityResult{}, err
	}
	return workflowengine.ActivityResult{Output: apps}, nil
}

type DisableAndroidPlayStoreActivity struct {
	workflowengine.BaseActivity
}

func NewDisableAndroidPlayStoreActivity() *DisableAndroidPlayStoreActivity {
	return &DisableAndroidPlayStoreActivity{
		BaseActivity: workflowengine.BaseActivity{
			Name: "Disable Android Play Store",
		},
	}
}

func (a *DisableAndroidPlayStoreActivity) Name() string {
	return a.BaseActivity.Name
}

func (a *DisableAndroidPlayStoreActivity) Execute(
	ctx context.Context,
	input workflowengine.ActivityInput,
) (workflowengine.ActivityResult, error) {
	runInput := buildMobileInput(
		ctx,
		input.Payload,
		a.NewActivityError,
		nil,
		true,
	)

	res, err := mobile.DisableAndroidPlayStore(ctx, runInput)
	if err != nil {
		return workflowengine.ActivityResult{}, err
	}

	return workflowengine.ActivityResult{Output: res}, nil
}

type StartRecordingActivity struct {
	workflowengine.BaseActivity
}

func NewStartRecordingActivity() *StartRecordingActivity {
	return &StartRecordingActivity{
		BaseActivity: workflowengine.BaseActivity{
			Name: "Start recording device screen",
		},
	}
}

func (a *StartRecordingActivity) Name() string {
	return a.BaseActivity.Name
}

func (a *StartRecordingActivity) Execute(
	ctx context.Context,
	input workflowengine.ActivityInput,
) (workflowengine.ActivityResult, error) {
	ctx = mobile.WithTelemetryContext(ctx, input.Config)
	runInput := buildMobileInput(
		ctx,
		input.Payload,
		a.NewActivityError,
		map[string]mobile.ErrorCode{
			"TempFileCreationFailed": {
				Code:        errorcodes.Codes[errorcodes.TempFileCreationFailed].Code,
				Description: errorcodes.Codes[errorcodes.TempFileCreationFailed].Description,
			},
		},
		true,
	)

	res, err := mobile.StartVideoRecording(ctx, runInput)
	if err != nil {
		return workflowengine.ActivityResult{}, err
	}

	return workflowengine.ActivityResult{Output: res}, nil
}

type StartIOSRecordingActivity struct {
	workflowengine.BaseActivity
}

func NewStartIOSRecordingActivity() *StartIOSRecordingActivity {
	return &StartIOSRecordingActivity{
		BaseActivity: workflowengine.BaseActivity{
			Name: "Start recording iOS device screen",
		},
	}
}

func (a *StartIOSRecordingActivity) Name() string {
	return a.BaseActivity.Name
}

func (a *StartIOSRecordingActivity) Execute(
	ctx context.Context,
	input workflowengine.ActivityInput,
) (workflowengine.ActivityResult, error) {
	ctx = mobile.WithTelemetryContext(ctx, input.Config)
	runInput := buildMobileInput(
		ctx,
		input.Payload,
		a.NewActivityError,
		map[string]mobile.ErrorCode{
			"TempFileCreationFailed": {
				Code:        errorcodes.Codes[errorcodes.TempFileCreationFailed].Code,
				Description: errorcodes.Codes[errorcodes.TempFileCreationFailed].Description,
			},
		},
		true,
	)

	res, err := mobile.StartIOSVideoRecording(ctx, runInput)
	if err != nil {
		return workflowengine.ActivityResult{}, err
	}

	return workflowengine.ActivityResult{Output: res}, nil
}

type StopRecordingActivity struct {
	workflowengine.BaseActivity
}

func NewStopRecordingActivity() *StopRecordingActivity {
	return &StopRecordingActivity{
		BaseActivity: workflowengine.BaseActivity{
			Name: "Stop recording device screen",
		},
	}
}

func (a *StopRecordingActivity) Name() string {
	return a.BaseActivity.Name
}

func (a *StopRecordingActivity) Execute(
	ctx context.Context,
	input workflowengine.ActivityInput,
) (workflowengine.ActivityResult, error) {
	ctx = mobile.WithTelemetryContext(ctx, input.Config)
	runInput := buildMobileInput(
		ctx,
		input.Payload,
		a.NewActivityError,
		nil,
		true,
	)

	res, err := mobile.StopVideoRecording(ctx, runInput)
	if err != nil {
		return workflowengine.ActivityResult{}, err
	}

	return workflowengine.ActivityResult{Output: res}, nil
}

type StopIOSRecordingActivity struct {
	workflowengine.BaseActivity
}

func NewStopIOSRecordingActivity() *StopIOSRecordingActivity {
	return &StopIOSRecordingActivity{
		BaseActivity: workflowengine.BaseActivity{
			Name: "Stop recording iOS device screen",
		},
	}
}

func (a *StopIOSRecordingActivity) Name() string {
	return a.BaseActivity.Name
}

func (a *StopIOSRecordingActivity) Execute(
	ctx context.Context,
	input workflowengine.ActivityInput,
) (workflowengine.ActivityResult, error) {
	ctx = mobile.WithTelemetryContext(ctx, input.Config)
	runInput := buildMobileInput(
		ctx,
		input.Payload,
		a.NewActivityError,
		nil,
		true,
	)

	res, err := mobile.StopIOSVideoRecording(ctx, runInput)
	if err != nil {
		return workflowengine.ActivityResult{}, err
	}

	return workflowengine.ActivityResult{Output: res}, nil
}

// deviceLogActivity wraps one credimi-extra device-log entry point. The device
// log is captured independently of the screen recording, so runs without video
// still produce it.
type deviceLogActivity struct {
	workflowengine.BaseActivity
	run func(context.Context, mobile.MobileActivityInput) (map[string]any, error)
}

func (a *deviceLogActivity) Name() string {
	return a.BaseActivity.Name
}

func (a *deviceLogActivity) Execute(
	ctx context.Context,
	input workflowengine.ActivityInput,
) (workflowengine.ActivityResult, error) {
	ctx = mobile.WithTelemetryContext(ctx, input.Config)
	runInput := buildMobileInput(
		ctx,
		input.Payload,
		a.NewActivityError,
		map[string]mobile.ErrorCode{
			"TempFileCreationFailed": {
				Code:        errorcodes.Codes[errorcodes.TempFileCreationFailed].Code,
				Description: errorcodes.Codes[errorcodes.TempFileCreationFailed].Description,
			},
		},
		true,
	)

	res, err := a.run(ctx, runInput)
	if err != nil {
		return workflowengine.ActivityResult{}, err
	}

	return workflowengine.ActivityResult{Output: res}, nil
}

type StartAndroidDeviceLogActivity struct{ deviceLogActivity }

func NewStartAndroidDeviceLogActivity() *StartAndroidDeviceLogActivity {
	return &StartAndroidDeviceLogActivity{deviceLogActivity{
		BaseActivity: workflowengine.BaseActivity{Name: "Start capturing Android device log"},
		run:          mobile.StartAndroidDeviceLog,
	}}
}

type StartIOSDeviceLogActivity struct{ deviceLogActivity }

func NewStartIOSDeviceLogActivity() *StartIOSDeviceLogActivity {
	return &StartIOSDeviceLogActivity{deviceLogActivity{
		BaseActivity: workflowengine.BaseActivity{Name: "Start capturing iOS device log"},
		run:          mobile.StartIOSDeviceLog,
	}}
}

type StopAndroidDeviceLogActivity struct{ deviceLogActivity }

func NewStopAndroidDeviceLogActivity() *StopAndroidDeviceLogActivity {
	return &StopAndroidDeviceLogActivity{deviceLogActivity{
		BaseActivity: workflowengine.BaseActivity{Name: "Stop capturing Android device log"},
		run:          mobile.StopAndroidDeviceLog,
	}}
}

type StopIOSDeviceLogActivity struct{ deviceLogActivity }

func NewStopIOSDeviceLogActivity() *StopIOSDeviceLogActivity {
	return &StopIOSDeviceLogActivity{deviceLogActivity{
		BaseActivity: workflowengine.BaseActivity{Name: "Stop capturing iOS device log"},
		run:          mobile.StopIOSDeviceLog,
	}}
}

type RunMobileFlowActivity struct {
	workflowengine.BaseActivity
}

func NewRunMobileFlowActivity() *RunMobileFlowActivity {
	return &RunMobileFlowActivity{
		BaseActivity: workflowengine.BaseActivity{
			Name: "Run a mobile test flow",
		},
	}
}

func (a *RunMobileFlowActivity) Name() string {
	return a.BaseActivity.Name
}

func (a *RunMobileFlowActivity) Execute(
	ctx context.Context,
	input workflowengine.ActivityInput,
) (workflowengine.ActivityResult, error) {
	ctx = mobile.WithTelemetryContext(ctx, input.Config)
	runInput := buildMobileInput(
		ctx,
		input.Payload,
		func(failure workflowengine.ActivityError) error {
			withMaestroFacts(failure.Details, "stdout")
			return a.NewActivityError(failure)
		},
		map[string]mobile.ErrorCode{
			"TempFileCreationFailed": {
				Code:        errorcodes.Codes[errorcodes.TempFileCreationFailed].Code,
				Description: errorcodes.Codes[errorcodes.TempFileCreationFailed].Description,
			},
			"MobileDeviceDisconnected": {
				Code:        errorcodes.Codes[errorcodes.MobileDeviceDisconnected].Code,
				Description: errorcodes.Codes[errorcodes.MobileDeviceDisconnected].Description,
			},
		},
		true,
	)

	res, err := mobile.RunMobileFlow(ctx, runInput)
	if err != nil {
		return workflowengine.ActivityResult{}, err
	}
	withMaestroFacts(res, "output")

	return workflowengine.ActivityResult{
		Output: res,
	}, nil
}

// withMaestroFacts replaces credimi-extra's flow report in a run's output or failure details
// with Credimi's maestroflow.Report, and adds maestroflow.OutputTailKey, the tail of Maestro's
// stdout (under stdoutKey: "output" in an output, "stdout" in failure details) when Maestro ran.
func withMaestroFacts(m map[string]any, stdoutKey string) {
	if report, ok := m[mobile.FlowReportKey].(*mobile.FlowReport); ok {
		m[maestroflow.ReportKey] = flowReport(report)
	}
	if stdout, ok := m[stdoutKey].(string); ok {
		m[maestroflow.OutputTailKey] = maestroflow.OutputTail(stdout)
	}
}

// flowReport converts credimi-extra's flow report field by field, so a
// change on either side fails the build instead of dropping a fact.
func flowReport(report *mobile.FlowReport) *maestroflow.Report {
	if report == nil {
		return nil
	}
	converted := &maestroflow.Report{
		Commands:      make([]maestroflow.Command, len(report.Commands)),
		FailedCommand: report.FailedCommand,
	}
	for i, command := range report.Commands {
		converted.Commands[i] = maestroflow.Command{
			Description: command.Description,
			Status:      string(command.Status),
			Depth:       command.Depth,
		}
	}
	if report.OpenedLinks != nil {
		converted.OpenedLinks = make(map[string]maestroflow.OpenedLink, len(report.OpenedLinks))
		for key, link := range report.OpenedLinks {
			converted.OpenedLinks[key] = maestroflow.OpenedLink{Browser: link.Browser}
		}
	}
	if link := report.UnhandledLink; link != nil {
		converted.UnhandledLink = &maestroflow.UnhandledLink{
			Command:    link.Command,
			Parameters: link.Parameters,
			Scheme:     link.Scheme,
		}
	}
	return converted
}

func buildMobileInput(
	ctx context.Context,
	payload any,
	newErr func(workflowengine.ActivityError) error,
	extraErrorCodes map[string]mobile.ErrorCode,
	withCommand bool,
) mobile.MobileActivityInput {
	baseCodes := map[string]mobile.ErrorCode{
		"MissingOrInvalidPayload": {
			Code:        errorcodes.Codes[errorcodes.MissingOrInvalidPayload].Code,
			Description: errorcodes.Codes[errorcodes.MissingOrInvalidPayload].Description,
		},
		"CommandExecutionFailed": {
			Code:        errorcodes.Codes[errorcodes.CommandExecutionFailed].Code,
			Description: errorcodes.Codes[errorcodes.CommandExecutionFailed].Description,
		},
	}

	for k, v := range extraErrorCodes {
		baseCodes[k] = v
	}

	in := mobile.MobileActivityInput{
		Payload:          payload,
		GetEnv:           mobileEnvironmentFromContext(ctx),
		NewActivityError: newErr,
		ErrorCodes:       baseCodes,
		Heartbeat: func(details ...any) {
			workflowengine.RecordHeartbeat(ctx, details...)
		},
	}

	if withCommand {
		in.CommandContext = mobileCommandContext(ctx)
	}

	return in
}
