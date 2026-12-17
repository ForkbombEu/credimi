// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package maestroflow is Credimi's reading of what Maestro reported about the
// commands of one mobile flow run, and the tail of its console output. The
// report is produced by credimi-extra's mobile.FlowReport through
// RunMobileFlowActivity, which converts it field by field, so code built
// without the credimi_extra tag can read it.
package maestroflow

import "encoding/json"

// ReportKey names a run's Report in the output of a mobile flow and in the
// details of its failure.
const ReportKey = "flow_report"

// Report is what Maestro reported about the commands of one mobile flow run.
type Report struct {
	// Commands is every command Maestro logged, in the order they started; a
	// command that ended in an exception or was in flight when Maestro stopped
	// keeps RUNNING.
	Commands []Command `json:"commands"`
	// FailedCommand is the first command Maestro reported FAILED that has no
	// FAILED command inside it; "" when none.
	FailedCommand string `json:"failed_command,omitempty"`
	// OpenedLinks holds, per step parameter whose exact value a completed
	// openLink opened, whether only in the browser; empty when none opened,
	// nil when unknown.
	OpenedLinks map[string]OpenedLink `json:"opened_links"`
	// UnhandledLink is the direct openLink that ended the flow because no app
	// on the device handles its link; nil otherwise.
	UnhandledLink *UnhandledLink `json:"unhandled_link,omitempty"`
}

// Command is one command row of a flow. Description never contains step
// parameter values.
type Command struct {
	Description string `json:"description"`
	Status      string `json:"status"`
	Depth       int    `json:"depth"`
}

// Maestro command statuses Credimi reads.
const (
	StatusRunning   = "RUNNING"
	StatusCompleted = "COMPLETED"
	StatusFailed    = "FAILED"
)

// OpenedLink says how a flow opened a parameter's link.
type OpenedLink struct {
	Browser bool `json:"browser"`
}

// UnhandledLink is an openLink Android could not resolve to any app.
type UnhandledLink struct {
	// Command is the crashed open, as Maestro describes it.
	Command string `json:"command"`
	// Parameters are the sorted step parameters whose exact value is the link.
	Parameters []string `json:"parameters"`
	// Scheme is the link's scheme, before the first ':'.
	Scheme string `json:"scheme"`
}

// Decode reads a Report from a *Report or its JSON form (a decoded map, as
// Temporal returns it); nil for nil or anything that does not decode.
func Decode(raw any) *Report {
	switch value := raw.(type) {
	case nil:
		return nil
	case *Report:
		return value
	}
	data, err := json.Marshal(raw)
	if err != nil {
		return nil
	}
	var report Report
	if err := json.Unmarshal(data, &report); err != nil {
		return nil
	}
	return &report
}
