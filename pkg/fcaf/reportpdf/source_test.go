// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package reportpdf

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLoadMaterialsReadsASupersededRevisionFromItsArchive(t *testing.T) {
	root := t.TempDir()
	write := func(path, content string) {
		path = filepath.Join(root, path)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	}
	test := func(id, path string) {
		write("config_templates/fcaf/"+DefaultSuite+"/tests/"+id+".yaml",
			"id: "+id+"\nsource:\n  path: "+path+"\n  previous_path: before.md\n"+
				"suite: {sut: wallet_solution, role: relying_party}\n"+
				"normative_references: [{title: t}]\n"+
				"evidence: {e: {from: pipeline.a.outputs.b}}\n"+
				"assertions: [{id: a, validator: evidence.non_empty, input: evidence.e}]\n"+
				"verdict: {pass_when: all_assertions_pass}\n")
	}
	test("CHANGED", "changed.md")
	test("SAME", "same.md")
	superseded := strings.Repeat("a", 40)
	sources := "config_templates/fcaf_sources/"
	write(sources+DefaultSuite+"/changed.md", "# new text\n")
	write(sources+DefaultSuite+"/same.md", "# same text\n")
	write(sources+"archive/"+superseded+"/"+DefaultSuite+"/changed.md", "# old text\n")
	t.Chdir(root)

	_, loaded, first := LoadMaterials("", superseded, []string{"CHANGED", "SAME"})
	require.Equal(t, "old text", loaded["CHANGED"].Title, first)
	require.Equal(t, "same text", loaded["SAME"].Title)
	require.Contains(t, loaded["SAME"].URL, superseded)

	_, loaded, warnings := LoadMaterials("", strings.Repeat("b", 40), []string{"SAME"})
	require.Empty(t, loaded)
	require.Contains(t, strings.Join(warnings, "\n"), "unknown FCAF source revision")
}
