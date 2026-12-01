// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package activities

import (
	"database/sql"
	"encoding/json"
	"strings"
	"testing"

	"github.com/forkbombeu/credimi/pkg/fcaf/walletroles"
	"github.com/forkbombeu/credimi/pkg/internal/actionauthor"
	"github.com/forkbombeu/credimi/pkg/internal/errorcodes"
	"github.com/pocketbase/pocketbase/core"
	"github.com/stretchr/testify/require"
)

// fcafAutoSaveSessionLookup fakes a running, Credimi-signed FCAF session of
// the relying-party suite on session's build, started with fcaf_auto_save.
func fcafAutoSaveSessionLookup(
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
		"fcaf_auto_save":            true,
	})
	return lookup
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
		ReplayCount:     1,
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

func TestFCAFAutoSaveFlagIsSignedByCredimi(t *testing.T) {
	setFCAFTestEnv(t)
	app, session, _ := authorSaveFixture(t)
	organization, _, _ := strings.Cut(session.WalletVersionIdentifier, "/")
	// Credimi signed an authoring session; its start input claims auto-save.
	grant, err := actionauthor.SignSession(app, actionauthor.SessionGrant{
		SessionWorkflowID:       authorTestSessionID,
		Namespace:               authorTestNamespace,
		Organization:            organization,
		Platform:                session.Platform,
		WalletVersionIdentifier: session.WalletVersionIdentifier,
		ActorID:                 session.ActorID,
		Mode:                    actionauthor.SessionModeFCAF,
		FCAFSuite:               actionauthor.FCAFRelyingPartySuite,
	})
	require.NoError(t, err)
	// The grant check refuses the start input before any run grant is read.
	lookup := unsignedSessionLookup(app)
	lookup.history = sessionHistory(t, map[string]any{
		"platform":                  session.Platform,
		"wallet_version_identifier": session.WalletVersionIdentifier,
		"actor_id":                  session.ActorID,
		"mode":                      actionauthor.SessionModeFCAF,
		"fcaf_suite":                actionauthor.FCAFRelyingPartySuite,
		"fcaf_auto_save":            true,
		"namespace":                 authorTestNamespace,
		"organization":              organization,
		"grant":                     grant,
	})
	list := NewListActionAuthorFCAFRolesActivity(app)
	list.authorSessionLookup = lookup.lookup()

	_, err = list.list(t.Context(), authorTestCaller())
	requireActivityError(t, err, errorcodes.RecordNotAccessible, true)
	require.ErrorContains(t, err, "action author session was not started by Credimi")
}

func TestFCAFAutoSaveSessionSavesWithoutApproval(t *testing.T) {
	setFCAFTestEnv(t)
	app, session, namespace := authorSaveFixture(t)
	caller := authorTestCaller()
	payload := fcafResetSave(t, app, session, namespace)

	// A session without the flag still needs a review's approval.
	_, err := fcafSessionLookup(t, app, session).activity(t, app).
		save(t.Context(), caller, payload)
	requireActivityError(t, err, errorcodes.RecordNotAccessible, true)
	require.ErrorContains(t, err, actionauthor.ErrForbidden.Error())

	// The checks of a review's approval still apply.
	invalid := payload
	invalid.FCAFResult = &actionauthor.FCAFResult{Status: "great"}
	_, err = fcafAutoSaveSessionLookup(t, app, session).activity(t, app).
		save(t.Context(), caller, invalid)
	require.Error(t, err)

	receipt, err := fcafAutoSaveSessionLookup(t, app, session).activity(t, app).
		save(t.Context(), caller, payload)
	require.NoError(t, err)
	require.True(t, receipt.Created)
	require.True(t, receipt.Provenance.Unreviewed)
	require.Nil(t, receipt.Provenance.Previous)
	require.Equal(t, session.ActorID, receipt.Provenance.ApproverID)
	record, err := app.FindRecordById("wallet_actions", receipt.RecordID)
	require.NoError(t, err)
	var stored actionauthor.Provenance
	require.NoError(t, json.Unmarshal([]byte(record.GetString("authoring_provenance")), &stored))
	require.True(t, stored.Unreviewed)
}

