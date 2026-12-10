// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package handlers

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"time"

	"github.com/forkbombeu/credimi/pkg/internal/actionauthor"
	"github.com/forkbombeu/credimi/pkg/internal/apierror"
	"github.com/forkbombeu/credimi/pkg/internal/canonify"
	"github.com/forkbombeu/credimi/pkg/internal/claudebilling"
	"github.com/forkbombeu/credimi/pkg/internal/middlewares"
	"github.com/forkbombeu/credimi/pkg/internal/mobilerunner"
	"github.com/forkbombeu/credimi/pkg/internal/pbutils"
	"github.com/forkbombeu/credimi/pkg/internal/routing"
	"github.com/forkbombeu/credimi/pkg/internal/temporalclient"
	"github.com/forkbombeu/credimi/pkg/workflowengine"
	"github.com/forkbombeu/credimi/pkg/workflowengine/activities"
	"github.com/forkbombeu/credimi/pkg/workflowengine/authorsession"
	"github.com/forkbombeu/credimi/pkg/workflowengine/mobiledevicesemaphore"
	"github.com/forkbombeu/credimi/pkg/workflowengine/semaphoreclient"
	"github.com/google/uuid"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/hook"
	commonpb "go.temporal.io/api/common/v1"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"
	workflowpb "go.temporal.io/api/workflow/v1"
	"go.temporal.io/api/workflowservice/v1"
	"go.temporal.io/sdk/client"
)

// ActionAuthorRoutes starts sessions after authenticating and authorizing their Credimi actor.
var ActionAuthorRoutes = routing.RouteGroup{
	BaseURL:                "/api/action-author",
	AuthenticationRequired: true,
	Middlewares: []*hook.Handler[*core.RequestEvent]{
		{Func: middlewares.ErrorHandlingMiddleware},
	},
	Routes: []routing.RouteDefinition{
		{
			Method:         http.MethodGet,
			Path:           "/wallet-versions",
			Handler:        HandleActionAuthorWalletVersions,
			OperationID:    "actionAuthor.listWalletVersions",
			Summary:        "List wallet versions available for authoring",
			Description:    "List the builds available for authoring to the authenticated caller, member of an organization (the user's first organization, as for pipeline runs): builds of the caller's organization's wallets and of other organizations' published wallets (their Play Store app, and their versions whose installer is downloadable), with the platforms each build supports and its source. A build is a wallet version with an Android APK or iOS simulator app (source installer, identifier organization/wallet/version), or, for Android only, a wallet with a Play Store app (google_app_id, or the id of its play.google.com playstore_url), installed from the Play Store at session start (source store, identifier organization/wallet, version_tag \"store install\", platforms [android]). The iOS simulator has no App Store, so iOS builds are only wallet versions with an iOS simulator app. These are the only builds accepted by the session start endpoint. A caller without an organization gets an empty list.",
			ResponseSchema: ActionAuthorWalletVersionsResponse{},
		},
		{
			Method:         http.MethodGet,
			Path:           "/devices",
			Handler:        HandleActionAuthorDevices,
			OperationID:    "actionAuthor.listDevices",
			Summary:        "List devices available for authoring",
			Description:    "List the Android devices and iOS simulators the caller's organization can author on: devices of its own enabled runners, and of enabled runners of other organizations that offer the agent to other organizations (`agent_others_daily_tokens` above 0) or accept sessions billed to the caller's Claude organization (linked billing) and are shared with the caller's organization as for pipelines (`mobilerunner.SharedWith`: published), with the authoring platform each device implies. billing_options lists who can pay for a session on the device: runner (the runner's own model key) and linked (the caller organization's linked Claude organization); an organization linked to Claude gets only linked on other organizations' runners that accept it. Every session runs in its runner's namespace, runner-<runner record id>. agent_available reports whether the runner's action author polled its task queue there in the last two minutes (false when Temporal is unreachable); only devices with is_online and agent_available can start a session. Sorted by runner name, then device name. A caller without an organization gets an empty list.",
			ResponseSchema: ActionAuthorDevicesResponse{},
		},
		{
			Method:         http.MethodPost,
			Path:           "/sessions",
			Handler:        HandleActionAuthorStart,
			OperationID:    "actionAuthor.startSession",
			Summary:        "Queue a wallet-action authoring session on a runner device",
			Description:    "Queue an authoring session for a member of an organization (the user's first organization, as for pipeline runs) on the selected device through the mobile-device semaphore. The session runs in the device runner's namespace, runner-<runner record id>. The device type decides the platform (Android devices: android, iOS simulators: ios). wallet_version_identifier is organization/wallet/version for an uploaded installer of that platform of a wallet of the caller's organization or a published wallet of another organization (downloadable versions only), or, on an Android device only, organization/wallet for its wallet installed from the Play Store at session start (the device needs the Play Store with a signed-in account; otherwise the agent reports the failure in the chat and closes the session); GET /api/action-author/wallet-versions lists both. Saved actions are owned by the caller's organization. The iOS simulator has no App Store: organization/wallet on an iOS simulator answers 400 invalid_request before anything is queued. An unpublished wallet of another organization, or a non-downloadable version of one, answers 403 forbidden. The device must belong to an enabled, online runner of the caller's organization, or to a published runner of another organization that offers the agent to other organizations; any other device answers 404 device_not_found, and a disabled runner answers like an offline one (503). A caller who is not a member of any organization answers 403 forbidden. A runner whose action author has not polled <runner_id>-ActionAuthor in the runner's namespace in the last two minutes answers 503 agent_unavailable. The agent sets each action's plan in the chat and Credimi checks it on every call that uses it; the session can save several actions. mode fcaf (Android devices only, else 422 fcaf_not_supported) authors the wallet's FCAF actions of the relying-party suite; with fcaf_fix true (only with mode fcaf, else 400 invalid_request) the session fixes only the roles whose action failed in the wallet's last FCAF pipeline run (their coverage verdict is failing), starting from their saved actions and replaying them on the requests they failed on, and answers 422 fcaf_nothing_to_fix when no role failed. With fcaf_auto_save true (only with mode fcaf, else 400 invalid_request) the session saves its actions at the end without a review, marked unreviewed in the FCAF coverage for an owner to keep or discard (POST /api/action-author/fcaf-actions/keep and /discard), and closes after saving. The runner owner sets two daily limits of model tokens (UTC day) in the runner's configuration: one for sessions of the runner's own organization (0: no limit) and one shared by every other organization (0: the agent is not offered to them). A start after the day's tokens of the caller's pool reach its limit answers 429 quota_exceeded. Poll GET /api/pipeline/queue/{ticket_id}?device_ids=<device_id>: once running, its workflow_id is the session and <workflow_id>-author is the chat workflow. Unless fcaf_auto_save, this endpoint does not save an action: the session's user accepts or refuses each candidate through POST /api/action-author/reviews. billing is runner or linked (empty: runner when the runner accepts it, else linked); billing_token_budget (10000-10000000, default 600000) is the token budget of a linked session. Errors: 409 billing_not_available when the device's runner does not accept that billing, 402 link_required when the organization is not linked to a Claude organization, 429 budget_exhausted when its daily Claude budget is used, 422 budget_too_large when the session budget exceeds what is left today.",
			ResponseStatus: http.StatusAccepted,
			RequestSchema:  ActionAuthorStartRequest{},
			ResponseSchema: ActionAuthorStartResponse{},
		},
		{
			Method:         http.MethodGet,
			Path:           "/sessions",
			Handler:        HandleActionAuthorSessions,
			OperationID:    "actionAuthor.listSessions",
			Summary:        "List a wallet's recent authoring sessions",
			Description:    "List the ten latest authoring sessions the caller started for their organization on the wallet organization/wallet (its Play Store build and every version), newest first, with their Temporal status (for example Running or Completed), start time (RFC 3339), build, mode (chat or fcaf), device path and device name (empty when the device no longer exists). A session Temporal cannot describe is left out.",
			ResponseSchema: ActionAuthorSessionsResponse{},
			QuerySearchAttributes: []routing.QuerySearchAttribute{
				{
					Name:        "wallet",
					Required:    true,
					Description: "Wallet of the sessions: organization/wallet (canonified names).",
				},
			},
		},
		{
			Method:         http.MethodGet,
			Path:           "/fcaf-coverage",
			Handler:        HandleActionAuthorFCAFCoverage,
			OperationID:    "actionAuthor.fcafCoverage",
			Summary:        "FCAF coverage of a wallet",
			Description:    "Lists the FCAF relying-party roles and, for each, the caller organization's action on the wallet: missing, current, incomplete, stale or unmanaged, the role's fails_when (what the wallet does when the action's wallet check trips), and for a saved FCAF action the agent's verdict (passed, unsupported or finding) and note (without a leading verdict prefix), with the warnings about the wallet. unreviewed marks an action an FCAF session saved automatically that no owner kept yet, discard_restores one whose discard restores the version it replaced, and discard_blocked one whose replaced version was too large to keep, so Discard answers 409. run_summary (null without one) and run_url are the test summary and link of the latest finished complete run of the wallet's FCAF pipelines (POST /api/action-author/fcaf-pipeline), else of its latest finished subset run, and each role's run how its action did in the latest finished run that ran it (the complete run, or a newer subset run): status ok, failing (the action stopped somewhere other than one of its wallet checks, the assertTrue: false it runs only when the wallet does what the role forbids and the labelled assertions of the same command list, with the Maestro command and the fixture of its first such step; failed_fixtures lists the fixtures <scenario>#<step> of every such step, at most 32), finding (the action failed only at its wallet checks: the wallet did what the role forbids; finding_fixtures lists the fixtures of those steps, at most 32) or not_run, with steps_run the requests the action ran, and the role's verdict from the run: failing, finding (a finding run, or the action ran and one of the role's tests failed, failed_tests lists at most 20), blocked, passed or not_run, with tests_run; null when no such run ran it. Test statuses merge across runs like the outcomes. A current or incomplete action the run covered has verdict_source pipeline and the run's verdict as verdict; otherwise a recorded agent verdict is the verdict with verdict_source authoring (not verified yet). Only the 20 newest runs of the caller's organization on the wallet's FCAF records are read. A failing run changes neither status nor result.",
			ResponseSchema: ActionAuthorFCAFCoverageResponse{},
			QuerySearchAttributes: []routing.QuerySearchAttribute{
				{
					Name:        "wallet",
					Required:    true,
					Description: "Wallet: organization/wallet (canonified names).",
				},
			},
		},
		{
			Method:         http.MethodPost,
			Path:           "/fcaf-pipeline",
			Handler:        HandleActionAuthorFCAFPipeline,
			OperationID:    "actionAuthor.runFCAFPipeline",
			Summary:        "Build and run a wallet's FCAF relying-party validation",
			Description:    "Build the FCAF relying-party validation pipeline of a wallet build (wallet_version_identifier as for sessions, Android installer or store build) from the caller organization's FCAF actions of the wallet, and queue it on device_id as POST /api/pipeline/queue does. Only an owner of the caller's organization may (403 forbidden otherwise). Roles whose action is current or incomplete are the wallet's; a scenario needing another role is left out and listed in skipped with its missing roles, and only its tests are dropped: every build keeps only the tests whose evidence it produces. The pipeline record \"FCAF relying-party validation - <wallet owner>/<wallet>\" (the canonified wallet path) of the caller's organization is created unpublished or its yaml replaced (a published one answers 409 conflict); scenarios (scenario file names of the suite, with or without .yaml) limits the build to those scenarios and stores it on the record of that set of scenarios, suffixed \" - scenarios <hash>\" (the first 8 hex digits of the sha256 of the sorted file names joined by newlines). The pipeline runs the scenarios' reference credentials and use cases, which must be the caller organization's own or published: 422 fcaf_credential_unavailable lists the others. When the wallet's FCAF profile says credential_issuer jwt-proof, the pipeline issues Capture's jwt-proof twin of every credential (from Capture's /fcaf list) and needs the published `<record>-jwt-proof` reference credentials; 503 capture_unavailable when that list cannot be read. An unknown or repeated scenario answers 422 fcaf_unknown_scenario, no scenario that can run 422 fcaf_nothing_to_run, a device that is not Android 422 fcaf_not_supported; device access and availability are checked as for pipelines.",
			RequestSchema:  ActionAuthorFCAFPipelineRequest{},
			ResponseSchema: ActionAuthorFCAFPipelineResponse{},
		},
		{
			Method:         http.MethodPost,
			Path:           "/fcaf-actions/keep",
			Handler:        HandleActionAuthorKeepFCAFAction,
			OperationID:    "actionAuthor.keepFCAFAction",
			Summary:        "Keep an FCAF action saved automatically",
			Description:    "Mark an FCAF action of the caller's organization that an FCAF session saved automatically (unreviewed in the FCAF coverage) as reviewed, keeping its code; the keeping owner becomes its approver (approver_id, approved_at). action is the action's path, organization/wallet/action, as the coverage reports it. Only an owner of the caller's organization may (403 forbidden otherwise); an action of another organization or no action answers 404 action_not_found, an action not waiting for review 409 action_reviewed. result is kept.",
			RequestSchema:  ActionAuthorFCAFActionRequest{},
			ResponseSchema: ActionAuthorFCAFActionResponse{},
		},
		{
			Method:         http.MethodPost,
			Path:           "/fcaf-actions/discard",
			Handler:        HandleActionAuthorDiscardFCAFAction,
			OperationID:    "actionAuthor.discardFCAFAction",
			Summary:        "Discard an FCAF action saved automatically",
			Description:    "Undo the automatic save of an FCAF action of the caller's organization (unreviewed in the FCAF coverage): an action the save created is deleted (result deleted); an action that replaced an earlier version gets that version's name, code, category, tags and provenance back, keeping its id and published flag (result restored; discard_restores in the coverage). action is the action's path, organization/wallet/action, as the coverage reports it. Only an owner of the caller's organization may (403 forbidden otherwise); an action of another organization or no action answers 404 action_not_found, an action not waiting for review 409 action_reviewed, and 409 conflict when another action has the earlier version's name or the earlier version was too large to keep.",
			RequestSchema:  ActionAuthorFCAFActionRequest{},
			ResponseSchema: ActionAuthorFCAFActionResponse{},
		},
		{
			Method:         http.MethodGet,
			Path:           "/sessions/{session_id}",
			Handler:        HandleActionAuthorSession,
			OperationID:    "actionAuthor.getSession",
			Summary:        "Read an authoring session",
			Description:    "Read the authoring session session_id (ActionAuthorSession-<runner record id>-<ticket uuid>, the session_id of the start response) that the caller started for their organization, running or closed: its run, agent chat workflow (chat_workflow_id), Temporal status, times, build, device, runner and model, and fcaf_auto_save, true for an FCAF session that saves its actions without a review. live_view is true while a session runs on an Android device that streams its screen (POST /api/pipeline/live-view opens it with the session ID and run). For a running session, chat_ready reports whether the agent chat has started its first turn, closes_at (RFC 3339, empty while a turn runs or when unknown) when the idle session closes to free the device, fcaf_progress the campaign of an FCAF session (the role being written and each role's status: pending, working, passed, unsupported, finding, blocked or skipped, with the agent's note), null otherwise or when the agent does not answer it, and pending_review the review waiting for the caller's decisions (POST /api/action-author/reviews), null otherwise: its tool_id and its actions, one per candidate key, each with its name, build, code, candidate_sha256, plan, the candidate keys among its plan's prerequisites (starts_from) and their names (starts_from_names: the review's action of that key, else the action the session saved for it, else the key), the action it replaces with the pipelines using it (used_by), and why its previous accept did not save (error). A session that has not started yet, an unknown session and one another user started all answer 404 session_not_found (follow a queued session's ticket in the device queue).",
			ResponseSchema: ActionAuthorSessionResponse{},
		},
		{
			Method:         http.MethodGet,
			Path:           "/sessions/{session_id}/transcript",
			Handler:        HandleActionAuthorSessionTranscript,
			OperationID:    "actionAuthor.sessionTranscript",
			Summary:        "Read the transcript of an authoring session's chat",
			Description:    "The read-only transcript of a session's chat, read from Temporal history: user messages, the agent's replies, its tool calls, review decisions and saved actions. Only the session's starter can read it (404 otherwise).",
			ResponseSchema: ActionAuthorTranscriptResponse{},
		},
		{
			Method:         http.MethodGet,
			Path:           "/sessions/{session_id}/replay",
			Handler:        HandleActionAuthorSessionReplay,
			OperationID:    "actionAuthor.sessionReplay",
			Summary:        "Check whether an authoring session's ended chat can be replayed",
			Description:    "Whether the chat UI can replay the ended chat of a session the caller started: replayable is true when the runner's agent answers the chat's first workflow stream poll query, with at least one event, within 10 seconds. A running or missing chat, or a query that fails or times out (no agent polls the runner's task queue, the agent changed since the chat ran, its history is gone), answers false; the session page then shows the transcript (GET /api/action-author/sessions/{session_id}/transcript). Only the session's starter can ask (404 otherwise).",
			ResponseSchema: ActionAuthorReplayResponse{},
		},
		{
			Method:         http.MethodPost,
			Path:           "/sessions/{session_id}/close",
			Handler:        HandleActionAuthorSessionClose,
			OperationID:    "actionAuthor.closeSession",
			Summary:        "End an authoring session",
			Description:    "End the running authoring session session_id that the caller started: Credimi asks the agent chat to close, or cancels the session while its device is still being prepared. The session then cleans and releases its device. A session that has already ended answers 409 session_not_running; an unknown session, or one another user started, answers 404 session_not_found as GET /api/action-author/sessions/{session_id} does.",
			ResponseStatus: http.StatusAccepted,
			ResponseSchema: ActionAuthorSessionCloseResponse{},
		},
		{
			Method:         http.MethodPost,
			Path:           "/reviews",
			Handler:        HandleActionAuthorReview,
			OperationID:    "actionAuthor.reviewActions",
			Summary:        "Decide on the actions of an authoring session's review",
			Description:    "Deliver the human decisions on the pending review tool_id of the agent workflow author_workflow_id, one per action key: accept, refuse, or change with a comment saying what to change. Only the user who started the session can review it; a session another user or organization started, or a workflow that is not the agent of a running session, answers 404 session_not_found. A key that does not match a<number> or is given twice, a change without a comment, or an accept of an action whose plan starts from a candidate of the same review that is not accepted answers 400 invalid_request, and nothing is sent. Each decision's plan is the action's plan as the review shows it, its candidate prerequisites unresolved; Credimi checks it again and binds the approval to it: for an accept, a missing or invalid plan answers 400 invalid_request; a refusal or change never reads the plan. Each accept carries a Credimi-signed approval of its candidate_sha256, of its plan's hash (plan_sha256) and of its key that the save activity verifies (valid for 30 minutes); the agent cannot save without it, nor with another plan or key, nor save a key twice. The save resolves candidate prerequisites to the actions this session saved for them. A review that is no longer pending (unknown or settled tool_id) answers 409 review_not_pending.",
			RequestSchema:  ActionAuthorReviewRequest{},
			ResponseSchema: ActionAuthorReviewResponse{},
		},
	},
}

