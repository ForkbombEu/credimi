// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package maestroflow

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestOutputTail(t *testing.T) {
	t.Run("noise removed", func(t *testing.T) {
		stdout := strings.Join([]string{
			"WARNING: A restricted method in java.lang.System has been called",
			"SLF4J: No SLF4J providers were found.",
			"kotlin-logging: initializing",
			"Running on emulator-5554",
			"",
			"Launch app \"eu.wallet\"... COMPLETED",
			"Assert that \"MY WALLET\" is visible... FAILED",
			"   ",
			"Element not found: Text matching regex: MY WALLET\r",
		}, "\n")
		assert.Equal(t, strings.Join([]string{
			"Running on emulator-5554",
			"Launch app \"eu.wallet\"... COMPLETED",
			"Assert that \"MY WALLET\" is visible... FAILED",
			"Element not found: Text matching regex: MY WALLET",
		}, "\n"), OutputTail(stdout))
	})

	t.Run("maestro cloud box removed", func(t *testing.T) {
		box := func(frame, side string) []string {
			return []string{
				frame,
				side + "   Run your flows on Maestro Cloud:   " + side,
				side + "   maestro cloud app_file flows_folder/   " + side,
				frame,
			}
		}
		for _, lines := range [][]string{
			box("????????????????", "?"),
			box("╭──────────────╮", "│"),
		} {
			stdout := strings.Join(append([]string{"Tap on \"Share\"... FAILED"}, lines...), "\n")
			assert.Equal(t, "Tap on \"Share\"... FAILED", OutputTail(stdout))
		}
	})

	t.Run("noise only and long output", func(t *testing.T) {
		assert.Empty(t, OutputTail("WARNING: x\nSLF4J: y\n"))

		lines := make([]string, 0, 60)
		for i := range 60 {
			lines = append(lines, fmt.Sprintf("line %d", i))
		}
		assert.Equal(
			t,
			strings.Join(lines[20:], "\n"),
			OutputTail(strings.Join(lines, "\n")),
		)

		long := strings.Repeat(strings.Repeat("é", 199)+"\n", 30) + "end"
		tail := OutputTail(long)
		assert.Len(t, []rune(tail), 4000)
		assert.True(t, strings.HasSuffix(long, tail))
	})
}
