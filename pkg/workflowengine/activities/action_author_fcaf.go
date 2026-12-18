// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package activities

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/forkbombeu/credimi/pkg/fcaf/catalog"
	"github.com/forkbombeu/credimi/pkg/fcaf/engine"
	"github.com/forkbombeu/credimi/pkg/fcaf/evidence"
	"github.com/forkbombeu/credimi/pkg/fcaf/validators"
	"github.com/forkbombeu/credimi/pkg/fcaf/walletroles"
	"github.com/forkbombeu/credimi/pkg/internal/actionauthor"
	"github.com/forkbombeu/credimi/pkg/internal/errorcodes"
	pipelineinternal "github.com/forkbombeu/credimi/pkg/internal/pipeline"
	"github.com/forkbombeu/credimi/pkg/workflowengine"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/inflector"
)

// Action author activities the Python agent calls to author FCAF actions.
const (
	ListActionAuthorFCAFRolesActivityName     = "List action author FCAF roles"
	DescribeActionAuthorFCAFRoleActivityName  = "Describe action author FCAF role"
	CheckActionAuthorFCAFEvidenceActivityName = "Check action author FCAF evidence"
	CheckActionAuthorFCAFProfileActivityName  = "Check action author FCAF profile"
)

const (
	// fcafEvidenceScreenshots caps the screenshot names of an evidence check.
	fcafEvidenceScreenshots = 64
	// fcafEvidenceScreenshotURL prefixes the screenshot URLs an evidence
	// check makes up: the validators read only their file names.
	fcafEvidenceScreenshotURL = "https://credimi.invalid/fcaf-authoring/"
	// fcafEvidenceNoTests is the status of an evidence check whose fixture
	// runs no test.
	fcafEvidenceNoTests = "no_tests"
)

// fcafSessionID bounds the protocol session ID an evidence check fetches.
var fcafSessionID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

// fcafSession reauthorizes the caller's session and returns it, its
// selection and its FCAF scope, refusing a chat session.
func (l authorSessionLookup) fcafSession(
	ctx context.Context,
	base *workflowengine.BaseActivity,
	app core.App,
	caller authorCaller,
) (ActionAuthorSessionRef, actionauthor.Selection, *actionauthor.FCAFScope, error) {
	ref, selection, scope, err := l.sessionRefScope(ctx, base, app, caller)
	if err != nil {
		return ActionAuthorSessionRef{}, actionauthor.Selection{}, nil, err
	}
	if scope == nil {
		return ActionAuthorSessionRef{}, actionauthor.Selection{}, nil, actionAuthorError(
			base,
			fmt.Errorf("%w: this session does not author FCAF actions", actionauthor.ErrForbidden),
		)
	}
	return ref, selection, scope, nil
}

// ListActionAuthorFCAFRolesOutput is the session suite, the contract's
// authoring rules, the coverage of every role of the suite in the session
// wallet (in a fix session with the roles it fixes marked fix, with the
// fixtures their action failed on in the wallet's last FCAF run and the
// command it failed at; actionauthor.FCAFFixCoverage), each role whose
// action FCAF pipelines run (actionauthor.FCAFWrittenActions: current,
// incomplete or stale) to its path, which the agent's plans start from, the
// newest saved FCAF profile, null when none, the wallet's credential issuer
// that profile records (actionauthor.FCAFProfileCredentialIssuer:
// key-attestation without one) and the FCAF findings about the wallet that
// profile implies (actionauthor.FCAFWarnings), which the wallet's coverage
// shows.
type ListActionAuthorFCAFRolesOutput struct {
	Suite            string                          `json:"suite"`
	Rules            []string                        `json:"rules"`
	Roles            []actionauthor.FCAFRoleCoverage `json:"roles"`
	WrittenActions   map[string]string               `json:"written_actions"`
	Profile          map[string]any                  `json:"profile"`
	CredentialIssuer string                          `json:"credential_issuer"`
	Warnings         []string                        `json:"warnings"`
}

// ListActionAuthorFCAFRolesActivity lists the FCAF roles of the caller
// session's suite and the session wallet's action for each.
type ListActionAuthorFCAFRolesActivity struct {
	workflowengine.BaseActivity
	authorSessionLookup
	app core.App
}

// NewListActionAuthorFCAFRolesActivity binds the role listing to the application.
func NewListActionAuthorFCAFRolesActivity(app core.App) *ListActionAuthorFCAFRolesActivity {
	return &ListActionAuthorFCAFRolesActivity{
		BaseActivity: workflowengine.BaseActivity{
			Name: ListActionAuthorFCAFRolesActivityName,
		},
		authorSessionLookup: newAuthorSessionLookup(app),
		app:                 app,
	}
}

// Name returns the registered Temporal activity name.
func (a *ListActionAuthorFCAFRolesActivity) Name() string { return a.BaseActivity.Name }