func TestFCAFAutoSaveKeepsTheReplacedVersion(t *testing.T) {
	setFCAFTestEnv(t)
	app, session, namespace := authorSaveFixture(t)
	caller := authorTestCaller()
	payload := fcafResetSave(t, app, session, namespace)
	oldCode := "appId: eu.wallet\n---\n- launchApp\n"
	target := seedAuthorAction(t, app, session, payload.Name, oldCode)
	recordProvenance(t, app, target, actionauthor.Provenance{Slot: "onboarding"})
	seeded, err := app.FindFirstRecordByData("wallet_actions", "name", payload.Name)
	require.NoError(t, err)
	seeded.Set("tags", "mine, fcaf")
	require.NoError(t, app.Save(seeded))
	payload.Spec.Replaces = &actionauthor.ReplaceSpec{Action: target}

	receipt, err := fcafAutoSaveSessionLookup(t, app, session).activity(t, app).
		save(t.Context(), caller, payload)
	require.NoError(t, err)
	require.True(t, receipt.Replaced)
	require.True(t, receipt.Provenance.Unreviewed)
	previous := receipt.Provenance.Previous
	require.NotNil(t, previous)
	require.Equal(t, payload.Name, previous.Name)
	require.Equal(t, oldCode, previous.Code)
	require.Equal(t, "onboarding", previous.Category)
	require.Equal(t, []string{"mine", "fcaf"}, previous.Tags)
	var old actionauthor.Provenance
	require.NoError(t, json.Unmarshal(previous.Provenance, &old))
	require.Equal(t, actionauthor.CodeSHA256(oldCode), old.YAMLSHA256)
	record, err := app.FindRecordById("wallet_actions", receipt.RecordID)
	require.NoError(t, err)
	require.Equal(t, seeded.Id, record.Id)
	require.Equal(t, payload.Code, record.GetString("code"))
}

func TestFCAFAutoSaveRefusesActionsWithoutARole(t *testing.T) {
	setFCAFTestEnv(t)
	app, session, namespace := authorSaveFixture(t)
	caller := authorTestCaller()
	payload := fcafResetSave(t, app, session, namespace)
	payload.Name = "Install helper"
	payload.Spec.FCAFRole = ""
	payload.FCAFResult = nil
	oldCode := "appId: eu.wallet\n---\n- launchApp\n"
	target := seedAuthorAction(t, app, session, "Onboard", oldCode)
	replacing := payload
	replacing.Spec.Replaces = &actionauthor.ReplaceSpec{Action: target}

	for _, request := range []actionauthor.SaveRequest{payload, replacing} {
		_, err := fcafAutoSaveSessionLookup(t, app, session).activity(t, app).
			save(t.Context(), caller, request)
		requireActivityError(t, err, errorcodes.RecordNotAccessible, true)
		require.ErrorContains(t, err, "an automatic save is only for FCAF actions")
	}
	_, err := app.FindFirstRecordByData("wallet_actions", "name", payload.Name)
	require.ErrorIs(t, err, sql.ErrNoRows)
	record, err := app.FindFirstRecordByData("wallet_actions", "name", "Onboard")
	require.NoError(t, err)
	require.Equal(t, oldCode, record.GetString("code"))
	require.False(t, record.GetDateTime("updated").After(record.GetDateTime("created")))
}

func TestFCAFAutoSaveRefusesToReplaceAPublishedAction(t *testing.T) {
	setFCAFTestEnv(t)
	app, session, namespace := authorSaveFixture(t)
	caller := authorTestCaller()
	payload := fcafResetSave(t, app, session, namespace)
	oldCode := "appId: eu.wallet\n---\n- launchApp\n"
	target := seedAuthorAction(t, app, session, payload.Name, oldCode)
	seeded, err := app.FindFirstRecordByData("wallet_actions", "name", payload.Name)
	require.NoError(t, err)
	seeded.Set("published", true)
	require.NoError(t, app.Save(seeded))
	payload.Spec.Replaces = &actionauthor.ReplaceSpec{Action: target}

	_, err = fcafAutoSaveSessionLookup(t, app, session).activity(t, app).
		save(t.Context(), caller, payload)
	requireActivityError(t, err, errorcodes.RecordNotAccessible, true)
	require.ErrorContains(t, err, "a published action needs a review")
	record, err := app.FindRecordById("wallet_actions", seeded.Id)
	require.NoError(t, err)
	require.Equal(t, oldCode, record.GetString("code"))
	require.Equal(t, seeded.GetDateTime("updated").String(), record.GetDateTime("updated").String())
}
