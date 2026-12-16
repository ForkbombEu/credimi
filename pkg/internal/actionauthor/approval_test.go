// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package actionauthor

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestProfileSHA256(t *testing.T) {
	assert.Empty(t, ProfileSHA256(nil))
	assert.Empty(t, ProfileSHA256(map[string]any{}))
	// The sha256 of {"a":"2","b":"1"} whatever the map's insertion order.
	got := ProfileSHA256(map[string]any{"b": "1", "a": "2"})
	assert.Equal(t, CodeSHA256(`{"a":"2","b":"1"}`), got)
	assert.Equal(t, got, ProfileSHA256(map[string]any{"a": "2", "b": "1"}))
}

func TestFCAFResultSHA256(t *testing.T) {
	assert.Empty(t, FCAFResultSHA256(nil))
	passed := FCAFResultSHA256(&FCAFResult{Status: FCAFResultPassed})
	unsupported := FCAFResultSHA256(&FCAFResult{Status: FCAFResultUnsupported})
	assert.Equal(t, CodeSHA256(`{"status":"passed","note":""}`), passed)
	assert.NotEqual(t, passed, unsupported)
}

func TestApprovalSignAndVerify(t *testing.T) {
	app, _, _ := authoringFixture(t)
	now := time.Unix(1_800_000_000, 0)
	sha := strings.Repeat("a", 64)
	approval := Approval{
		AuthorWorkflowID: "ActionAuthorSession-t-author",
		CandidateSHA256:  sha,
		ApproverID:       "user-1",
		ApprovedAt:       now.Unix(),
	}
	token, err := SignApproval(app, approval)
	require.NoError(t, err)

	verified, err := VerifyApproval(
		app,
		token,
		approval.AuthorWorkflowID,
		sha,
		now.Add(29*time.Minute),
	)
	require.NoError(t, err)
	assert.Equal(t, approval, verified)

	payload, signature, _ := strings.Cut(token, ".")
	other, err := SignApproval(app, Approval{
		AuthorWorkflowID: approval.AuthorWorkflowID,
		CandidateSHA256:  sha,
		ApproverID:       "user-2",
		ApprovedAt:       now.Unix(),
	})
	require.NoError(t, err)
	otherPayload, _, _ := strings.Cut(other, ".")
	for name, tc := range map[string]struct {
		token, workflowID, sha string
		at                     time.Time
		message                string
	}{
		"forged":           {token: "forged.x", message: "not signed by Credimi"},
		"unsigned":         {token: payload, message: "not signed by Credimi"},
		"tampered payload": {token: otherPayload + "." + signature, message: "not signed by Credimi"},
		"wrong workflow":   {workflowID: "ActionAuthorSession-u-author", message: "another session"},
		"wrong candidate":  {sha: strings.Repeat("b", 64), message: "another candidate"},
		"expired":          {at: now.Add(31 * time.Minute), message: "the approval expired"},
	} {
		t.Run(name, func(t *testing.T) {
			if tc.token == "" {
				tc.token = token
			}
			if tc.workflowID == "" {
				tc.workflowID = approval.AuthorWorkflowID
			}
			if tc.sha == "" {
				tc.sha = sha
			}
			if tc.at.IsZero() {
				tc.at = now
			}
			_, err := VerifyApproval(app, tc.token, tc.workflowID, tc.sha, tc.at)
			require.ErrorIs(t, err, ErrForbidden)
			assert.ErrorContains(t, err, tc.message)
		})
	}

	// Rotating the users token secret revokes pending approvals.
	users, err := app.FindCollectionByNameOrId("users")
	require.NoError(t, err)
	users.AuthToken.Secret = strings.Repeat("r", 50)
	require.NoError(t, app.Save(users))
	_, err = VerifyApproval(app, token, approval.AuthorWorkflowID, sha, now)
	require.ErrorIs(t, err, ErrForbidden)

	users.AuthToken.Secret = "short"
	require.NoError(t, app.SaveNoValidate(users))
	_, err = SignApproval(app, approval)
	require.ErrorContains(t, err, "too short")
}

func TestSessionSignAndVerify(t *testing.T) {
	app, _, _ := authoringFixture(t)
	grant := SessionGrant{
		SessionWorkflowID:       "ActionAuthorSession-ticket",
		Namespace:               "runner-abc",
		Organization:            "org-a",
		DeviceID:                "org-a/runner/pixel",
		Platform:                "android",
		WalletVersionIdentifier: "org-a/wallet/v1",
		ActorID:                 "user-1",
	}
	token, err := SignSession(app, grant)
	require.NoError(t, err)
	require.NoError(t, VerifySession(app, token, grant))
	// Device paths compare normalized.
	withSlash := grant
	withSlash.DeviceID = "/" + grant.DeviceID
	require.NoError(t, VerifySession(app, token, withSlash))

	payload, _, _ := strings.Cut(token, ".")
	changed := map[string]func(*SessionGrant){
		"session":   func(g *SessionGrant) { g.SessionWorkflowID = "ActionAuthorSession-other" },
		"namespace": func(g *SessionGrant) { g.Namespace = "runner-other" },
		"org":       func(g *SessionGrant) { g.Organization = "org-b" },
		"device":    func(g *SessionGrant) { g.DeviceID = "org-a/runner/other" },
		"platform":  func(g *SessionGrant) { g.Platform = "ios" },
		"wallet":    func(g *SessionGrant) { g.WalletVersionIdentifier = "org-a/wallet/v2" },
		"actor":     func(g *SessionGrant) { g.ActorID = "user-2" },
		"mode":      func(g *SessionGrant) { g.Mode = SessionModeFCAF },
		"suite":     func(g *SessionGrant) { g.FCAFSuite = FCAFRelyingPartySuite },
		"fix":       func(g *SessionGrant) { g.FCAFFix = true },
		"auto save": func(g *SessionGrant) { g.FCAFAutoSave = true },
	}
	for name, change := range changed {
		t.Run(name, func(t *testing.T) {
			want := grant
			change(&want)
			err := VerifySession(app, token, want)
			require.ErrorIs(t, err, ErrForbidden)
			assert.ErrorContains(t, err, "action author session was not started by Credimi")
		})
	}
	for name, bad := range map[string]string{"unsigned": payload, "empty": ""} {
		t.Run(name, func(t *testing.T) {
			err := VerifySession(app, bad, grant)
			require.ErrorIs(t, err, ErrForbidden)
			assert.ErrorContains(t, err, "action author session was not started by Credimi")
		})
	}
}

