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

// ReadActionAuthorCaptureSessionOutput is the Capture session of a
// fixture's session fetch (captureSessionPath): Wallet what Capture recorded
// the wallet doing (validators.DescribeCaptureSession; empty when Capture
// cannot tell), Reached whether the wallet received the request
// (actionauthor.FCAFWalletReached) and Record what Capture wrote about the
// exchange (captureRecord). All are empty for a fixture without that fetch.
type ReadActionAuthorCaptureSessionOutput struct {
	Wallet  string         `json:"wallet"`
	Reached bool           `json:"reached"`
	Record  map[string]any `json:"record"`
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
	output := ReadActionAuthorCaptureSessionOutput{Record: map[string]any{}}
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
	body, _ := response["body"].(map[string]any)
	output.Wallet = string(validators.DescribeCaptureSession(body).Wallet)
	output.Record = captureRecord(body)
	output.Reached = actionauthor.FCAFWalletReached(output.Wallet)
	return output, nil
}

// captureRecord copies, as Capture wrote them, the members of a session that
// explain how the exchange went: its status, events and checks, a Digital
// Credentials API invocation, and each request to the issuer with the
// response it got (a refusal shows nowhere else). The rest of a session
// repeats the exchange's payloads, credentials included, many times over.
func captureRecord(session map[string]any) map[string]any {
	record := map[string]any{}
	for _, key := range []string{"status", "events", "checks"} {
		if value, ok := session[key]; ok {
			record[key] = value
		}
	}
	dcAPI, _ := session["dc_api"].(map[string]any)
	if invocation, ok := dcAPI["invocation"]; ok {
		record["dc_api_invocation"] = invocation
	}
	raw, _ := session["raw"].(map[string]any)
	requests, _ := raw["oid4vci_requests"].([]any)
	exchanges := make([]any, 0, len(requests))
	for _, value := range requests {
		request, _ := value.(map[string]any)
		exchanges = append(exchanges, map[string]any{
			"method":   request["method"],
			"path":     request["path"],
			"response": request["response"],
		})
	}
	if len(exchanges) > 0 {
		record["issuer_requests"] = exchanges
	}
	return record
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
