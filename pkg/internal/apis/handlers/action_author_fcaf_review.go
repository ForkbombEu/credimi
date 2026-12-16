// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package handlers

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/forkbombeu/credimi/pkg/internal/actionauthor"
	"github.com/forkbombeu/credimi/pkg/internal/apierror"
	"github.com/forkbombeu/credimi/pkg/internal/pbutils"
	"github.com/forkbombeu/credimi/pkg/internal/routing"
	"github.com/pocketbase/pocketbase/core"
)

// ActionAuthorFCAFActionRequest names an FCAF action an FCAF session saved
// automatically.
type ActionAuthorFCAFActionRequest struct {
	// Action is the action's canonified path, organization/wallet/action, as
	// the FCAF coverage reports it.
	Action string `json:"action" validate:"required"`
}

// ActionAuthorFCAFActionResponse is what keeping or discarding the action did.
type ActionAuthorFCAFActionResponse struct {
	Action string `json:"action"`
	// Result is kept, deleted (discarding an action the session created) or
	// restored (discarding an action that replaced an earlier version).
	Result string `json:"result"`
}

// HandleActionAuthorKeepFCAFAction marks an automatically saved FCAF action
// of the caller's organization as reviewed. Only an owner of the
// organization may.
func HandleActionAuthorKeepFCAFAction() func(*core.RequestEvent) error {
	return func(e *core.RequestEvent) error {
		input, orgID, apiErr := fcafReviewRequest(e)
		if apiErr != nil {
			return apiErr
		}
		if err := actionauthor.KeepFCAFAction(e.App, orgID, input.Action, e.Auth.Id); err != nil {
			return fcafReviewError(e, err)
		}
		return e.JSON(http.StatusOK, ActionAuthorFCAFActionResponse{
			Action: input.Action,
			Result: actionauthor.FCAFActionKept,
		})
	}
}

// HandleActionAuthorDiscardFCAFAction undoes the automatic save of an FCAF
// action of the caller's organization: it restores the version the save
// replaced, or deletes the action the save created. Only an owner of the
// organization may.
func HandleActionAuthorDiscardFCAFAction() func(*core.RequestEvent) error {
	return func(e *core.RequestEvent) error {
		input, orgID, apiErr := fcafReviewRequest(e)
		if apiErr != nil {
			return apiErr
		}
		result, err := actionauthor.DiscardFCAFAction(e.App, orgID, input.Action)
		if err != nil {
			return fcafReviewError(e, err)
		}
		return e.JSON(http.StatusOK, ActionAuthorFCAFActionResponse{
			Action: input.Action,
			Result: result,
		})
	}
}

// fcafReviewRequest returns the request and the id of the caller's
// organization, of which the caller must be an owner.
func fcafReviewRequest(
	e *core.RequestEvent,
) (ActionAuthorFCAFActionRequest, string, *apierror.APIError) {
	input, err := routing.GetValidatedInput[ActionAuthorFCAFActionRequest](e)
	if err != nil {
		return input, "", authoringAPIError(e, actionauthor.ErrInvalid)
	}
	if _, apiErr := actionAuthorCallerNamespace(e); apiErr != nil {
		return input, "", apiErr
	}
	org, err := pbutils.GetUserOrganization(e.App, e.Auth.Id)
	if err != nil {
		return input, "", authoringAPIError(e, fmt.Errorf("read organization: %w", err))
	}
	owner, err := isOrganizationOwner(e.App, e.Auth.Id, org.Id)
	if err != nil {
		return input, "", authoringAPIError(e, fmt.Errorf("check organization ownership: %w", err))
	}
	if !owner {
		return input, "", apierror.New(
			http.StatusForbidden,
			"action_author",
			"forbidden",
			"only an owner of the organization can keep or discard its FCAF actions",
		)
	}
	return input, org.Id, nil
}

// fcafReviewError answers a refused keep or discard.
func fcafReviewError(e *core.RequestEvent, err error) *apierror.APIError {
	switch {
	case errors.Is(err, actionauthor.ErrFCAFActionNotFound):
		return apierror.New(http.StatusNotFound, "action_author", "action_not_found", err.Error())
	case errors.Is(err, actionauthor.ErrFCAFActionReviewed):
		return apierror.New(http.StatusConflict, "action_author", "action_reviewed", err.Error())
	case errors.Is(err, actionauthor.ErrFCAFPreviousNameTaken),
		errors.Is(err, actionauthor.ErrFCAFPreviousDropped):
		return apierror.New(http.StatusConflict, "action_author", "conflict", err.Error())
	default:
		return authoringAPIError(e, err)
	}
}
