// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package activities

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/forkbombeu/credimi/pkg/fcaf/engine"
	"github.com/forkbombeu/credimi/pkg/fcaf/validators"
	"github.com/forkbombeu/credimi/pkg/fcaf/walletroles"
	"github.com/forkbombeu/credimi/pkg/internal/actionauthor"
	"github.com/forkbombeu/credimi/pkg/internal/errorcodes"
	pipelineinternal "github.com/forkbombeu/credimi/pkg/internal/pipeline"
	"github.com/forkbombeu/credimi/pkg/workflowengine"
	"github.com/pocketbase/pocketbase/core"
	"github.com/stretchr/testify/require"
	"go.temporal.io/sdk/temporal"
)

// fcafSessionLookup fakes a running, Credimi-signed FCAF session of the
// relying-party suite on session's build.
func fcafSessionLookup(
	t *testing.T,
	app core.App,
	session actionauthor.BuildRequest,
) sessionLookup {
	t.Helper()
	lookup := unsignedSessionLookup(app)
	lookup.history = signedSessionHistory(t, app, map[string]any{
		"platform":                  session.Platform,
		"wallet_version_identifier": session.WalletVersionIdentifier,
		"actor_id":                  session.ActorID,
		"mode":                      actionauthor.SessionModeFCAF,
		"fcaf_suite":                actionauthor.FCAFRelyingPartySuite,
	})
	return lookup
}

// testFCAFScope is the repository contract's relying-party scope.
func testFCAFScope(t *testing.T) *actionauthor.FCAFScope {
	t.Helper()
	scope, err := FCAFScope(ActionAuthorSessionRef{
		Mode:      actionauthor.SessionModeFCAF,
		FCAFSuite: actionauthor.FCAFRelyingPartySuite,
	})
	require.NoError(t, err)
	require.NotNil(t, scope)
	return scope
}

// withStarts completes an FCAF plan with candidate prerequisites for the
// roles it starts from.
func withStarts(plan actionauthor.Spec, starts []string) actionauthor.Spec {
	plan.Prerequisites = nil
	for i := range starts {
		plan.Prerequisites = append(plan.Prerequisites, actionauthor.PrerequisiteSpec{
			Candidate: "a" + string(rune('1'+i)),
		})
	}
	return plan
}

// hostRewrite sends every request to host through next.
type hostRewrite struct {
	host string
	next http.RoundTripper
}

func (r hostRewrite) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.URL.Host = r.host
	req.Host = r.host
	return r.next.RoundTrip(req)
}

func TestFCAFScope(t *testing.T) {
	scope, err := FCAFScope(ActionAuthorSessionRef{})
	require.NoError(t, err)
	require.Nil(t, scope)

	scope = testFCAFScope(t)
	require.Equal(t, actionauthor.FCAFRelyingPartySuite, scope.Suite)
	require.NotEmpty(t, scope.Contract.Roles)
}

func TestActionAuthorFCAFActivitiesRefuseChatSessions(t *testing.T) {
	setFCAFTestEnv(t)
	app, session, _ := authorSaveFixture(t)
	caller := authorTestCaller()
	// A faked session history is read once: each activity gets its own.
	lookup := func() authorSessionLookup { return buildSessionLookup(t, app, session).lookup() }

	list := NewListActionAuthorFCAFRolesActivity(app)
	list.authorSessionLookup = lookup()
	describe := NewDescribeActionAuthorFCAFRoleActivity(app)
	describe.authorSessionLookup = lookup()
	check := NewCheckActionAuthorFCAFEvidenceActivity(app)
	check.authorSessionLookup = lookup()
	profile := NewCheckActionAuthorFCAFProfileActivity(app)
	profile.authorSessionLookup = lookup()

	for name, run := range map[string]func() error{
		"list": func() error {
			_, err := list.list(t.Context(), caller)
			return err
		},
		"describe": func() error {
			_, err := describe.describe(t.Context(), caller, DescribeActionAuthorFCAFRoleInput{
				Role: "fcaf-reset-and-onboard",
			})
			return err
		},
		"evidence": func() error {
			_, err := check.check(t.Context(), caller, CheckActionAuthorFCAFEvidenceInput{})
			return err
		},
		"profile": func() error {
			_, err := profile.check(t.Context(), caller, CheckActionAuthorFCAFProfileInput{})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			err := run()
			requireActivityError(t, err, errorcodes.RecordNotAccessible, true)
			require.ErrorContains(t, err, "this session does not author FCAF actions")
		})
	}
}

func TestActionAuthorFCAFActivitiesRejectCallersOutsideASession(t *testing.T) {
	for name, a := range map[string]workflowengine.ExecutableActivity{
		"list":     NewListActionAuthorFCAFRolesActivity(nil),
		"describe": NewDescribeActionAuthorFCAFRoleActivity(nil),
		"evidence": NewCheckActionAuthorFCAFEvidenceActivity(nil),
		"profile":  NewCheckActionAuthorFCAFProfileActivity(nil),
	} {
		// The test environment's caller is a workflow of another type.
		_, err := executeActivity(t, a, map[string]any{})
		requireActivityError(t, err, errorcodes.RecordNotAccessible, true)
		require.ErrorContains(t, err, "caller is not an action author session agent", name)

		_, err = executeActivity(t, a, "not a request")
		requireActivityError(t, err, errorcodes.MissingOrInvalidPayload, false)
	}
}

