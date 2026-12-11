// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package handlers

import (
	"errors"
	"net/http"
	"time"

	"github.com/forkbombeu/credimi/pkg/internal/actionauthor"
	"github.com/forkbombeu/credimi/pkg/internal/apierror"
	"github.com/forkbombeu/credimi/pkg/internal/claudebilling"
	"github.com/forkbombeu/credimi/pkg/internal/routing"
	"github.com/pocketbase/pocketbase/core"
)

// MobileRunnerClaudeTokenRequest names a running action author session of
// the runner paid by its organization's linked Claude organization. Refused
// is the token Anthropic last refused to the runner, which Credimi replaces.
type MobileRunnerClaudeTokenRequest struct {
	RunnerID  string `json:"runner_id"  validate:"required"`
	SessionID string `json:"session_id" validate:"required"`
	Refused   string `json:"refused"`
}

// MobileRunnerClaudeTokenResponse is a customer access token of the
// session's organization, which bills model calls to its Claude organization.
type MobileRunnerClaudeTokenResponse struct {
	AccessToken string `json:"access_token"`
	ExpiresAt   string `json:"expires_at"`
}

// HandleMobileRunnerClaudeToken hands a runner's model proxy the access token
// of the linked Claude organization that pays a running session of the
// runner. The token is never logged.
func HandleMobileRunnerClaudeToken() func(*core.RequestEvent) error {
	return func(e *core.RequestEvent) error {
		input, err := routing.GetValidatedInput[MobileRunnerClaudeTokenRequest](e)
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
		b := claudeBilling()
		if b == nil {
			return claudeBillingNotEnabled()
		}
		ref, org, apiErr := runningRunnerSession(e, record, input.SessionID)
		if apiErr != nil {
			return apiErr
		}
		// The runner must still be one that may run the organization's
		// linked sessions: a runner that is no longer admin-managed, or no
		// longer calls Anthropic, gets no token.
		if ref.Billing != actionauthor.BillingLinked ||
			!actionauthor.LinkedBillingRunner(record, org.Id) {
			return apierror.New(
				http.StatusForbidden,
				"action_author",
				"session_not_linked",
				"this session is not paid by a linked Claude organization",
			)
		}
		tok, err := b.AccessToken(e.Request.Context(), e.App, org.Id, input.Refused)
		if errors.Is(err, claudebilling.ErrNotLinked) {
			return apierror.New(
				http.StatusConflict,
				"claude_billing",
				"not_linked",
				"your organization's Claude link has ended; an owner must link it again in the organization settings",
			)
		}
		if err != nil {
			e.App.Logger().Error(
				"claude access token",
				"organization", org.Id,
				"session", input.SessionID,
				"error", err,
			)
			return claudeAnthropicUnavailable(
				"Anthropic did not issue a token for your organization",
			)
		}
		return e.JSON(http.StatusOK, MobileRunnerClaudeTokenResponse{
			AccessToken: tok.Token,
			ExpiresAt:   tok.Expires.UTC().Format(time.RFC3339),
		})
	}
}
