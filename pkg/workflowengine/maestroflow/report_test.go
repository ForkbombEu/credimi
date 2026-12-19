// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package maestroflow

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDecode(t *testing.T) {
	report := &Report{FailedCommand: "Tap on \"OK\""}
	require.Same(t, report, Decode(report))
	require.Nil(t, Decode(nil))
	require.Nil(t, Decode("x"))

	decoded := Decode(map[string]any{
		"commands": []any{
			map[string]any{"description": "action a", "status": "RUNNING", "depth": 0},
		},
		"unhandled_link": map[string]any{
			"command":    "Open ${deeplink}",
			"parameters": []any{"deeplink"},
			"scheme":     "eu-eaap",
		},
	})
	require.NotNil(t, decoded)
	require.Equal(t, []Command{{Description: "action a", Status: StatusRunning}}, decoded.Commands)
	require.Equal(
		t,
		&UnhandledLink{
			Command:    "Open ${deeplink}",
			Parameters: []string{"deeplink"},
			Scheme:     "eu-eaap",
		},
		decoded.UnhandledLink,
	)
}
