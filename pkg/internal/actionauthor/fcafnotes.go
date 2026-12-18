// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package actionauthor

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
)

// fcafRoleNotesCollection holds the agent's note on each FCAF role of a
// wallet, one per organization, wallet and role.
const fcafRoleNotesCollection = "fcaf_role_notes"

// MaxFCAFNoteRunes bounds an agent's note on an FCAF role.
const MaxFCAFNoteRunes = 2000

// RecordFCAFNote stores note as the organization's note on the FCAF role of
// the wallet, replacing the one it had. An empty note, or one longer than
// MaxFCAFNoteRunes, is ErrInvalid.
func RecordFCAFNote(app core.App, organizationID, walletID, role, note string) error {
	switch {
	case strings.TrimSpace(note) == "":
		return fmt.Errorf("%w: fcaf note: the note is empty", ErrInvalid)
	case utf8.RuneCountInString(note) > MaxFCAFNoteRunes:
		return fmt.Errorf(
			"%w: fcaf note: the note is longer than %d characters", ErrInvalid, MaxFCAFNoteRunes,
		)
	}
	record, err := app.FindFirstRecordByFilter(
		fcafRoleNotesCollection,
		"owner = {:owner} && wallet = {:wallet} && role = {:role}",
		dbx.Params{"owner": organizationID, "wallet": walletID, "role": role},
	)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		collection, err := app.FindCollectionByNameOrId(fcafRoleNotesCollection)
		if err != nil {
			return fmt.Errorf("find %s: %w", fcafRoleNotesCollection, err)
		}
		record = core.NewRecord(collection)
		record.Set("owner", organizationID)
		record.Set("wallet", walletID)
		record.Set("role", role)
	case err != nil:
		return fmt.Errorf("find fcaf note: %w", err)
	}
	record.Set("note", note)
	if err := app.Save(record); err != nil {
		return fmt.Errorf("save fcaf note: %w", err)
	}
	return nil
}

// fcafNotes returns the organization's notes on the FCAF roles of the
// wallet, by role.
func fcafNotes(app core.App, organizationID, walletID string) (map[string]string, error) {
	records, err := app.FindAllRecords(
		fcafRoleNotesCollection,
		dbx.HashExp{"owner": organizationID, "wallet": walletID},
	)
	if err != nil {
		return nil, fmt.Errorf("list fcaf notes: %w", err)
	}
	notes := make(map[string]string, len(records))
	for _, record := range records {
		notes[record.GetString("role")] = record.GetString("note")
	}
	return notes, nil
}
