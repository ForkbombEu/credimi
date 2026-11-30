// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package actionauthor

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/forkbombeu/credimi/pkg/internal/canonify"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
)

// WalletAction is one action a session can run as a prerequisite. StartsFrom
// lists the actions it was saved to start from, in order, by their current
// paths (their saved paths when their records are gone), and
// ParameterSources the record sources its parameters were saved with. Owned
// actions belong to the caller's organization: only they can be replaced.
type WalletAction struct {
	Path             string            `json:"path"`
	Name             string            `json:"name"`
	Category         string            `json:"category"`
	Published        bool              `json:"published"`
	Owned            bool              `json:"owned"`
	Parameters       []string          `json:"parameters"`
	StartsFrom       []string          `json:"starts_from"`
	ParameterSources []ParameterSource `json:"parameter_sources"`
}

// ParameterSource is the credential offer or use-case verification record a
// wallet action's parameter was saved with.
type ParameterSource struct {
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Source string `json:"source"`
}

// savedProvenance decodes a wallet action's authoring provenance. It is the
// zero Provenance for an action without one or whose provenance can't be decoded.
func savedProvenance(record *core.Record) Provenance {
	var provenance Provenance
	raw := record.GetString("authoring_provenance")
	if raw == "" || json.Unmarshal([]byte(raw), &provenance) != nil {
		return Provenance{}
	}
	return provenance
}

// startsFrom returns the stored paths of the actions a wallet action was
// saved to start from, in order. It is empty, never nil.
func startsFrom(provenance Provenance) []string {
	paths := make([]string, 0, len(provenance.Prerequisites))
	for _, path := range provenance.Prerequisites {
		paths = append(paths, canonify.NormalizePath(path))
	}
	return paths
}

// savedStart is one action a wallet action was saved to start from: its
// record ID, empty for provenance saved without prerequisite_ids, and its
// path at that save.
type savedStart struct {
	ID   string
	Path string
}

// savedStarts returns the actions a wallet action was saved to start from,
// in order. The IDs are used only when the provenance has one for each path.
func savedStarts(provenance Provenance) []savedStart {
	paths := startsFrom(provenance)
	withIDs := len(provenance.PrerequisiteIDs) == len(paths)
	starts := make([]savedStart, len(paths))
	for i, path := range paths {
		starts[i].Path = path
		if withIDs {
			starts[i].ID = provenance.PrerequisiteIDs[i]
		}
	}
	return starts
}

// matches reports whether the start is record, whose current path is
// current; nil (an unsaved candidate) never matches. A start with an ID
// matches only that record. One without (provenance saved before
// prerequisite_ids) matches by its stored path, or by the organization and
// action segments of it: starting actions belong to the same wallet, so a
// renamed wallet changes only the middle segment.
func (s savedStart) matches(record *core.Record, current string) bool {
	if record == nil {
		return false
	}
	if s.ID != "" {
		return s.ID == record.Id
	}
	if s.Path == current {
		return true
	}
	stored, now := strings.Split(s.Path, "/"), strings.Split(current, "/")
	return len(stored) == 3 && len(now) == 3 && stored[0] == now[0] && stored[2] == now[2]
}

// savedStartPath returns the current path of the record a start's ID
// resolves to, else its stored path.
func savedStartPath(app core.App, start savedStart) (string, error) {
	if start.ID == "" {
		return start.Path, nil
	}
	record, err := app.FindRecordById("wallet_actions", start.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return start.Path, nil
	}
	if err != nil {
		return "", fmt.Errorf("find wallet action %s: %w", start.ID, err)
	}
	return walletActionPath(app, record)
}

// currentStartsFrom returns the current paths of the actions a wallet
// action was saved to start from, in order (savedStartPath). It is empty,
// never nil.
func currentStartsFrom(app core.App, provenance Provenance) ([]string, error) {
	starts := savedStarts(provenance)
	paths := make([]string, 0, len(starts))
	for _, start := range starts {
		path, err := savedStartPath(app, start)
		if err != nil {
			return nil, err
		}
		paths = append(paths, path)
	}
	return paths, nil
}

// parameterSources returns the provenance parameters that have a source, in
// order. It is empty, never nil.
func parameterSources(provenance Provenance) []ParameterSource {
	sources := make([]ParameterSource, 0, len(provenance.Parameters))
	for _, parameter := range provenance.Parameters {
		if parameter.Source != "" {
			sources = append(sources, ParameterSource(parameter))
		}
	}
	return sources
}

// ListWalletActions returns the selected wallet's actions that the caller's
// organization (selection.Organization, not the wallet's owner) owns or that
// are published, sorted by category then name. A non-empty category keeps
// only that category.
func ListWalletActions(app core.App, selection Selection, category string) ([]WalletAction, error) {
	filter := "wallet = {:wallet} && (owner = {:org} || published = true)"
	params := dbx.Params{"wallet": selection.Wallet.Id, "org": selection.Organization.Id}
	if category != "" {
		filter += " && category = {:category}"
		params["category"] = category
	}
	records, err := app.FindRecordsByFilter("wallet_actions", filter, "category,name", 0, 0, params)
	if err != nil {
		return nil, fmt.Errorf("list wallet actions: %w", err)
	}
	actions := make([]WalletAction, 0, len(records))
	for _, record := range records {
		path, err := walletActionPath(app, record)
		if err != nil {
			return nil, err
		}
		provenance := savedProvenance(record)
		starts, err := currentStartsFrom(app, provenance)
		if err != nil {
			return nil, err
		}
		actions = append(actions, WalletAction{
			Path:             path,
			Name:             record.GetString("name"),
			Category:         record.GetString("category"),
			Published:        record.GetBool("published"),
			Owned:            record.GetString("owner") == selection.Organization.Id,
			Parameters:       ActionParameters(record.GetString("code")),
			StartsFrom:       starts,
			ParameterSources: parameterSources(provenance),
		})
	}
	return actions, nil
}

// walletActionPath returns the canonified org/wallet/action path of a
// wallet action record.
func walletActionPath(app core.App, record *core.Record) (string, error) {
	path, err := canonify.BuildPath(
		app,
		record,
		canonify.CanonifyPaths["wallet_actions"],
		record.GetString("canonified_name"),
	)
	if err != nil {
		return "", fmt.Errorf("build wallet action path: %w", err)
	}
	return path, nil
}