// ActionAuthorWalletVersionsResponse lists builds selectable by the authenticated actor.
type ActionAuthorWalletVersionsResponse struct {
	WalletVersions []actionauthor.BuildOption `json:"wallet_versions"`
}

// HandleActionAuthorWalletVersions lists only versions the caller can use to start authoring.
func HandleActionAuthorWalletVersions() func(*core.RequestEvent) error {
	return func(e *core.RequestEvent) error {
		if e.Auth == nil {
			return authoringAPIError(e, actionauthor.ErrForbidden)
		}
		versions, err := actionauthor.ListBuildOptions(e.App, authoringActor(e.Auth))
		if err != nil {
			return authoringAPIError(e, err)
		}
		return e.JSON(http.StatusOK, ActionAuthorWalletVersionsResponse{WalletVersions: versions})
	}
}

// ActionAuthorDevice is one runner device the caller can author on.
type ActionAuthorDevice struct {
	Path       string `json:"path"`
	Name       string `json:"name"`
	RunnerName string `json:"runner_name"`
	// RunnerOwner is the name of the organization that owns the runner.
	RunnerOwner string `json:"runner_owner"`
	// Model is the runner's model as "<provider> / <model>", the provider
	// alone without a model, or empty when the runner reports neither.
	Model    string `json:"model"`
	Type     string `json:"type"`
	Platform string `json:"platform"`
	IsOnline bool   `json:"is_online"`
	// AgentAvailable reports whether the runner's action author polled its
	// task queue in the last two minutes; select only online devices with it.
	AgentAvailable bool `json:"agent_available"`
	// RunsAhead is the number of runs on the device's semaphore, running or
	// waiting: the runs a new ticket waits for. Reported only for online
	// devices whose semaphore could be read.
	RunsAhead *int `json:"runs_ahead,omitempty"`
	// BillingOptions names who can pay the device's sessions: "runner" (the
	// runner's own model key) and "linked" (the caller's linked Claude
	// organization), in that order.
	BillingOptions []string `json:"billing_options"`
}