// Execute lists the roles for the activity's actual caller.
func (a *ListActionAuthorFCAFRolesActivity) Execute(
	ctx context.Context,
	in workflowengine.ActivityInput,
) (workflowengine.ActivityResult, error) {
	var result workflowengine.ActivityResult
	if _, err := workflowengine.DecodePayload[struct{}](in.Payload); err != nil {
		return result, a.NewMissingOrInvalidPayloadError(err)
	}
	output, err := a.list(ctx, activityCaller(ctx))
	if err != nil {
		return result, err
	}
	result.Output = output
	return result, nil
}

func (a *ListActionAuthorFCAFRolesActivity) list(
	ctx context.Context,
	caller authorCaller,
) (ListActionAuthorFCAFRolesOutput, error) {
	ref, selection, scope, err := a.fcafSession(ctx, &a.BaseActivity, a.app, caller)
	if err != nil {
		return ListActionAuthorFCAFRolesOutput{}, err
	}
	// The agent's coverage reads no run. A fix session's marks the roles it
	// fixes, which keep only their failed fixtures and command: no role
	// carries the run or the pipeline's verdict.
	var roles []actionauthor.FCAFRoleCoverage
	var profile map[string]any
	if ref.FCAFFix {
		roles, profile, err = actionauthor.FCAFFixCoverage(
			a.app,
			selection,
			scope,
			a.fcafRunState(ctx, ref.Organization),
			ref.Started,
		)
		withoutRuns(roles)
	} else {
		roles, profile, err = actionauthor.FCAFCoverage(a.app, selection, scope)
	}
	if err != nil {
		return ListActionAuthorFCAFRolesOutput{}, actionAuthorError(&a.BaseActivity, err)
	}
	return ListActionAuthorFCAFRolesOutput{
		Suite:            scope.Suite,
		Rules:            nonNil(scope.Contract.Rules),
		Roles:            nonNil(roles),
		WrittenActions:   actionauthor.FCAFWrittenActions(roles),
		Profile:          profile,
		CredentialIssuer: actionauthor.FCAFProfileCredentialIssuer(profile),
		Warnings:         actionauthor.FCAFWarnings(profile),
	}, nil
}

// withoutRuns drops from coverage what the wallet's FCAF runs say: each
// role's run, and a pipeline verdict and readiness, replaced by the agent's
// as coverage without runs gives them.
func withoutRuns(coverage []actionauthor.FCAFRoleCoverage) {
	for i := range coverage {
		entry := &coverage[i]
		entry.Run = nil
		entry.Verdict, entry.VerdictSource = "", ""
		if entry.Result != "" &&
			(entry.Status == actionauthor.FCAFCurrent || entry.Status == actionauthor.FCAFIncomplete) {
			entry.Verdict, entry.VerdictSource = entry.Result, actionauthor.FCAFVerdictFromAuthoring
		}
		actionauthor.SetFCAFAgentReadiness(entry)
	}
}

// DescribeActionAuthorFCAFRoleInput names a role of the session suite and
// the wallet's credential issuer: empty or key-attestation, or jwt-proof for
// fixture plans that issue the jwt-proof twin of every Capture credential.
type DescribeActionAuthorFCAFRoleInput struct {
	Role             string `json:"role"`
	CredentialIssuer string `json:"credential_issuer,omitempty"`
}

// DescribeActionAuthorFCAFRoleOutput is a role of the session suite with its
// reference code, the roles its action starts from and Credimi-built plans
// (the authoring rules are in ListActionAuthorFCAFRolesOutput): Plan for a
// role without parameters, one per fixture of the role's authoring set
// (walletroles.Contract.AuthoringSet) otherwise, followed in a fix session by
// the role's other fixtures its action failed on in the wallet's last FCAF
// run (actionauthor.FCAFFixFixtures). PIDIssuance holds the
// parameter source of the injected PID issuance per credential issuer
// (walletroles.CredentialIssuers), then per PID format ("sd-jwt", "mdoc").
// Plans carry no prerequisites: the agent adds the wallet's actions or
// candidates for StartsFrom, in order.
type DescribeActionAuthorFCAFRoleOutput struct {
	Role        walletroles.Role                              `json:"role"`
	RoleSHA256  string                                        `json:"role_sha256"`
	StartsFrom  []string                                      `json:"starts_from"`
	Plan        *actionauthor.Spec                            `json:"plan"`
	Fixtures    []FCAFFixtureOption                           `json:"fixtures"`
	PIDIssuance map[string]map[string]actionauthor.SourceSpec `json:"pid_issuance"`
	// BrowserAppID is the browser package a role that uses the browser may
	// target, as Save allows it.
	BrowserAppID string `json:"browser_app_id"`
}

