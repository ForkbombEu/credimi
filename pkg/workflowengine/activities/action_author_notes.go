// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package activities

import (
	"context"
	"strings"

	"github.com/forkbombeu/credimi/pkg/internal/actionauthor"
	"github.com/forkbombeu/credimi/pkg/workflowengine"
	"github.com/pocketbase/pocketbase/core"
)

// RecordActionAuthorFCAFNoteActivityName is the action author activity the
// Python agent calls to record its note on an FCAF role.
const RecordActionAuthorFCAFNoteActivityName = "Record action author FCAF note"

// RecordActionAuthorFCAFNoteInput is the agent's note on a role of the
// session's suite.
type RecordActionAuthorFCAFNoteInput struct {
	Role string `json:"role"`
	Note string `json:"note"`
}

// RecordActionAuthorFCAFNoteActivity stores the caller FCAF session's note on
// a role of its wallet, for the session's organization
// (actionauthor.RecordFCAFNote); a fix session records only the roles it
// fixes.
type RecordActionAuthorFCAFNoteActivity struct {
	workflowengine.BaseActivity
	authorSessionLookup
	app core.App
}

// NewRecordActionAuthorFCAFNoteActivity binds the note store to the
// application.
func NewRecordActionAuthorFCAFNoteActivity(app core.App) *RecordActionAuthorFCAFNoteActivity {
	return &RecordActionAuthorFCAFNoteActivity{
		BaseActivity: workflowengine.BaseActivity{
			Name: RecordActionAuthorFCAFNoteActivityName,
		},
		authorSessionLookup: newAuthorSessionLookup(app),
		app:                 app,
	}
}

// Name returns the registered Temporal activity name.
func (a *RecordActionAuthorFCAFNoteActivity) Name() string { return a.BaseActivity.Name }

// Execute records the note for the activity's actual caller.
func (a *RecordActionAuthorFCAFNoteActivity) Execute(
	ctx context.Context,
	in workflowengine.ActivityInput,
) (workflowengine.ActivityResult, error) {
	var result workflowengine.ActivityResult
	payload, err := workflowengine.DecodePayload[RecordActionAuthorFCAFNoteInput](in.Payload)
	if err != nil {
		return result, a.NewMissingOrInvalidPayloadError(err)
	}
	if err := a.record(ctx, activityCaller(ctx), payload); err != nil {
		return result, err
	}
	result.Output = struct{}{}
	return result, nil
}

func (a *RecordActionAuthorFCAFNoteActivity) record(
	ctx context.Context,
	caller authorCaller,
	payload RecordActionAuthorFCAFNoteInput,
) error {
	ref, selection, scope, err := a.fcafSession(ctx, &a.BaseActivity, a.app, caller)
	if err != nil {
		return err
	}
	role := strings.TrimSpace(payload.Role)
	if _, err := actionauthor.FCAFSuiteRole(scope, role); err != nil {
		return actionAuthorError(&a.BaseActivity, err)
	}
	scope, err = FCAFFixScope(a.app, ref, selection, scope, a.fcafRunState(ctx, ref.Organization))
	if err != nil {
		return actionAuthorError(&a.BaseActivity, err)
	}
	if err := actionauthor.CheckFCAFFixRole(scope, role); err != nil {
		return actionAuthorError(&a.BaseActivity, err)
	}
	err = actionauthor.RecordFCAFNote(
		a.app,
		selection.Organization.Id,
		selection.Wallet.Id,
		role,
		payload.Note,
	)
	if err != nil {
		return actionAuthorError(&a.BaseActivity, err)
	}
	return nil
}
