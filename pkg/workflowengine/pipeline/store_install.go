// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package pipeline

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/forkbombeu/credimi/pkg/internal/actionauthor"
	"github.com/forkbombeu/credimi/pkg/internal/errorcodes"
	"github.com/forkbombeu/credimi/pkg/workflowengine"
	"github.com/forkbombeu/credimi/pkg/workflowengine/activities"
	"github.com/forkbombeu/credimi/pkg/workflowengine/maestroflow"
	"github.com/forkbombeu/credimi/pkg/workflowengine/mobiledevice"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"
	"gopkg.in/yaml.v3"
)

const (
	// storeInstallStepID labels the store install flow in live progress, as
	// the action author agent does.
	storeInstallStepID = "store-install"
	// storeStopStepID labels the flow that stops the Play Store after a
	// failed install.
	storeStopStepID = "store-stop"
	// playStorePackage is the Play Store app on Android.
	playStorePackage = "com.android.vending"
	// storeInstallFlowTimeout bounds one store install flow run: it waits up
	// to a minute for the store page and up to five for the download.
	storeInstallFlowTimeout = 10 * time.Minute
	// storeStopFlowTimeout bounds the flow that stops the Play Store.
	storeStopFlowTimeout = 2 * time.Minute
	// storeInstallWait is how long Prepare waits, after the flow, for the
	// package to be on the device.
	storeInstallWait = 5 * time.Minute
	// storeInstallPollInterval separates two installed-apps checks.
	storeInstallPollInterval = 5 * time.Second
)

// maestroFlowHeader is the first document of a Maestro flow.
type maestroFlowHeader struct {
	AppID string `yaml:"appId"`
	Name  string `yaml:"name,omitempty"`
}

// maestroFlow encodes a Maestro flow: header, then the commands document.
// Every value goes through the YAML encoder, so a value cannot add commands.
func maestroFlow(header maestroFlowHeader, commands ...any) string {
	var flow strings.Builder
	encoder := yaml.NewEncoder(&flow)
	encoder.SetIndent(2)
	// Encoding strings, booleans, numbers and maps or lists of them cannot
	// fail.
	_ = encoder.Encode(header)
	_ = encoder.Encode(commands)
	_ = encoder.Close()
	return flow.String()
}

// storeInstallFlow is the action author agent's built-in flow that installs a
// store wallet: it opens the wallet's Play Store page, taps Install when
// shown, and waits while the store shows Cancel (the download runs). The wait
// is optional: the store's buttons do not say when the install is over, the
// package on the device does (installFromStore polls for it).
func storeInstallFlow(packageID string) string {
	return maestroFlow(
		maestroFlowHeader{AppID: packageID, Name: "Install " + packageID + " from the store"},
		map[string]any{"openLink": map[string]any{
			"link":       "market://details?id=" + packageID,
			"autoVerify": false,
		}},
		map[string]any{"extendedWaitUntil": map[string]any{
			"visible": "Install|Open|Update",
			"timeout": 60000,
		}},
		map[string]any{"runFlow": map[string]any{
			"when":     map[string]any{"visible": "Install"},
			"commands": []any{map[string]any{"tapOn": "Install"}},
		}},
		map[string]any{"extendedWaitUntil": map[string]any{
			"notVisible": "Cancel",
			"timeout":    300000,
			"optional":   true,
		}},
	)
}

// storeStopFlow force-stops the Play Store (Maestro's stopApp runs
// `am force-stop`), which ends its pending downloads.
func storeStopFlow() string {
	return maestroFlow(
		maestroFlowHeader{AppID: playStorePackage, Name: "Stop the Play Store"},
		"stopApp",
	)
}