// runnerAgentModel describes the model a runner reports for its agent.
func runnerAgentModel(runner *core.Record) string {
	provider, model := runner.GetString("agent_provider"), runner.GetString("agent_model")
	if model == "" {
		return provider
	}
	return provider + " / " + model
}

// actionAuthorRunnerDetails returns the name of the organization that owns
// runner and the model its agent reports.
func actionAuthorRunnerDetails(app core.App, runner *core.Record) (owner, model string, err error) {
	organization, err := app.FindRecordById("organizations", runner.GetString("owner"))
	if err != nil {
		return "", "", fmt.Errorf("find runner organization: %w", err)
	}
	return organization.GetString("name"), runnerAgentModel(runner), nil
}

// ActionAuthorDevicesResponse lists the devices accepted by the session start endpoint.
type ActionAuthorDevicesResponse struct {
	Devices []ActionAuthorDevice `json:"devices"`
}

// HandleActionAuthorDevices lists the supported devices of the caller's
// organization's own enabled runners (admin-managed or not) and of runners of
// other organizations that offer the agent to other organizations
// (agent_others_daily_tokens above 0) or accept sessions billed to the
// caller's linked Claude organization, and are shared with the caller's
// organization as for pipelines (mobilerunner.SharedWith). Every session runs
// in its runner's namespace (mobilerunner.RunnerNamespace).
func HandleActionAuthorDevices() func(*core.RequestEvent) error {
	return func(e *core.RequestEvent) error {
		if e.Auth == nil {
			return authoringAPIError(e, actionauthor.ErrForbidden)
		}
		if apiErr := requireAuthoringUser(e.Auth); apiErr != nil {
			return apiErr
		}
		response := ActionAuthorDevicesResponse{Devices: []ActionAuthorDevice{}}
		org, err := pbutils.GetUserOrganization(e.App, e.Auth.Id)
		if err != nil {
			return e.JSON(http.StatusOK, response)
		}
		listed, err := listMobileRunnerRecords(e.App, org.Id)
		if err != nil {
			return authoringAPIError(e, fmt.Errorf("list authoring runners: %w", err))
		}
		runners := make([]*core.Record, 0, len(listed))
		billingByRunner := make(map[string][]string, len(listed))
		for _, runner := range enabledMobileRunnerRecords(listed) {
			options := actionauthor.BillingOptionsFor(runner, org, claudeBillingEnabled())
			if options.Any() {
				runners = append(runners, runner)
				billingByRunner[runner.Id] = options.List()
			}
		}
		agents := runnersActionAuthorAvailable(e, runners)
		now := time.Now()
		for _, runner := range runners {
			owner, model, err := actionAuthorRunnerDetails(e.App, runner)
			if err != nil {
				return authoringAPIError(e, err)
			}
			// Heartbeat freshness, as GET /api/mobile-devices reports it.
			runnerOnline := mobilerunner.RecentlyAlive(runner, now) &&
				mobilerunner.URLUsable(mobilerunner.RunnerURL(runner))
			agentAvailable := agents[runner.Id]
			devices, err := e.App.FindAllRecords(
				"mobile_devices",
				dbx.HashExp{"runner": runner.Id},
			)
			if err != nil {
				return authoringAPIError(e, fmt.Errorf("list authoring devices: %w", err))
			}
			for _, device := range devices {
				platform := actionAuthorPlatform(device.GetString("type"))
				if platform == "" {
					continue
				}
				path, err := mobileDeviceIdentifier(e.App, device)
				if err != nil {
					return authoringAPIError(e, fmt.Errorf("build device path: %w", err))
				}
				entry := ActionAuthorDevice{
					Path:           path,
					Name:           device.GetString("name"),
					RunnerName:     runner.GetString("name"),
					RunnerOwner:    owner,
					Model:          model,
					Type:           device.GetString("type"),
					Platform:       platform,
					IsOnline:       runnerOnline && device.GetBool("online"),
					AgentAvailable: agentAvailable,
					BillingOptions: billingByRunner[runner.Id],
				}
				if entry.IsOnline {
					// One unreadable queue never fails the list.
					runsAhead, apiErr := mobileDeviceRunsAhead(e.Request.Context(), path)
					if apiErr != nil {
						e.App.Logger().
							Warn("action author device queue", "device", path, "error", apiErr)
					} else {
						entry.RunsAhead = &runsAhead
					}
				}
				response.Devices = append(response.Devices, entry)
			}
		}
		sort.SliceStable(response.Devices, func(i, j int) bool {
			left, right := response.Devices[i], response.Devices[j]
			if left.RunnerName != right.RunnerName {
				return left.RunnerName < right.RunnerName
			}
			return left.Name < right.Name
		})
		return e.JSON(http.StatusOK, response)
	}
}

// ActionAuthorStartRequest selects the device and wallet version for a new session.
type ActionAuthorStartRequest struct {
	DeviceID                string `json:"device_id"                 validate:"required"`
	WalletVersionIdentifier string `json:"wallet_version_identifier" validate:"required"`
	// Mode is "fcaf" for a session that authors the FCAF wallet actions of
	// the relying-party suite; "chat" or empty starts a chat session.
	Mode string `json:"mode" validate:"omitempty,oneof=chat fcaf"`
	// FCAFFix, only with mode fcaf, starts a session that fixes the roles
	// whose action failed in the wallet's last FCAF pipeline run.
	FCAFFix bool `json:"fcaf_fix"`
	// FCAFAutoSave, only with mode fcaf, starts a session that saves its
	// actions without a review, marked not reviewed, and closes after saving.
	FCAFAutoSave bool `json:"fcaf_auto_save"`
	// Billing is who pays the session's model calls: "runner" for the
	// runner's own model key, "linked" for the caller's organization's linked
	// Claude organization; empty is "runner" when the runner accepts it, else
	// "linked".
	Billing string `json:"billing" validate:"omitempty,oneof=runner linked"`
	// BillingTokenBudget, only with billing linked, is the session's token
	// budget (default 600000).
	BillingTokenBudget int `json:"billing_token_budget" validate:"omitempty,min=10000,max=10000000"`
}

// ActionAuthorStartResponse identifies the queued session ticket.
type ActionAuthorStartResponse struct {
	// SessionID is the session workflow the ticket starts once granted,
	// ActionAuthorSession-<runner record id>-<ticket_id>.
	SessionID               string `json:"session_id"`
	TicketID                string `json:"ticket_id"`
	DeviceID                string `json:"device_id"`
	Status                  string `json:"status"`
	Position                int    `json:"position"`
	WalletVersionIdentifier string `json:"wallet_version_identifier"`
}

// enqueueActionAuthorTicket enqueues a session ticket and is stubbed in unit tests.
var enqueueActionAuthorTicket = semaphoreclient.EnqueueRun

// authoringActor is the actor of an auth record that requireAuthoringUser accepted.
func authoringActor(auth *core.Record) actionauthor.Actor {
	return actionauthor.Actor{ActorID: auth.Id}
}

// requireAuthoringUser refuses auth records outside the users collection:
// sessions belong to organization members.
func requireAuthoringUser(auth *core.Record) *apierror.APIError {
	if auth.Collection().Name != "users" {
		return apierror.New(
			http.StatusForbidden,
			"action_author",
			"forbidden",
			"the action author is for organization members",
		)
	}
	return nil
}

// actionAuthorRunnerOffered reports whether a runner offers the agent to the
// organization with any billing: its own key (always to its own organization,
// to others when it has an allowance for them) or linked Claude billing.
func actionAuthorRunnerOffered(runner, org *core.Record) bool {
	return actionauthor.BillingOptionsFor(runner, org, claudeBillingEnabled()).Any()
}

// actionAuthorPlatform maps a device type to its authoring platform; it is
// empty for types the action author does not support (ios_phone needs a
// simulator clone to reset).
func actionAuthorPlatform(deviceType string) string {
	switch deviceType {
	case "android_phone", "android_emulator", "redroid":
		return actionauthor.PlatformAndroid
	case "ios_simulator":
		return actionauthor.PlatformIOS
	default:
		return ""
	}
}

// authoringAPIError maps authoring errors to API errors; it logs the cause of
// internal errors, which the response hides.
func authoringAPIError(e *core.RequestEvent, err error) *apierror.APIError {
	switch {
	case errors.Is(err, actionauthor.ErrForbidden):
		return apierror.New(
			http.StatusForbidden,
			"action_author",
			"forbidden",
			"not authorized to author actions for this wallet",
		)
	case errors.Is(err, actionauthor.ErrInvalid):
		return apierror.New(http.StatusBadRequest, "action_author", "invalid_request", err.Error())
	case errors.Is(err, actionauthor.ErrConflict):
		return apierror.New(http.StatusConflict, "action_author", "conflict", err.Error())
	default:
		e.App.Logger().Error("action author operation failed", "error", err)
		return apierror.New(
			http.StatusInternalServerError,
			"action_author",
			"operation_failed",
			"action author operation failed",
		)
	}
}

// requireFCAFFixRoles answers 422 fcaf_nothing_to_fix unless the selected
// wallet's coverage has a role whose pipeline verdict is failing, the roles
// a fix session fixes (actionauthor.FCAFFixCoverage as of now).
func requireFCAFFixRoles(
	e *core.RequestEvent,
	selection actionauthor.Selection,
	organization string,
) *apierror.APIError {
	scope, err := activities.LoadFCAFScope(actionauthor.FCAFRelyingPartySuite)
	if err != nil {
		return authoringAPIError(e, fmt.Errorf("load fcaf role contract: %w", err))
	}
	coverage, _, err := actionauthor.FCAFFixCoverage(
		e.App,
		selection,
		scope,
		fcafRunStateReader(e, organization),
		time.Now(),
	)
	if err != nil {
		return authoringAPIError(e, err)
	}
	if len(actionauthor.FCAFFixRoles(coverage)) == 0 {
		return apierror.New(
			http.StatusUnprocessableEntity,
			"action_author",
			"fcaf_nothing_to_fix",
			"no FCAF role of this wallet failed in its last FCAF pipeline run",
		)
	}
	return nil
}