// FCAFFixtureOption is a fixture of an FCAF scenario that exercises the role,
// with its behaviour class and the plan whose parameter it generates.
// PIDIssuer is set only for the injected issuance's fixtures. Offer is set
// when a stored Credimi credential's offer generates the parameter (the plan's
// source is then that credential_offer). Setup is what
// the start state holds beyond StartsFrom, never nil; Complete is set when it
// holds all of it. Fix is set, in a fix session, on the fixtures the role's
// action failed on in the wallet's last FCAF run. Required: a verdict needs
// a replay on it (actionauthor.FCAFFixturesRequired).
type FCAFFixtureOption struct {
	ID           string                     `json:"id"`
	Scenario     string                     `json:"scenario"`
	MobileStepID string                     `json:"mobile_step_id"`
	Class        string                     `json:"class"`
	Standalone   bool                       `json:"standalone"`
	PIDFormat    string                     `json:"pid_format"`
	PIDIssuer    string                     `json:"pid_issuer"`
	Offer        *walletroles.FixtureOffer  `json:"offer,omitempty"`
	TestIDs      []string                   `json:"test_ids"`
	Setup        []walletroles.FixtureSetup `json:"setup"`
	Complete     bool                       `json:"complete"`
	Fix          bool                       `json:"fix,omitempty"`
	Required     bool                       `json:"required"`
	Plan         actionauthor.Spec          `json:"plan"`
}

// DescribeActionAuthorFCAFRoleActivity describes a role of the caller
// session's suite.
type DescribeActionAuthorFCAFRoleActivity struct {
	workflowengine.BaseActivity
	authorSessionLookup
	app core.App
}

// NewDescribeActionAuthorFCAFRoleActivity binds the role description to the application.
func NewDescribeActionAuthorFCAFRoleActivity(app core.App) *DescribeActionAuthorFCAFRoleActivity {
	return &DescribeActionAuthorFCAFRoleActivity{
		BaseActivity: workflowengine.BaseActivity{
			Name: DescribeActionAuthorFCAFRoleActivityName,
		},
		authorSessionLookup: newAuthorSessionLookup(app),
		app:                 app,
	}
}

// Name returns the registered Temporal activity name.
func (a *DescribeActionAuthorFCAFRoleActivity) Name() string { return a.BaseActivity.Name }

// Execute describes the role for the activity's actual caller.
func (a *DescribeActionAuthorFCAFRoleActivity) Execute(
	ctx context.Context,
	in workflowengine.ActivityInput,
) (workflowengine.ActivityResult, error) {
	var result workflowengine.ActivityResult
	payload, err := workflowengine.DecodePayload[DescribeActionAuthorFCAFRoleInput](in.Payload)
	if err != nil {
		return result, a.NewMissingOrInvalidPayloadError(err)
	}
	output, err := a.describe(ctx, activityCaller(ctx), payload)
	if err != nil {
		return result, err
	}
	result.Output = output
	return result, nil
}

func (a *DescribeActionAuthorFCAFRoleActivity) describe(
	ctx context.Context,
	caller authorCaller,
	payload DescribeActionAuthorFCAFRoleInput,
) (DescribeActionAuthorFCAFRoleOutput, error) {
	issuer := payload.CredentialIssuer
	if issuer != "" && !slices.Contains(walletroles.CredentialIssuers, issuer) {
		return DescribeActionAuthorFCAFRoleOutput{}, a.NewCodedError(
			errorcodes.MissingOrInvalidPayload,
			false,
			errors.New("credential_issuer must be key-attestation or jwt-proof"),
		)
	}
	ref, selection, scope, err := a.fcafSession(ctx, &a.BaseActivity, a.app, caller)
	if err != nil {
		return DescribeActionAuthorFCAFRoleOutput{}, err
	}
	scope, err = FCAFFixScope(a.app, ref, selection, scope, a.fcafRunState(ctx, ref.Organization))
	if err != nil {
		return DescribeActionAuthorFCAFRoleOutput{}, actionAuthorError(&a.BaseActivity, err)
	}
	output, err := describeFCAFRole(ctx, scope, strings.TrimSpace(payload.Role), issuer)
	if err != nil {
		var twinErr fcafTwinError
		if errors.As(err, &twinErr) {
			return DescribeActionAuthorFCAFRoleOutput{}, a.NewCodedError(
				errorcodes.MissingOrInvalidPayload,
				false,
				err,
			)
		}
		if errors.Is(err, errCaptureTwinsUnavailable) {
			return DescribeActionAuthorFCAFRoleOutput{}, fmt.Errorf("describe fcaf role: %w", err)
		}
		return DescribeActionAuthorFCAFRoleOutput{}, actionAuthorError(&a.BaseActivity, err)
	}
	return output, nil
}

// errCaptureTwinsUnavailable wraps a failed read of Capture's jwt-proof twins.
var errCaptureTwinsUnavailable = errors.New("capture jwt-proof twins unavailable")

// fcafTwinError is a fixture request Capture's twins cannot twin.
type fcafTwinError struct{ err error }

func (e fcafTwinError) Error() string { return e.err.Error() }
func (e fcafTwinError) Unwrap() error { return e.err }

// fcafRequestTwinner twins fixture requests with Capture's jwt-proof twins,
// read once, on first use.
type fcafRequestTwinner struct {
	ctx   context.Context
	twins *walletroles.CredentialTwins
}

