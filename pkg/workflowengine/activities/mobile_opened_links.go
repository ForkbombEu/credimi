// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package activities

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"

	"github.com/forkbombeu/credimi/pkg/internal/actionauthor"
)

const (
	// mobileFlowDirKey is the runner-local Maestro output directory of a run
	// (holding commands.json) that credimi-extra returns; it never leaves the
	// runner (withOpenedLinks removes it).
	mobileFlowDirKey = "maestro_flow_dir"
	// mobileOpenedLinksKey holds, per step parameter, whether the flow
	// opened exactly its value (actionauthor.FCAFOpenedLink).
	mobileOpenedLinksKey = "opened_links"
	// mobileCommandsReportLimit bounds the commands.json read.
	mobileCommandsReportLimit = 8 << 20
)

// maestroOpenLink is the openLinkCommand of a commands.json entry.
type maestroOpenLink struct {
	Link    string `json:"link"`
	Browser bool   `json:"browser"`
}

// maestroCommandReport is the part of one entry of Maestro's commands.json
// that says whether it opened a link (cli-2.13.0: every command, nested
// runFlow children included, is a top-level entry): the command as written
// and, under metadata, as evaluated (its ${...} substituted).
type maestroCommandReport struct {
	Command struct {
		OpenLinkCommand *maestroOpenLink `json:"openLinkCommand"`
	} `json:"command"`
	Metadata struct {
		Status           string `json:"status"`
		EvaluatedCommand *struct {
			OpenLinkCommand *maestroOpenLink `json:"openLinkCommand"`
		} `json:"evaluatedCommand"`
	} `json:"metadata"`
}

// mobileOpenedLinks reads <flowDir>/commands.json (at most 8 MiB) and
// returns, per parameter, whether a completed openLink opened exactly its
// value, and if only in the browser; ok is false when flowDir is empty, the
// file is missing, cannot be decoded or is not a list, or a completed
// openLink lacks its evaluated link (a report this reader does not know,
// where "nothing opened" would be a guess).
func mobileOpenedLinks(
	flowDir string,
	parameters map[string]string,
) (links map[string]actionauthor.FCAFOpenedLink, ok bool) {
	if flowDir == "" {
		return nil, false
	}
	file, err := os.Open(filepath.Join(flowDir, "commands.json"))
	if err != nil {
		return nil, false
	}
	defer file.Close()
	var commands []maestroCommandReport
	if err := json.NewDecoder(io.LimitReader(file, mobileCommandsReportLimit)).
		Decode(&commands); err != nil || commands == nil {
		return nil, false
	}
	links = map[string]actionauthor.FCAFOpenedLink{}
	for _, command := range commands {
		if command.Metadata.Status != "COMPLETED" {
			continue
		}
		var open *maestroOpenLink
		if evaluated := command.Metadata.EvaluatedCommand; evaluated != nil {
			open = evaluated.OpenLinkCommand
		}
		if open == nil {
			if command.Command.OpenLinkCommand != nil {
				return nil, false
			}
			continue
		}
		for key, value := range parameters {
			if value == "" || value != open.Link {
				continue
			}
			seen, found := links[key]
			// A direct open wins over a browser one.
			links[key] = actionauthor.FCAFOpenedLink{
				Browser: open.Browser && (!found || seen.Browser),
			}
		}
	}
	return links, true
}

// withOpenedLinks replaces the runner-local Maestro flow directory of a run's
// output or failure details with the links the run opened
// (mobileOpenedLinks), left out when they are unknown.
func withOpenedLinks(m map[string]any, parameters map[string]string) {
	if m == nil {
		return
	}
	dir, _ := m[mobileFlowDirKey].(string)
	delete(m, mobileFlowDirKey)
	if links, ok := mobileOpenedLinks(dir, parameters); ok {
		m[mobileOpenedLinksKey] = links
	}
}