func TestListActionAuthorFCAFRoles(t *testing.T) {
	setFCAFTestEnv(t)
	app, session, _ := authorSaveFixture(t)
	a := NewListActionAuthorFCAFRolesActivity(app)
	a.authorSessionLookup = fcafSessionLookup(t, app, session).lookup()

	output, err := a.list(t.Context(), authorTestCaller())
	require.NoError(t, err)
	scope := testFCAFScope(t)
	require.Equal(t, actionauthor.FCAFRelyingPartySuite, output.Suite)
	require.Equal(t, scope.Contract.Rules, output.Rules)
	require.Nil(t, output.Profile)
	require.Equal(t, walletroles.CredentialIssuerKeyAttestation, output.CredentialIssuer)
	require.Equal(t, []string{}, output.Warnings)
	require.Equal(t, map[string]string{}, output.WrittenActions)
	require.NotEmpty(t, output.Roles)
	require.Equal(t, scope.Contract.Injected(walletroles.InjectedReset).Name, output.Roles[0].Role)
	require.Equal(
		t,
		scope.Contract.Injected(walletroles.InjectedIssuance).Name,
		output.Roles[1].Role,
	)
	for _, role := range output.Roles {
		require.Equal(t, actionauthor.FCAFMissing, role.Status, role.Role)
	}

	// A profile whose PID issuer is jwt-proof misses FCAF's key attestation.
	reset := scope.Contract.Injected(walletroles.InjectedReset).Name
	action := seedAuthorAction(t, app, session, reset, "appId: eu.wallet")
	for issuer, warnings := range map[string][]string{
		walletroles.CredentialIssuerJWTProof:       {actionauthor.FCAFKeyAttestationFinding},
		walletroles.CredentialIssuerKeyAttestation: {},
	} {
		profile := map[string]any{"pin": "123456", "credential_issuer": issuer}
		recordProvenance(t, app, action, actionauthor.Provenance{
			FCAFRole:    reset,
			FCAFProfile: profile,
		})
		a.authorSessionLookup = fcafSessionLookup(t, app, session).lookup()
		output, err = a.list(t.Context(), authorTestCaller())
		require.NoError(t, err, issuer)
		require.Equal(t, profile, output.Profile, issuer)
		require.Equal(t, warnings, output.Warnings, issuer)
		require.Equal(t, issuer, output.CredentialIssuer, issuer)
		require.Equal(
			t,
			actionauthor.FCAFWrittenActions(output.Roles),
			output.WrittenActions,
			issuer,
		)
		// The reset's action is written: the agent's plans start from it.
		resetEntry := output.Roles[0]
		require.NotEqual(t, actionauthor.FCAFMissing, resetEntry.Status, issuer)
		require.NotEmpty(t, resetEntry.Action, issuer)
		require.Equal(t, resetEntry.Action, output.WrittenActions[reset], issuer)
	}

	// A profile stored under the former pid_issuer key is not the wallet's profile.
	recordProvenance(t, app, action, actionauthor.Provenance{
		FCAFRole:    reset,
		FCAFProfile: map[string]any{"pid_issuer": walletroles.CredentialIssuerJWTProof},
	})
	a.authorSessionLookup = fcafSessionLookup(t, app, session).lookup()
	output, err = a.list(t.Context(), authorTestCaller())
	require.NoError(t, err)
	require.Nil(t, output.Profile)
	require.Equal(t, []string{}, output.Warnings)
	require.Equal(t, walletroles.CredentialIssuerKeyAttestation, output.CredentialIssuer)
}

func TestCheckActionAuthorFCAFProfile(t *testing.T) {
	setFCAFTestEnv(t)
	app, session, _ := authorSaveFixture(t)
	check := func(profile map[string]any) CheckActionAuthorFCAFProfileOutput {
		a := NewCheckActionAuthorFCAFProfileActivity(app)
		a.authorSessionLookup = fcafSessionLookup(t, app, session).lookup()
		output, err := a.check(t.Context(), authorTestCaller(), CheckActionAuthorFCAFProfileInput{
			Profile: profile,
		})
		require.NoError(t, err)
		return output
	}

	// The oldest of 21 notes is dropped, as Save takes at most 20.
	notes := make([]any, 21)
	for i := range notes {
		notes[i] = fmt.Sprintf("note %d", i)
	}
	fitted := check(map[string]any{"pin": "135792", "notes": notes})
	require.Equal(t, []string{}, fitted.Problems)
	require.Equal(t, map[string]any{"pin": "135792", "notes": notes[1:]}, fitted.Profile)
	encoded, err := json.Marshal(fitted)
	require.NoError(t, err)
	require.Contains(t, string(encoded), `"problems":[]`)

	refused := check(map[string]any{"pin": "12"})
	require.Nil(t, refused.Profile)
	require.Equal(t, []string{
		"fcaf_profile: must be {pin: 4-8 digits, notes: at most 20 notes of up to 300 characters, " +
			"credential_issuer: key-attestation or jwt-proof, request_scheme: openid4vp://}",
	}, refused.Problems)
}

