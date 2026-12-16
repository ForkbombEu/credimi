// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package activities

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/forkbombeu/credimi/pkg/internal/actionauthor"
	"github.com/stretchr/testify/require"
)

// maestroCommandsReport is a commands.json as Maestro 2.13.0 writes it: a
// completed direct open, a completed browser open, a failed open, a
// completed open of another link inside a runFlow, and a labelled tap whose
// label spells an open of a parameter.
const maestroCommandsReport = `[
 {"command":{"openLinkCommand":{"link":"${a}"}},"metadata":{"status":"COMPLETED",
  "evaluatedCommand":{"openLinkCommand":{"link":"https://x/1","browser":false}}}},
 {"command":{"openLinkCommand":{"link":"${b}","browser":true}},"metadata":{"status":"COMPLETED",
  "evaluatedCommand":{"openLinkCommand":{"link":"https://x/2","browser":true}}}},
 {"command":{"openLinkCommand":{"link":"${c}"}},"metadata":{"status":"FAILED",
  "evaluatedCommand":{"openLinkCommand":{"link":"https://x/3"}}}},
 {"command":{"openLinkCommand":{"link":"https://other"}},"metadata":{"status":"COMPLETED","depth":1,
  "evaluatedCommand":{"openLinkCommand":{"link":"https://other"}}}},
 {"command":{"tapOnElement":{"label":"Open ${d}"}},"metadata":{"status":"COMPLETED",
  "evaluatedCommand":{"tapOnElement":{"label":"Open https://x/4"}}}}
]`

func writeCommandsReport(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "commands.json"), []byte(content), 0o600))
	return dir
}

func TestMobileOpenedLinks(t *testing.T) {
	dir := writeCommandsReport(t, maestroCommandsReport)
	parameters := map[string]string{
		"a": "https://x/1",
		"b": "https://x/2",
		"c": "https://x/3",
		"d": "https://x/4",
		"e": "",
	}
	links, ok := mobileOpenedLinks(dir, parameters)
	require.True(t, ok)
	require.Equal(t, map[string]actionauthor.FCAFOpenedLink{
		"a": {},
		"b": {Browser: true},
	}, links)

	// A direct open of the same link wins over a browser one, in any order.
	both := writeCommandsReport(t, `[
 {"metadata":{"status":"COMPLETED","evaluatedCommand":{"openLinkCommand":{"link":"https://x/1","browser":true}}}},
 {"metadata":{"status":"COMPLETED","evaluatedCommand":{"openLinkCommand":{"link":"https://x/1"}}}},
 {"metadata":{"status":"COMPLETED","evaluatedCommand":{"openLinkCommand":{"link":"https://x/1","browser":true}}}}
]`)
	links, ok = mobileOpenedLinks(both, map[string]string{"a": "https://x/1"})
	require.True(t, ok)
	require.Equal(t, map[string]actionauthor.FCAFOpenedLink{"a": {}}, links)

	// A report that opens no parameter's link is known and empty.
	links, ok = mobileOpenedLinks(dir, map[string]string{"z": "https://nothing"})
	require.True(t, ok)
	require.NotNil(t, links)
	require.Empty(t, links)

	// A failed command's entry holding a screen hierarchy over 8 MiB (the
	// wallet controls the screen) does not hide the open before it.
	hierarchy := strings.Repeat(`{"text":"wallet text","children":[]},`, 300_000)
	large := writeCommandsReport(t, `[
 {"metadata":{"status":"COMPLETED","evaluatedCommand":{"openLinkCommand":{"link":"https://x/1"}}}},
 {"metadata":{"status":"FAILED","error":{"message":"Assertion is false",
  "hierarchyRoot":{"children":[`+hierarchy+`{}]}}}}
]`)
	info, err := os.Stat(filepath.Join(large, "commands.json"))
	require.NoError(t, err)
	require.Greater(t, info.Size(), int64(8<<20))
	links, ok = mobileOpenedLinks(large, map[string]string{"a": "https://x/1"})
	require.True(t, ok)
	require.Equal(t, map[string]actionauthor.FCAFOpenedLink{"a": {}}, links)

	// A commands.json that is not a regular file is not read.
	symlinked := t.TempDir()
	require.NoError(t, os.Symlink(
		filepath.Join(dir, "commands.json"),
		filepath.Join(symlinked, "commands.json"),
	))
	links, ok = mobileOpenedLinks(symlinked, parameters)
	require.False(t, ok)
	require.Nil(t, links)

	for name, flowDir := range map[string]string{
		"no directory":   "",
		"no report":      t.TempDir(),
		"not a report":   writeCommandsReport(t, `{"metadata":{}}`),
		"null report":    writeCommandsReport(t, `null`),
		"truncated file": writeCommandsReport(t, maestroCommandsReport[:40]),
		"unclosed list": writeCommandsReport(t, strings.TrimSuffix(
			strings.TrimSpace(maestroCommandsReport), "]")),
		// A completed openLink whose evaluated link the report does not
		// carry: it may have opened any parameter's link.
		"an open without its evaluated link": writeCommandsReport(t, `[
 {"command":{"openLinkCommand":{"link":"${a}"}},"metadata":{"status":"COMPLETED"}}]`),
		"an evaluated command without the open": writeCommandsReport(t, `[
 {"command":{"openLinkCommand":{"link":"${a}"}},"metadata":{"status":"COMPLETED",
  "evaluatedCommand":{"tapOnElement":{}}}}]`),
	} {
		links, ok := mobileOpenedLinks(flowDir, parameters)
		require.False(t, ok, name)
		require.Nil(t, links, name)
	}
}

func TestWithOpenedLinks(t *testing.T) {
	dir := writeCommandsReport(t, maestroCommandsReport)
	output := map[string]any{"output": "stdout", mobileFlowDirKey: dir}
	withOpenedLinks(output, map[string]string{"deeplink": "https://x/1"})
	require.Equal(t, map[string]any{
		"output":             "stdout",
		mobileOpenedLinksKey: map[string]actionauthor.FCAFOpenedLink{"deeplink": {}},
	}, output)

	// Without a report the open fact stays unknown: no key at all.
	details := map[string]any{mobileFlowDirKey: t.TempDir()}
	withOpenedLinks(details, map[string]string{"deeplink": "https://x/1"})
	require.Empty(t, details)

	withOpenedLinks(nil, nil)
}