// installFromStore installs req.PackageID from the Play Store with
// storeInstallFlow, then polls the device's installed apps every
// storeInstallPollInterval until the package is there, for storeInstallWait
// at most. The installed package is the only reliable sign that the store
// finished: its Open button can show while the download is still pending. A
// failed flow or a package still missing stops the Play Store, so the app
// does not land after cleanup, and fails Prepare without retry.
func installFromStore(
	ctx workflow.Context,
	mobileCtx workflow.Context,
	req mobiledevice.MobileDeviceRequest,
	serial string,
	deviceType mobileDeviceType,
) error {
	pkg := req.PackageID
	flowOptions := workflow.GetActivityOptions(mobileCtx)
	flowOptions.RetryPolicy = &temporal.RetryPolicy{MaximumAttempts: 1}
	flowOptions.StartToCloseTimeout = max(flowOptions.StartToCloseTimeout, storeInstallFlowTimeout)
	if flowOptions.ScheduleToCloseTimeout != 0 {
		flowOptions.ScheduleToCloseTimeout = max(
			flowOptions.ScheduleToCloseTimeout,
			storeInstallFlowTimeout,
		)
	}
	flowCtx := workflow.WithActivityOptions(ctx, flowOptions)
	if err := runStoreFlow(
		ctx,
		flowCtx,
		req,
		serial,
		deviceType,
		storeInstallStepID,
		storeInstallFlow(pkg),
	); err != nil {
		if temporal.IsCanceledError(err) {
			return err
		}
		stopPlayStore(ctx, flowOptions, req, serial, deviceType)
		return storeInstallError(fmt.Sprintf(
			"the store could not install %s: %s",
			pkg,
			storeFlowFailure(err),
		))
	}

	deadline := workflow.Now(ctx).Add(storeInstallWait)
	for {
		apps, err := listInstalledAppsOnRunner(mobileCtx, req.DeviceID, serial, deviceType.String())
		if err != nil {
			return err
		}
		if slices.Contains(apps, pkg) {
			return nil
		}
		if !workflow.Now(ctx).Before(deadline) {
			stopPlayStore(ctx, flowOptions, req, serial, deviceType)
			return storeInstallError(fmt.Sprintf(
				"the store did not finish installing %s within %d minutes "+
					"(the Play Store may show it as Pending: check the network and pending updates)",
				pkg,
				int(storeInstallWait.Minutes()),
			))
		}
		if err := workflow.Sleep(ctx, storeInstallPollInterval); err != nil {
			return err
		}
	}
}

// runStoreFlow runs a Maestro flow of the store install on the device.
func runStoreFlow(
	ctx workflow.Context,
	flowCtx workflow.Context,
	req mobiledevice.MobileDeviceRequest,
	serial string,
	deviceType mobileDeviceType,
	stepID string,
	flow string,
) error {
	var result workflowengine.ActivityResult
	return workflow.ExecuteActivity(
		flowCtx,
		activities.NewRunMobileFlowActivity().Name(),
		workflowengine.ActivityInput{
			Payload: map[string]any{
				"device_id":   req.DeviceID,
				"serial":      serial,
				"type":        deviceType.String(),
				"yaml":        flow,
				"workflow_id": req.RunIdentifier,
				"step_id":     stepID,
			},
			Config: workflowengine.ActivityTelemetryConfig(flowCtx, nil),
		},
	).Get(ctx, &result)
}

// stopPlayStore force-stops the Play Store after a failed install, so a
// download Prepare gave up on does not install the app after cleanup. It is
// best effort: the install failure is what Prepare reports.
func stopPlayStore(
	ctx workflow.Context,
	flowOptions workflow.ActivityOptions,
	req mobiledevice.MobileDeviceRequest,
	serial string,
	deviceType mobileDeviceType,
) {
	flowOptions.StartToCloseTimeout = storeStopFlowTimeout
	stopCtx := workflow.WithActivityOptions(ctx, flowOptions)
	if err := runStoreFlow(
		ctx,
		stopCtx,
		req,
		serial,
		deviceType,
		storeStopStepID,
		storeStopFlow(),
	); err != nil {
		workflow.GetLogger(ctx).Warn(
			"could not stop the Play Store after a failed store install",
			"device_id", req.DeviceID,
			"error", err,
		)
	}
}

// storeFlowFailure is why the store install flow failed: the Maestro command
// that failed and the last lines of its output, or the error message when
// Maestro reported no failed command.
func storeFlowFailure(err error) string {
	failure := workflowengine.ParseWorkflowError(err)
	report := maestroflow.Decode(failure.Details[maestroflow.ReportKey])
	if report != nil && report.FailedCommand != "" {
		stdout, _ := failure.Details["stdout"].(string)
		return report.FailedCommand + "; last output lines:\n" + actionauthor.MaestroOutputTail(
			stdout,
		)
	}
	return cmp.Or(failure.Message, err.Error())
}

func storeInstallError(message string) error {
	errCode := errorcodes.Codes[errorcodes.PipelineExecutionError]
	return workflowengine.NewNonRetryableAppError(workflowengine.WorkflowError{
		Code:    errCode.Code,
		Summary: errCode.Description,
		Message: message,
	})
}