func TestDescribeActionAuthorFCAFRole(t *testing.T) {
	setFCAFTestEnv(t)
	serveTestCaptureTwins(t)
	app, session, _ := authorSaveFixture(t)
	caller := authorTestCaller()
	describe := func(role string) (DescribeActionAuthorFCAFRoleOutput, error) {
		a := NewDescribeActionAuthorFCAFRoleActivity(app)
		a.authorSessionLookup = fcafSessionLookup(t, app, session).lookup()
		return a.describe(t.Context(), caller, DescribeActionAuthorFCAFRoleInput{Role: role})
	}

	rejected, err := describe("fcaf-expect-request-rejected")
	require.NoError(t, err)
	require.Equal(t, "fcaf-expect-request-rejected", rejected.Role.Name)
	require.NotEmpty(t, rejected.Role.ReferenceCode)
	require.Equal(t, rejected.Role.SHA256(), rejected.RoleSHA256)
	require.Equal(t, []string{"fcaf-reset-and-onboard", "fcaf-issue-pid"}, rejected.StartsFrom)
	require.Nil(t, rejected.Plan)
	require.Equal(t, "com.android.chrome", rejected.BrowserAppID)
	// One authoring fixture: the role pins none.
	require.Len(t, rejected.Fixtures, 1)
	all, err := testFCAFScope(t).Contract.Fixtures(
		fcafTemplatesRoot(), actionauthor.FCAFRelyingPartySuite, "fcaf-expect-request-rejected",
	)
	require.NoError(t, err)
	authoring, ok := walletroles.AuthoringFixture(all, "")
	require.True(t, ok)
	require.Equal(t, authoring.ID, rejected.Fixtures[0].ID)
	require.Equal(t, authoring.Class, rejected.Fixtures[0].Class)
	require.True(t, rejected.Fixtures[0].Required)
	first := rejected.Fixtures[0]
	require.NotEmpty(t, first.TestIDs)
	require.Equal(t, "fcaf-expect-request-rejected", first.Plan.FCAFRole)
	require.Len(t, first.Plan.Parameters, 1)
	source := first.Plan.Parameters[0].Source
	require.Equal(t, actionauthor.SourceHTTP, source.Kind)
	require.Equal(t, http.MethodPost, source.Request.Method)
	require.Equal(
		t,
		"https://test-issuer-verifier.credimi.io/openid4vp/sessions",
		source.Request.URL,
	)
	require.Equal(t, map[string]string{"session_id": "session_id"}, source.Captures)
	require.Equal(t, actionauthor.SourceSpec{
		Kind: actionauthor.SourceHTTP,
		Request: httpSourceRequest(
			walletroles.PIDIssuance("mdoc"),
		),
		ValuePath: "deeplink",
	}, rejected.PIDIssuance[walletroles.CredentialIssuerKeyAttestation]["mdoc"])
	require.ElementsMatch(
		t,
		walletroles.CredentialIssuers,
		slices.Collect(maps.Keys(rejected.PIDIssuance)),
	)
	for _, formats := range rejected.PIDIssuance {
		require.ElementsMatch(t, []string{"sd-jwt", "mdoc"}, slices.Collect(maps.Keys(formats)))
	}
	jwtProof := rejected.PIDIssuance[walletroles.CredentialIssuerJWTProof]["sd-jwt"]
	require.Equal(t, http.MethodPost, jwtProof.Request.Method)
	require.Equal(t, map[string]any{
		"issuer_configuration_id":     "eu-pid-jwt-proof-only",
		"credential_configuration_id": "urn:eu.europa.ec.eudi:pid:1.sd-jwt.jwt-proof",
	}, jwtProof.Request.Body)

	reset, err := describe("fcaf-reset-and-onboard")
	require.NoError(t, err)
	require.NotNil(t, reset.Plan)
	require.Equal(t, "fcaf-reset-and-onboard", reset.Plan.FCAFRole)
	require.Empty(t, reset.Fixtures)
	require.NotNil(t, reset.Fixtures)
	require.Empty(t, reset.StartsFrom)
	require.NotNil(t, reset.StartsFrom)

	pid, err := describe("fcaf-issue-pid")
	require.NoError(t, err)
	ids := make([]string, 0, len(pid.Fixtures))
	issuers := make([]string, 0, len(pid.Fixtures))
	for _, fixture := range pid.Fixtures {
		ids = append(ids, fixture.ID)
		issuers = append(issuers, fixture.PIDIssuer)
	}
	require.Equal(
		t,
		[]string{"pid-sd-jwt", "pid-mdoc", "pid-jwt-proof-sd-jwt", "pid-jwt-proof-mdoc"},
		ids,
	)
	require.Equal(t, []string{
		walletroles.CredentialIssuerKeyAttestation,
		walletroles.CredentialIssuerKeyAttestation,
		walletroles.CredentialIssuerJWTProof,
		walletroles.CredentialIssuerJWTProof,
	}, issuers)
	for _, fixture := range rejected.Fixtures {
		require.Empty(t, fixture.PIDIssuer, fixture.ID)
	}
	// The PID issuance's fixtures are alternative PID issuers: none is required.
	for _, fixture := range pid.Fixtures {
		require.False(t, fixture.Required, fixture.ID)
	}

	for name, tc := range map[string]struct {
		role string
		want string
	}{
		"unknown role":      {role: "fcaf-unknown", want: "fcaf_role: fcaf-unknown is not an FCAF role"},
		"outside the suite": {role: "fcaf-observe-wallet", want: "is not part of the wallet_solution/relying_party suite"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := describe(tc.role)
			requireActivityError(t, err, errorcodes.MissingOrInvalidPayload, true)
			require.ErrorContains(t, err, tc.want)
		})
	}
}

// Every plan Describe builds for a relying-party role, completed with
// candidates for the roles it starts from, passes the contract check.
func TestDescribeFCAFRolePlansPassTheContract(t *testing.T) {
	serveTestCaptureTwins(t)
	scope := testFCAFScope(t)
	for _, role := range scope.Contract.Roles {
		if !slices.Contains(role.Suites, scope.Suite) {
			continue
		}
		for _, issuer := range walletroles.CredentialIssuers {
			t.Run(role.Name+"/"+issuer, func(t *testing.T) {
				described, err := describeFCAFRole(t.Context(), scope, role.Name, issuer)
				require.NoError(t, err)
				plans := []actionauthor.Spec{}
				if described.Plan != nil {
					plans = append(plans, *described.Plan)
				}
				for _, fixture := range described.Fixtures {
					plans = append(plans, fixture.Plan)
				}
				require.NotEmpty(t, plans)
				for _, plan := range plans {
					plan = withStarts(plan, described.StartsFrom)
					require.NoError(t, plan.Normalize())
					_, err := actionauthor.CheckFCAFPlan(scope, &plan)
					require.NoError(t, err)
				}
			})
		}
	}
}

// A presentation of both PID formats starts from the injected PID of one
// format and gets the other in its fixture's setup.
func TestDescribeFCAFRoleFixtureSetup(t *testing.T) {
	serveTestCaptureTwins(t)
	scope := testFCAFScope(t)
	described, err := describeFCAFRole(t.Context(), scope, "fcaf-present-all-credentials", "")
	require.NoError(t, err)
	require.NotEmpty(t, described.Fixtures)
	issuance := scope.Contract.Injected(walletroles.InjectedIssuance).Name
	encoded, err := json.Marshal(described.Fixtures[0].Setup)
	require.NoError(t, err)
	require.JSONEq(t, `[{"role":"`+issuance+`","pid_format":"sd-jwt"}]`, string(encoded))
	for _, fixture := range described.Fixtures {
		require.NotNil(t, fixture.Setup, fixture.ID)
	}
	// A standalone fixture's setup reproduces its start state.
	require.True(t, described.Fixtures[0].Standalone)
	require.True(t, described.Fixtures[0].Complete)
	encoded, err = json.Marshal(described.Fixtures[0])
	require.NoError(t, err)
	require.Contains(t, string(encoded), `"complete":true`)
}