// twin returns request issuing the jwt-proof twin of its credential; a
// request of an issuer Capture's twins do not list stays as written.
func (t *fcafRequestTwinner) twin(
	request walletroles.FixtureRequest,
) (walletroles.FixtureRequest, error) {
	if t.twins == nil {
		twins, err := actionauthor.CaptureCredentialTwins(t.ctx)
		if err != nil {
			return walletroles.FixtureRequest{}, fmt.Errorf(
				"%w: %w",
				errCaptureTwinsUnavailable,
				err,
			)
		}
		t.twins = &twins
	}
	twinned, _, err := t.twins.Request(request)
	if err != nil {
		return walletroles.FixtureRequest{}, fcafTwinError{err}
	}
	return twinned, nil
}

// describeFCAFRole describes the role name of the scope suite. With issuer
// jwt-proof, every fixture plan and setup request issues the jwt-proof twin
// of its credential, and every stored credential offer is its published
// jwt-proof twin record (walletroles.JWTProofRecordPath); a PID issuance
// fixture always issues from its own PIDIssuer.
func describeFCAFRole(
	ctx context.Context,
	scope *actionauthor.FCAFScope,
	name string,
	issuer string,
) (DescribeActionAuthorFCAFRoleOutput, error) {
	role, err := actionauthor.FCAFSuiteRole(scope, name)
	if err != nil {
		return DescribeActionAuthorFCAFRoleOutput{}, err
	}
	twinner := &fcafRequestTwinner{ctx: ctx}
	// request is the request a plan of fixture sends for r.
	request := func(
		fixture walletroles.Fixture,
		r walletroles.FixtureRequest,
	) (walletroles.FixtureRequest, error) {
		twin := issuer == walletroles.CredentialIssuerJWTProof
		if fixture.PIDIssuer != "" {
			twin = fixture.PIDIssuer == walletroles.CredentialIssuerJWTProof
		}
		if !twin || r.Method == "" {
			return r, nil
		}
		return twinner.twin(r)
	}
	output := DescribeActionAuthorFCAFRoleOutput{
		Role:        role,
		RoleSHA256:  role.SHA256(),
		StartsFrom:  nonNil(scope.Contract.StartsFrom(role)),
		Fixtures:    []FCAFFixtureOption{},
		PIDIssuance: map[string]map[string]actionauthor.SourceSpec{},
		// The browser package Save allows for roles that use the browser.
		BrowserAppID: scope.Contract.Reference.AppIDs[walletroles.AppBrowser],
	}
	// The PID issuances the generator may inject, per issuer and PID format.
	issuances, err := scope.Contract.Fixtures(
		fcafTemplatesRoot(),
		scope.Suite,
		scope.Contract.Injected(walletroles.InjectedIssuance).Name,
	)
	if err != nil {
		return DescribeActionAuthorFCAFRoleOutput{}, err
	}
	for _, issuance := range issuances {
		if output.PIDIssuance[issuance.PIDIssuer] == nil {
			output.PIDIssuance[issuance.PIDIssuer] = map[string]actionauthor.SourceSpec{}
		}
		issuanceRequest, err := request(issuance, issuance.Request)
		if err != nil {
			return DescribeActionAuthorFCAFRoleOutput{}, err
		}
		output.PIDIssuance[issuance.PIDIssuer][issuance.PIDFormat] = actionauthor.SourceSpec{
			Kind:      actionauthor.SourceHTTP,
			Request:   httpSourceRequest(issuanceRequest),
			ValuePath: issuance.ValuePath,
		}
	}
	if len(role.Parameters) == 0 {
		plan := fcafRolePlan(role)
		output.Plan = &plan
		return output, nil
	}
	// One authoring fixture and the role's pins (the issuance role: every PID
	// issuer and format), then, in a fix session, the role's fixtures its
	// action failed on in the last run.
	fixtures, err := scope.Contract.AuthoringSet(scope.Root, scope.Suite, role.Name)
	if err != nil {
		return DescribeActionAuthorFCAFRoleOutput{}, err
	}
	fix, err := actionauthor.FCAFFixFixtures(scope, role.Name)
	if err != nil {
		return DescribeActionAuthorFCAFRoleOutput{}, err
	}
	for _, fixture := range fix {
		if !slices.ContainsFunc(fixtures, func(f walletroles.Fixture) bool {
			return f.ID == fixture.ID
		}) {
			fixtures = append(fixtures, fixture)
		}
	}
	// offer is the stored credential offer a plan or setup sends for o.
	offer := func(o *walletroles.FixtureOffer) *walletroles.FixtureOffer {
		if o == nil || issuer != walletroles.CredentialIssuerJWTProof {
			return o
		}
		return &walletroles.FixtureOffer{
			CredentialID: walletroles.JWTProofRecordPath(o.CredentialID),
		}
	}
	for _, fixture := range fixtures {
		fixture.Request, err = request(fixture, fixture.Request)
		if err != nil {
			return DescribeActionAuthorFCAFRoleOutput{}, err
		}
		fixture.Offer = offer(fixture.Offer)
		setup := make([]walletroles.FixtureSetup, len(fixture.Setup))
		for i, entry := range fixture.Setup {
			if entry.Request != nil {
				twinned, err := request(walletroles.Fixture{}, *entry.Request)
				if err != nil {
					return DescribeActionAuthorFCAFRoleOutput{}, err
				}
				entry.Request = &twinned
			}
			entry.Offer = offer(entry.Offer)
			setup[i] = entry
		}
		output.Fixtures = append(output.Fixtures, FCAFFixtureOption{
			ID:           fixture.ID,
			Scenario:     fixture.Scenario,
			MobileStepID: fixture.MobileStepID,
			Class:        fixture.Class,
			Standalone:   fixture.Standalone,
			PIDFormat:    fixture.PIDFormat,
			PIDIssuer:    fixture.PIDIssuer,
			Offer:        fixture.Offer,
			TestIDs:      nonNil(fixture.TestIDs),
			Setup:        setup,
			Complete:     fixture.Complete,
			Fix:          slices.Contains(scope.Fix[role.Name], fixture.ID),
			Required:     actionauthor.FCAFFixturesRequired(role),
			Plan:         fixturePlan(role, fixture),
		})
	}
	return output, nil
}

