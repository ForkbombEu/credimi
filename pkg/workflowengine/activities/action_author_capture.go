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
	"github.com/forkbombeu/credimi/pkg/workflowengine/maestroflow"
	"github.com/pocketbase/pocketbase/core"
)

// ReadActionAuthorCaptureSessionActivityName is the action author activity
// the Python agent calls to read the protocol session a fixture's replay
// opened.
const ReadActionAuthorCaptureSessionActivityName = "Read action author capture session"

// captureSessionPath ends the URL of a fixture's fetch of its Capture session.
const captureSessionPath = "/sessions/${session_id}"

// ReadActionAuthorCaptureSessionInput is a candidate's plan, the fixture its
// replay ran, the values captured when the fixture's parameter was
// generated, how the replay ended (Passed, and Flow, the replay's Maestro
// flow report: its failed command, the links it opened and the link no app
// handled; nil when unknown), PassedElsewhere (the same code passed on
// another fixture of the role in this session) and the candidate's Code
// (for its wallet checks).
type ReadActionAuthorCaptureSessionInput struct {
	Plan            actionauthor.Spec   `json:"plan"`
	Fixture         string              `json:"fixture"`
	Captures        map[string]string   `json:"captures"`
	Passed          bool                `json:"passed"`
	PassedElsewhere bool                `json:"passed_elsewhere"`
	Flow            *maestroflow.Report `json:"flow_report"`
	Code            string              `json:"code"`
}

// ReadActionAuthorCaptureSessionOutput is the Capture session of a
// fixture's session fetch (captureSessionPath): Status the session's status,
// Wallet, Stop and Verdict the replay's judgement
// (actionauthor.JudgeFCAFReplay); all empty for a fixture without that fetch.
type ReadActionAuthorCaptureSessionOutput struct {
	Status  string `json:"status"`
	Wallet  string `json:"wallet"`
	Stop    string `json:"stop"`
	Verdict string `json:"verdict"`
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
	output := ReadActionAuthorCaptureSessionOutput{}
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
	output.Status, _ = body["status"].(string)
	// fcafEvidenceFixture found the fixture, so the contract knows the role.
	role, _ := scope.Contract.Role(plan.FCAFRole)
	facts := actionauthor.FCAFStepFacts{
		Outcome: role.Outcome,
		Link:    len(role.Parameters) > 0,
		Passed:  payload.Passed,
		Capture: validators.DescribeCaptureSession(body),
	}
	if facts.Link {
		facts.LinkKey = role.Parameters[0]
	}
	if flow := payload.Flow; flow != nil {
		facts.OpenedLinks = flow.OpenedLinks
		facts.FailedCommand = flow.FailedCommand
		if flow.FailedCommand == "" && flow.UnhandledLink != nil {
			facts.FailedCommand = flow.UnhandledLink.Command
			facts.UnhandledLink = slices.Contains(flow.UnhandledLink.Parameters, facts.LinkKey)
		}
	}
	if !payload.Passed {
		facts.WalletChecks = actionauthor.WalletCheckFailureCommands(payload.Code, role.Outcome)
	}
	judged := actionauthor.JudgeFCAFReplay(facts, payload.PassedElsewhere)
	output.Wallet, output.Stop, output.Verdict = string(judged.Wallet), judged.Stop, judged.Verdict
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