// HandleActionAuthorStart queues a session, in the runner's namespace
// for the caller's organization, on a device of a runner that offers the agent to the caller's
// organization.
func HandleActionAuthorStart() func(*core.RequestEvent) error {
	return func(e *core.RequestEvent) error {
		input, err := routing.GetValidatedInput[ActionAuthorStartRequest](e)
		if err != nil {
			return authoringAPIError(e, actionauthor.ErrInvalid)
		}
		if e.Auth == nil {
			return authoringAPIError(e, actionauthor.ErrForbidden)
		}
		if apiErr := requireAuthoringUser(e.Auth); apiErr != nil {
			return apiErr
		}
		actor := authoringActor(e.Auth)
		org, err := pbutils.GetUserOrganization(e.App, actor.ActorID)
		if err != nil {
			return apierror.New(
				http.StatusForbidden,
				"action_author",
				"forbidden",
				"you are not a member of any organization",
			)
		}
		deviceID := canonify.NormalizePath(input.DeviceID)
		device, runner, err := mobilerunner.ResolveDevice(e.App, deviceID)
		switch {
		case errors.Is(err, mobilerunner.ErrDeviceNotFound),
			errors.Is(err, mobilerunner.ErrDeviceRunnerNotFound):
			return actionAuthorDeviceNotFound(deviceID)
		case err != nil:
			return authoringAPIError(e, err)
		}
		// Devices the organization cannot use, or whose runner does not offer
		// it the agent, answer as unknown devices before their type is revealed.
		err = mobilerunner.ValidateDeviceAccess(e.App, org.Id, []string{deviceID})
		switch {
		case errors.Is(err, mobilerunner.ErrDeviceNotAccessible):
			return actionAuthorDeviceNotFound(deviceID)
		case err != nil:
			return authoringAPIError(e, err)
		}
		if !actionAuthorRunnerOffered(runner, org) {
			return actionAuthorDeviceNotFound(deviceID)
		}
		billing, apiErr := actionAuthorBilling(
			e,
			runner,
			org,
			input.Billing,
			input.BillingTokenBudget,
		)
		if apiErr != nil {
			return apiErr
		}
		platform := actionAuthorPlatform(device.GetString("type"))
		if platform == "" {
			return apierror.New(
				http.StatusUnprocessableEntity,
				"action_author",
				"device_type_not_supported",
				"the action author supports Android devices and iOS simulators",
			)
		}
		fcaf := input.Mode == actionauthor.SessionModeFCAF
		if apiErr := requireFCAFStartOptions(e, input, platform); apiErr != nil {
			return apiErr
		}
		// The device list hides disabled runners; starting on one answers as
		// starting on an offline runner.
		if runner.GetBool("disabled") {
			return mobileDeviceRunnerOfflineError(deviceID)
		}
		orgNamespace := org.GetString("canonified_name")
		runnerNamespace := mobilerunner.RunnerNamespace(runner.Id)
		selection, err := actionauthor.Select(e.App, orgNamespace, actionauthor.BuildRequest{
			Actor:                   actor,
			WalletVersionIdentifier: input.WalletVersionIdentifier,
			Platform:                platform,
		})
		if err != nil {
			return authoringAPIError(e, err)
		}
		if input.FCAFFix {
			if apiErr := requireFCAFFixRoles(e, selection, orgNamespace); apiErr != nil {
				return apiErr
			}
		}
		if apiErr := requireMobileDeviceRunnersOnline(
			e.Request.Context(),
			e.App,
			[]string{deviceID},
		); apiErr != nil {
			return apiErr
		}
		if apiErr := requireActionAuthorAgent(e, runner); apiErr != nil {
			return apiErr
		}
		ticketID := uuid.NewString()
		// The ticket carries Credimi's signature of the enqueued session; the
		// start activity checks it and signs the session itself
		// (SessionInput.Grant), so no session grant reaches the semaphore's
		// history.
		sessionInput := authorsession.SessionInput{
			DeviceID:                deviceID,
			Platform:                platform,
			WalletVersionIdentifier: selection.Identifier,
			ActorID:                 actor.ActorID,
			Namespace:               runnerNamespace,
			Organization:            orgNamespace,
		}
		if fcaf {
			sessionInput.Mode = actionauthor.SessionModeFCAF
			sessionInput.FCAFSuite = actionauthor.FCAFRelyingPartySuite
			sessionInput.FCAFFix = input.FCAFFix
			sessionInput.FCAFAutoSave = input.FCAFAutoSave
		}
		// Before the ticket is signed: the grant carries the billing.
		if apiErr := requireSessionBilling(
			e,
			runner,
			org,
			billing,
			input.BillingTokenBudget,
			&sessionInput,
		); apiErr != nil {
			return apiErr
		}
		sessionInput.TicketGrant, err = actionauthor.SignTicket(e.App, actionauthor.SessionGrant{
			SessionWorkflowID:       actionauthor.SessionWorkflowID(runner.Id, ticketID),
			Namespace:               sessionInput.Namespace,
			Organization:            sessionInput.Organization,
			DeviceID:                sessionInput.DeviceID,
			Platform:                sessionInput.Platform,
			WalletVersionIdentifier: sessionInput.WalletVersionIdentifier,
			ActorID:                 sessionInput.ActorID,
			Mode:                    sessionInput.Mode,
			FCAFSuite:               sessionInput.FCAFSuite,
			FCAFFix:                 sessionInput.FCAFFix,
			FCAFAutoSave:            sessionInput.FCAFAutoSave,
			Billing:                 sessionInput.Billing,
			BillingTokenBudget:      sessionInput.BillingTokenBudget,
		})
		if err != nil {
			return authoringAPIError(e, err)
		}
		session, err := sessionInputMap(sessionInput)
		if err != nil {
			return authoringAPIError(e, err)
		}
		c, err := queueTemporalClient(workflowengine.MobileDeviceSemaphoreDefaultNamespace)
		if err != nil {
			return temporalUnavailableError()
		}
		resp, err := enqueueActionAuthorTicket(
			e.Request.Context(),
			c,
			deviceID,
			mobiledevicesemaphore.MobileDeviceSemaphoreEnqueueRunRequest{
				TicketID:            ticketID,
				OwnerNamespace:      orgNamespace,
				EnqueuedAt:          time.Now().UTC(),
				DeviceID:            deviceID,
				RequiredDeviceIDs:   []string{deviceID},
				LeaderDeviceID:      deviceID,
				MaxPipelinesInQueue: org.GetInt("max_pipelines_in_queue"),
				WaitTimeoutSeconds:  semaphoreclient.WaitTimeoutSeconds(),
				RunKind:             mobiledevicesemaphore.RunKindActionAuthor,
				ActionAuthor:        session,
			},
		)
		if err != nil {
			if isQueueLimitExceeded(err) {
				return apierror.New(
					http.StatusConflict,
					"queue_limit",
					"queue limit exceeded",
					err.Error(),
				)
			}
			// A failed enqueue can still have reached the semaphore (timeouts).
			rollbackActionAuthorTicket(e, deviceID, ticketID, orgNamespace)
			return apierror.New(
				http.StatusServiceUnavailable,
				"action_author",
				"start_failed",
				"cannot start authoring session",
			)
		}
		return e.JSON(http.StatusAccepted, ActionAuthorStartResponse{
			SessionID:               actionauthor.SessionWorkflowID(runner.Id, ticketID),
			TicketID:                ticketID,
			DeviceID:                deviceID,
			Status:                  string(resp.Status),
			Position:                resp.Position,
			WalletVersionIdentifier: selection.Identifier,
		})
	}
}

// actionAuthorQuotaExceeded refuses a session whose pool the runner reported
// used up today.
func actionAuthorQuotaExceeded(allowance actionauthor.Allowance) *apierror.APIError {
	whose := "its organization"
	if allowance.Pool == actionauthor.PoolOthers {
		whose = "other organizations"
	}
	return apierror.New(
		http.StatusTooManyRequests,
		"action_author",
		"quota_exceeded",
		fmt.Sprintf(
			"this runner's daily action author allowance for %s is used (%d tokens); it resets at 00:00 UTC",
			whose,
			allowance.Tokens,
		),
	)
}

// defaultLinkedSessionBudget is the token budget of a linked session that
// names none.
const defaultLinkedSessionBudget = 600000

// actionAuthorBilling returns the billing of a session on runner for org:
// requested, else the runner's own key when runner accepts it, else linked
// billing. It answers 409 billing_not_available unless runner accepts that
// billing for sessions of org. A token budget (requestedBudget) is only
// accepted with linked billing.
func actionAuthorBilling(
	e *core.RequestEvent,
	runner, org *core.Record,
	requested string,
	requestedBudget int,
) (string, *apierror.APIError) {
	options := actionauthor.BillingOptionsFor(runner, org, claudeBillingEnabled())
	billing := requested
	if billing == "" {
		billing = actionauthor.BillingRunner
		if !options.Runner && options.Linked {
			billing = actionauthor.BillingLinked
		}
	}
	if billing == actionauthor.BillingRunner && requestedBudget != 0 {
		return "", authoringAPIError(e, fmt.Errorf(
			"%w: billing_token_budget needs billing linked", actionauthor.ErrInvalid,
		))
	}
	switch {
	case billing == actionauthor.BillingLinked && !options.Linked:
		return "", billingNotAvailable(
			"this runner does not accept sessions paid by your Claude organization",
		)
	case billing == actionauthor.BillingRunner && options.Linked &&
		runner.GetString("owner") != org.Id &&
		org.GetString("claude_link_status") == claudebilling.LinkStatusLinked:
		return "", billingNotAvailable(
			"your organization is linked to Claude: sessions on other organizations' runners are paid by your Claude organization",
		)
	case billing == actionauthor.BillingRunner && !options.Runner:
		return "", billingNotAvailable("this runner does not accept sessions paid by its own key")
	}
	return billing, nil
}

func billingNotAvailable(message string) *apierror.APIError {
	return apierror.New(http.StatusConflict, "action_author", "billing_not_available", message)
}

// requireSessionBilling checks what pays a new session of org on runner and
// records it on session. A session the runner pays for needs the runner's
// pool for org not reported used up today (the runner meters its model's
// usage and reports it in heartbeats); a linked session needs org linked and
// a budget within org's daily budget (linkedSessionBudget).
func requireSessionBilling(
	e *core.RequestEvent,
	runner, org *core.Record,
	billing string,
	requestedBudget int,
	session *authorsession.SessionInput,
) *apierror.APIError {
	if billing == actionauthor.BillingRunner {
		allowance := actionauthor.AllowanceFor(runner, org.Id)
		if allowance.Exhausted(runner, time.Now()) {
			return actionAuthorQuotaExceeded(allowance)
		}
		return nil
	}
	budget, apiErr := linkedSessionBudget(e, org, requestedBudget)
	if apiErr != nil {
		return apiErr
	}
	session.Billing = actionauthor.BillingLinked
	session.BillingTokenBudget = budget
	return nil
}