// fcafRolePlan is the plan of the role's action without parameters or
// prerequisites.
func fcafRolePlan(role walletroles.Role) actionauthor.Spec {
	slot, _ := actionauthor.SlotForCategory(role.Category)
	return actionauthor.Spec{
		Slot:        slot,
		Outcome:     actionauthor.FCAFOutcome(role.Outcome),
		WaitSeconds: role.WaitSeconds,
		FCAFRole:    role.Name,
	}
}

// fixturePlan is the role's plan whose parameter the fixture's request
// generates, capturing the protocol session its fetches read and the fields of
// the request's response its tests read, or the offer of its stored credential.
func fixturePlan(role walletroles.Role, fixture walletroles.Fixture) actionauthor.Spec {
	plan := fcafRolePlan(role)
	if fixture.Offer != nil {
		plan.Parameters = []actionauthor.ParameterSpec{{
			Name: fixture.Parameter,
			Source: actionauthor.SourceSpec{
				Kind:       actionauthor.SourceCredentialOffer,
				Identifier: fixture.Offer.CredentialID,
			},
		}}
		return plan
	}
	if fixture.Request.Method == "" {
		return plan
	}
	source := actionauthor.SourceSpec{
		Kind:      actionauthor.SourceHTTP,
		Request:   httpSourceRequest(fixture.Request),
		ValuePath: fixture.ValuePath,
	}
	captures := map[string]string{}
	if len(fixture.Fetches) > 0 {
		captures["session_id"] = "session_id"
	}
	for _, field := range fixture.CreateFields {
		captures[field] = field
	}
	if len(captures) > 0 {
		source.Captures = captures
	}
	plan.Parameters = []actionauthor.ParameterSpec{{Name: fixture.Parameter, Source: source}}
	return plan
}

func httpSourceRequest(request walletroles.FixtureRequest) *actionauthor.HTTPSourceRequest {
	return &actionauthor.HTTPSourceRequest{
		Method:  request.Method,
		URL:     request.URL,
		Headers: request.Headers,
		Body:    request.Body,
	}
}

// CheckActionAuthorFCAFProfileInput is a wallet profile the agent would
// record.
type CheckActionAuthorFCAFProfileInput struct {
	Profile map[string]any `json:"profile"`
}

// CheckActionAuthorFCAFProfileOutput is the profile as
// actionauthor.FitFCAFProfile fits it, null with problems, or the problems
// Save would refuse it for; problems is never null.
type CheckActionAuthorFCAFProfileOutput struct {
	Profile  map[string]any `json:"profile"`
	Problems []string       `json:"problems"`
}

// CheckActionAuthorFCAFProfileActivity fits and checks a wallet profile for
// the caller's FCAF session by the rules Save applies.
type CheckActionAuthorFCAFProfileActivity struct {
	workflowengine.BaseActivity
	authorSessionLookup
	app core.App
}

// NewCheckActionAuthorFCAFProfileActivity binds the profile check to the application.
func NewCheckActionAuthorFCAFProfileActivity(app core.App) *CheckActionAuthorFCAFProfileActivity {
	return &CheckActionAuthorFCAFProfileActivity{
		BaseActivity: workflowengine.BaseActivity{
			Name: CheckActionAuthorFCAFProfileActivityName,
		},
		authorSessionLookup: newAuthorSessionLookup(app),
		app:                 app,
	}
}

// Name returns the registered Temporal activity name.
func (a *CheckActionAuthorFCAFProfileActivity) Name() string { return a.BaseActivity.Name }

// Execute checks the profile for the activity's actual caller.
func (a *CheckActionAuthorFCAFProfileActivity) Execute(
	ctx context.Context,
	in workflowengine.ActivityInput,
) (workflowengine.ActivityResult, error) {
	var result workflowengine.ActivityResult
	payload, err := workflowengine.DecodePayload[CheckActionAuthorFCAFProfileInput](in.Payload)
	if err != nil {
		return result, a.NewMissingOrInvalidPayloadError(err)
	}
	output, err := a.check(ctx, activityCaller(ctx), payload)
	if err != nil {
		return result, err
	}
	result.Output = output
	return result, nil
}

