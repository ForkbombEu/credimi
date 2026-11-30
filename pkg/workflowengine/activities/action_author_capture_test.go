// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package activities

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/forkbombeu/credimi/pkg/internal/actionauthor"
	"github.com/forkbombeu/credimi/pkg/internal/errorcodes"
	"github.com/forkbombeu/credimi/pkg/workflowengine"
	"github.com/stretchr/testify/require"
)

func TestReadActionAuthorCaptureSession(t *testing.T) {
	setFCAFTestEnv(t)
	app, session, _ := authorSaveFixture(t)
	scope := testFCAFScope(t)
	described, err := describeFCAFRole(scope, "fcaf-expect-request-rejected")
	require.NoError(t, err)
	fixture := described.Fixtures[0]
	plan := withStarts(fixture.Plan, described.StartsFrom)

	var fetched atomic.Value
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fetched.Store(r.Method + " " + r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		events := []map[string]any{{"type": "vp_request_retrieved"}}
		switch {
		case strings.HasSuffix(r.URL.Path, "/missing"):
			w.WriteHeader(http.StatusNotFound)
		case strings.HasSuffix(r.URL.Path, "/answered"):
			events = append(events, map[string]any{"type": captureAnsweredEvent})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"session_id": "s1",
			"status":     "request_retrieved",
			"events":     events,
		})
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

	silent, err := read(valid)
	require.NoError(t, err)
	require.Contains(t, fetched.Load(), "GET /openid4vp/sessions/s1")
	require.Equal(t, ReadActionAuthorCaptureSessionOutput{
		Fetched:  true,
		Status:   "request_retrieved",
		Answered: false,
		Events:   []string{"vp_request_retrieved"},
	}, silent)

	answeredInput := valid
	answeredInput.Captures = map[string]string{"session_id": "answered"}
	answered, err := read(answeredInput)
	require.NoError(t, err)
	require.True(t, answered.Fetched)
	require.True(t, answered.Answered)
	require.Equal(t, []string{"vp_request_retrieved", captureAnsweredEvent}, answered.Events)

	// A fixture that fetches nothing has no session to read.
	pid, err := describeFCAFRole(scope, "fcaf-issue-pid")
	require.NoError(t, err)
	require.NotEmpty(t, pid.Fixtures)
	unfetched, err := read(ReadActionAuthorCaptureSessionInput{
		Plan:    withStarts(pid.Fixtures[0].Plan, pid.StartsFrom),
		Fixture: pid.Fixtures[0].ID,
	})
	require.NoError(t, err)
	require.Equal(t, ReadActionAuthorCaptureSessionOutput{Events: []string{}}, unfetched)
	encoded, err := json.Marshal(unfetched)
	require.NoError(t, err)
	require.Contains(t, string(encoded), `"events":[]`)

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
