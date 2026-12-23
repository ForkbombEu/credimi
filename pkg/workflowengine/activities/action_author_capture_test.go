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

	// The output is what Capture recorded the wallet doing, as recorded,
	// whether the wallet received the request, and Capture's record.
	for sessionID, want := range map[string]struct {
		status, wallet string
		reached        bool
	}{
		"s1":        {"request_retrieved", "silent", true},
		"created":   {"created", "not_received", false},
		"answered":  {"request_retrieved", "declined", true},
		"validated": {"presentation_validated", "completed", true},
		"dcapi":     {"created", "not_received", false},
	} {
		in := valid
		in.Captures = map[string]string{"session_id": sessionID}
		output, err := read(in)
		require.NoError(t, err)
		require.Equal(t, "GET /openid4vp/sessions/"+sessionID, fetched.Load())
		require.Equal(t, want.wallet, output.Wallet, sessionID)
		require.Equal(t, want.reached, output.Reached, sessionID)
		require.Equal(t, want.status, output.Record["status"], sessionID)
		require.NotEmpty(t, output.Record["events"], sessionID)
	}

	// A PID issuance replay reads its issuer session back.
	pid, err := describeFCAFRole(t.Context(), scope, "fcaf-issue-pid", "")
	require.NoError(t, err)
	require.NotEmpty(t, pid.Fixtures)
	fetched.Store("")
	issued, err := read(ReadActionAuthorCaptureSessionInput{
		Plan:     withStarts(pid.Fixtures[0].Plan, pid.StartsFrom),
		Fixture:  pid.Fixtures[0].ID,
		Captures: map[string]string{"session_id": "pid"},
	})
	require.NoError(t, err)
	require.Equal(t, "GET /sessions/pid", fetched.Load())
	require.NotEmpty(t, issued.Record)

	// A fixture that fetches nothing (a stored credential's offer) has no
	// session to read, and nothing is fetched.
	const offerRole = "getcredential-generic-credential-without-authentication"
	offers, err := describeFCAFRole(t.Context(), scope, offerRole, "")
	require.NoError(t, err)
	fixtures, err := scope.Contract.Fixtures(fcafTemplatesRoot(), scope.Suite, offerRole)
	require.NoError(t, err)
	index := slices.IndexFunc(fixtures, func(fixture walletroles.Fixture) bool {
		return fixture.Offer != nil
	})
	require.GreaterOrEqual(t, index, 0, "a stored credential's offer")
	fetched.Store("")
	unfetched, err := read(ReadActionAuthorCaptureSessionInput{
		Plan:    withStarts(offers.Fixtures[0].Plan, offers.StartsFrom),
		Fixture: fixtures[index].ID,
	})
	require.NoError(t, err)
	require.Equal(t, ReadActionAuthorCaptureSessionOutput{Record: map[string]any{}}, unfetched)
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
	require.Equal(t, "completed", output.Wallet)
	require.True(t, output.Reached)
	require.Equal(t, "credential_issued", output.Record["status"])

	// An issued credential without a notification is reported as recorded.
	issued := read(ReadActionAuthorCaptureSessionInput{
		Captures: map[string]string{"session_id": "issued"},
	})
	require.Equal(t, "issued", issued.Wallet)
	require.True(t, issued.Reached)
}

// The record keeps what explains the exchange exactly as Capture wrote it, and
// leaves out the payloads.
func TestCaptureRecord(t *testing.T) {
	events := []any{map[string]any{
		"at": "2026-12-21T16:28:16Z", "type": "vp_x", "detail": map[string]any{"new": "field"},
	}}
	checks := map[string]any{
		"errors":         []any{"\t- pid[0]: Invalid sd_hash\n{}"},
		"nonce_verified": false,
	}
	invocation := map[string]any{"outcome": "rejected", "error_message": "user dismissed"}
	require.Equal(t, map[string]any{
		"status":            "presentation_invalid",
		"events":            events,
		"checks":            checks,
		"dc_api_invocation": invocation,
	}, captureRecord(map[string]any{
		"session_id": "s1",
		"status":     "presentation_invalid",
		"events":     events,
		"checks":     checks,
		"dc_api":     map[string]any{"invocation": invocation, "origin": "https://x"},
		"raw":        map[string]any{"presentation_response_decrypted": "vp_token"},
		"observed":   map[string]any{"wallet_response": "vp_token"},
	}))

	refusal := map[string]any{
		"status": float64(400), "body": map[string]any{"error": "invalid_dpop_proof"},
	}
	require.Equal(t, map[string]any{
		"status": "created",
		"issuer_requests": []any{map[string]any{
			"method": "POST", "path": "/issuers/x/token", "response": refusal,
		}},
	}, captureRecord(map[string]any{
		"status": "created",
		"raw": map[string]any{"oid4vci_requests": []any{map[string]any{
			"method": "POST", "path": "/issuers/x/token", "response": refusal,
			"headers": map[string]any{"dpop": "secret"}, "body": "code=secret",
		}}},
	}))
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