// A fixture fed by a stored credential is described with a credential_offer
// plan, and so is the setup entry of a later step; under jwt-proof both name
// the published jwt-proof twin record. A fix session describes a failed one
// and accepts its replay.
func TestDescribeFCAFRoleStoredCredentialOffers(t *testing.T) {
	serveTestCaptureTwins(t)
	const (
		getCredential = "getcredential-generic-credential-without-authentication"
		haip          = "fcaf-engagement-haip-vp"
		offerFixture  = "fcaf-wallet-solution-relying-party-engagement-haip-vp#obtain-pid-sdjwt"
		presentation  = "fcaf-wallet-solution-relying-party-engagement-haip-vp#invoke-wallet-with-haip-vp"
		record        = "fcaf-1/misc-issuer-integration-demo/capture-issuer-pid-dc-sd-jwt"
	)
	scope := *testFCAFScope(t)
	scope.Fix = map[string][]string{getCredential: {offerFixture}, haip: {presentation}}
	find := func(described DescribeActionAuthorFCAFRoleOutput, id string) FCAFFixtureOption {
		t.Helper()
		index := slices.IndexFunc(described.Fixtures, func(f FCAFFixtureOption) bool {
			return f.ID == id
		})
		require.GreaterOrEqual(t, index, 0, id)
		return described.Fixtures[index]
	}

	tests := []struct {
		name       string
		issuer     string
		credential string
	}{
		{name: "key-attestation", credential: record},
		{
			name:       "jwt-proof",
			issuer:     walletroles.CredentialIssuerJWTProof,
			credential: walletroles.JWTProofRecordPath(record),
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			described, err := describeFCAFRole(t.Context(), &scope, getCredential, tc.issuer)
			require.NoError(t, err)
			fixture := find(described, offerFixture)
			require.True(t, fixture.Fix)
			require.Equal(
				t,
				"credential offer, dc+sd-jwt, openid-credential-offer://",
				fixture.Class,
			)
			require.Len(t, fixture.Plan.Parameters, 1)
			require.Equal(t, "deeplink", fixture.Plan.Parameters[0].Name)
			require.Equal(t, actionauthor.SourceSpec{
				Kind:       actionauthor.SourceCredentialOffer,
				Identifier: tc.credential,
			}, fixture.Plan.Parameters[0].Source)
			encoded, err := json.Marshal(fixture)
			require.NoError(t, err)
			require.Contains(t, string(encoded), `"offer":{"credential_id":"`+tc.credential+`"}`)
			plan := withStarts(fixture.Plan, described.StartsFrom)
			require.NoError(t, plan.Normalize())
			_, err = actionauthor.CheckFCAFPlan(&scope, &plan)
			require.NoError(t, err)

			described, err = describeFCAFRole(t.Context(), &scope, haip, tc.issuer)
			require.NoError(t, err)
			later := find(described, presentation)
			require.True(t, later.Complete)
			encoded, err = json.Marshal(later.Setup)
			require.NoError(t, err)
			require.JSONEq(t, `[{"role":"`+getCredential+`","pid_format":"",`+
				`"offer":{"credential_id":"`+tc.credential+`"}}]`, string(encoded))
		})
	}

	require.NoError(t, actionauthor.CheckFCAFReplays(&scope, []actionauthor.FCAFReplay{{
		Fixture: offerFixture,
		Class:   "credential offer, dc+sd-jwt, openid-credential-offer://",
		Status:  actionauthor.FCAFReplayPassed,
	}}, getCredential))
}

