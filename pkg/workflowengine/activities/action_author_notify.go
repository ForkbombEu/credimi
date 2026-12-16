// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package activities

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/forkbombeu/credimi/pkg/internal/actionauthor"
	"github.com/forkbombeu/credimi/pkg/internal/errorcodes"
	"github.com/forkbombeu/credimi/pkg/internal/webpush"
	"github.com/forkbombeu/credimi/pkg/workflowengine"
	"github.com/pocketbase/pocketbase/core"
)

// NotifyActionAuthorCampaignActivityName is the action author activity the
// Python agent calls when an FCAF campaign that saved its actions
// automatically ends.
const NotifyActionAuthorCampaignActivityName = "Notify action author campaign"

// NotifyActionAuthorCampaignInput counts the campaign's roles by how they
// ended. The counts come from the agent and are only displayed.
type NotifyActionAuthorCampaignInput struct {
	Saved   int `json:"saved"`
	Blocked int `json:"blocked"`
	Skipped int `json:"skipped"`
}

// NotifyActionAuthorCampaignOutput reports how many Web Push notifications
// were delivered.
type NotifyActionAuthorCampaignOutput struct {
	Sent int `json:"sent"`
}

// notifiedCampaigns holds the session workflow IDs whose campaign was, or is
// being, notified, so a session notifies once even when its notifications run
// concurrently: an ID is reserved before sending and released if the send
// fails. It is cleared whole when it passes maxNotifiedCampaigns entries.
var (
	notifiedCampaigns     sync.Map
	notifiedCampaignCount atomic.Int64
)

const maxNotifiedCampaigns = 4096

// NotifyActionAuthorCampaignActivity tells the user who started the caller's
// FCAF session with fcaf_auto_save, through Web Push, that its campaign
// ended, once per session. Nothing is stored in the database.
type NotifyActionAuthorCampaignActivity struct {
	workflowengine.BaseActivity
	authorSessionLookup
	app core.App
}

// NewNotifyActionAuthorCampaignActivity binds the campaign notification to
// the application.
func NewNotifyActionAuthorCampaignActivity(app core.App) *NotifyActionAuthorCampaignActivity {
	return &NotifyActionAuthorCampaignActivity{
		BaseActivity: workflowengine.BaseActivity{
			Name: NotifyActionAuthorCampaignActivityName,
		},
		authorSessionLookup: newAuthorSessionLookup(app),
		app:                 app,
	}
}

// Name returns the registered Temporal activity name.
func (a *NotifyActionAuthorCampaignActivity) Name() string { return a.BaseActivity.Name }

// Execute notifies the session starter of the activity's actual caller.
func (a *NotifyActionAuthorCampaignActivity) Execute(
	ctx context.Context,
	in workflowengine.ActivityInput,
) (workflowengine.ActivityResult, error) {
	var result workflowengine.ActivityResult
	payload, err := workflowengine.DecodePayload[NotifyActionAuthorCampaignInput](in.Payload)
	if err != nil {
		return result, a.NewMissingOrInvalidPayloadError(err)
	}
	output, err := a.notify(ctx, activityCaller(ctx), payload)
	if err != nil {
		return result, err
	}
	result.Output = output
	return result, nil
}

func (a *NotifyActionAuthorCampaignActivity) notify(
	ctx context.Context,
	caller authorCaller,
	payload NotifyActionAuthorCampaignInput,
) (NotifyActionAuthorCampaignOutput, error) {
	ref, selection, _, err := a.fcafSession(ctx, &a.BaseActivity, a.app, caller)
	if err != nil {
		return NotifyActionAuthorCampaignOutput{}, err
	}
	if !ref.FCAFAutoSave {
		return NotifyActionAuthorCampaignOutput{}, actionAuthorError(&a.BaseActivity, fmt.Errorf(
			"%w: only a session started with fcaf_auto_save notifies its campaign",
			actionauthor.ErrForbidden,
		))
	}
	if _, notified := notifiedCampaigns.LoadOrStore(ref.SessionWorkflowID, struct{}{}); notified {
		return NotifyActionAuthorCampaignOutput{}, actionAuthorError(&a.BaseActivity, fmt.Errorf(
			"%w: this session's campaign was already notified",
			actionauthor.ErrForbidden,
		))
	}
	walletName := ""
	if selection.Wallet != nil {
		walletName = selection.Wallet.GetString("name")
	}
	sent, err := webpush.NotifyActionAuthorCampaign(ctx, a.app, webpush.CampaignRequest{
		UserID:     ref.Session.ActorID,
		WalletName: walletName,
		SessionID:  ref.SessionWorkflowID,
		Summary:    campaignSummary(payload),
		AppURL:     workflowengine.AppURL(a.app),
	})
	if err != nil {
		notifiedCampaigns.Delete(ref.SessionWorkflowID)
		return NotifyActionAuthorCampaignOutput{}, a.NewCodedError(
			errorcodes.ExecuteHTTPRequestFailed,
			true,
			fmt.Errorf("send action author campaign notifications: %w", err),
		)
	}
	if notifiedCampaignCount.Add(1) > maxNotifiedCampaigns {
		notifiedCampaigns.Clear()
		notifiedCampaignCount.Store(1)
		notifiedCampaigns.Store(ref.SessionWorkflowID, struct{}{})
	}
	return NotifyActionAuthorCampaignOutput{Sent: sent}, nil
}

// campaignSummary displays the agent's counts, a negative one as 0.
func campaignSummary(payload NotifyActionAuthorCampaignInput) string {
	return fmt.Sprintf(
		"%d saved, %d blocked, %d skipped",
		max(payload.Saved, 0), max(payload.Blocked, 0), max(payload.Skipped, 0),
	)
}