// check fits the profile (actionauthor.FitFCAFProfile) in an FCAF session;
// a profile Save would refuse is the single problem.
func (a *CheckActionAuthorFCAFProfileActivity) check(
	ctx context.Context,
	caller authorCaller,
	payload CheckActionAuthorFCAFProfileInput,
) (CheckActionAuthorFCAFProfileOutput, error) {
	if _, _, _, err := a.fcafSession(ctx, &a.BaseActivity, a.app, caller); err != nil {
		return CheckActionAuthorFCAFProfileOutput{}, err
	}
	fitted, err := actionauthor.FitFCAFProfile(payload.Profile)
	if err != nil {
		return CheckActionAuthorFCAFProfileOutput{Problems: []string{
			strings.TrimPrefix(err.Error(), actionauthor.ErrInvalid.Error()+": "),
		}}, nil
	}
	return CheckActionAuthorFCAFProfileOutput{Profile: fitted, Problems: []string{}}, nil
}

// CheckActionAuthorFCAFEvidenceInput is a candidate's plan, the fixture its
// replay ran, the values captured when the fixture's parameter was generated
// and the names of the screenshots the replay stored.
type CheckActionAuthorFCAFEvidenceInput struct {
	Plan        actionauthor.Spec `json:"plan"`
	Fixture     string            `json:"fixture"`
	Captures    map[string]string `json:"captures"`
	Screenshots []string          `json:"screenshots"`
}

// CheckActionAuthorFCAFEvidenceOutput is the verdict of the fixture's FCAF
// tests on the replay: Status "no_tests" when the fixture runs none, else
// "failed" when a test failed, errored, was blocked or inconclusive and
// "passed" otherwise; Tests how many ran; and the replay's verdict
// (actionauthor.JudgeFCAFEvidence).
type CheckActionAuthorFCAFEvidenceOutput struct {
	Status string `json:"status"`
	Tests  int    `json:"tests"`
	actionauthor.FCAFEvidenceJudgement
}

// CheckActionAuthorFCAFEvidenceActivity runs the FCAF validators of a
// fixture on a candidate's replay: the protocol session the fixture's
// fetches read, the create-step fields captured when the parameter was
// generated and the screenshots the replay stored. The screenshot names and
// captures come from the agent: the verdict is an authoring aid, which the
// wallet's next FCAF pipeline judges again, not a security boundary.
type CheckActionAuthorFCAFEvidenceActivity struct {
	workflowengine.BaseActivity
	authorSessionLookup
	app core.App
	// transport sends the fetches.
	transport http.RoundTripper
}

// NewCheckActionAuthorFCAFEvidenceActivity binds the evidence check to the application.
func NewCheckActionAuthorFCAFEvidenceActivity(app core.App) *CheckActionAuthorFCAFEvidenceActivity {
	return &CheckActionAuthorFCAFEvidenceActivity{
		BaseActivity: workflowengine.BaseActivity{
			Name: CheckActionAuthorFCAFEvidenceActivityName,
		},
		authorSessionLookup: newAuthorSessionLookup(app),
		app:                 app,
		transport:           actionAuthorTransport(),
	}
}

// Name returns the registered Temporal activity name.
func (a *CheckActionAuthorFCAFEvidenceActivity) Name() string { return a.BaseActivity.Name }

// Execute checks the evidence for the activity's actual caller.
func (a *CheckActionAuthorFCAFEvidenceActivity) Execute(
	ctx context.Context,
	in workflowengine.ActivityInput,
) (workflowengine.ActivityResult, error) {
	var result workflowengine.ActivityResult
	payload, err := workflowengine.DecodePayload[CheckActionAuthorFCAFEvidenceInput](in.Payload)
	if err != nil {
		return result, a.NewMissingOrInvalidPayloadError(err)
	}
	output, err := a.check(ctx, activityCaller(ctx), payload)
	if err != nil {
		return result, err
	}
	result.Output = output
	return result, nil
}

func (a *CheckActionAuthorFCAFEvidenceActivity) check(
	ctx context.Context,
	caller authorCaller,
	payload CheckActionAuthorFCAFEvidenceInput,
) (CheckActionAuthorFCAFEvidenceOutput, error) {
	_, selection, scope, err := a.fcafSession(ctx, &a.BaseActivity, a.app, caller)
	if err != nil {
		return CheckActionAuthorFCAFEvidenceOutput{}, err
	}
	output, err := a.checkEvidence(ctx, selection, scope, payload)
	if err != nil {
		return CheckActionAuthorFCAFEvidenceOutput{}, actionAuthorError(&a.BaseActivity, err)
	}
	return output, nil
}