func TestCheckActionAuthorFCAFEvidence(t *testing.T) {
	setFCAFTestEnv(t)
	serveTestCaptureTwins(t)
	app, session, _ := authorSaveFixture(t)
	scope := testFCAFScope(t)
	described, err := describeFCAFRole(t.Context(), scope, "fcaf-expect-request-rejected", "")
	require.NoError(t, err)
	fixture := described.Fixtures[0]
	plan := withStarts(fixture.Plan, described.StartsFrom)

	var fetched atomic.Value
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fetched.Store(r.Method + " " + r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/missing") {
			w.WriteHeader(http.StatusNotFound)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"session_id": "s1", "status": "created"})
	}))
	t.Cleanup(server.Close)
	serverURL, err := url.Parse(server.URL)
	require.NoError(t, err)

	check := func(payload CheckActionAuthorFCAFEvidenceInput) (CheckActionAuthorFCAFEvidenceOutput, error) {
		a := NewCheckActionAuthorFCAFEvidenceActivity(app)
		a.authorSessionLookup = fcafSessionLookup(t, app, session).lookup()
		a.transport = hostRewrite{host: serverURL.Host, next: server.Client().Transport}
		return a.check(t.Context(), authorTestCaller(), payload)
	}
	valid := CheckActionAuthorFCAFEvidenceInput{
		Plan:        plan,
		Fixture:     fixture.ID,
		Captures:    map[string]string{"session_id": "s1"},
		Screenshots: []string{"request-refused"},
	}

	refused, err := check(valid)
	require.NoError(t, err)
	// The fixture's fetches read back the captured session.
	require.Contains(t, fetched.Load(), "GET /openid4vp/sessions/s1")
	require.Positive(t, refused.Tests)
	require.Contains(t, []string{"passed", "failed"}, refused.Status)
	require.NotEqual(t, actionauthor.FCAFStepBroken, refused.Verdict)
	require.Empty(t, refused.Defects)

	// A strict role's missing screenshot is the action's defect.
	other := valid
	other.Screenshots = []string{"other"}
	wrong, err := check(other)
	require.NoError(t, err)
	require.Equal(t, "failed", wrong.Status)
	require.Equal(t, actionauthor.FCAFStepBroken, wrong.Verdict)
	require.NotEmpty(t, wrong.Defects)

	chatPlan := actionauthor.Spec{Slot: "onboarding"}
	for name, tc := range map[string]struct {
		mutate func(*CheckActionAuthorFCAFEvidenceInput)
		want   string
	}{
		"unknown fixture": {
			mutate: func(in *CheckActionAuthorFCAFEvidenceInput) { in.Fixture = "missing#step" },
			want:   "fixture missing#step is not one of ",
		},
		"missing session id": {
			mutate: func(in *CheckActionAuthorFCAFEvidenceInput) { in.Captures = nil },
			want:   "captures.session_id is required",
		},
		"session id outside its shape": {
			mutate: func(in *CheckActionAuthorFCAFEvidenceInput) {
				in.Captures = map[string]string{"session_id": "../x"}
			},
			want: "captures.session_id must be 1-128 letters, digits, '-' or '_'",
		},
		"fetch of a missing session": {
			mutate: func(in *CheckActionAuthorFCAFEvidenceInput) {
				in.Captures = map[string]string{"session_id": "missing"}
			},
			want: "answered HTTP 404",
		},
		"bad screenshot name": {
			mutate: func(in *CheckActionAuthorFCAFEvidenceInput) { in.Screenshots = []string{"a b"} },
			want:   `screenshots: "a b" is not a screenshot name`,
		},
		"too many screenshots": {
			mutate: func(in *CheckActionAuthorFCAFEvidenceInput) {
				in.Screenshots = make([]string, fcafEvidenceScreenshots+1)
			},
			want: "screenshots: at most 64 names",
		},
		"plan without a role": {
			mutate: func(in *CheckActionAuthorFCAFEvidenceInput) { in.Plan = chatPlan },
			want:   "the plan has no fcaf_role",
		},
		"plan against the contract": {
			mutate: func(in *CheckActionAuthorFCAFEvidenceInput) {
				in.Plan.Prerequisites = in.Plan.Prerequisites[:1]
			},
			want: "fcaf_role: fcaf-expect-request-rejected starts from",
		},
	} {
		t.Run(name, func(t *testing.T) {
			payload := valid
			tc.mutate(&payload)
			_, err := check(payload)
			requireActivityError(t, err, errorcodes.MissingOrInvalidPayload, true)
			require.ErrorContains(t, err, tc.want)
		})
	}
}

// TestEvidenceOutputJudgesTheReplay pins that the evidence check judges
// the report's assertions that did not pass with JudgeFCAFEvidence.
func TestEvidenceOutputJudgesTheReplay(t *testing.T) {
	output := evidenceOutput(engine.Report{Tests: []engine.TestResult{
		{
			ID:     "T1",
			Status: validators.StatusFail,
			Assertions: []engine.AssertionResult{
				{ID: "pass", Status: validators.StatusPass},
				{
					ID:        "shot",
					Validator: "evidence.screenshot_named",
					Status:    validators.StatusFail,
					Message:   "no screenshot request-refused",
					Details:   map[string]any{validators.DetailScreenshot: "request-refused"},
				},
			},
		},
		{
			ID:     "T2",
			Status: validators.StatusBlocked,
			Assertions: []engine.AssertionResult{{
				ID: "missing", Status: validators.StatusBlocked,
				Details: map[string]any{engine.DetailBlocked: engine.BlockedMissingEvidence},
			}},
		},
	}}, walletroles.Role{Outcome: walletroles.OutcomeRejection})
	require.Equal(t, "failed", output.Status)
	require.Equal(t, 2, output.Tests)
	require.Equal(t, actionauthor.FCAFStepBroken, output.Verdict)
	require.Equal(t, []string{"T1: no screenshot request-refused"}, output.Defects)
	require.Equal(t, []string{"T2"}, output.Blocked)
	require.Empty(t, output.Findings)
}

// A test reading a field of the response that created the request (test 064
// reads the configured redirect_uri) belongs to the role: Describe captures
// the field, and the evidence check needs and resolves it.
func TestCheckActionAuthorFCAFEvidenceReadsTheCreateStepFields(t *testing.T) {
	setFCAFTestEnv(t)
	serveTestCaptureTwins(t)
	app, session, _ := authorSaveFixture(t)
	scope := testFCAFScope(t)
	const role = "fcaf-exercise-http-error-redirect-response"
	described, err := describeFCAFRole(t.Context(), scope, role, "")
	require.NoError(t, err)
	require.NotEmpty(t, described.Fixtures)
	fixture := described.Fixtures[0]
	require.Contains(t, fixture.TestIDs, "WS_RP_IA_MainInteraction__064")
	require.Equal(t, map[string]string{
		"session_id":   "session_id",
		"redirect_uri": "redirect_uri",
	}, fixture.Plan.Parameters[0].Source.Captures)

	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"session_id": "s1", "status": "created"})
	}))
	t.Cleanup(server.Close)
	serverURL, err := url.Parse(server.URL)
	require.NoError(t, err)
	check := func(captures map[string]string) (CheckActionAuthorFCAFEvidenceOutput, error) {
		a := NewCheckActionAuthorFCAFEvidenceActivity(app)
		a.authorSessionLookup = fcafSessionLookup(t, app, session).lookup()
		a.transport = hostRewrite{host: serverURL.Host, next: server.Client().Transport}
		return a.check(t.Context(), authorTestCaller(), CheckActionAuthorFCAFEvidenceInput{
			Plan:        withStarts(fixture.Plan, described.StartsFrom),
			Fixture:     fixture.ID,
			Captures:    captures,
			Screenshots: []string{"fcaf-supportive-redirect-uri-opened"},
		})
	}

	const redirect = "https://verifier.example/openid4vp/redirect"
	output, err := check(map[string]string{"session_id": "s1", "redirect_uri": redirect})
	require.NoError(t, err)
	require.Equal(t, len(fixture.TestIDs), output.Tests)

	// The engine gets the captured redirect_uri as test 064's callback evidence.
	contractFixture, err := fcafEvidenceFixture(scope, role, fixture.ID)
	require.NoError(t, err)
	a := NewCheckActionAuthorFCAFEvidenceActivity(app)
	a.transport = hostRewrite{host: serverURL.Host, next: server.Client().Transport}
	dataCtx, err := a.evidenceContext(
		t.Context(),
		contractFixture,
		CheckActionAuthorFCAFEvidenceInput{
			Captures: map[string]string{"session_id": "s1", "redirect_uri": redirect},
		},
	)
	require.NoError(t, err)
	resolved, err := pipelineinternal.ResolveExpressions(contractFixture.PipelineOutputs, dataCtx)
	require.NoError(t, err)
	outputs, _ := resolved.(map[string]any)
	source, _ := outputs["pipeline.protocol.verifier-response-controls"].(map[string]any)
	values, _ := source["output"].(map[string]any)
	callback, _ := values["http_error_redirect_callback"].(map[string]any)
	require.Equal(t, redirect, callback["configured_redirect_uri"])

	_, err = check(map[string]string{"session_id": "s1"})
	requireActivityError(t, err, errorcodes.MissingOrInvalidPayload, true)
	require.ErrorContains(t, err, "captures.redirect_uri is required")
}

