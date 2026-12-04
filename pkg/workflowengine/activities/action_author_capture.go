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
// replay ran and the values captured when the fixture's parameter was
// generated.
type ReadActionAuthorCaptureSessionInput struct {
	Plan     actionauthor.Spec `json:"plan"`
	Fixture  string            `json:"fixture"`
	Captures map[string]string `json:"captures"`
}

// ReadActionAuthorCaptureSessionOutput is the protocol session of a
// presentation fixture's session fetch (captureSessionPath): Fetched is false
// for an offer fixture or one without that fetch; Status is the session's
// status, Events the types of its events, Answered whether one of them
// records the wallet's presentation response, and Retrieved whether Capture
// records any wallet request for it (the request retrieved, a response, a
// Digital Credentials API invocation): without one the wallet may never have
// received the request (validators.ClassifyCaptureSession).
type ReadActionAuthorCaptureSessionOutput struct {
	Fetched   bool     `json:"fetched"`
	Status    string   `json:"status"`
	Answered  bool     `json:"answered"`
	Retrieved bool     `json:"retrieved"`
	Events    []string `json:"events"`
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
	case validators.CaptureWalletStopped, validators.CapturePresentationValidated:
		output.Retrieved = true
	}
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

// captureSessionFetch returns the first fetch of a presentation fixture whose
// URL ends with captureSessionPath; ok is false for an offer fixture, whose
// session is an issuer's, or a fixture without that fetch.
func captureSessionFetch(fixture walletroles.Fixture) (walletroles.FixtureFetch, bool) {
	if !walletroles.IsPresentationRequest(fixture.Request.Body) {
		return walletroles.FixtureFetch{}, false
	}
	index := slices.IndexFunc(fixture.Fetches, func(fetch walletroles.FixtureFetch) bool {
		return strings.HasSuffix(fetch.URL, captureSessionPath)
	})
	if index < 0 {
		return walletroles.FixtureFetch{}, false
	}
	return fixture.Fetches[index], true
}
