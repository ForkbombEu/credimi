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
	"time"

	"github.com/forkbombeu/credimi/pkg/internal/canonify"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/types"
)

// Errors of KeepFCAFAction and DiscardFCAFAction.
var (
	// ErrFCAFActionNotFound: the path is no wallet action of the organization.
	ErrFCAFActionNotFound = errors.New("no such action of your organization")
	// ErrFCAFActionReviewed: the action was not saved automatically, or an
	// owner already kept it.
	ErrFCAFActionReviewed = errors.New("this action is not waiting for review")
	// ErrFCAFPreviousNameTaken: another action has the name of the version
	// discarding restores.
	ErrFCAFPreviousNameTaken = errors.New("an action with this name already exists")
	// ErrFCAFPreviousDropped: the action replaced a version too large to keep
	// with it, so discarding cannot restore it.
	ErrFCAFPreviousDropped = errors.New(
		"the previous version was not kept; edit or delete the action instead",
	)
)

// Results of DiscardFCAFAction, and of KeepFCAFAction.
const (
	FCAFActionKept     = "kept"
	FCAFActionDeleted  = "deleted"
	FCAFActionRestored = "restored"
)

// KeepFCAFAction marks the automatically saved action at path (its
// canonified path) of the organization (a record id) as reviewed, keeping
// its code and recording the keeper (a user id) as its approver.
func KeepFCAFAction(app core.App, organizationID, path, keeperID string) error {
	return app.RunInTransaction(func(tx core.App) error {
		record, provenance, err := unreviewedAction(tx, organizationID, path)
		if err != nil {
			return err
		}
		provenance.Unreviewed = false
		provenance.Previous = nil
		provenance.ApproverID = keeperID
		provenance.ApprovedAt = time.Now().UTC().Format(time.RFC3339)
		record.Set("authoring_provenance", provenance)
		if err := tx.Save(record); err != nil {
			return fmt.Errorf("keep wallet action: %w", err)
		}
		return nil
	})
}

// DiscardFCAFAction undoes the automatic save of the action at path of the
// organization: it restores, in the same record, the version the save
// replaced (FCAFActionRestored), or deletes the action the save created
// (FCAFActionDeleted).
func DiscardFCAFAction(app core.App, organizationID, path string) (string, error) {
	var result string
	err := app.RunInTransaction(func(tx core.App) error {
		record, provenance, err := unreviewedAction(tx, organizationID, path)
		if err != nil {
			return err
		}
		previous := provenance.Previous
		if previous == nil {
			if provenance.ReplacedCodeSHA256 != "" {
				return ErrFCAFPreviousDropped
			}
			if err := tx.Delete(record); err != nil {
				return fmt.Errorf("delete wallet action: %w", err)
			}
			result = FCAFActionDeleted
			return nil
		}
		other, err := tx.FindFirstRecordByFilter(
			"wallet_actions",
			"owner = {:owner} && wallet = {:wallet} && name = {:name} && id != {:id}",
			dbx.Params{
				"owner":  organizationID,
				"wallet": record.GetString("wallet"),
				"name":   previous.Name,
				"id":     record.Id,
			},
		)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("find wallet action: %w", err)
		}
		if other != nil {
			return ErrFCAFPreviousNameTaken
		}
		record.Set("name", previous.Name)
		record.Set("code", previous.Code)
		record.Set("category", previous.Category)
		record.Set("tags", strings.Join(previous.Tags, ", "))
		// Runs made since the automatic save ran the discarded code.
		var restored json.RawMessage
		if len(previous.Provenance) > 0 {
			restored, err = withSavedAt(previous.Provenance, time.Now())
			if err != nil {
				return fmt.Errorf("restore wallet action: %w", err)
			}
		}
		if restored == nil {
			record.Set("authoring_provenance", nil)
		} else {
			record.Set("authoring_provenance", types.JSONRaw(restored))
		}
		if err := tx.Save(record); err != nil {
			return fmt.Errorf("restore wallet action: %w", err)
		}
		result = FCAFActionRestored
		return nil
	})
	return result, err
}

// withSavedAt is the raw provenance with saved_at set to at, every other
// key as stored; nil for a raw `null`.
func withSavedAt(raw json.RawMessage, at time.Time) (json.RawMessage, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, err
	}
	if fields == nil {
		return nil, nil
	}
	saved, err := json.Marshal(at.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return nil, err
	}
	fields["saved_at"] = saved
	return json.Marshal(fields)
}

// unreviewedAction returns the wallet action at path of the organization and
// its provenance, when an automatic save marked it not reviewed.
func unreviewedAction(
	app core.App,
	organizationID, path string,
) (*core.Record, Provenance, error) {
	record, err := canonify.Resolve(app, canonify.NormalizePath(path))
	if err != nil || record.Collection().Name != "wallet_actions" ||
		record.GetString("owner") != organizationID {
		return nil, Provenance{}, ErrFCAFActionNotFound
	}
	provenance := savedProvenance(record)
	if !provenance.Unreviewed {
		return nil, Provenance{}, ErrFCAFActionReviewed
	}
	return record, provenance, nil
}