// fcafResetSave is an unapproved save request of the injected reset role's
// reference action for the session's build.
func fcafResetSave(
	t *testing.T,
	app core.App,
	session actionauthor.BuildRequest,
	namespace string,
) actionauthor.SaveRequest {
	t.Helper()
	build, err := actionauthor.Resolve(app, namespace, session)
	require.NoError(t, err)
	scope := testFCAFScope(t)
	role := scope.Contract.Injected(walletroles.InjectedReset)
	code := strings.ReplaceAll(
		role.ReferenceCode,
		scope.Contract.Reference.AppIDs[walletroles.AppWallet],
		"eu.wallet",
	)
	return actionauthor.SaveRequest{
		Name:            role.Name,
		Code:            code,
		CandidateSHA256: actionauthor.CodeSHA256(code),
		InstallerSHA256: build.InstallerSHA256,
		PackageID:       "eu.wallet",
		Spec: actionauthor.Spec{
			Slot:     "onboarding",
			Outcome:  actionauthor.OutcomeSuccess,
			FCAFRole: role.Name,
		},
		BatchKey: "a1",
		FCAFResult: &actionauthor.FCAFResult{
			Status: actionauthor.FCAFResultPassed,
			Note:   "reset done",
		},
	}
}

// An FCAF session saves its roles' actions without a review's approval and
// records no approver; it refuses other actions and a published replacement.
func TestFCAFSessionSavesWithoutApproval(t *testing.T) {
	setFCAFTestEnv(t)
	caller := authorTestCaller()
	save := func(
		app core.App,
		session actionauthor.BuildRequest,
		payload actionauthor.SaveRequest,
	) (actionauthor.Receipt, error) {
		return fcafSessionLookup(t, app, session).activity(t, app).
			save(t.Context(), caller, payload)
	}
	const oldCode = "appId: eu.wallet\n---\n- launchApp\n"

	t.Run("created without an approver", func(t *testing.T) {
		app, session, namespace := authorSaveFixture(t)
		payload := fcafResetSave(t, app, session, namespace)
		payload.FCAFProfile = map[string]any{"pin": "123456"}
		payload.FCAFResult = &actionauthor.FCAFResult{
			Status: actionauthor.FCAFResultUnsupported,
			Note:   "no Deny button",
		}

		invalid := payload
		invalid.FCAFResult = &actionauthor.FCAFResult{Status: "great"}
		_, err := save(app, session, invalid)
		require.ErrorContains(t, err, "fcaf_result: status must be passed, unsupported or finding")

		receipt, err := save(app, session, payload)
		require.NoError(t, err)
		require.True(t, receipt.Created)
		record, err := app.FindRecordById("wallet_actions", receipt.RecordID)
		require.NoError(t, err)
		var stored actionauthor.Provenance
		require.NoError(
			t,
			json.Unmarshal([]byte(record.GetString("authoring_provenance")), &stored),
		)
		require.Equal(t, payload.FCAFProfile, stored.FCAFProfile)
		require.Equal(t, payload.FCAFResult, stored.FCAFResult)
		require.Empty(t, stored.ApproverID)
		require.Empty(t, stored.ApprovedAt)
	})

	t.Run("only the actions of its roles", func(t *testing.T) {
		app, session, namespace := authorSaveFixture(t)
		payload := fcafResetSave(t, app, session, namespace)
		payload.Name = "Install helper"
		payload.Spec.FCAFRole = ""
		payload.FCAFResult = nil
		target := seedAuthorAction(t, app, session, "Onboard", oldCode)
		replacing := payload
		replacing.Spec.Replaces = &actionauthor.ReplaceSpec{Action: target}

		for _, request := range []actionauthor.SaveRequest{payload, replacing} {
			_, err := save(app, session, request)
			requireActivityError(t, err, errorcodes.RecordNotAccessible, true)
			require.ErrorContains(t, err, "an FCAF session saves only the actions of its roles")
		}
		_, err := app.FindFirstRecordByData("wallet_actions", "name", payload.Name)
		require.ErrorIs(t, err, sql.ErrNoRows)
		record, err := app.FindFirstRecordByData("wallet_actions", "name", "Onboard")
		require.NoError(t, err)
		require.Equal(t, oldCode, record.GetString("code"))
	})

	t.Run("replaces an unpublished action in place", func(t *testing.T) {
		app, session, namespace := authorSaveFixture(t)
		payload := fcafResetSave(t, app, session, namespace)
		target := seedAuthorAction(t, app, session, payload.Name, oldCode)
		recordProvenance(t, app, target, actionauthor.Provenance{Slot: "onboarding"})
		seeded, err := app.FindFirstRecordByData("wallet_actions", "name", payload.Name)
		require.NoError(t, err)
		seeded.Set("tags", "mine, fcaf")
		require.NoError(t, app.Save(seeded))
		payload.Spec.Replaces = &actionauthor.ReplaceSpec{Action: target}

		receipt, err := save(app, session, payload)
		require.NoError(t, err)
		require.True(t, receipt.Replaced)
		require.Equal(t, seeded.Id, receipt.RecordID)
		require.Equal(t, actionauthor.CodeSHA256(oldCode), receipt.Provenance.ReplacedCodeSHA256)
		require.Empty(t, receipt.Provenance.ApproverID)
		record, err := app.FindRecordById("wallet_actions", seeded.Id)
		require.NoError(t, err)
		require.Equal(t, payload.Code, record.GetString("code"))
		require.Equal(t, "mine, fcaf, ws_rp, ws_ap", record.GetString("tags"))
	})

	t.Run("refuses to replace a published action", func(t *testing.T) {
		app, session, namespace := authorSaveFixture(t)
		payload := fcafResetSave(t, app, session, namespace)
		target := seedAuthorAction(t, app, session, payload.Name, oldCode)
		seeded, err := app.FindFirstRecordByData("wallet_actions", "name", payload.Name)
		require.NoError(t, err)
		seeded.Set("published", true)
		require.NoError(t, app.Save(seeded))
		payload.Spec.Replaces = &actionauthor.ReplaceSpec{Action: target}

		_, err = save(app, session, payload)
		requireActivityError(t, err, errorcodes.RecordNotAccessible, true)
		require.ErrorContains(t, err, "unpublish it first")
		record, err := app.FindRecordById("wallet_actions", seeded.Id)
		require.NoError(t, err)
		require.Equal(t, oldCode, record.GetString("code"))
		require.Equal(
			t,
			seeded.GetDateTime("updated").String(),
			record.GetDateTime("updated").String(),
		)
	})
}

