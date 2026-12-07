// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package activities

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/forkbombeu/credimi/pkg/fcaf/validators"
	"github.com/forkbombeu/credimi/pkg/fcaf/walletroles"
	"github.com/forkbombeu/credimi/pkg/internal/actionauthor"
	"github.com/forkbombeu/credimi/pkg/workflowengine"
	"github.com/pocketbase/pocketbase/core"
)

// ReadActionAuthorCaptureSessionActivityName is the action author activity
// the Python agent calls to read the protocol session a fixture's replay
// opened.
const ReadActionAuthorCaptureSessionActivityName = "Read action author capture session"

// captureAnsweredEvent is the Capture event recorded when the wallet sent
// its presentation response.
const captureAnsweredEvent = "vp_presentation_response_received"

// captureSessionPath ends the URL of a fixture's fetch of its Capture session.
const captureSessionPath = "/sessions/${session_id}"

// ReadActionAuthorCaptureSessionInput is a candidate's plan, the fixture its
// replay ran, the values captured when the fixture's parameter was
// generated, and how the replay ended: Passed, the FailedCommand of a failed
// replay, whether its output shows the openLink of the link parameter
// completed directly (OpenedLink, "Open ${<parameter>}... COMPLETED" or its
// " with auto verification" form; nil from a runner that predates it) or in
// the browser (OpenedLinkInBrowser, the " in browser" forms), and the
// candidate's Code (for its wallet checks and CodeTrustsOpenLink).
type ReadActionAuthorCaptureSessionInput struct {
	Plan                actionauthor.Spec `json:"plan"`
	Fixture             string            `json:"fixture"`
	Captures            map[string]string `json:"captures"`
	Passed              bool              `json:"passed"`
	FailedCommand       string            `json:"failed_command"`
	OpenedLink          *bool             `json:"opened_link"`
	OpenedLinkInBrowser bool              `json:"opened_link_in_browser"`
	Code                string            `json:"code"`
}

// ReadActionAuthorCaptureSessionOutput is the Capture session of a
// fixture's session fetch (captureSessionPath): Fetched is false for a
// fixture without that fetch, or for an issuer fixture read by a runner that
// predates OpenedLink; Status is the session's status, Events the
// types of its events, Answered whether one of them records the wallet's
// presentation response, and Retrieved whether Capture records any wallet
// request for it (validators.ClassifyCaptureSession). Wallet is what the
// session proves the wallet did (actionauthor.FCAFLinkWallet), Stop where a
// failed replay stopped (actionauthor.FCAFStopOf; empty for a passed one),
// and Verdict the replay's verdict (actionauthor.JudgeFCAFStep), all empty
// when not fetched.
type ReadActionAuthorCaptureSessionOutput struct {
	Fetched   bool     `json:"fetched"`
	Status    string   `json:"status"`
	Answered  bool     `json:"answered"`
	Retrieved bool     `json:"retrieved"`
	Events    []string `json:"events"`
	Wallet    string   `json:"wallet"`
	Stop      string   `json:"stop"`
	Verdict   string   `json:"verdict"`
}

// ReadActionAuthorCaptureSessionActivity reads the Capture session of a
// candidate's replay, so the agent can tell a wallet that never answered a
// request from an action that failed.
type ReadActionAuthorCaptureSessionActivity struct {
	workflowengine.BaseActivity
	authorSessionLookup
	app core.App
	// transport sends the fetch.
	transport http.RoundTripper
}

// NewReadActionAuthorCaptureSessionActivity binds the Capture session read to
// the application.
func NewReadActionAuthorCaptureSessionActivity(
	app core.App,
) *ReadActionAuthorCaptureSessionActivity {
	return &ReadActionAuthorCaptureSessionActivity{
		BaseActivity: workflowengine.BaseActivity{
			Name: ReadActionAuthorCaptureSessionActivityName,
		},
		authorSessionLookup: newAuthorSessionLookup(app),
		app:                 app,
		transport:           actionAuthorTransport(),
	}
}

// Name returns the registered Temporal activity name.
func (a *ReadActionAuthorCaptureSessionActivity) Name() string { return a.BaseActivity.Name }

// Execute reads the Capture session for the activity's actual caller.
func (a *ReadActionAuthorCaptureSessionActivity) Execute(
	ctx context.Context,
	in workflowengine.ActivityInput,
) (workflowengine.ActivityResult, error) {
	var result workflowengine.ActivityResult
	payload, err := workflowengine.DecodePayload[ReadActionAuthorCaptureSessionInput](in.Payload)
	if err != nil {
		return result, a.NewMissingOrInvalidPayloadError(err)
	}
	output, err := a.read(ctx, activityCaller(ctx), payload)
	if err != nil {
		return result, err
	}
	result.Output = output
	return result, nil
}