// requireFCAFStartOptions refuses FCAF options without mode fcaf, and FCAF
// sessions on a platform other than Android.
func requireFCAFStartOptions(
	e *core.RequestEvent,
	input ActionAuthorStartRequest,
	platform string,
) *apierror.APIError {
	fcaf := input.Mode == actionauthor.SessionModeFCAF
	if input.FCAFFix && !fcaf {
		return authoringAPIError(e, fmt.Errorf(
			"%w: fcaf_fix needs mode fcaf", actionauthor.ErrInvalid,
		))
	}
	if input.FCAFAutoSave && !fcaf {
		return authoringAPIError(e, fmt.Errorf(
			"%w: fcaf_auto_save needs mode fcaf", actionauthor.ErrInvalid,
		))
	}
	if fcaf && platform != actionauthor.PlatformAndroid {
		return apierror.New(
			http.StatusUnprocessableEntity,
			"action_author",
			"fcaf_not_supported",
			"FCAF sessions run on Android devices only",
		)
	}
	return nil
}

// linkedSessionBudget returns the token budget of a session billed to org's
// linked Claude organization: requested, or defaultLinkedSessionBudget. It
// answers 402 link_required unless org is linked, and, when org has a daily
// budget, 429 budget_exhausted when it is used and 422 budget_too_large when
// the session's budget exceeds what is left today.
func linkedSessionBudget(
	e *core.RequestEvent,
	org *core.Record,
	requested int,
) (int, *apierror.APIError) {
	linked, err := linkActive(e.Request.Context(), e.App, org)
	if err != nil {
		return 0, authoringAPIError(e, fmt.Errorf("check claude link: %w", err))
	}
	if !linked {
		return 0, apierror.New(
			http.StatusPaymentRequired,
			"claude_billing",
			"link_required",
			"link your Claude organization in your organization settings first",
		)
	}
	budget := requested
	if budget == 0 {
		budget = defaultLinkedSessionBudget
	}
	daily := int64(org.GetInt("claude_daily_tokens"))
	if daily <= 0 {
		return budget, nil
	}
	used, err := usedToday(e.App, org.Id)
	if err != nil {
		return 0, authoringAPIError(e, fmt.Errorf("read claude usage: %w", err))
	}
	remaining := daily - used
	if remaining <= 0 {
		return 0, apierror.New(
			http.StatusTooManyRequests,
			"claude_billing",
			"budget_exhausted",
			"your organization's daily Claude budget is used; it resets at 00:00 UTC",
		)
	}
	if int64(budget) > remaining {
		return 0, apierror.New(
			http.StatusUnprocessableEntity,
			"claude_billing",
			"budget_too_large",
			fmt.Sprintf("your organization has %d tokens left today", remaining),
		)
	}
	return budget, nil
}

func actionAuthorDeviceNotFound(deviceID string) *apierror.APIError {
	return apierror.New(
		http.StatusNotFound,
		"action_author",
		"device_not_found",
		"mobile device "+deviceID+" not found",
	)
}

// sessionInputMap encodes the session as the semaphore ticket carries it.
func sessionInputMap(session authorsession.SessionInput) (map[string]any, error) {
	encoded, err := json.Marshal(session)
	if err != nil {
		return nil, fmt.Errorf("encode authoring session: %w", err)
	}
	var values map[string]any
	if err := json.Unmarshal(encoded, &values); err != nil {
		return nil, fmt.Errorf("decode authoring session: %w", err)
	}
	return values, nil
}

func rollbackActionAuthorTicket(e *core.RequestEvent, deviceID, ticketID, namespace string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := cancelRunTicket(
		ctx,
		deviceID,
		mobiledevicesemaphore.MobileDeviceSemaphoreRunCancelRequest{
			TicketID:       ticketID,
			OwnerNamespace: namespace,
		},
	); err != nil &&
		!errors.Is(err, semaphoreclient.ErrRunTicketNotFound) {
		e.App.Logger().Warn(fmt.Sprintf(
			"failed to rollback action author ticket %s for device %s: %v",
			ticketID,
			deviceID,
			err,
		))
	}
}

// Agent chat workflow queries and signal of the Temporal Agent Harness that
// the session page reads and sends.
const (
	actionAuthorIdleStateQuery    = "idle_state"
	actionAuthorFCAFProgressQuery = "fcaf_progress"
	actionAuthorAgentStatusQuery  = "agent_status"
	// actionAuthorStreamPollQuery reads the chat's retained stream events
	// (temporalio's workflow streams); the chat UI's attach replays a closed
	// chat through it.
	actionAuthorStreamPollQuery = "__temporal_workflow_stream_poll"
	actionAuthorCloseSignal     = "close"
	actionAuthorReviewTool      = "review_wallet_actions"
	actionAuthorRecentSessions  = 10
)

// actionAuthorReplayTimeout bounds the replay check: without a worker polling
// the chat's task queue, a query waits for one until its deadline.
const actionAuthorReplayTimeout = 10 * time.Second

// actionAuthorSessionTemporalClient connects to a session's namespace and is
// stubbed in unit tests.
var actionAuthorSessionTemporalClient = temporalclient.GetTemporalClientWithNamespace

var actionAuthorWalletPattern = regexp.MustCompile(`^[^/]+/[^/]+$`)

// ActionAuthorSessionResponse is a session Credimi started, running or closed.
type ActionAuthorSessionResponse struct {
	SessionID      string `json:"session_id"`
	RunID          string `json:"run_id"`
	ChatWorkflowID string `json:"chat_workflow_id"`
	// Status is the Temporal status of the session, for example Running.
	Status string `json:"status"`
	// StartTime and CloseTime are RFC 3339; CloseTime is empty while the session runs.
	StartTime               string `json:"start_time"`
	CloseTime               string `json:"close_time,omitempty"`
	WalletVersionIdentifier string `json:"wallet_version_identifier"`
	Platform                string `json:"platform"`
	// Mode is "fcaf" for an FCAF authoring session, else "chat".
	Mode string `json:"mode"`
	// FCAFAutoSave reports an FCAF session started with fcaf_auto_save, which
	// saves its actions without a review.
	FCAFAutoSave bool   `json:"fcaf_auto_save"`
	DeviceID     string `json:"device_id"`
	DeviceName   string `json:"device_name"`
	RunnerName   string `json:"runner_name"`
	RunnerOwner  string `json:"runner_owner"`
	Model        string `json:"model"`
	// LiveView reports a running session on an Android device that streams its
	// screen and that the session still holds (its release ends the live view).
	LiveView bool `json:"live_view"`
	// ChatReady reports that the agent chat has started its first turn; it
	// stays true once the chat or the session ended.
	ChatReady bool `json:"chat_ready"`
	// ChatRunning reports that the agent chat still runs.
	ChatRunning bool `json:"chat_running"`
	// ClosesAt is when the idle session closes, empty when unknown or while a turn runs.
	ClosesAt      string                     `json:"closes_at"`
	PendingReview *ActionAuthorPendingReview `json:"pending_review"`
	// FCAFProgress is the campaign of an FCAF session while its chat runs,
	// null otherwise.
	FCAFProgress *ActionAuthorFCAFProgress `json:"fcaf_progress"`
}

// ActionAuthorPendingReview is the review waiting for the caller's
// decisions: one action per candidate key, in key order.
type ActionAuthorPendingReview struct {
	ToolID string `json:"tool_id"`
	// Profile is the FCAF profile the agent saves with every action of an
	// FCAF review (wallet UI notes, never secrets); an accept binds it.
	Profile map[string]any `json:"profile,omitempty"`
	// Warnings are the agent's FCAF findings about the wallet itself (such
	// as actionauthor.FCAFKeyAttestationFinding), shown above the actions:
	// at most actionAuthorWarningCount of actionAuthorWarningRunes runes
	// each, never nil.
	Warnings []string                   `json:"warnings"`
	Actions  []ActionAuthorReviewAction `json:"actions"`
}

// ActionAuthorFCAFProgress is where an FCAF session's campaign stands.
type ActionAuthorFCAFProgress struct {
	CurrentRole string                 `json:"current_role"`
	Roles       []ActionAuthorFCAFRole `json:"roles"`
}

// ActionAuthorFCAFRole is one role of the campaign: pending, working,
// passed, unsupported, finding, blocked or skipped, with the agent's note.
type ActionAuthorFCAFRole struct {
	Role   string `json:"role"`
	Status string `json:"status"`
	Key    string `json:"key"`
	Note   string `json:"note"`
}

// ActionAuthorReviewAction is one action of a pending review.
type ActionAuthorReviewAction struct {
	Key             string `json:"key"`
	Name            string `json:"name"`
	Build           string `json:"build"`
	Code            string `json:"code"`
	CandidateSHA256 string `json:"candidate_sha256"`
	// Replaces is the path of the action the candidate replaces, empty when none.
	Replaces string `json:"replaces"`
	// Error is why the previous accept of this action did not save, empty when none.
	Error string `json:"error"`
	// Note is the agent's note on the action (wallet findings, or why the
	// wallet cannot do an FCAF role), empty when none.
	Note string `json:"note,omitempty"`
	// FCAFStatus is passed, unsupported or finding for an FCAF action; empty otherwise.
	FCAFStatus string `json:"fcaf_status,omitempty"`
	// FCAFReplays are an FCAF action's replays on fixtures of its role's
	// authoring set, which the review sends back with an accept; absent otherwise.
	FCAFReplays []actionauthor.FCAFReplay `json:"fcaf_replays,omitempty"`
	// Plan is nil when the action has no object plan.
	Plan map[string]any `json:"plan"`
	// StartsFrom lists the candidate keys among the plan's prerequisites.
	StartsFrom []string `json:"starts_from"`
	// StartsFromNames names each key of StartsFrom: the review's action of
	// that key, else the action this session saved for it, else the key.
	StartsFromNames map[string]string `json:"starts_from_names"`
	// UsedBy counts the pipelines of the caller's organization or published
	// that use the replaced action, 0 without a replacement.
	UsedBy int `json:"used_by"`
}

// ActionAuthorSessionsResponse lists a wallet's recent sessions.
type ActionAuthorSessionsResponse struct {
	Sessions []ActionAuthorSessionListItem `json:"sessions"`
}

