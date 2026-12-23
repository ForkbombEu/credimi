// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGeneratedScenariosAreUpToDate(t *testing.T) {
	committed := filepath.Join("..", "..", scenarioDirectory)
	generated := t.TempDir()
	const template = "fcaf-wallet-solution-attestation-provider-type-metadata-root-path.yaml"
	data, err := os.ReadFile(filepath.Join(committed, template))
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(generated, template), data, 0o600))

	previous := scenarioDirectory
	scenarioDirectory = generated
	t.Cleanup(func() { scenarioDirectory = previous })
	require.NoError(t, writePathScenarios())
	require.NoError(t, writeCacheScenarios())

	entries, err := os.ReadDir(generated)
	require.NoError(t, err)
	for _, entry := range entries {
		want, err := os.ReadFile(filepath.Join(generated, entry.Name()))
		require.NoError(t, err)
		got, err := os.ReadFile(filepath.Join(committed, entry.Name()))
		require.NoError(t, err)
		require.Equal(t, string(want), string(got), "%s is stale", entry.Name())
	}
}
