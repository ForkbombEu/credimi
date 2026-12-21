// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package activities

import (
	"strings"
	"testing"

	"github.com/forkbombeu/credimi/pkg/internal/actionauthor"
	"github.com/forkbombeu/credimi/pkg/internal/errorcodes"
	"github.com/stretchr/testify/require"
)

const noteTestRole = "fcaf-expect-request-rejected"

func TestRecordActionAuthorFCAFNote(t *testing.T) {
	setFCAFTestEnv(t)
	app, session, _ := authorSaveFixture(t)
	record := func() *RecordActionAuthorFCAFNoteActivity {
		a := NewRecordActionAuthorFCAFNoteActivity(app)
		a.authorSessionLookup = fcafSessionLookup(t, app, session).lookup()
		return a
	}
	notes := func() []string {
		records, err := app.FindAllRecords("fcaf_role_notes")
		require.NoError(t, err)
		texts := make([]string, len(records))
		for i, r := range records {
			texts[i] = r.GetString("role") + ": " + r.GetString("note")
		}
		return texts
	}

	chat := NewRecordActionAuthorFCAFNoteActivity(app)
	chat.authorSessionLookup = buildSessionLookup(t, app, session).lookup()
	err := chat.record(t.Context(), authorTestCaller(), RecordActionAuthorFCAFNoteInput{
		Role: noteTestRole, Note: "n",
	})
	requireActivityError(t, err, errorcodes.RecordNotAccessible, true)
	require.ErrorContains(t, err, "this session does not author FCAF actions")

	err = record().record(t.Context(), authorTestCaller(), RecordActionAuthorFCAFNoteInput{
		Role: "fcaf-no-such-role", Note: "n",
	})
	requireActivityError(t, err, errorcodes.MissingOrInvalidPayload, true)

	err = record().record(t.Context(), authorTestCaller(), RecordActionAuthorFCAFNoteInput{
		Role: noteTestRole, Note: strings.Repeat("é", actionauthor.MaxFCAFNoteRunes+1),
	})
	requireActivityError(t, err, errorcodes.MissingOrInvalidPayload, true)
	require.ErrorContains(t, err, "longer than 2000 characters")
	require.Empty(t, notes())

	for _, note := range []string{"the wallet never answers", "it shows an error screen"} {
		require.NoError(t, record().record(t.Context(), authorTestCaller(),
			RecordActionAuthorFCAFNoteInput{Role: noteTestRole, Note: note}))
	}
	require.Equal(t, []string{noteTestRole + ": it shows an error screen"}, notes(),
		"the second note replaces the first")
}

func TestFCAFCoverageShowsNotes(t *testing.T) {
	setFCAFTestEnv(t)
	app, session, _ := authorSaveFixture(t)
	record := NewRecordActionAuthorFCAFNoteActivity(app)
	record.authorSessionLookup = fcafSessionLookup(t, app, session).lookup()
	require.NoError(t, record.record(
		t.Context(),
		authorTestCaller(),
		RecordActionAuthorFCAFNoteInput{
			Role: noteTestRole,
			Note: "cannot be written: no reject button",
		},
	))

	list := NewListActionAuthorFCAFRolesActivity(app)
	list.authorSessionLookup = fcafSessionLookup(t, app, session).lookup()
	output, err := list.list(t.Context(), authorTestCaller())
	require.NoError(t, err)
	for _, role := range output.Roles {
		if role.Role != noteTestRole {
			require.Empty(t, role.Note, role.Role)
			continue
		}
		require.Equal(t, actionauthor.FCAFStateToWrite, role.State)
		require.Equal(t, "cannot be written: no reject button", role.Note)
	}
}