func (a *CheckActionAuthorFCAFEvidenceActivity) checkEvidence(
	ctx context.Context,
	selection actionauthor.Selection,
	scope *actionauthor.FCAFScope,
	payload CheckActionAuthorFCAFEvidenceInput,
) (CheckActionAuthorFCAFEvidenceOutput, error) {
	plan, err := SessionPlan(a.app, selection, payload.Plan, scope)
	if err != nil {
		return CheckActionAuthorFCAFEvidenceOutput{}, err
	}
	if plan.FCAFRole == "" {
		return CheckActionAuthorFCAFEvidenceOutput{}, fmt.Errorf(
			"%w: the plan has no fcaf_role", actionauthor.ErrInvalid,
		)
	}
	fixture, err := fcafEvidenceFixture(scope, plan.FCAFRole, payload.Fixture)
	if err != nil {
		return CheckActionAuthorFCAFEvidenceOutput{}, err
	}
	if err := checkEvidenceInput(fixture, payload); err != nil {
		return CheckActionAuthorFCAFEvidenceOutput{}, err
	}
	// fcafEvidenceFixture found the fixture, so the contract knows the role.
	role, _ := scope.Contract.Role(plan.FCAFRole)
	if len(fixture.TestIDs) == 0 {
		return CheckActionAuthorFCAFEvidenceOutput{
			Status:                fcafEvidenceNoTests,
			FCAFEvidenceJudgement: actionauthor.JudgeFCAFEvidence(role, nil),
		}, nil
	}
	dataCtx, err := a.evidenceContext(ctx, fixture, payload)
	if err != nil {
		return CheckActionAuthorFCAFEvidenceOutput{}, err
	}
	resolvedValue, err := pipelineinternal.ResolveExpressions(fixture.PipelineOutputs, dataCtx)
	if err != nil {
		return CheckActionAuthorFCAFEvidenceOutput{}, fmt.Errorf(
			"%w: resolve the evidence: %w", actionauthor.ErrInvalid, err,
		)
	}
	resolved, _ := resolvedValue.(map[string]any)
	cat, err := catalog.Load(filepath.Join(fcafTemplatesRoot(), filepath.FromSlash(scope.Suite)))
	if err != nil {
		return CheckActionAuthorFCAFEvidenceOutput{}, fmt.Errorf("load the FCAF catalog: %w", err)
	}
	fcafEngine, err := engine.New(nil)
	if err != nil {
		return CheckActionAuthorFCAFEvidenceOutput{}, fmt.Errorf("create the FCAF engine: %w", err)
	}
	report, err := fcafEngine.ExecuteCatalog(
		ctx,
		cat,
		fixture.TestIDs,
		scope.Suite,
		nil,
		evidence.Bundle{PipelineOutputs: resolved},
	)
	if err != nil {
		return CheckActionAuthorFCAFEvidenceOutput{}, fmt.Errorf("run the FCAF tests: %w", err)
	}
	report.PopulateDerivedViews()
	return evidenceOutput(report, role), nil
}

// fcafEvidenceFixture returns the fixture id of the role.
func fcafEvidenceFixture(
	scope *actionauthor.FCAFScope,
	role, id string,
) (walletroles.Fixture, error) {
	fixtures, err := scope.Contract.Fixtures(fcafTemplatesRoot(), scope.Suite, role)
	if err != nil {
		return walletroles.Fixture{}, err
	}
	ids := make([]string, 0, len(fixtures))
	for _, fixture := range fixtures {
		if fixture.ID == id {
			return fixture, nil
		}
		ids = append(ids, fixture.ID)
	}
	return walletroles.Fixture{}, fmt.Errorf(
		"%w: fixture %s is not one of %s", actionauthor.ErrInvalid, id, strings.Join(ids, ", "),
	)
}

// checkEvidenceInput checks the screenshot names and the captures the
// fixture's fetches and create-step fields need.
func checkEvidenceInput(
	fixture walletroles.Fixture,
	payload CheckActionAuthorFCAFEvidenceInput,
) error {
	if len(payload.Screenshots) > fcafEvidenceScreenshots {
		return fmt.Errorf(
			"%w: screenshots: at most %d names", actionauthor.ErrInvalid, fcafEvidenceScreenshots,
		)
	}
	for _, name := range payload.Screenshots {
		if !actionauthor.ValidScreenshotName(name) {
			return fmt.Errorf(
				"%w: screenshots: %q is not a screenshot name "+
					"(1-64 letters, digits, '-' or '_')",
				actionauthor.ErrInvalid, name,
			)
		}
	}
	for _, field := range fixture.CreateFields {
		if payload.Captures[field] == "" {
			return fmt.Errorf("%w: captures.%s is required", actionauthor.ErrInvalid, field)
		}
	}
	if len(fixture.Fetches) == 0 {
		return nil
	}
	_, err := fcafCapturedSessionID(payload.Captures)
	return err
}

