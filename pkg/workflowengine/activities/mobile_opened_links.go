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
	// (holding commands.json) that credimi-extra returns; withOpenedLinks
	// removes it from the output and the failure details.
	mobileFlowDirKey = "maestro_flow_dir"
	// mobileOpenedLinksKey holds, per step parameter, whether the flow
	// opened exactly its value (actionauthor.FCAFOpenedLink).
	mobileOpenedLinksKey = "opened_links"
	// mobileCommandsReportLimit bounds the commands.json read. Maestro saves
	// the screen's whole hierarchy in a failed command's entry, which the
	// wallet under test controls, so the bound is far above any real report
	// (tens of KB) and entries are decoded one at a time: a large failure
	// entry neither hides the opens before it nor holds the whole file in
	// memory.
	mobileCommandsReportLimit = 256 << 20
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

// mobileOpenedLinks reads <flowDir>/commands.json, a regular file of at most
// mobileCommandsReportLimit bytes, one entry at a time, and returns, per
// parameter, whether a completed openLink opened exactly its value, and if
// only in the browser; ok is false when flowDir is empty, the file is
// missing, not a regular file, too large, cannot be decoded or is not a
// list, or a completed openLink lacks its evaluated link (a report this
// reader does not know, where "nothing opened" would be a guess).
func mobileOpenedLinks(
	flowDir string,
	parameters map[string]string,
) (links map[string]actionauthor.FCAFOpenedLink, ok bool) {
	if flowDir == "" {
		return nil, false
	}
	path := filepath.Join(flowDir, "commands.json")
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > mobileCommandsReportLimit {
		return nil, false
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	defer file.Close()
	decoder := json.NewDecoder(io.LimitReader(file, mobileCommandsReportLimit))
	if token, err := decoder.Token(); err != nil || token != json.Delim('[') {
		return nil, false
	}
	links = map[string]actionauthor.FCAFOpenedLink{}
	for decoder.More() {
		var command maestroCommandReport
		if err := decoder.Decode(&command); err != nil {
			return nil, false
		}
		if !addOpenedLink(links, command, parameters) {
			return nil, false
		}
	}
	if token, err := decoder.Token(); err != nil || token != json.Delim(']') {
		return nil, false
	}
	return links, true
}

// addOpenedLink adds to links the parameters whose value a completed
// openLink entry opened; false when a completed openLink lacks its
// evaluated link.
func addOpenedLink(
	links map[string]actionauthor.FCAFOpenedLink,
	command maestroCommandReport,
	parameters map[string]string,
) bool {
	if command.Metadata.Status != "COMPLETED" {
		return true
	}
	var open *maestroOpenLink
	if evaluated := command.Metadata.EvaluatedCommand; evaluated != nil {
		open = evaluated.OpenLinkCommand
	}
	if open == nil {
		return command.Command.OpenLinkCommand == nil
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
	return true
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
