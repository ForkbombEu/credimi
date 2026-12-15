// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package aggregate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/forkbombeu/credimi/pkg/internal/canonify"
	"github.com/forkbombeu/credimi/pkg/internal/pipeline"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

// TestCommittedPipelinesReferenceOnlyReferenceOrganizationRecords parses every
// committed FCAF pipeline with the pipeline parser the server uses and checks
// that each action and credential it names is one the fcaf-1 reference
// organization holds (config_templates/fcaf/imports/fcaf-1, what `fcaf sync`
// uploads). A scenario that names a record nobody synced fails only at run time.
func TestCommittedPipelinesReferenceOnlyReferenceOrganizationRecords(t *testing.T) {
	imports := filepath.Join(testFCAFRoot, "imports", "fcaf-1")

	var catalog struct {
		Organization string `yaml:"organization"`
		Wallet       string `yaml:"wallet"`
		Actions      []struct {
			Name string `yaml:"name"`
		} `yaml:"actions"`
	}
	data, err := os.ReadFile(filepath.Join(imports, "wallet-actions.yaml"))
	require.NoError(t, err)
	require.NoError(t, yaml.Unmarshal(data, &catalog))
	known := map[string]bool{}
	for _, action := range catalog.Actions {
		known[canonify.NormalizePath(catalog.Organization+"/"+catalog.Wallet+"/"+action.Name)] = true
	}
	require.NotEmpty(t, known)

	credentials, err := filepath.Glob(filepath.Join(imports, "credentials", "*", "*.yaml"))
	require.NoError(t, err)
	for _, path := range credentials {
		var record struct {
			CanonifiedName string `yaml:"canonified_name"`
		}
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		require.NoError(t, yaml.Unmarshal(data, &record))
		known[canonify.NormalizePath(catalog.Organization+"/"+filepath.Base(filepath.Dir(path))+"/"+record.CanonifiedName)] = true
	}

	pipelines, err := filepath.Glob(
		filepath.Join(testFCAFRoot, "wallet_solution", "*", "pipelines", "*.yaml"),
	)
	require.NoError(t, err)
	require.NotEmpty(t, pipelines)
	for _, path := range pipelines {
		t.Run(filepath.Base(path), func(t *testing.T) {
			data, err := os.ReadFile(path)
			require.NoError(t, err)
			definition, err := pipeline.ParseWorkflow(string(data))
			require.NoError(t, err)
			require.NoError(t, pipeline.ValidateStepIDs(definition))
			ids, err := pipeline.ParseEntityIDs(string(data))
			require.NoError(t, err)
			require.NotEmpty(t, ids.Actions, "every wallet-solution pipeline drives the wallet")
			for _, id := range append(append([]string{}, ids.Actions...), ids.Credentials...) {
				require.Truef(
					t,
					known[id],
					"%s names %q, which fcaf-1 does not hold",
					filepath.Base(path),
					id,
				)
			}
			require.Empty(
				t,
				ids.UseCases,
				"wallet-solution pipelines use stored credentials, not use cases",
			)
			require.False(t, strings.Contains(string(data), "capture-wallet.credimi.io"))
		})
	}
}
