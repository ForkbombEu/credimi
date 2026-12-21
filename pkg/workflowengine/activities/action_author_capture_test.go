// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package activities

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/forkbombeu/credimi/pkg/fcaf/walletroles"
	"github.com/forkbombeu/credimi/pkg/internal/actionauthor"
	"github.com/forkbombeu/credimi/pkg/internal/errorcodes"
	"github.com/forkbombeu/credimi/pkg/workflowengine"
	"github.com/stretchr/testify/require"
)

func TestReadActionAuthorCaptureSession(t *testing.T) {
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
		events := []map[string]any{{"type": "vp_request_retrieved"}}
		status := "request_retrieved"
		record := map[string]any{"request_delivery": "by_reference"}
		switch {
		case strings.HasSuffix(r.URL.Path, "/missing"):
			w.WriteHeader(http.StatusNotFound)
		case strings.HasSuffix(r.URL.Path, "/answered"):
			events = append(events, map[string]any{"type": "vp_presentation_response_received"})
		case strings.HasSuffix(r.URL.Path, "/validated"):
			events = append(events, map[string]any{"type": "vp_presentation_response_received"})
			status = "presentation_validated"
		case strings.HasSuffix(r.URL.Path, "/created"):
			events, status = []map[string]any{{"type": "vp_session_created"}}, "created"
		case strings.HasSuffix(r.URL.Path, "/dcapi"):
			events, status = []map[string]any{{"type": "vp_session_created"}}, "created"
			record["dc_api"] = map[string]any{}
		}
		record["session_id"], record["status"], record["events"] = "s1", status, events
		_ = json.NewEncoder(w).Encode(record)
	}))
	t.Cleanup(server.Close)
	serverURL, err := url.Parse(server.URL)
	require.NoError(t, err)

	read := func(payload ReadActionAuthorCaptureSessionInput) (ReadActionAuthorCaptureSessionOutput, error) {
		a := NewReadActionAuthorCaptureSessionActivity(app)
		a.authorSessionLookup = fcafSessionLookup(t, app, session).lookup()
		a.transport = hostRewrite{host: serverURL.Host, next: server.Client().Transport}
		return a.read(t.Context(), authorTestCaller(), payload)
	}
	valid := ReadActionAuthorCaptureSessionInput{
		Plan:     plan,
		Fixture:  fixture.ID,
		Captures: map[string]string{"session_id": "s1"},
	}

	// The output is the Capture session's status and what Capture recorded
	// the wallet doing, as recorded, and whether the wallet received the request.
	for sessionID, want := range map[string]ReadActionAuthorCaptureSessionOutput{
		"s1":        {Status: "request_retrieved", Wallet: "silent", Reached: true},
		"created":   {Status: "created", Wallet: "not_received"},
		"answered":  {Status: "request_retrieved", Wallet: "declined", Reached: true},
		"validated": {Status: "presentation_validated", Wallet: "completed", Reached: true},
		"dcapi":     {Status: "created", Wallet: "not_received"},
	} {
		in := valid
		in.Captures = map[string]string{"session_id": sessionID}
		fetched.Store("")
		output, err := read(in)
		require.NoError(t, err)
		require.Contains(t, fetched.Load(), "GET /openid4vp/sessions/"+sessionID)
		require.Equal(t, want, output, sessionID)
	}

	// A fixture that fetches nothing has no session to read, and nothing is
	// fetched.
	fetched.Store("")
	pid, err := describeFCAFRole(t.Context(), scope, "fcaf-issue-pid", "")
	require.NoError(t, err)
	require.NotEmpty(t, pid.Fixtures)
	unfetched, err := read(ReadActionAuthorCaptureSessionInput{
		Plan:    withStarts(pid.Fixtures[0].Plan, pid.StartsFrom),
		Fixture: pid.Fixtures[0].ID,
	})
	require.NoError(t, err)
	require.Equal(t, ReadActionAuthorCaptureSessionOutput{}, unfetched)
	require.Empty(t, fetched.Load())

	for name, tc := range map[string]struct {
		mutate func(*ReadActionAuthorCaptureSessionInput)
		want   string
	}{
		"unknown fixture": {
			mutate: func(in *ReadActionAuthorCaptureSessionInput) { in.Fixture = "missing#step" },
			want:   "fixture missing#step is not one of ",
		},
		"missing session id": {
			mutate: func(in *ReadActionAuthorCaptureSessionInput) { in.Captures = nil },
			want:   "captures.session_id is required",
		},
		"session id outside its shape": {
			mutate: func(in *ReadActionAuthorCaptureSessionInput) {
				in.Captures = map[string]string{"session_id": "../x"}
			},
			want: "captures.session_id must be 1-128 letters, digits, '-' or '_'",
		},
		"fetch of a missing session": {
			mutate: func(in *ReadActionAuthorCaptureSessionInput) {
				in.Captures = map[string]string{"session_id": "missing"}
			},
			want: "answered HTTP 404",
		},
		"plan without a role": {
			mutate: func(in *ReadActionAuthorCaptureSessionInput) {
				in.Plan = actionauthor.Spec{Slot: "onboarding"}
			},
			want: "the plan has no fcaf_role",
		},
	} {
		t.Run(name, func(t *testing.T) {
			payload := valid
			tc.mutate(&payload)
			_, err := read(payload)
			requireActivityError(t, err, errorcodes.MissingOrInvalidPayload, true)
			require.ErrorContains(t, err, tc.want)
		})
	}
}

