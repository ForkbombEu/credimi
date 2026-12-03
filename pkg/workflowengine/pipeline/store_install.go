// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package pipeline

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"github.com/forkbombeu/credimi/pkg/internal/errorcodes"
	"github.com/forkbombeu/credimi/pkg/workflowengine"
	"github.com/forkbombeu/credimi/pkg/workflowengine/activities"
	"github.com/forkbombeu/credimi/pkg/workflowengine/mobiledevice"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"
)

const (
	// storeInstallStepID labels the store install flow in live progress, as
	// the action author agent does.
	storeInstallStepID = "store-install"
	// storeInstallFlowTimeout bounds one store install flow run: it waits up
	// to a minute for the store page and up to five for the download.
	storeInstallFlowTimeout = 10 * time.Minute
	// storeInstallWait is how long Prepare waits, after the flow, for the
	// package to be on the device.
	storeInstallWait = 5 * time.Minute
	// storeInstallPollInterval separates two installed-apps checks.
	storeInstallPollInterval = 5 * time.Second
)

// storeInstallFlow is the action author agent's built-in flow that installs a
// store wallet: it opens the wallet's Play Store page, taps Install when
// shown, and waits while the store shows Cancel (the download runs). The wait
// is optional: the store's buttons do not say when the install is over, the
// package on the device does (installFromStore polls for it).
func storeInstallFlow(packageID string) string {
	return "appId: " + packageID + "\n" +
		"name: Install " + packageID + " from the store\n" +
		"---\n" +
		"- openLink:\n" +
		`    link: "market://details?id=` + packageID + `"` + "\n" +
		"    autoVerify: false\n" +
		"- extendedWaitUntil:\n" +
		`    visible: "Install|Open|Update"` + "\n" +
		"    timeout: 60000\n" +
		"- runFlow:\n" +
		"    when:\n" +
		`      visible: "Install"` + "\n" +
		"    commands:\n" +
		`      - tapOn: "Install"` + "\n" +
		"- extendedWaitUntil:\n" +
		`    notVisible: "Cancel"` + "\n" +
		"    timeout: 300000\n" +
		"    optional: true\n"
}

// installFromStore installs req.PackageID from the Play Store with
// storeInstallFlow, then polls the device's installed apps every
// storeInstallPollInterval until the package is there, for storeInstallWait
// at most. The installed package is the only reliable sign that the store
// finished: its Open button can show while the download is still pending. A
// failed flow or a package still missing fails Prepare without retry.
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
	var flowResult workflowengine.ActivityResult
	if err := workflow.ExecuteActivity(
		flowCtx,
		activities.NewRunMobileFlowActivity().Name(),
		workflowengine.ActivityInput{
			Payload: map[string]any{
				"device_id":   req.DeviceID,
				"serial":      serial,
				"type":        deviceType.String(),
				"yaml":        storeInstallFlow(pkg),
				"workflow_id": req.RunIdentifier,
				"step_id":     storeInstallStepID,
			},
			Config: workflowengine.ActivityTelemetryConfig(flowCtx, nil),
		},
	).Get(ctx, &flowResult); err != nil {
		if temporal.IsCanceledError(err) {
			return err
		}
		return storeInstallError(fmt.Sprintf(
			"the store could not install %s: %s",
			pkg,
			cmp.Or(workflowengine.ParseWorkflowError(err).Message, err.Error()),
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
			return storeInstallError(fmt.Sprintf(
				"the store did not finish installing %s within 5 minutes "+
					"(the Play Store may show it as Pending: check the network and pending updates)",
				pkg,
			))
		}
		if err := workflow.Sleep(ctx, storeInstallPollInterval); err != nil {
			return err
		}
	}
}

func storeInstallError(message string) error {
	errCode := errorcodes.Codes[errorcodes.PipelineExecutionError]
	return workflowengine.NewNonRetryableAppError(workflowengine.WorkflowError{
		Code:    errCode.Code,
		Summary: errCode.Description,
		Message: message,
	})
}