func (a *ReadActionAuthorCaptureSessionActivity) read(
	ctx context.Context,
	caller authorCaller,
	payload ReadActionAuthorCaptureSessionInput,
) (ReadActionAuthorCaptureSessionOutput, error) {
	_, selection, scope, err := a.fcafSession(ctx, &a.BaseActivity, a.app, caller)
	if err != nil {
		return ReadActionAuthorCaptureSessionOutput{}, err
	}
	output, err := a.readSession(ctx, selection, scope, payload)
	if err != nil {
		return ReadActionAuthorCaptureSessionOutput{}, actionAuthorError(&a.BaseActivity, err)
	}
	return output, nil
}

func (a *ReadActionAuthorCaptureSessionActivity) readSession(
	ctx context.Context,
	selection actionauthor.Selection,
	scope *actionauthor.FCAFScope,
	payload ReadActionAuthorCaptureSessionInput,
) (ReadActionAuthorCaptureSessionOutput, error) {
	plan, err := SessionPlan(a.app, selection, payload.Plan, scope)
	if err != nil {
		return ReadActionAuthorCaptureSessionOutput{}, err
	}
	if plan.FCAFRole == "" {
		return ReadActionAuthorCaptureSessionOutput{}, fmt.Errorf(
			"%w: the plan has no fcaf_role", actionauthor.ErrInvalid,
		)
	}
	fixture, err := fcafEvidenceFixture(scope, plan.FCAFRole, payload.Fixture)
	if err != nil {
		return ReadActionAuthorCaptureSessionOutput{}, err
	}
	output := ReadActionAuthorCaptureSessionOutput{Events: []string{}}
	fetch, ok := captureSessionFetch(fixture)
	if !ok {
		return output, nil
	}
	if payload.OpenedLink == nil && !walletroles.IsPresentationRequest(fixture.Request.Body) {
		// A runner without opened_link reads only verifier sessions: an
		// issuer session would change how it judges the replay.
		return output, nil
	}
	direct := payload.OpenedLink != nil && *payload.OpenedLink
	inBrowser := payload.OpenedLinkInBrowser
	sessionID, err := fcafCapturedSessionID(payload.Captures)
	if err != nil {
		return ReadActionAuthorCaptureSessionOutput{}, err
	}
	response, err := fetchFCAFSession(ctx, &a.BaseActivity, a.transport, fetch, sessionID)
	if err != nil {
		return ReadActionAuthorCaptureSessionOutput{}, err
	}
	output.Fetched = true
	body, _ := response["body"].(map[string]any)
	output.Status, _ = body["status"].(string)
	switch validators.ClassifyCaptureSession(body) {
	case validators.CaptureWalletStopped,
		validators.CapturePresentationValidated,
		validators.CaptureCredentialIssued:
		output.Retrieved = true
	}
	role, _ := scope.Contract.Role(plan.FCAFRole)
	link := len(role.Parameters) > 0
	parameter := ""
	if link {
		parameter = role.Parameters[0]
	}
	if (direct || inBrowser) && !actionauthor.CodeTrustsOpenLink(payload.Code, parameter) {
		direct, inBrowser = false, false
	}
	facts := validators.DescribeCaptureSession(body)
	opened := actionauthor.FCAFLinkOpenedFor(direct, inBrowser, facts)
	wallet := actionauthor.FCAFLinkWallet(facts, opened)
	stop := ""
	if !payload.Passed {
		stop = actionauthor.FCAFStopOf(
			payload.FailedCommand,
			actionauthor.WalletCheckFailureCommands(payload.Code, role.Outcome),
			link,
			actionauthor.FCAFLinkDelivered(opened, wallet),
		)
	}
	output.Wallet = string(wallet)
	output.Stop = stop
	output.Verdict = actionauthor.JudgeFCAFStep(role.Outcome, link, payload.Passed, stop, wallet)
	events, _ := body["events"].([]any)
	for _, event := range events {
		fields, _ := event.(map[string]any)
		kind, _ := fields["type"].(string)
		if kind == "" {
			continue
		}
		output.Events = append(output.Events, kind)
		if kind == captureAnsweredEvent {
			output.Answered = true
		}
	}
	return output, nil
}

// captureSessionFetch returns the first fetch of a fixture whose URL ends
// with captureSessionPath, a verifier's or an issuer's session; ok is false
// for a fixture without that fetch.
func captureSessionFetch(fixture walletroles.Fixture) (walletroles.FixtureFetch, bool) {
	index := slices.IndexFunc(fixture.Fetches, func(fetch walletroles.FixtureFetch) bool {
		return strings.HasSuffix(fetch.URL, captureSessionPath)
	})
	if index < 0 {
		return walletroles.FixtureFetch{}, false
	}
	return fixture.Fetches[index], true
}