func TestReadActionAuthorCaptureSessionReadsIssuerSessions(t *testing.T) {
	setFCAFTestEnv(t)
	serveTestCaptureTwins(t)
	app, session, _ := authorSaveFixture(t)
	scope := testFCAFScope(t)
	described, err := describeFCAFRole(
		t.Context(), scope, "getcredential-generic-credential-without-authentication", "",
	)
	require.NoError(t, err)
	fixtures, err := scope.Contract.Fixtures(
		fcafTemplatesRoot(), scope.Suite, "getcredential-generic-credential-without-authentication",
	)
	require.NoError(t, err)
	fetching := map[string]bool{}
	for _, fixture := range fixtures {
		fetching[fixture.ID] = len(fixture.Fetches) > 0
	}
	index := slices.IndexFunc(described.Fixtures, func(fixture FCAFFixtureOption) bool {
		return fetching[fixture.ID]
	})
	require.GreaterOrEqual(t, index, 0, "an issuer fixture that fetches its session")
	fixture := described.Fixtures[index]

	var fetched atomic.Value
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fetched.Store(r.Method + " " + r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		events := []map[string]any{{
			"type":   "notification_received",
			"detail": map[string]any{"event": "credential_accepted"},
		}}
		if strings.HasSuffix(r.URL.Path, "/issued") {
			events = []map[string]any{}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"session_id":        "s1",
			"status":            "credential_issued",
			"issuer_identifier": "https://issuer.example",
			"events":            events,
		})
	}))
	t.Cleanup(server.Close)
	serverURL, err := url.Parse(server.URL)
	require.NoError(t, err)
	read := func(payload ReadActionAuthorCaptureSessionInput) ReadActionAuthorCaptureSessionOutput {
		a := NewReadActionAuthorCaptureSessionActivity(app)
		a.authorSessionLookup = fcafSessionLookup(t, app, session).lookup()
		a.transport = hostRewrite{host: serverURL.Host, next: server.Client().Transport}
		payload.Plan = withStarts(fixture.Plan, described.StartsFrom)
		payload.Fixture = fixture.ID
		if payload.Captures == nil {
			payload.Captures = map[string]string{"session_id": "s1"}
		}
		output, err := a.read(t.Context(), authorTestCaller(), payload)
		require.NoError(t, err)
		return output
	}
	output := read(ReadActionAuthorCaptureSessionInput{})
	require.Equal(t, "GET /sessions/s1", fetched.Load())
	require.Equal(t, ReadActionAuthorCaptureSessionOutput{
		Status:  "credential_issued",
		Wallet:  "completed",
		Reached: true,
	}, output)

	// An issued credential without a notification is reported as recorded.
	issued := read(ReadActionAuthorCaptureSessionInput{
		Captures: map[string]string{"session_id": "issued"},
	})
	require.Equal(t, ReadActionAuthorCaptureSessionOutput{
		Status:  "credential_issued",
		Wallet:  "issued",
		Reached: true,
	}, issued)
}

func TestCaptureSessionFetch(t *testing.T) {
	const session = "https://capture.example/openid4vp/sessions/${session_id}"
	presentation := walletroles.FixtureRequest{Body: map[string]any{
		"presentation_request": map[string]any{"dcql_query": map[string]any{}},
	}}
	request := walletroles.FixtureFetch{StepID: "request", URL: session + "/request"}
	read := walletroles.FixtureFetch{StepID: "session", URL: session}

	fetch, ok := captureSessionFetch(walletroles.Fixture{
		Request: presentation,
		Fetches: []walletroles.FixtureFetch{request, read},
	})
	require.True(t, ok)
	require.Equal(t, read, fetch)

	_, ok = captureSessionFetch(walletroles.Fixture{
		Request: presentation,
		Fetches: []walletroles.FixtureFetch{request},
	})
	require.False(t, ok, "no session fetch")

	fetch, ok = captureSessionFetch(walletroles.Fixture{
		Request: walletroles.FixtureRequest{Body: map[string]any{
			"credential_configuration_id": "eu.europa.ec.eudi.pid_mdoc",
		}},
		Fetches: []walletroles.FixtureFetch{{
			StepID: "session", URL: "https://capture.example/sessions/${session_id}",
		}},
	})
	require.True(t, ok, "an offer's issuer session")
	require.Equal(t, "session", fetch.StepID)
}

func TestReadActionAuthorCaptureSessionRefusesChatSessions(t *testing.T) {
	setFCAFTestEnv(t)
	app, session, _ := authorSaveFixture(t)
	a := NewReadActionAuthorCaptureSessionActivity(app)
	a.authorSessionLookup = buildSessionLookup(t, app, session).lookup()

	_, err := a.read(t.Context(), authorTestCaller(), ReadActionAuthorCaptureSessionInput{})
	requireActivityError(t, err, errorcodes.RecordNotAccessible, true)
	require.ErrorContains(t, err, "this session does not author FCAF actions")
}

func TestActionAuthorCampaignActivitiesRejectCallersOutsideASession(t *testing.T) {
	for name, a := range map[string]workflowengine.ExecutableActivity{
		"capture": NewReadActionAuthorCaptureSessionActivity(nil),
		"notify":  NewNotifyActionAuthorCampaignActivity(nil),
	} {
		// The test environment's caller is a workflow of another type.
		_, err := executeActivity(t, a, map[string]any{})
		requireActivityError(t, err, errorcodes.RecordNotAccessible, true)
		require.ErrorContains(t, err, "caller is not an action author session agent", name)

		_, err = executeActivity(t, a, "not a request")
		requireActivityError(t, err, errorcodes.MissingOrInvalidPayload, false)
	}
}