func TestFCAFEvidenceStatusIgnoresNotApplicableAndSkippedTests(t *testing.T) {
	report := func(statuses ...validators.Status) engine.Report {
		r := engine.Report{Status: "failed"}
		for i, status := range statuses {
			r.Tests = append(r.Tests, engine.TestResult{ID: string(rune('a' + i)), Status: status})
		}
		return r
	}
	// The pipeline report says failed whenever a test did not pass; a not
	// applicable or skipped test is not a wallet finding.
	require.Equal(t, "passed", evidenceOutput(report(
		validators.StatusPass, validators.StatusNotApplicable, validators.StatusSkipped,
	), walletroles.Role{}).Status)
	for _, status := range []validators.Status{
		validators.StatusFail, validators.StatusBlocked, validators.StatusError,
		validators.StatusInconclusive,
	} {
		require.Equal(
			t,
			"failed",
			evidenceOutput(report(validators.StatusPass, status), walletroles.Role{}).Status,
			status,
		)
	}
}

// testCaptureTwinsJSON is the shape of Capture's /fcaf answer.
const testCaptureTwinsJSON = `[{"issuer_configuration_id":"eu-pid-device-bound","credential_configuration_ids":[` +
	`"urn:eu.europa.ec.eudi:pid:1.sd-jwt.key-attestation-required",` +
	`"urn:eu.europa.ec.eudi:pid:1.mdoc.key-attestation-required",` +
	`"urn:credimi:degree:1.sd-jwt.key-attestation-required",` +
	`"urn:credimi:numeric-claims:1.sd-jwt.key-attestation-required",` +
	`"urn:eudi:pid:xx:1.sd-jwt.key-attestation-required",` +
	`"urn:eudi:pid:xx:1.mdoc.key-attestation-required"]},` +
	`{"issuer_configuration_id":"eu-pid-jwt-proof-only","credential_configuration_ids":[` +
	`"urn:eu.europa.ec.eudi:pid:1.sd-jwt.jwt-proof",` +
	`"urn:eu.europa.ec.eudi:pid:1.mdoc.jwt-proof",` +
	`"urn:credimi:degree:1.sd-jwt.jwt-proof",` +
	`"urn:credimi:numeric-claims:1.sd-jwt.jwt-proof",` +
	`"urn:eudi:pid:xx:1.sd-jwt.jwt-proof",` +
	`"urn:eudi:pid:xx:1.mdoc.jwt-proof"]}]`

// serveTestCaptureTwins points Capture's /fcaf at a test server answering
// testCaptureTwinsJSON while healthy holds, 500 otherwise.
func serveTestCaptureTwins(t *testing.T) *atomic.Bool {
	t.Helper()
	healthy := &atomic.Bool{}
	healthy.Store(true)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if !healthy.Load() {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte(testCaptureTwinsJSON))
	}))
	previous := walletroles.CredentialTwinsURL
	walletroles.CredentialTwinsURL = server.URL
	actionauthor.ResetCaptureCredentialTwins()
	t.Cleanup(func() {
		server.Close()
		walletroles.CredentialTwinsURL = previous
		actionauthor.ResetCaptureCredentialTwins()
	})
	return healthy
}

