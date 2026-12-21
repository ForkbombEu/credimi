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

// savedStart is one action a wallet action was saved to start from: its
// record ID, empty when the provenance has no ID for each path (savedStarts)
// or its record is gone (liveStarts), and its path at that save.
type savedStart struct {
	ID   string
	Path string
}

// unknownStarts says what an action whose provenance has unknown starts (savedStarts) lacks.
const unknownStarts = "was saved without the IDs of its starting actions, " +
	"so later actions can't start from it"

// savedStarts returns the actions a wallet action was saved to start from,
// in order, with their stored paths normalized, and whether they are known:
// the provenance has an ID for each path. Unknown starts carry their stored
// paths only (resolvePrerequisiteRecords refuses them; ListWalletActions
// shows the paths). It is empty, never nil.
func savedStarts(provenance Provenance) (starts []savedStart, known bool) {
	known = len(provenance.PrerequisiteIDs) == len(provenance.Prerequisites)
	starts = make([]savedStart, len(provenance.Prerequisites))
	for i, path := range provenance.Prerequisites {
		starts[i].Path = canonify.NormalizePath(path)
		if known {
			starts[i].ID = provenance.PrerequisiteIDs[i]
		}
	}
	return starts, known
}

// liveStarts clears the ID of each start whose record is gone, so a starting
// action deleted and saved again under the same name falls back to the path
// rule of matches.
func liveStarts(app core.App, starts []savedStart) ([]savedStart, error) {
	for i := range starts {
		if starts[i].ID == "" {
			continue
		}
		_, err := app.FindRecordById("wallet_actions", starts[i].ID)
		if errors.Is(err, sql.ErrNoRows) {
			starts[i].ID = ""
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("find wallet action %s: %w", starts[i].ID, err)
		}
	}
	return starts, nil
}

// matches reports whether the start is record, an action of the selected
// wallet; nil (an unsaved candidate) never matches. A start with an ID
// matches only that record. One without (its record is gone) matches by the
// action segment of its stored path, so a renamed wallet or organization
// keeps it.
func (s savedStart) matches(record *core.Record) bool {
	if record == nil {
		return false
	}
	if s.ID != "" {
		return s.ID == record.Id
	}
	stored := strings.Split(s.Path, "/")
	return len(stored) == 3 && stored[2] == record.GetString("canonified_name")
}

// hiddenStartPath stands for a start that is another organization's
// unpublished action, whose path its owner keeps private, or a stored path
// that names no action orgID may see.
const hiddenStartPath = "(an action your organization cannot see)"

// savedStartPath returns the current path of the record a start's ID
// resolves to when that record is published or owned by orgID, and
// hiddenStartPath when it is another organization's unpublished action. A
// start without an ID, or whose record is gone, returns storedStartPath;
// holderOwner owns the action whose provenance holds the start.
func savedStartPath(app core.App, orgID, holderOwner string, start savedStart) (string, error) {
	if start.ID == "" {
		return storedStartPath(app, orgID, holderOwner, start.Path)
	}
	record, err := app.FindRecordById("wallet_actions", start.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return storedStartPath(app, orgID, holderOwner, start.Path)
	}
	if err != nil {
		return "", fmt.Errorf("find wallet action %s: %w", start.ID, err)
	}
	if !record.GetBool("published") && record.GetString("owner") != orgID {
		return hiddenStartPath, nil
	}
	return walletActionPath(app, record)
}

// storedStartPath returns a start's stored path to orgID when orgID owns the
// action whose provenance holds it (holderOwner: the path is its own history,
// even after a rename or a deletion) or when the path names an action orgID
// may see (CheckRecordAccess), else hiddenStartPath: the path may name
// another organization's unpublished action.
func storedStartPath(app core.App, orgID, holderOwner, path string) (string, error) {
	if holderOwner == orgID {
		return path, nil
	}
	_, err := CheckRecordAccess(app, "wallet_actions", path, orgID)
	if errors.Is(err, ErrInvalid) {
		return hiddenStartPath, nil
	}
	if err != nil {
		return "", err
	}
	return path, nil
}

// currentStartsFrom returns the paths of the actions a wallet action was
// saved to start from, in order, as savedStartPath shows them to orgID. The
// action is owned by holderOwner. It is empty, never nil.
func currentStartsFrom(
	app core.App,
	orgID, holderOwner string,
	provenance Provenance,
) ([]string, error) {
	starts, _ := savedStarts(provenance)
	paths := make([]string, 0, len(starts))
	for _, start := range starts {
		path, err := savedStartPath(app, orgID, holderOwner, start)
		if err != nil {
			return nil, err
		}
		paths = append(paths, path)
	}
	return paths, nil
}

// parameterSources returns the provenance parameters that have a source
// orgID owns or that is published, in order: another organization's
// unpublished or a missing source is left out. It is empty, never nil.
func parameterSources(
	app core.App,
	orgID string,
	provenance Provenance,
) ([]ParameterSource, error) {
	sources := make([]ParameterSource, 0, len(provenance.Parameters))
	for _, parameter := range provenance.Parameters {
		collection, ok := sourceCollections[parameter.Kind]
		if parameter.Source == "" || !ok {
			continue
		}
		_, err := CheckRecordAccess(app, collection, parameter.Source, orgID)
		if errors.Is(err, ErrInvalid) {
			continue
		}
		if err != nil {
			return nil, err
		}
		sources = append(sources, ParameterSource(parameter))
	}
	return sources, nil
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
		starts, err := currentStartsFrom(
			app,
			selection.Organization.Id,
			record.GetString("owner"),
			provenance,
		)
		if err != nil {
			return nil, err
		}
		sources, err := parameterSources(app, selection.Organization.Id, provenance)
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
			ParameterSources: sources,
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