// ActionAuthorSessionListItem is one recent session of a wallet.
type ActionAuthorSessionListItem struct {
	SessionID               string `json:"session_id"`
	Status                  string `json:"status"`
	StartTime               string `json:"start_time"`
	WalletVersionIdentifier string `json:"wallet_version_identifier"`
	DeviceID                string `json:"device_id"`
	DeviceName              string `json:"device_name"`
	// Mode is "fcaf" for an FCAF authoring session, else "chat".
	Mode string `json:"mode"`
}

// ActionAuthorFCAFCoverageResponse is the FCAF relying-party coverage of a
// wallet by the caller organization's actions.
type ActionAuthorFCAFCoverageResponse struct {
	Suite    string                          `json:"suite"`
	Roles    []actionauthor.FCAFRoleCoverage `json:"roles"`
	Warnings []string                        `json:"warnings"`
	// RunSummary is the test summary of the wallet's latest finished FCAF
	// run, null without one; RunURL its link, empty without one.
	RunSummary *actionauthor.FCAFRunSummary `json:"run_summary"`
	RunURL     string                       `json:"run_url"`
	// ReadinessCounts counts the roles per readiness
	// (actionauthor.FCAFReadinessCounts), every state present.
	ReadinessCounts map[string]int `json:"readiness_counts"`
}

// ActionAuthorTranscriptResponse is the transcript of a session's chat, in event order.
type ActionAuthorTranscriptResponse struct {
	Entries []activities.TranscriptEntry `json:"entries"`
}

// ActionAuthorReplayResponse tells whether the chat UI can replay a session's ended chat.
type ActionAuthorReplayResponse struct {
	Replayable bool `json:"replayable"`
}

// ActionAuthorSessionCloseResponse names the session asked to end.
type ActionAuthorSessionCloseResponse struct {
	SessionID string `json:"session_id"`
}

func actionAuthorSessionMissing() *apierror.APIError {
	return apierror.New(
		http.StatusNotFound,
		"action_author",
		"session_not_found",
		"This authoring session does not exist.",
	)
}

// actionAuthorCallerNamespace is the organization canonified_name of the
// authenticated organization member.
func actionAuthorCallerNamespace(e *core.RequestEvent) (string, *apierror.APIError) {
	if e.Auth == nil {
		return "", authoringAPIError(e, actionauthor.ErrForbidden)
	}
	if apiErr := requireAuthoringUser(e.Auth); apiErr != nil {
		return "", apiErr
	}
	namespace, err := pbutils.GetUserOrganizationCanonifiedName(e.App, e.Auth.Id)
	if err != nil {
		return "", apierror.New(
			http.StatusForbidden,
			"action_author",
			"forbidden",
			"you are not a member of any organization",
		)
	}
	return namespace, nil
}

// readCallerActionAuthorSession reads the session session_id of the path
// that the caller started for their organization, and returns a client of
// the namespace the session runs in.
func readCallerActionAuthorSession(
	e *core.RequestEvent,
) (client.Client, activities.ActionAuthorSessionInfo, *apierror.APIError) {
	var info activities.ActionAuthorSessionInfo
	organization, apiErr := actionAuthorCallerNamespace(e)
	if apiErr != nil {
		return nil, info, apiErr
	}
	sessionID := e.Request.PathValue("session_id")
	if !actionauthor.IsSessionID(sessionID) {
		return nil, info, actionAuthorSessionMissing()
	}
	var c client.Client
	var clientErr error
	clientFor := func(namespace string) (client.Client, error) {
		c, clientErr = actionAuthorSessionTemporalClient(namespace)
		return c, clientErr
	}
	info, err := activities.ReadActionAuthorSession(
		e.Request.Context(),
		e.App,
		clientFor,
		organization,
		sessionID,
		e.Auth.Id,
	)
	switch {
	case errors.Is(err, actionauthor.ErrSessionNotVisible),
		errors.Is(err, actionauthor.ErrForbidden):
		return nil, info, actionAuthorSessionMissing()
	case clientErr != nil:
		return nil, info, temporalUnavailableError()
	case err != nil:
		return nil, info, authoringAPIError(e, err)
	}
	return c, info, nil
}

// HandleActionAuthorSession reads a session the caller started and,
// while it runs, the state of its agent chat.
func HandleActionAuthorSession() func(*core.RequestEvent) error {
	return func(e *core.RequestEvent) error {
		c, info, apiErr := readCallerActionAuthorSession(e)
		if apiErr != nil {
			return apiErr
		}
		running := info.Status == enumspb.WORKFLOW_EXECUTION_STATUS_RUNNING
		response := ActionAuthorSessionResponse{
			SessionID:               info.SessionWorkflowID,
			RunID:                   info.SessionRunID,
			ChatWorkflowID:          info.SessionWorkflowID + activities.ActionAuthorWorkflowIDSuffix,
			Status:                  info.Status.String(),
			StartTime:               info.StartTime.UTC().Format(time.RFC3339),
			WalletVersionIdentifier: info.Session.WalletVersionIdentifier,
			Platform:                info.Session.Platform,
			Mode:                    actionAuthorSessionMode(info.Mode),
			FCAFAutoSave:            info.FCAFAutoSave,
			DeviceID:                info.DeviceID,
		}
		if !info.CloseTime.IsZero() {
			response.CloseTime = info.CloseTime.UTC().Format(time.RFC3339)
		}
		device, runner, err := mobilerunner.ResolveDevice(e.App, info.DeviceID)
		if err == nil {
			owner, model, err := actionAuthorRunnerDetails(e.App, runner)
			if err != nil {
				return authoringAPIError(e, err)
			}
			response.DeviceName = device.GetString("name")
			response.RunnerName = runner.GetString("name")
			response.RunnerOwner = owner
			response.Model = model
			response.LiveView = running &&
				info.Session.Platform == actionauthor.PlatformAndroid &&
				device.GetBool("live_stream")
			if response.LiveView {
				// The live view stops with the device release; a failed
				// query only hides it.
				held, err := actionAuthorSessionHoldsDevice(
					e.Request.Context(),
					e.App,
					c,
					info.SessionWorkflowID,
					info.SessionRunID,
					runner.Id,
				)
				response.LiveView = err == nil && held
			}
		}
		readActionAuthorChat(e, c, response.ChatWorkflowID, running, info.FCAFSuite, &response)
		return e.JSON(http.StatusOK, response)
	}
}

// actionAuthorSessionMode names a session's mode, "chat" when it has none.
func actionAuthorSessionMode(mode string) string {
	if mode == "" {
		return "chat"
	}
	return mode
}

// HandleActionAuthorSessionTranscript reads the transcript of the chat of a
// session the caller started from its Temporal history.
func HandleActionAuthorSessionTranscript() func(*core.RequestEvent) error {
	return func(e *core.RequestEvent) error {
		c, info, apiErr := readCallerActionAuthorSession(e)
		if apiErr != nil {
			return apiErr
		}
		entries, err := activities.ReadActionAuthorTranscript(
			e.Request.Context(),
			c,
			info.SessionWorkflowID+activities.ActionAuthorWorkflowIDSuffix,
		)
		switch {
		case errors.Is(err, activities.ErrActionAuthorTranscriptNotFound):
			return actionAuthorSessionMissing()
		case err != nil:
			e.App.Logger().
				Warn("action author transcript", "session", info.SessionWorkflowID, "error", err)
			return temporalUnavailableError()
		}
		return e.JSON(http.StatusOK, ActionAuthorTranscriptResponse{Entries: entries})
	}
}

// HandleActionAuthorSessionReplay tells whether the runner's agent can replay
// the ended chat of a session the caller started, by running its first
// workflow stream poll query: the chat UI's attach replays a closed chat
// through it.
func HandleActionAuthorSessionReplay() func(*core.RequestEvent) error {
	return func(e *core.RequestEvent) error {
		c, info, apiErr := readCallerActionAuthorSession(e)
		if apiErr != nil {
			return apiErr
		}
		chatID := info.SessionWorkflowID + activities.ActionAuthorWorkflowIDSuffix
		replayable, err := actionAuthorChatReplayable(e.Request.Context(), c, chatID)
		if err != nil {
			e.App.Logger().Warn("action author chat replay", "chat", chatID, "error", err)
		}
		return e.JSON(http.StatusOK, ActionAuthorReplayResponse{Replayable: replayable})
	}
}

// actionAuthorChatReplayable reports whether the chat has ended and its
// agent answers the first workflow stream poll query, with at least one
// event. Agents on temporalio before 1.35 have no such query.
func actionAuthorChatReplayable(ctx context.Context, c client.Client, chatID string) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, actionAuthorReplayTimeout)
	defer cancel()
	described, err := temporalclient.Describe(ctx, c, chatID, "")
	if err != nil {
		return false, err
	}
	if described.GetWorkflowExecutionInfo().
		GetStatus() ==
		enumspb.WORKFLOW_EXECUTION_STATUS_RUNNING {
		return false, nil
	}
	var page struct {
		Items []struct{} `json:"items"`
	}
	encoded, err := c.QueryWorkflow(
		ctx,
		chatID,
		"",
		actionAuthorStreamPollQuery,
		map[string]any{"topics": []string{}, "from_offset": 0},
	)
	if err != nil {
		return false, err
	}
	if err := encoded.Get(&page); err != nil {
		return false, err
	}
	return len(page.Items) > 0, nil
}