// fcafCapturedSessionID returns the captured protocol session ID, which the
// fixture's fetch URLs need.
func fcafCapturedSessionID(captures map[string]string) (string, error) {
	sessionID := captures["session_id"]
	if sessionID == "" {
		return "", fmt.Errorf("%w: captures.session_id is required", actionauthor.ErrInvalid)
	}
	// The session ID goes into the fetch URLs' path as is.
	if !fcafSessionID.MatchString(sessionID) {
		return "", fmt.Errorf(
			"%w: captures.session_id must be 1-128 letters, digits, '-' or '_'",
			actionauthor.ErrInvalid,
		)
	}
	return sessionID, nil
}

// fetchFCAFSession GETs a fixture's fetch of the protocol session sessionID
// and returns the response output map; an error or a non-2xx answer wraps
// actionauthor.ErrInvalid.
func fetchFCAFSession(
	ctx context.Context,
	base *workflowengine.BaseActivity,
	transport http.RoundTripper,
	fetch walletroles.FixtureFetch,
	sessionID string,
) (map[string]any, error) {
	result, err := executeHTTPRequest(ctx, HTTPActivityPayload{
		Method:  http.MethodGet,
		URL:     strings.ReplaceAll(fetch.URL, "${session_id}", sessionID),
		Headers: map[string]string{"Accept": "application/json"},
	}, nil, base, sourceRedirectPolicy{next: transport}, actionAuthorStatusBodyLimit)
	if err != nil {
		return nil, fmt.Errorf("%w: fetch %s: %w", actionauthor.ErrInvalid, fetch.StepID, err)
	}
	response, _ := result.Output.(map[string]any)
	if status, _ := response["status"].(int); status < 200 || status > 299 {
		return nil, fmt.Errorf(
			"%w: fetch %s answered HTTP %v",
			actionauthor.ErrInvalid,
			fetch.StepID,
			response["status"],
		)
	}
	return response, nil
}

// evidenceContext is the data context the fixture's pipeline outputs resolve
// against: the outputs of its fetches of the protocol session, the fields of
// the create step's response body its tests read (as captured when the
// parameter was generated), and the mobile step's screenshot URLs, named as
// Credimi stores them.
func (a *CheckActionAuthorFCAFEvidenceActivity) evidenceContext(
	ctx context.Context,
	fixture walletroles.Fixture,
	payload CheckActionAuthorFCAFEvidenceInput,
) (map[string]any, error) {
	dataCtx := make(map[string]any, len(fixture.Fetches)+2)
	if len(fixture.CreateFields) > 0 {
		body := make(map[string]any, len(fixture.CreateFields))
		for _, field := range fixture.CreateFields {
			body[field] = payload.Captures[field]
		}
		dataCtx[fixture.CreateStepID] = map[string]any{"outputs": map[string]any{"body": body}}
	}
	for _, fetch := range fixture.Fetches {
		response, err := fetchFCAFSession(
			ctx, &a.BaseActivity, a.transport, fetch, payload.Captures["session_id"],
		)
		if err != nil {
			return nil, err
		}
		dataCtx[fetch.StepID] = map[string]any{"outputs": response}
	}
	urls := make([]any, 0, len(payload.Screenshots))
	for _, name := range payload.Screenshots {
		urls = append(urls, fcafEvidenceScreenshotURL+
			inflector.Snakecase(fixture.MobileStepID+"-"+name)+"_0000000000.png")
	}
	dataCtx[fixture.MobileStepID] = map[string]any{"outputs": map[string]any{
		"flow_output": map[string]any{"maestro_screenshot_urls": urls},
	}}
	return dataCtx, nil
}

// evidenceOutput is the verdict of report on a replay of role's action
// (actionauthor.JudgeFCAFEvidence). Its status is "failed" when a test is
// a finding or blocked (actionauthor.FCAFTestKind).
func evidenceOutput(
	report engine.Report,
	role walletroles.Role,
) CheckActionAuthorFCAFEvidenceOutput {
	output := CheckActionAuthorFCAFEvidenceOutput{Status: "passed", Tests: len(report.Tests)}
	tests := make([]actionauthor.FCAFEvidenceTest, 0, len(report.Tests))
	for _, test := range report.Tests {
		evidence := actionauthor.FCAFEvidenceTest{
			ID:      test.ID,
			Status:  test.Status,
			Message: test.Message,
		}
		for _, assertion := range test.Assertions {
			if assertion.Status == validators.StatusPass {
				continue
			}
			screenshot, _ := assertion.Details[validators.DetailScreenshot].(string)
			evidence.Problems = append(evidence.Problems, actionauthor.FCAFEvidenceProblem{
				Validator:  assertion.Validator,
				Status:     assertion.Status,
				Message:    assertion.Message,
				Screenshot: screenshot,
			})
		}
		switch actionauthor.FCAFTestKind(engine.ExecutionStatus(test.Status)) {
		case actionauthor.FCAFVerdictFinding, actionauthor.FCAFVerdictBlocked:
			output.Status = "failed"
		}
		tests = append(tests, evidence)
	}
	output.FCAFEvidenceJudgement = actionauthor.JudgeFCAFEvidence(role, tests)
	return output
}

// nonNil returns values, or an empty slice when it is nil.
func nonNil[T any](values []T) []T {
	if values == nil {
		return []T{}
	}
	return values
}