func TestFCAFSessionTokenIsNotAChatSession(t *testing.T) {
	app, _, _ := authoringFixture(t)
	grant := SessionGrant{
		SessionWorkflowID:       "ActionAuthorSession-ticket",
		Namespace:               "runner-abc",
		Organization:            "org-a",
		DeviceID:                "org-a/runner/pixel",
		Platform:                "android",
		WalletVersionIdentifier: "org-a/wallet/v1",
		ActorID:                 "user-1",
		Mode:                    SessionModeFCAF,
		FCAFSuite:               FCAFRelyingPartySuite,
	}
	token, err := SignSession(app, grant)
	require.NoError(t, err)
	require.NoError(t, VerifySession(app, token, grant))

	chat := grant
	chat.Mode = ""
	err = VerifySession(app, token, chat)
	require.ErrorIs(t, err, ErrForbidden)
	assert.ErrorContains(t, err, "action author session was not started by Credimi")

	// A session started to author is not a fix session, and the reverse.
	fix := grant
	fix.FCAFFix = true
	err = VerifySession(app, token, fix)
	require.ErrorIs(t, err, ErrForbidden)
	fixToken, err := SignSession(app, fix)
	require.NoError(t, err)
	require.NoError(t, VerifySession(app, fixToken, fix))
	require.ErrorIs(t, VerifySession(app, fixToken, grant), ErrForbidden)
	ticket, err := SignTicket(app, grant)
	require.NoError(t, err)
	require.ErrorIs(t, VerifyTicket(app, ticket, fix), ErrForbidden)
}

func TestTicketAndSessionTokensAreNotInterchangeable(t *testing.T) {
	app, _, _ := authoringFixture(t)
	grant := SessionGrant{
		SessionWorkflowID:       "ActionAuthorSession-ticket",
		Namespace:               "org-a",
		DeviceID:                "org-a/runner/pixel",
		Platform:                "android",
		WalletVersionIdentifier: "org-a/wallet/v1",
		ActorID:                 "user-1",
	}
	ticket, err := SignTicket(app, grant)
	require.NoError(t, err)
	require.NoError(t, VerifyTicket(app, ticket, grant))
	other := grant
	other.ActorID = "user-2"
	err = VerifyTicket(app, ticket, other)
	require.ErrorIs(t, err, ErrForbidden)
	assert.ErrorContains(t, err, "action author ticket was not enqueued by Credimi")

	// A ticket copied from the semaphore's history is no session grant.
	err = VerifySession(app, ticket, grant)
	require.ErrorIs(t, err, ErrForbidden)
	assert.ErrorContains(t, err, "action author session was not started by Credimi")
	session, err := SignSession(app, grant)
	require.NoError(t, err)
	err = VerifyTicket(app, session, grant)
	require.ErrorIs(t, err, ErrForbidden)
}

func TestRunSignAndVerify(t *testing.T) {
	app, _, _ := authoringFixture(t)
	run := RunGrant{SessionWorkflowID: "ActionAuthorSession-ticket", RunID: "run-1"}
	token, err := SignRun(app, run)
	require.NoError(t, err)
	require.NoError(t, VerifyRun(app, token, run))

	session, err := SignSession(app, SessionGrant{SessionWorkflowID: run.SessionWorkflowID})
	require.NoError(t, err)
	payload, _, _ := strings.Cut(token, ".")
	for name, tc := range map[string]struct {
		token string
		want  RunGrant
	}{
		// A run grant copied to a run started later under the same ID.
		"other run":     {token, RunGrant{SessionWorkflowID: run.SessionWorkflowID, RunID: "run-2"}},
		"other session": {token, RunGrant{SessionWorkflowID: "ActionAuthorSession-x", RunID: "run-1"}},
		"session grant": {session, run},
		"unsigned":      {payload, run},
		"empty":         {"", run},
	} {
		t.Run(name, func(t *testing.T) {
			err := VerifyRun(app, tc.token, tc.want)
			require.ErrorIs(t, err, ErrForbidden)
			assert.ErrorContains(t, err, "action author session run was not started by Credimi")
		})
	}
}

func TestFCAFReplaysSHA256(t *testing.T) {
	assert.Empty(t, FCAFReplaysSHA256(nil))
	assert.Empty(t, FCAFReplaysSHA256([]FCAFReplay{}))
	replays := []FCAFReplay{
		{Fixture: "s#a", Class: "dc+sd-jwt, haip-vp://", Status: FCAFReplayPassed},
	}
	assert.Equal(
		t,
		CodeSHA256(`[{"fixture":"s#a","class":"dc+sd-jwt, haip-vp://","status":"passed"}]`),
		FCAFReplaysSHA256(replays),
	)
}