// readActionAuthorChat fills the chat state of a session in any state. The
// idle state and the pending review are read only while the session and its
// started chat run. A missing chat, or a query that fails, leaves them empty.
// fcafSuite is the suite of an FCAF session, which bounds its progress.
func readActionAuthorChat(
	e *core.RequestEvent,
	c client.Client,
	chatID string,
	sessionRunning bool,
	fcafSuite string,
	response *ActionAuthorSessionResponse,
) {
	ctx := e.Request.Context()
	described, err := temporalclient.Describe(ctx, c, chatID, "")
	if err != nil {
		var notFound *serviceerror.NotFound
		if !errors.As(err, &notFound) {
			e.App.Logger().Warn("action author chat describe", "chat", chatID, "error", err)
		}
		return
	}
	chat := described.GetWorkflowExecutionInfo()
	// The chat runs its first workflow task once the agent's worker picked it up.
	response.ChatReady = chat.GetHistoryLength() > 2
	response.ChatRunning = chat.GetStatus() == enumspb.WORKFLOW_EXECUTION_STATUS_RUNNING
	if !response.ChatReady || !response.ChatRunning || !sessionRunning {
		return
	}
	var idle struct {
		ClosesAt string `json:"closes_at"`
	}
	if err := queryActionAuthorChat(ctx, c, chatID, actionAuthorIdleStateQuery, &idle); err != nil {
		e.App.Logger().Warn("action author chat idle state", "chat", chatID, "error", err)
	} else {
		response.ClosesAt = idle.ClosesAt
	}
	if response.Mode == actionauthor.SessionModeFCAF {
		// A runner without the query answers an error: no progress shows.
		var progress ActionAuthorFCAFProgress
		if err := queryActionAuthorChat(
			ctx,
			c,
			chatID,
			actionAuthorFCAFProgressQuery,
			&progress,
		); err != nil {
			e.App.Logger().Warn("action author fcaf progress", "chat", chatID, "error", err)
		} else {
			response.FCAFProgress = fcafProgress(e, progress, fcafSuite)
		}
	}
	var status struct {
		PendingCallbacks []struct {
			ToolID    string         `json:"tool_id"`
			ToolName  string         `json:"tool_name"`
			ToolInput map[string]any `json:"tool_input"`
		} `json:"pending_callbacks"`
	}
	if err := queryActionAuthorChat(
		ctx,
		c,
		chatID,
		actionAuthorAgentStatusQuery,
		&status,
	); err != nil {
		e.App.Logger().Warn("action author chat status", "chat", chatID, "error", err)
		return
	}
	for _, callback := range status.PendingCallbacks {
		if callback.ToolName != actionAuthorReviewTool {
			continue
		}
		response.PendingReview = actionAuthorPendingReview(
			e,
			chatID,
			callback.ToolID,
			callback.ToolInput,
		)
		return
	}
}

// actionAuthorProgressNoteRunes caps a role's note in the progress, as the agent does.
const actionAuthorProgressNoteRunes = 500

// actionAuthorProgressMaxRoles caps the roles read from the runner's answer.
const actionAuthorProgressMaxRoles = 64

// fcafProgressStatuses are the statuses of a role in an FCAF campaign.
var fcafProgressStatuses = map[string]bool{
	"pending":     true,
	"working":     true,
	"passed":      true,
	"unsupported": true,
	"finding":     true,
	"blocked":     true,
	"skipped":     true,
}

// fcafProgress keeps, from the first actionAuthorProgressMaxRoles roles of the runner's
// answer, the roles of the session's suite once each with a known status, each note cut to
// actionAuthorProgressNoteRunes and each key a candidate key; current_role only when it is a
// kept role. Nil when the contract does not load.
func fcafProgress(
	e *core.RequestEvent,
	in ActionAuthorFCAFProgress,
	suite string,
) *ActionAuthorFCAFProgress {
	scope, err := activities.LoadFCAFScope(suite)
	if err != nil {
		e.App.Logger().Warn("action author fcaf progress contract", "error", err)
		return nil
	}
	out := &ActionAuthorFCAFProgress{Roles: []ActionAuthorFCAFRole{}}
	seen := map[string]bool{}
	for _, r := range in.Roles[:min(len(in.Roles), actionAuthorProgressMaxRoles)] {
		if _, err := actionauthor.FCAFSuiteRole(scope, r.Role); err != nil ||
			seen[r.Role] || !fcafProgressStatuses[r.Status] {
			continue
		}
		seen[r.Role] = true
		if !actionauthor.IsCandidateKey(r.Key) {
			r.Key = ""
		}
		r.Note = truncateRunes(r.Note, actionAuthorProgressNoteRunes)
		out.Roles = append(out.Roles, r)
	}
	if seen[in.CurrentRole] {
		out.CurrentRole = in.CurrentRole
	}
	return out
}

// actionAuthorPendingReview decodes the actions of a review callback's
// input of the chat chatID; an action without a string key or code is
// skipped. Each action starts from the candidate prerequisites of its plan.
// The caller's organization is resolved once for the whole review.
func actionAuthorPendingReview(
	e *core.RequestEvent,
	chatID, toolID string,
	input map[string]any,
) *ActionAuthorPendingReview {
	orgID, err := pbutils.GetUserOrganizationID(e.App, e.Auth.Id)
	if err != nil {
		e.App.Logger().Warn("action author pending review organization", "error", err)
	}
	profile, _ := input["profile"].(map[string]any)
	review := &ActionAuthorPendingReview{
		ToolID:   toolID,
		Profile:  profile,
		Warnings: actionAuthorWarnings(input["warnings"]),
		Actions:  []ActionAuthorReviewAction{},
	}
	names := map[string]string{}
	items, _ := input["actions"].([]any)
	for _, item := range items {
		fields, _ := item.(map[string]any)
		key, keyOK := fields["key"].(string)
		code, codeOK := fields["code"].(string)
		if !keyOK || !codeOK {
			continue
		}
		text := func(name string) string {
			value, _ := fields[name].(string)
			return value
		}
		plan, _ := fields["plan"].(map[string]any)
		action := ActionAuthorReviewAction{
			Key:             key,
			Name:            text("name"),
			Build:           text("build"),
			Code:            code,
			CandidateSHA256: text("candidate_sha256"),
			Replaces:        text("replaces"),
			Error:           text("error"),
			Note:            truncateRunes(text("note"), actionAuthorNoteRunes),
			FCAFStatus:      fcafReviewStatus(text("fcaf_status")),
			FCAFReplays:     fcafReviewReplays(fields["fcaf_replays"]),
			Plan:            plan,
			StartsFrom:      planCandidates(plan),
			StartsFromNames: map[string]string{},
		}
		if action.Replaces != "" {
			action.UsedBy = actionAuthorUsedBy(e, orgID, action.Replaces)
		}
		names[key] = action.Name
		review.Actions = append(review.Actions, action)
	}
	for _, action := range review.Actions {
		for _, start := range action.StartsFrom {
			name, ok := names[start]
			if !ok {
				name = actionAuthorSavedName(e, orgID, chatID, start)
				names[start] = name
			}
			if name == "" {
				name = start
			}
			action.StartsFromNames[start] = name
		}
	}
	return review
}

// fcafReviewStatus keeps an FCAF review action's status when it is passed,
// unsupported or finding, empty otherwise.
func fcafReviewStatus(status string) string {
	if actionauthor.IsFCAFResultStatus(status) {
		return status
	}
	return ""
}

// fcafReviewReplays returns the replays of an FCAF review action whose
// fixture, class and status are strings, at most actionauthor.MaxFCAFReplays
// as Save allows; nil when none. Credimi checks them when the review accepts
// the action.
func fcafReviewReplays(value any) []actionauthor.FCAFReplay {
	items, _ := value.([]any)
	var replays []actionauthor.FCAFReplay
	for _, item := range items[:min(len(items), actionauthor.MaxFCAFReplays)] {
		fields, _ := item.(map[string]any)
		fixture, fixtureOK := fields["fixture"].(string)
		class, classOK := fields["class"].(string)
		status, statusOK := fields["status"].(string)
		if fixtureOK && classOK && statusOK {
			replays = append(replays, actionauthor.FCAFReplay{
				Fixture: fixture,
				Class:   class,
				Status:  status,
			})
		}
	}
	return replays
}

// actionAuthorNoteRunes bounds the agent's note on a review action.
const actionAuthorNoteRunes = 2000

// Bounds of the agent's review warnings: at most actionAuthorWarningCount
// warnings of actionAuthorWarningRunes runes each.
const (
	actionAuthorWarningCount = 10
	actionAuthorWarningRunes = 1000
)

// actionAuthorWarnings returns the string items of a review's warnings, at
// most actionAuthorWarningCount, each cut at actionAuthorWarningRunes runes;
// empty, never nil.
func actionAuthorWarnings(value any) []string {
	items, _ := value.([]any)
	warnings := []string{}
	for _, item := range items {
		if len(warnings) == actionAuthorWarningCount {
			break
		}
		if text, ok := item.(string); ok {
			warnings = append(warnings, truncateRunes(text, actionAuthorWarningRunes))
		}
	}
	return warnings
}

// truncateRunes keeps the first limit runes of text.
func truncateRunes(text string, limit int) string {
	count := 0
	for index := range text {
		if count == limit {
			return text[:index]
		}
		count++
	}
	return text
}

// planCandidates lists the candidate keys among plan's prerequisites, in
// order.
func planCandidates(plan map[string]any) []string {
	keys := []string{}
	prerequisites, _ := plan["prerequisites"].([]any)
	for _, prerequisite := range prerequisites {
		fields, _ := prerequisite.(map[string]any)
		if key, _ := fields["candidate"].(string); key != "" && !slices.Contains(keys, key) {
			keys = append(keys, key)
		}
	}
	return keys
}

// actionAuthorSavedName is the name of the action of the organization orgID
// that the chat chatID saved as key, empty when none or orgID is empty.
func actionAuthorSavedName(e *core.RequestEvent, orgID, chatID, key string) string {
	if orgID == "" {
		return ""
	}
	record, err := e.App.FindFirstRecordByFilter(
		"wallet_actions",
		"owner = {:owner} && authoring_provenance.workflow_id = {:workflow} && "+
			"authoring_provenance.batch_key = {:key}",
		dbx.Params{"owner": orgID, "workflow": chatID, "key": key},
	)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			e.App.Logger().Warn("action author starting action", "key", key, "error", err)
		}
		return ""
	}
	return record.GetString("name")
}

// actionAuthorUsedBy counts the pipelines owned by the organization orgID or
// published whose YAML names action; 0 when orgID is empty, with a warning
// on error.
func actionAuthorUsedBy(e *core.RequestEvent, orgID, action string) int {
	if orgID == "" {
		return 0
	}
	count, err := e.App.CountRecords(
		"pipelines",
		dbx.And(
			dbx.Or(dbx.HashExp{"owner": orgID}, dbx.HashExp{"published": true}),
			dbx.Like("yaml", action),
		),
	)
	if err != nil {
		e.App.Logger().Warn("action author used by", "action", action, "error", err)
		return 0
	}
	return int(count)
}

func queryActionAuthorChat(
	ctx context.Context,
	c client.Client,
	chatID, query string,
	value any,
) error {
	encoded, err := c.QueryWorkflow(ctx, chatID, "", query)
	if err != nil {
		return err
	}
	return encoded.Get(value)
}

