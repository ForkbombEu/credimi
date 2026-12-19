//go:build credimi_extra

// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package activities

import (
	"testing"

	"github.com/forkbombeu/credimi-extra/mobile"
	"github.com/forkbombeu/credimi/pkg/workflowengine/maestroflow"
	"github.com/stretchr/testify/require"
)

func TestWithMaestroFacts(t *testing.T) {
	t.Run("failure details", func(t *testing.T) {
		details := map[string]any{
			"stdout":             "WARNING: x\nTap on \"OK\"... FAILED",
			mobile.FlowReportKey: &mobile.FlowReport{FailedCommand: "Tap on \"OK\""},
		}
		withMaestroFacts(details, "stdout")
		require.Equal(t, "Tap on \"OK\"... FAILED", details[maestroflow.OutputTailKey])
		report, ok := details[maestroflow.ReportKey].(*maestroflow.Report)
		require.True(t, ok)
		require.Equal(t, "Tap on \"OK\"", report.FailedCommand)
	})

	t.Run("failure details without stdout", func(t *testing.T) {
		details := map[string]any{"exit_status": "exit status 1"}
		withMaestroFacts(details, "stdout")
		require.NotContains(t, details, maestroflow.OutputTailKey)
	})

	t.Run("output", func(t *testing.T) {
		output := map[string]any{"output": "SLF4J: y\nLaunch app... COMPLETED\n"}
		withMaestroFacts(output, "output")
		require.Equal(t, "Launch app... COMPLETED", output[maestroflow.OutputTailKey])
		require.NotContains(t, output, maestroflow.ReportKey)
	})
}
