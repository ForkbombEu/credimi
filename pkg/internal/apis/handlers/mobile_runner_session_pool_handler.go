// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package handlers

import (
	"database/sql"
	"errors"
	"net/http"

	"github.com/forkbombeu/credimi/pkg/internal/actionauthor"
	"github.com/forkbombeu/credimi/pkg/internal/apierror"
	"github.com/forkbombeu/credimi/pkg/internal/routing"
	"github.com/forkbombeu/credimi/pkg/internal/temporalclient"
	"github.com/forkbombeu/credimi/pkg/workflowengine/activities"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"
)

// MobileRunnerSessionPoolRequest names a running action author session of
// the runner.
type MobileRunnerSessionPoolRequest struct {
	RunnerID  string `json:"runner_id"  validate:"required"`
	SessionID string `json:"session_id" validate:"required"`
}

// MobileRunnerSessionPoolResponse names the daily token pool the session
// spends: "own" for a session of the runner's organization, "others" for any
// other organization's, "linked" for a session billed to its organization's
// linked Claude organization through Credimi's relay.
type MobileRunnerSessionPoolResponse struct {
	Pool string `json:"pool"`
}

// HandleMobileRunnerSessionPool tells a runner's model proxy which of the
// runner's daily token pools a running action author session of the runner
// spends; the proxy meters and enforces the limits itself. A session not
// visible in Temporal yet answers 503, which the proxy retries; a session that
// is not a running, trusted session of the runner answers 404.
func HandleMobileRunnerSessionPool() func(*core.RequestEvent) error {
	return func(e *core.RequestEvent) error {
		input, err := routing.GetValidatedInput[MobileRunnerSessionPoolRequest](e)
		if err != nil {
			return apierror.New(
				http.StatusBadRequest,
				"mobile_runner",
				"invalid_request",
				err.Error(),
			)
		}
		record, _, apiErr := authorizeRunnerKey(e, input.RunnerID)
		if apiErr != nil {
			return apiErr
		}
		if !record.GetBool("agent_enabled") {
			return agentNotEnabledError()
		}
		ref, org, apiErr := runningRunnerSession(e, record, input.SessionID)
		if apiErr != nil {
			return apiErr
		}
		if ref.Billing == actionauthor.BillingLinked {
			return e.JSON(http.StatusOK, MobileRunnerSessionPoolResponse{
				Pool: actionauthor.BillingLinked,
			})
		}
		return e.JSON(http.StatusOK, MobileRunnerSessionPoolResponse{
			Pool: string(actionauthor.AllowanceFor(record, org.Id).Pool),
		})
	}
}

// runningRunnerSession returns sessionID, a running action author session
// Credimi started on the runner record, and the organization it was started
// for. A session not visible in Temporal yet answers 503; a session that is
// not a running, trusted session of the runner answers 404.
func runningRunnerSession(
	e *core.RequestEvent,
	record *core.Record,
	sessionID string,
) (activities.ActionAuthorSessionRef, *core.Record, *apierror.APIError) {
	var none activities.ActionAuthorSessionRef
	if runnerID, ok := actionauthor.SessionRunnerID(sessionID); !ok ||
		runnerID != record.Id {
		return none, nil, runnerSessionNotFound()
	}
	ctx := e.Request.Context()
	ref, err := activities.TrustedActionAuthorSession(
		ctx,
		e.App,
		actionAuthorSessionTemporalClient,
		sessionID,
	)
	switch {
	case errors.Is(err, actionauthor.ErrForbidden):
		return none, nil, runnerSessionNotFound()
	case errors.Is(err, actionauthor.ErrSessionNotVisible):
		// Temporal lists the run, or Credimi's run grant reaches it,
		// shortly: the proxy retries.
		return none, nil, temporalUnavailableError()
	case err != nil:
		e.App.Logger().Warn(
			"action author session pool lookup",
			"session", sessionID,
			"error", err,
		)
		return none, nil, temporalUnavailableError()
	}
	c, err := actionAuthorSessionTemporalClient(ref.Namespace)
	if err != nil {
		return none, nil, temporalUnavailableError()
	}
	described, err := temporalclient.Describe(ctx, c, ref.SessionWorkflowID, ref.SessionRunID)
	var notFound *serviceerror.NotFound
	if errors.As(err, &notFound) {
		return none, nil, runnerSessionNotFound()
	}
	if err != nil {
		return none, nil, temporalUnavailableError()
	}
	if described.GetWorkflowExecutionInfo().GetStatus() !=
		enumspb.WORKFLOW_EXECUTION_STATUS_RUNNING {
		return none, nil, runnerSessionNotFound()
	}
	org, err := e.App.FindFirstRecordByFilter(
		"organizations",
		"canonified_name = {:name}",
		dbx.Params{"name": ref.Organization},
	)
	if errors.Is(err, sql.ErrNoRows) {
		return none, nil, runnerSessionNotFound()
	}
	if err != nil {
		return none, nil, apierror.New(
			http.StatusInternalServerError,
			"organization",
			"failed_to_find_organization",
			err.Error(),
		)
	}
	return ref, org, nil
}

// runnerSessionNotFound answers a session that is not a running action
// author session of the calling runner.
func runnerSessionNotFound() *apierror.APIError {
	return apierror.New(
		http.StatusNotFound,
		"action_author",
		"session_not_found",
		"no running action author session of this runner",
	)
}