// HandleActionAuthorSessions lists the latest sessions of a wallet that the
// caller started for their organization: Temporal lists them by search
// attributes in the ready runner namespaces of the runners that offer the
// caller's organization the agent, and each listed session is kept only when
// the listed ID has a trusted run of the caller's. Search attributes are
// written by whoever starts a workflow, so the newest listed IDs are read
// until actionAuthorRecentSessions are trusted: forged runs never hide them.
func HandleActionAuthorSessions() func(*core.RequestEvent) error {
	return func(e *core.RequestEvent) error {
		organization, apiErr := actionAuthorCallerNamespace(e)
		if apiErr != nil {
			return apiErr
		}
		wallet := e.Request.URL.Query().Get("wallet")
		if !actionAuthorWalletPattern.MatchString(wallet) {
			return authoringAPIError(e, fmt.Errorf(
				"%w: wallet must be organization/wallet",
				actionauthor.ErrInvalid,
			))
		}
		org, err := pbutils.GetUserOrganization(e.App, e.Auth.Id)
		if err != nil {
			return authoringAPIError(e, actionauthor.ErrForbidden)
		}
		listed, err := listMobileRunnerRecords(e.App, org.Id)
		if err != nil {
			return authoringAPIError(e, fmt.Errorf("list authoring runners: %w", err))
		}
		ctx := e.Request.Context()
		query := fmt.Sprintf(
			`WorkflowType = "%s" and %s = "%s" and %s = "%s"`,
			escapeTemporalQueryValue(activities.ActionAuthorSessionWorkflowName),
			workflowengine.ActionAuthorActorSearchAttribute,
			escapeTemporalQueryValue(e.Auth.Id),
			workflowengine.ActionAuthorWalletSearchAttribute,
			escapeTemporalQueryValue(wallet),
		)
		var executions []*workflowpb.WorkflowExecutionInfo
		namespaces, failed := 0, 0
		for _, runner := range enabledMobileRunnerRecords(listed) {
			if !actionAuthorRunnerOffered(runner, org) ||
				!mobilerunner.AgentEnabled(runner) ||
				!mobilerunner.RunnerNamespaceReady(runner) {
				continue
			}
			namespace := mobilerunner.RunnerNamespace(runner.Id)
			namespaces++
			listed, err := listRunnerActionAuthorSessions(e, namespace, query)
			if err != nil {
				failed++
				e.App.Logger().Warn(
					"action author sessions namespace skipped",
					"namespace", namespace,
					"error", err,
				)
				continue
			}
			executions = append(executions, listed...)
		}
		if failed > 0 && failed == namespaces {
			return temporalUnavailableError()
		}
		response := ActionAuthorSessionsResponse{Sessions: []ActionAuthorSessionListItem{}}
		for _, execution := range newestSessionRuns(executions) {
			if len(response.Sessions) == actionAuthorRecentSessions {
				break
			}
			sessionID := execution.GetExecution().GetWorkflowId()
			// Only the trusted run of a session the caller started counts.
			info, err := activities.ReadActionAuthorSession(
				ctx,
				e.App,
				actionAuthorSessionTemporalClient,
				organization,
				sessionID,
				e.Auth.Id,
			)
			if err != nil {
				e.App.Logger().Warn(
					"action author session skipped",
					"session", sessionID,
					"error", err,
				)
				continue
			}
			item := ActionAuthorSessionListItem{
				SessionID:               sessionID,
				Status:                  info.Status.String(),
				StartTime:               info.StartTime.UTC().Format(time.RFC3339),
				WalletVersionIdentifier: info.Session.WalletVersionIdentifier,
				DeviceID:                info.DeviceID,
				Mode:                    actionAuthorSessionMode(info.Mode),
			}
			if device, _, err := mobilerunner.ResolveDevice(e.App, info.DeviceID); err == nil {
				item.DeviceName = device.GetString("name")
			}
			response.Sessions = append(response.Sessions, item)
		}
		return e.JSON(http.StatusOK, response)
	}
}

// HandleActionAuthorFCAFCoverage reports the FCAF relying-party coverage of
// a wallet the caller can author: each role's action of the caller's
// organization, the newest FCAF wallet profile and its warnings.
func HandleActionAuthorFCAFCoverage() func(*core.RequestEvent) error {
	return func(e *core.RequestEvent) error {
		organization, apiErr := actionAuthorCallerNamespace(e)
		if apiErr != nil {
			return apiErr
		}
		wallet := e.Request.URL.Query().Get("wallet")
		if !actionAuthorWalletPattern.MatchString(wallet) {
			return authoringAPIError(e, fmt.Errorf(
				"%w: wallet must be organization/wallet",
				actionauthor.ErrInvalid,
			))
		}
		selection, err := actionauthor.SelectWallet(
			e.App,
			organization,
			authoringActor(e.Auth),
			wallet,
		)
		if err != nil {
			return authoringAPIError(e, err)
		}
		scope, err := activities.LoadFCAFScope(actionauthor.FCAFRelyingPartySuite)
		if err != nil {
			return authoringAPIError(e, fmt.Errorf("load fcaf role contract: %w", err))
		}
		roles, profile, lastRun, err := actionauthor.FCAFCoverageWithRun(
			e.App,
			selection,
			scope,
			fcafRunStateReader(e, organization),
		)
		if err != nil {
			return authoringAPIError(e, err)
		}
		response := ActionAuthorFCAFCoverageResponse{
			Suite:           actionauthor.FCAFRelyingPartySuite,
			Roles:           roles,
			Warnings:        actionauthor.FCAFWarnings(profile),
			ReadinessCounts: actionauthor.FCAFReadinessCounts(roles),
		}
		if lastRun != nil {
			response.RunSummary = &lastRun.Summary
			response.RunURL = lastRun.RunURL
		}
		return e.JSON(http.StatusOK, response)
	}
}

// newestSessionRuns keeps the newest listed run of each session ID, newest
// first.
func newestSessionRuns(
	executions []*workflowpb.WorkflowExecutionInfo,
) []*workflowpb.WorkflowExecutionInfo {
	slices.SortStableFunc(executions, func(a, b *workflowpb.WorkflowExecutionInfo) int {
		return b.GetStartTime().AsTime().Compare(a.GetStartTime().AsTime())
	})
	seen := make(map[string]bool, len(executions))
	return slices.DeleteFunc(executions, func(execution *workflowpb.WorkflowExecutionInfo) bool {
		id := execution.GetExecution().GetWorkflowId()
		if seen[id] {
			return true
		}
		seen[id] = true
		return false
	})
}

// listRunnerActionAuthorSessions returns the first page of the sessions query
// lists in a runner's namespace. A namespace without a client, not
// registered or without the search attributes yet is skipped; other list
// failures are returned.
func listRunnerActionAuthorSessions(
	e *core.RequestEvent,
	namespace, query string,
) ([]*workflowpb.WorkflowExecutionInfo, error) {
	c, err := actionAuthorSessionTemporalClient(namespace)
	if err != nil {
		e.App.Logger().Warn(
			"action author sessions namespace skipped",
			"namespace", namespace,
			"error", err,
		)
		return nil, nil
	}
	resp, err := c.ListWorkflow(e.Request.Context(), &workflowservice.ListWorkflowExecutionsRequest{
		Namespace: namespace,
		PageSize:  actionAuthorSessionsPageSize,
		Query:     query,
	})
	var notFound *serviceerror.NotFound
	var namespaceNotFound *serviceerror.NamespaceNotFound
	var invalid *serviceerror.InvalidArgument
	switch {
	case errors.As(err, &notFound),
		errors.As(err, &namespaceNotFound),
		errors.As(err, &invalid):
		e.App.Logger().Warn(
			"action author sessions namespace skipped",
			"namespace", namespace,
			"error", err,
		)
		return nil, nil
	case err != nil:
		return nil, fmt.Errorf("list action author sessions in %s: %w", namespace, err)
	}
	return resp.GetExecutions(), nil
}

// actionAuthorSessionsPageSize is how many sessions one runner namespace
// lists: forged runs listed under the caller's search attributes must not
// hide the caller's actionAuthorRecentSessions.
const actionAuthorSessionsPageSize = 50

// HandleActionAuthorSessionClose asks the agent chat of a running session to
// close, or cancels a session whose chat has not started; the session then
// cleans and releases its device. A chat that has already ended leaves the
// session releasing its device on its own.
func HandleActionAuthorSessionClose() func(*core.RequestEvent) error {
	return func(e *core.RequestEvent) error {
		c, info, apiErr := readCallerActionAuthorSession(e)
		if apiErr != nil {
			return apiErr
		}
		if info.Status != enumspb.WORKFLOW_EXECUTION_STATUS_RUNNING {
			return apierror.New(
				http.StatusConflict,
				"action_author",
				"session_not_running",
				"The session has already ended.",
			)
		}
		ctx := e.Request.Context()
		chatID := info.SessionWorkflowID + activities.ActionAuthorWorkflowIDSuffix
		err := signalChatClose(ctx, c, info.Namespace, chatID)
		var notFound *serviceerror.NotFound
		if errors.As(err, &notFound) {
			// Signals reach only running workflows: tell a chat that never
			// started (the device is still being prepared) from one that ended,
			// or one that started since the signal.
			var described *workflowservice.DescribeWorkflowExecutionResponse
			described, err = temporalclient.Describe(ctx, c, chatID, "")
			switch {
			case errors.As(err, &notFound):
				err = c.CancelWorkflow(ctx, info.SessionWorkflowID, info.SessionRunID)
			case err == nil && described.GetWorkflowExecutionInfo().GetStatus() ==
				enumspb.WORKFLOW_EXECUTION_STATUS_RUNNING:
				err = signalChatClose(ctx, c, info.Namespace, chatID)
				if errors.As(err, &notFound) {
					// It ended in between.
					err = nil
				}
			}
		}
		if err != nil {
			e.App.Logger().Error(
				"action author session close",
				"session", info.SessionWorkflowID,
				"error", err,
			)
			return temporalUnavailableError()
		}
		return e.JSON(
			http.StatusAccepted,
			ActionAuthorSessionCloseResponse{SessionID: info.SessionWorkflowID},
		)
	}
}

// signalChatClose sends the harness close signal without input: the agent's
// handler takes no argument, and client.SignalWorkflow always sends one.
var signalChatClose = func(ctx context.Context, c client.Client, namespace, chatID string) error {
	_, err := c.WorkflowService().SignalWorkflowExecution(ctx, chatCloseRequest(namespace, chatID))
	return err
}

func chatCloseRequest(namespace, chatID string) *workflowservice.SignalWorkflowExecutionRequest {
	return &workflowservice.SignalWorkflowExecutionRequest{
		Namespace:         namespace,
		WorkflowExecution: &commonpb.WorkflowExecution{WorkflowId: chatID},
		SignalName:        actionAuthorCloseSignal,
		Identity:          "credimi",
		RequestId:         uuid.NewString(),
	}
}