func TestDescribeActionAuthorFCAFRoleTwinsCredentialsForJWTProof(t *testing.T) {
	setFCAFTestEnv(t)
	healthy := serveTestCaptureTwins(t)
	app, session, _ := authorSaveFixture(t)
	describe := func(issuer string) (DescribeActionAuthorFCAFRoleOutput, error) {
		a := NewDescribeActionAuthorFCAFRoleActivity(app)
		a.authorSessionLookup = fcafSessionLookup(t, app, session).lookup()
		return a.describe(t.Context(), authorTestCaller(), DescribeActionAuthorFCAFRoleInput{
			Role:             "getcredential-generic-credential-without-authentication",
			CredentialIssuer: issuer,
		})
	}
	body := func(output DescribeActionAuthorFCAFRoleOutput) map[string]any {
		require.NotEmpty(t, output.Fixtures)
		parameters := output.Fixtures[0].Plan.Parameters
		require.Len(t, parameters, 1)
		body, ok := parameters[0].Source.Request.Body.(map[string]any)
		require.True(t, ok)
		return body
	}

	keyAttestation, err := describe("")
	require.NoError(t, err)
	require.Equal(t, "eu-pid-device-bound", body(keyAttestation)["issuer_configuration_id"])
	require.Contains(
		t,
		body(keyAttestation)["credential_configuration_id"],
		".key-attestation-required",
	)
	require.Equal(t, map[string]any{
		"issuer_configuration_id":     "eu-pid-jwt-proof-only",
		"credential_configuration_id": "urn:eu.europa.ec.eudi:pid:1.mdoc.jwt-proof",
	}, keyAttestation.PIDIssuance[walletroles.CredentialIssuerJWTProof]["mdoc"].Request.Body)
	require.Equal(
		t,
		"eu-pid-device-bound",
		keyAttestation.PIDIssuance[walletroles.CredentialIssuerKeyAttestation]["mdoc"].Request.Body.(map[string]any)["issuer_configuration_id"],
	)

	jwtProof, err := describe(walletroles.CredentialIssuerJWTProof)
	require.NoError(t, err)
	twinned := body(jwtProof)
	require.Equal(t, "eu-pid-jwt-proof-only", twinned["issuer_configuration_id"])
	require.Equal(t,
		strings.Replace(body(keyAttestation)["credential_configuration_id"].(string),
			".key-attestation-required", ".jwt-proof", 1),
		twinned["credential_configuration_id"],
	)

	_, err = describe("eu-pid-jwt-proof-only")
	requireActivityError(t, err, errorcodes.MissingOrInvalidPayload, true)
	require.ErrorContains(t, err, "credential_issuer must be key-attestation or jwt-proof")

	// Without any copy of Capture's list, Describe fails retryably.
	healthy.Store(false)
	actionauthor.ResetCaptureCredentialTwins()
	_, err = describe(walletroles.CredentialIssuerJWTProof)
	require.ErrorContains(t, err, "describe fcaf role")
	var appErr *temporal.ApplicationError
	require.False(t, errors.As(err, &appErr) && appErr.NonRetryable())
}

// Check action author code applies the FCAF role of the plan: a role's
// reference flow passes, and a while-screen screenshot under a condition that
// names no screen is loose.
func TestCheckActionAuthorCodeAppliesTheFCAFRole(t *testing.T) {
	setFCAFTestEnv(t)
	app, session, _ := authorSaveFixture(t)
	scope := testFCAFScope(t)
	role, ok := scope.Contract.Role("fcaf-expect-no-matching-document")
	require.True(t, ok)
	slot, ok := actionauthor.SlotForCategory(role.Category)
	require.True(t, ok)
	plan := actionauthor.Spec{
		Slot:     slot,
		Outcome:  actionauthor.FCAFOutcome(role.Outcome),
		FCAFRole: role.Name,
	}
	for _, name := range role.Parameters {
		plan.Parameters = append(plan.Parameters, actionauthor.ParameterSpec{
			Name: name,
			Source: actionauthor.SourceSpec{
				Kind:  actionauthor.SourceLiteral,
				Value: "openid4vp://x",
			},
		})
	}
	plan = withStarts(plan, scope.Contract.StartsFrom(role))
	check := func(code string) []string {
		t.Helper()
		a := NewCheckActionAuthorCodeActivity(app)
		a.authorSessionLookup = fcafSessionLookup(t, app, session).lookup()
		output, err := a.check(t.Context(), authorTestCaller(), CheckActionAuthorCodeInput{
			Plan:      plan,
			PackageID: "eu.europa.ec.euidi",
			Code:      code,
		})
		require.NoError(t, err)
		return output.Problems
	}

	require.Equal(t, []string{}, check(role.ReferenceCode))
	const anchored = `visible: "The requested document is not available.*"`
	require.Equal(t, 1, strings.Count(role.ReferenceCode, anchored))
	require.Equal(t, []string{
		"screenshot no-match-notice decides the verdict while its screen is shown: take it inside " +
			"runFlow when: visible with that screen's own words or a literal id, not a pattern: each `|` " +
			"alternative a literal of at least 3 characters (5 between a leading and a trailing `.*`) " +
			"with ( ) [ ] { } . * + ? ^ $ | \\ escaped, at most a leading or trailing `.*`, matching no " +
			"unrelated text",
	}, check(strings.Replace(role.ReferenceCode, anchored, `visible: ".*"`, 1)))
}

// Check action author plan answers the apps an FCAF plan's code may target:
// the wallet and, for a role that drives it, the contract's browser; no
// store pages.
func TestCheckActionAuthorPlanFCAFApps(t *testing.T) {
	setFCAFTestEnv(t)
	app, session, _ := authorSaveFixture(t)
	scope := testFCAFScope(t)
	role, ok := scope.Contract.Role("fcaf-dc-api-present")
	require.True(t, ok)
	slot, ok := actionauthor.SlotForCategory(role.Category)
	require.True(t, ok)
	plan := actionauthor.Spec{
		Slot:     slot,
		Outcome:  actionauthor.FCAFOutcome(role.Outcome),
		FCAFRole: role.Name,
	}
	for _, name := range role.Parameters {
		plan.Parameters = append(plan.Parameters, actionauthor.ParameterSpec{
			Name: name,
			Source: actionauthor.SourceSpec{
				Kind:  actionauthor.SourceLiteral,
				Value: "https://x.example",
			},
		})
	}
	plan = withStarts(plan, scope.Contract.StartsFrom(role))
	a := NewCheckActionAuthorPlanActivity(app)
	a.authorSessionLookup = fcafSessionLookup(t, app, session).lookup()
	output, err := a.check(t.Context(), authorTestCaller(), CheckActionAuthorPlanInput{
		Plan:       plan,
		PackageID:  "eu.europa.ec.euidi",
		Candidates: map[string][]string{"a1": {}, "a2": {"a1"}},
	})
	require.NoError(t, err)
	require.Equal(t, []string{}, output.Problems)
	require.Equal(t, []string{"eu.europa.ec.euidi", "com.android.chrome"}, output.AppIDs)
	require.Equal(t, []string{}, output.StoreLinks)
	require.Equal(t, "com.android.chrome", output.HeaderAppID)
}
