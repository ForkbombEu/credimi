// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package activities

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path"
	"strings"
	"testing"
	"time"

	"github.com/forkbombeu/credimi/pkg/internal/actionauthor"
	"github.com/forkbombeu/credimi/pkg/internal/canonify"
	"github.com/forkbombeu/credimi/pkg/internal/errorcodes"
	"github.com/forkbombeu/credimi/pkg/workflowengine"
	"github.com/pocketbase/pocketbase/core"
	"github.com/stretchr/testify/require"
)

// seedAuthorAction adds an action to the wallet of the session's build and
// returns its canonified path.
func seedAuthorAction(
	t *testing.T,
	app core.App,
	session actionauthor.BuildRequest,
	name, code string,
) string {
	t.Helper()
	selection, err := actionauthor.Select(app, "", session)
	require.NoError(t, err)
	collection, err := app.FindCollectionByNameOrId("wallet_actions")
	require.NoError(t, err)
	record := core.NewRecord(collection)
	record.Set("owner", selection.Organization.Id)
	record.Set("wallet", selection.Wallet.Id)
	record.Set("name", name)
	record.Set("code", code)
	record.Set("category", "onboarding")
	require.NoError(t, app.Save(record))
	return selection.Organization.GetString("canonified_name") + "/" +
		selection.Wallet.GetString("canonified_name") + "/" + record.GetString("canonified_name")
}

// recordStartsFrom stores an authoring provenance saying the action at path
// action was saved to start from prerequisites, in order.
func recordStartsFrom(t *testing.T, app core.App, action string, prerequisites ...string) {
	t.Helper()
	ids := make([]string, len(prerequisites))
	for i, prerequisite := range prerequisites {
		record, err := app.FindFirstRecordByData(
			"wallet_actions", "canonified_name", path.Base(prerequisite),
		)
		require.NoError(t, err)
		ids[i] = record.Id
	}
	recordProvenance(t, app, action, actionauthor.Provenance{
		Prerequisites:   prerequisites,
		PrerequisiteIDs: ids,
	})
}

// recordProvenance stores provenance as the authoring provenance of the
// action at path action, as saved by an authoring workflow.
func recordProvenance(
	t *testing.T,
	app core.App,
	action string,
	provenance actionauthor.Provenance,
) {
	t.Helper()
	record, err := app.FindFirstRecordByData("wallet_actions", "canonified_name", path.Base(action))
	require.NoError(t, err)
	provenance.WorkflowID = "authored"
	provenance.YAMLSHA256 = actionauthor.CodeSHA256(record.GetString("code"))
	encoded, err := json.Marshal(provenance)
	require.NoError(t, err)
	record.Set("authoring_provenance", string(encoded))
	require.NoError(t, app.Save(record))
}

// seedForeignAction adds an unpublished action of userB's organization and
// returns its canonified path, which userA's sessions cannot start from.
func seedForeignAction(t *testing.T, app core.App) string {
	t.Helper()
	org, err := app.FindFirstRecordByData("organizations", "name", "userB's organization")
	require.NoError(t, err)
	save := func(collection string, fields map[string]any) *core.Record {
		c, err := app.FindCollectionByNameOrId(collection)
		require.NoError(t, err)
		record := core.NewRecord(c)
		for key, value := range fields {
			record.Set(key, value)
		}
		require.NoError(t, app.Save(record))
		return record
	}
	wallet := save("wallets", map[string]any{"owner": org.Id, "name": "Foreign wallet"})
	action := save("wallet_actions", map[string]any{
		"owner":    org.Id,
		"wallet":   wallet.Id,
		"name":     "Foreign onboarding",
		"code":     "appId: eu.wallet\n---\n- launchApp\n",
		"category": "onboarding",
	})
	return org.GetString("canonified_name") + "/" + wallet.GetString("canonified_name") + "/" +
		action.GetString("canonified_name")
}

// foreignPlan is plan starting from an action the session's organization
// cannot use.
func foreignPlan(t *testing.T, app core.App, plan actionauthor.Spec) actionauthor.Spec {
	t.Helper()
	foreign := seedForeignAction(t, app)
	plan.Prerequisites = []actionauthor.PrerequisiteSpec{{Action: foreign}}
	return plan
}

func TestGenerateActionAuthorParametersChecksTheSentPlan(t *testing.T) {
	setFCAFTestEnv(t)
	app, session, _ := authorSaveFixture(t)
	caller := authorTestCaller()
	plan := actionauthor.Spec{
		Slot: "other",
		Parameters: []actionauthor.ParameterSpec{{
			Name:   "PIN",
			Source: actionauthor.SourceSpec{Kind: actionauthor.SourceLiteral, Value: "123456"},
		}},
	}
	generate := func(plan actionauthor.Spec) (GenerateActionAuthorParametersOutput, error) {
		a := NewGenerateActionAuthorParametersActivity(app)
		a.authorSessionLookup = buildSessionLookup(t, app, session).lookup()
		return a.generate(t.Context(), caller, GenerateActionAuthorParametersInput{
			Scope: ParameterScopeCandidate,
			Plan:  plan,
		})
	}

	output, err := generate(plan)
	require.NoError(t, err)
	require.Equal(t, map[string]string{"PIN": "123456"}, output.Values)

	_, err = generate(actionauthor.Spec{})
	requireActivityError(t, err, errorcodes.MissingOrInvalidPayload, true)
	require.ErrorContains(t, err, "no plan: describe the action with describe_action")

	foreign := foreignPlan(t, app, plan)
	_, err = generate(foreign)
	requireActivityError(t, err, errorcodes.MissingOrInvalidPayload, true)
	require.ErrorContains(t, err, foreign.Prerequisites[0].Action+" not found")
}

func TestCheckActionAuthorProtocolOutcomeChecksTheSentPlan(t *testing.T) {
	setFCAFTestEnv(t)
	app, session, _ := authorSaveFixture(t)
	caller := authorTestCaller()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "done"})
	}))
	t.Cleanup(server.Close)
	plan := actionauthor.Spec{
		Slot: "other",
		Parameters: []actionauthor.ParameterSpec{{
			Name: "deeplink",
			Source: actionauthor.SourceSpec{
				Kind: actionauthor.SourceHTTP,
				Request: &actionauthor.HTTPSourceRequest{
					Method: http.MethodPost,
					URL:    server.URL + "/sessions",
				},
				ValuePath: "deeplink",
				Status: &actionauthor.StatusSpec{
					URL:     server.URL + "/sessions/1",
					Path:    "status",
					Success: []string{"done"},
				},
			},
		}},
	}
	check := func(plan actionauthor.Spec) (CheckActionAuthorProtocolOutcomeOutput, error) {
		a := NewCheckActionAuthorProtocolOutcomeActivity(app)
		a.authorSessionLookup = buildSessionLookup(t, app, session).lookup()
		a.transport = server.Client().Transport
		return a.check(t.Context(), caller, CheckActionAuthorProtocolOutcomeInput{
			Parameter: "deeplink",
			Plan:      plan,
		})
	}

	output, err := check(plan)
	require.NoError(t, err)
	require.Equal(t, CheckActionAuthorProtocolOutcomeOutput{
		Reached:  true,
		Status:   "done",
		Expected: []string{"done"},
	}, output)

	_, err = check(actionauthor.Spec{})
	requireActivityError(t, err, errorcodes.MissingOrInvalidPayload, true)
	require.ErrorContains(t, err, "no plan: describe the action with describe_action")

	foreign := foreignPlan(t, app, plan)
	_, err = check(foreign)
	requireActivityError(t, err, errorcodes.MissingOrInvalidPayload, true)
	require.ErrorContains(t, err, foreign.Prerequisites[0].Action+" not found")
}

func TestSaveAuthoredWalletActionChecksTheSentPlan(t *testing.T) {
	setFCAFTestEnv(t)
	app, session, namespace := authorSaveFixture(t)
	build, err := actionauthor.Resolve(app, namespace, session)
	require.NoError(t, err)
	caller := authorTestCaller()
	plan := actionauthor.Spec{
		Slot: "other",
		Parameters: []actionauthor.ParameterSpec{{
			Name:   "PIN",
			Source: actionauthor.SourceSpec{Kind: actionauthor.SourceLiteral, Value: "123456"},
		}},
	}
	normalized := plan
	normalized.Outcome = actionauthor.OutcomeSuccess
	code := "appId: eu.wallet\n---\n- launchApp\n- inputText: ${PIN}\n" +
		"- assertVisible: Home\n- takeScreenshot: home\n"
	approval := func(planSHA256 string) string {
		token, err := actionauthor.SignApproval(app, actionauthor.Approval{
			AuthorWorkflowID: caller.WorkflowID,
			CandidateSHA256:  actionauthor.CodeSHA256(code),
			ApproverID:       session.ActorID,
			ApprovedAt:       time.Now().Unix(),
			PlanSHA256:       planSHA256,
			Key:              "a1",
		})
		require.NoError(t, err)
		return token
	}
	request := func(plan actionauthor.Spec, approvalToken string) actionauthor.SaveRequest {
		return actionauthor.SaveRequest{
			Name:            "Planned action",
			Code:            code,
			CandidateSHA256: actionauthor.CodeSHA256(code),
			InstallerSHA256: build.InstallerSHA256,
			PackageID:       "eu.wallet",
			Approval:        approvalToken,
			Spec:            plan,
			BatchKey:        "a1",
		}
	}
	save := func(payload actionauthor.SaveRequest) (actionauthor.Receipt, error) {
		return buildSessionLookup(t, app, session).activity(t, app).
			save(t.Context(), caller, payload)
	}
	approved := approval(actionauthor.PlanSHA256(normalized))

	_, err = save(request(actionauthor.Spec{}, approved))
	requireActivityError(t, err, errorcodes.MissingOrInvalidPayload, true)
	require.ErrorContains(t, err, "no plan: describe the action with describe_action")

	foreign := foreignPlan(t, app, plan)
	_, err = save(request(foreign, approved))
	requireActivityError(t, err, errorcodes.MissingOrInvalidPayload, true)
	require.ErrorContains(t, err, foreign.Prerequisites[0].Action+" not found")

	_, err = save(request(plan, approval(actionauthor.PlanSHA256(plan))))
	requireActivityError(t, err, errorcodes.RecordNotAccessible, true)
	require.ErrorContains(t, err, "approval is for another plan")

	receipt, err := save(request(plan, approved))
	require.NoError(t, err)
	require.True(t, receipt.Created)
	require.Equal(t, "other", receipt.Provenance.Slot)
	require.Equal(t, []actionauthor.ProvenanceParameter{{Name: "PIN", Kind: "literal"}},
		receipt.Provenance.Parameters)
}

func TestSaveAuthoredWalletActionReplacesInPlace(t *testing.T) {
	setFCAFTestEnv(t)
	app, session, namespace := authorSaveFixture(t)
	build, err := actionauthor.Resolve(app, namespace, session)
	require.NoError(t, err)
	caller := authorTestCaller()
	oldCode := "appId: eu.wallet\n---\n- launchApp\n"
	target := seedAuthorAction(t, app, session, "Onboarding", oldCode)
	code := "appId: eu.wallet\n---\n- launchApp\n- assertVisible: Home\n- takeScreenshot: home\n"
	// The agent sends the plan without the hash; the check fills it, and
	// the approval binds it.
	plan := actionauthor.Spec{
		Slot:     "onboarding",
		Replaces: &actionauthor.ReplaceSpec{Action: target},
	}
	normalized := actionauthor.Spec{
		Slot:    "onboarding",
		Outcome: actionauthor.OutcomeSuccess,
		Replaces: &actionauthor.ReplaceSpec{
			Action:     target,
			CodeSHA256: actionauthor.CodeSHA256(oldCode),
		},
	}
	token, err := actionauthor.SignApproval(app, actionauthor.Approval{
		AuthorWorkflowID: caller.WorkflowID,
		CandidateSHA256:  actionauthor.CodeSHA256(code),
		ApproverID:       session.ActorID,
		ApprovedAt:       time.Now().Unix(),
		PlanSHA256:       actionauthor.PlanSHA256(normalized),
		Key:              "a1",
	})
	require.NoError(t, err)
	request := func(plan actionauthor.Spec) actionauthor.SaveRequest {
		return actionauthor.SaveRequest{
			Name:            "Onboarding",
			Code:            code,
			CandidateSHA256: actionauthor.CodeSHA256(code),
			InstallerSHA256: build.InstallerSHA256,
			PackageID:       "eu.wallet",
			Approval:        token,
			Spec:            plan,
			BatchKey:        "a1",
		}
	}
	save := func(payload actionauthor.SaveRequest) (actionauthor.Receipt, error) {
		return buildSessionLookup(t, app, session).activity(t, app).
			save(t.Context(), caller, payload)
	}

	stale := normalized
	stale.Replaces = &actionauthor.ReplaceSpec{
		Action:     target,
		CodeSHA256: actionauthor.CodeSHA256("older code"),
	}
	_, err = save(request(stale))
	requireActivityError(t, err, errorcodes.MissingOrInvalidPayload, true)
	require.ErrorContains(t, err, "changed since the plan was checked")

	receipt, err := save(request(plan))
	require.NoError(t, err)
	require.True(t, receipt.Replaced)
	require.False(t, receipt.Created)
	record, err := app.FindFirstRecordByData("wallet_actions", "canonified_name", path.Base(target))
	require.NoError(t, err)
	require.Equal(t, receipt.RecordID, record.Id)
	require.Equal(t, code, record.GetString("code"))

	// An activity retry with the plan the agent stored returns the same receipt.
	retried, err := save(request(normalized))
	require.NoError(t, err)
	require.Equal(t, receipt, retried)
}

func TestSaveAuthoredWalletActionResolvesCandidatePrerequisites(t *testing.T) {
	setFCAFTestEnv(t)
	app, session, namespace := authorSaveFixture(t)
	build, err := actionauthor.Resolve(app, namespace, session)
	require.NoError(t, err)
	caller := authorTestCaller()
	code := "appId: eu.wallet\n---\n- launchApp\n- assertVisible: Home\n- takeScreenshot: home\n"
	save := func(
		key, name string,
		plan actionauthor.Spec,
		candidates map[string]string,
	) (actionauthor.Receipt, error) {
		normalized := plan
		require.NoError(t, normalized.Normalize())
		token, err := actionauthor.SignApproval(app, actionauthor.Approval{
			AuthorWorkflowID: caller.WorkflowID,
			CandidateSHA256:  actionauthor.CodeSHA256(code),
			ApproverID:       session.ActorID,
			ApprovedAt:       time.Now().Unix(),
			PlanSHA256:       actionauthor.PlanSHA256(normalized),
			Key:              key,
		})
		require.NoError(t, err)
		return buildSessionLookup(t, app, session).activity(t, app).
			save(t.Context(), caller, actionauthor.SaveRequest{
				Name:            name,
				Code:            code,
				CandidateSHA256: actionauthor.CodeSHA256(code),
				InstallerSHA256: build.InstallerSHA256,
				PackageID:       "eu.wallet",
				Approval:        token,
				Spec:            plan,
				BatchKey:        key,
				Candidates:      candidates,
			})
	}
	onboarding, err := save("a1", "Batch onboarding", actionauthor.Spec{Slot: "onboarding"}, nil)
	require.NoError(t, err)
	record, err := app.FindRecordById("wallet_actions", onboarding.RecordID)
	require.NoError(t, err)
	selection, err := actionauthor.Select(app, namespace, session)
	require.NoError(t, err)
	onboardingPath := selection.Organization.GetString("canonified_name") + "/" +
		selection.Wallet.GetString("canonified_name") + "/" + record.GetString("canonified_name")

	// The approval binds the plan as reviewed, with the candidate unresolved.
	receipt, err := save("a2", "Batch other", actionauthor.Spec{
		Slot:          "other",
		Prerequisites: []actionauthor.PrerequisiteSpec{{Candidate: "a1"}},
	}, map[string]string{"a1": onboarding.RecordID})
	require.NoError(t, err)
	require.True(t, receipt.Created)
	require.Equal(t, []string{onboardingPath}, receipt.Provenance.Prerequisites)
	require.Equal(t, "a2", receipt.Provenance.BatchKey)
}

func TestListActionAuthorWalletActions(t *testing.T) {
	setFCAFTestEnv(t)
	app, session, _ := authorSaveFixture(t)
	caller := authorTestCaller()
	onboarding := seedAuthorAction(
		t,
		app,
		session,
		"Onboarding",
		"appId: eu.wallet\n---\n- launchApp\n",
	)
	getPID := seedAuthorAction(t, app, session, "Get PID", "appId: eu.wallet\n---\n- back\n")
	selection, err := actionauthor.Select(app, "", session)
	require.NoError(t, err)
	credentialPath := seedOwnCredential(t, app, selection.Organization.Id)
	recordProvenance(t, app, getPID, actionauthor.Provenance{
		Prerequisites: []string{onboarding},
		Parameters: []actionauthor.ProvenanceParameter{
			{Name: "deeplink", Kind: actionauthor.SourceCredentialOffer, Source: credentialPath},
			{Name: "pin", Kind: actionauthor.SourceLiteral},
			// A missing source is left out.
			{Name: "request", Kind: actionauthor.SourceUseCaseVerification, Source: "org/v/age"},
		},
	})
	other, err := app.FindFirstRecordByData("organizations", "name", "userB's organization")
	require.NoError(t, err)
	collection, err := app.FindCollectionByNameOrId("wallet_actions")
	require.NoError(t, err)
	published := core.NewRecord(collection)
	published.Set("owner", other.Id)
	published.Set("wallet", selection.Wallet.Id)
	published.Set("name", "Published PID")
	published.Set("code", "appId: eu.wallet\n---\n- back\n")
	published.Set("category", "onboarding")
	published.Set("published", true)
	require.NoError(t, app.Save(published))
	a := NewListActionAuthorWalletActionsActivity(app)
	list := func(category string) (ListActionAuthorWalletActionsOutput, error) {
		a.authorSessionLookup = buildSessionLookup(t, app, session).lookup()
		return a.list(t.Context(), caller, ListActionAuthorWalletActionsInput{Category: category})
	}

	output, err := list("")
	require.NoError(t, err)
	require.Equal(t, []actionauthor.WalletAction{{
		Path:       getPID,
		Name:       "Get PID",
		Category:   "onboarding",
		Owned:      true,
		Parameters: []string{},
		StartsFrom: []string{onboarding},
		ParameterSources: []actionauthor.ParameterSource{
			{Name: "deeplink", Kind: actionauthor.SourceCredentialOffer, Source: credentialPath},
		},
	}, {
		Path:             onboarding,
		Name:             "Onboarding",
		Category:         "onboarding",
		Owned:            true,
		Parameters:       []string{},
		StartsFrom:       []string{},
		ParameterSources: []actionauthor.ParameterSource{},
	}, {
		Path:             path.Dir(onboarding) + "/" + published.GetString("canonified_name"),
		Name:             "Published PID",
		Category:         "onboarding",
		Published:        true,
		Parameters:       []string{},
		StartsFrom:       []string{},
		ParameterSources: []actionauthor.ParameterSource{},
	}}, output.Actions)
	encoded, err := json.Marshal(output.Actions[0])
	require.NoError(t, err)
	require.Contains(
		t,
		string(encoded),
		`"parameter_sources":[{"name":"deeplink","kind":"credential_offer","source":"`+credentialPath+`"}]`,
	)
	encoded, err = json.Marshal(output.Actions[1])
	require.NoError(t, err)
	require.Contains(t, string(encoded), `"starts_from":[]`)
	require.Contains(t, string(encoded), `"parameter_sources":[]`)
	require.Contains(t, string(encoded), `"owned":true`)

	output, err = list("onboarding")
	require.NoError(t, err)
	require.Len(t, output.Actions, 3)

	output, err = list("verify-credential")
	require.NoError(t, err)
	require.Equal(t, []actionauthor.WalletAction{}, output.Actions)
}

// seedOwnCredential saves an unpublished credential of the organization
// orgID and returns its canonified path.
func seedOwnCredential(t *testing.T, app core.App, orgID string) string {
	t.Helper()
	save := func(collection string, fields map[string]any) *core.Record {
		c, err := app.FindCollectionByNameOrId(collection)
		require.NoError(t, err)
		record := core.NewRecord(c)
		for key, value := range fields {
			record.Set(key, value)
		}
		require.NoError(t, app.SaveNoValidate(record))
		return record
	}
	issuer := save("credential_issuers", map[string]any{
		"owner": orgID,
		"name":  "Listed source issuer",
		"url":   "https://issuer.listed-source.test/",
	})
	credential := save("credentials", map[string]any{
		"owner":             orgID,
		"credential_issuer": issuer.Id,
		"name":              "listed-pid",
	})
	credentialPath, err := canonify.BuildPath(
		app,
		credential,
		canonify.CanonifyPaths["credentials"],
		credential.GetString("canonified_name"),
	)
	require.NoError(t, err)
	return credentialPath
}

func TestCheckActionAuthorPlan(t *testing.T) {
	setFCAFTestEnv(t)
	app, session, namespace := authorSaveFixture(t)
	caller := authorTestCaller()
	onboarding := seedAuthorAction(
		t,
		app,
		session,
		"Onboarding",
		"appId: eu.wallet\n---\n- launchApp\n",
	)
	check := func(plan actionauthor.Spec) (CheckActionAuthorPlanOutput, error) {
		a := NewCheckActionAuthorPlanActivity(app)
		a.authorSessionLookup = buildSessionLookup(t, app, session).lookup()
		return a.check(t.Context(), caller, CheckActionAuthorPlanInput{
			Plan:      plan,
			PackageID: "eu.wallet",
		})
	}
	problems := func(problems ...string) CheckActionAuthorPlanOutput {
		return CheckActionAuthorPlanOutput{
			Problems:      problems,
			Summary:       []string{},
			Prerequisites: []actionauthor.ResolvedPrerequisite{},
			Parameters:    []actionauthor.ParameterInfo{},
			AppIDs:        []string{},
			StoreLinks:    []string{},
		}
	}
	resolved := []actionauthor.ResolvedPrerequisite{{
		Action:     onboarding,
		Name:       "Onboarding",
		Code:       "appId: eu.wallet\n---\n- launchApp\n",
		Parameters: actionauthor.ActionParameters("appId: eu.wallet\n---\n- launchApp\n"),
	}}
	plan := actionauthor.Spec{
		Slot:          "get-credential",
		Prerequisites: []actionauthor.PrerequisiteSpec{{Action: "/" + onboarding}},
		Parameters: []actionauthor.ParameterSpec{{
			Name:   "PIN",
			Source: actionauthor.SourceSpec{Kind: actionauthor.SourceLiteral, Value: "123456"},
		}},
	}

	output, err := check(plan)
	require.NoError(t, err)
	normalized := plan
	normalized.Outcome = actionauthor.OutcomeSuccess
	normalized.Prerequisites = []actionauthor.PrerequisiteSpec{{Action: onboarding}}
	accepted := CheckActionAuthorPlanOutput{
		Problems: []string{},
		Plan:     &normalized,
		Summary: []string{
			"Category: get-credential-generic",
			"Outcome: success",
			"Starts from: Onboarding (" + onboarding + ")",
			"${PIN}: the fixed value \"123456\"",
		},
		Prerequisites: resolved,
		Parameters:    actionauthor.ParameterInfos(normalized),
		AppIDs:        []string{"eu.wallet"},
		StoreLinks:    []string{},
	}
	require.Equal(t, accepted, output)
	require.Len(t, output.Parameters, 1)

	output, err = check(actionauthor.Spec{Slot: "get-credential"})
	require.NoError(t, err)
	require.Equal(t, problems(
		"prerequisites: the get-credential slot needs at least one prerequisite",
	), output)
	encoded, err := json.Marshal(output)
	require.NoError(t, err)
	require.JSONEq(t, `{"problems": ["prerequisites: the get-credential slot needs at least `+
		`one prerequisite"], "plan": null, "summary": [], "prerequisites": [], "parameters": [], `+
		`"replaces": null, "app_ids": [], "store_links": [], "header_app_id": ""}`,
		string(encoded))

	missing := plan
	missing.Prerequisites = []actionauthor.PrerequisiteSpec{{Action: namespace + "/x/y"}}
	output, err = check(missing)
	require.NoError(t, err)
	require.Equal(t, problems(namespace+"/x/y not found"), output)

	getPID := seedAuthorAction(t, app, session, "Get PID", "appId: eu.wallet\n---\n- back\n")
	recordStartsFrom(t, app, getPID, onboarding)
	unchained := plan
	unchained.Prerequisites = []actionauthor.PrerequisiteSpec{{Action: getPID}}
	output, err = check(unchained)
	require.NoError(t, err)
	missingStart := problems(
		"prerequisite " + getPID + " starts from " + onboarding + ": list it before " + getPID,
	)
	missingStart.MissingStart = &CheckActionAuthorPlanMissingStart{
		Action: getPID,
		Start:  onboarding,
	}
	require.Equal(t, missingStart, output)

	wait := actionauthor.Spec{
		Slot:          "other",
		Outcome:       actionauthor.OutcomeWait,
		WaitSeconds:   240,
		Prerequisites: []actionauthor.PrerequisiteSpec{{Action: onboarding}},
	}
	output, err = check(wait)
	require.NoError(t, err)
	require.Equal(t, CheckActionAuthorPlanOutput{
		Problems: []string{},
		Plan:     &wait,
		Summary: []string{
			"Category: other",
			"Outcome: waits 240 s",
			"Starts from: Onboarding (" + onboarding + ")",
		},
		Prerequisites: resolved,
		Parameters:    []actionauthor.ParameterInfo{},
		AppIDs:        []string{"eu.wallet"},
		StoreLinks:    []string{},
	}, output)

	wait.WaitSeconds = 0
	output, err = check(wait)
	require.NoError(t, err)
	require.Equal(t, problems("wait_seconds: must be 1-600 for the wait outcome"), output)

	// A plan replacing an action gets its current code and the hash the
	// approval binds.
	onboardingCode := "appId: eu.wallet\n---\n- launchApp\n"
	replace := actionauthor.Spec{
		Slot:     "onboarding",
		Replaces: &actionauthor.ReplaceSpec{Action: "/" + onboarding},
	}
	output, err = check(replace)
	require.NoError(t, err)
	require.Equal(t, CheckActionAuthorPlanOutput{
		Problems: []string{},
		Plan: &actionauthor.Spec{
			Slot:    "onboarding",
			Outcome: actionauthor.OutcomeSuccess,
			Replaces: &actionauthor.ReplaceSpec{
				Action:     onboarding,
				CodeSHA256: actionauthor.CodeSHA256(onboardingCode),
			},
		},
		Summary: []string{
			"Category: onboarding",
			"Replaces: Onboarding (" + onboarding + ")",
			"Outcome: success",
			"Starts from: a freshly installed app",
		},
		Prerequisites: []actionauthor.ResolvedPrerequisite{},
		Parameters:    []actionauthor.ParameterInfo{},
		Replaces: &actionauthor.ReplaceTarget{
			Action:   onboarding,
			Name:     "Onboarding",
			Category: "onboarding",
			Code:     onboardingCode,
		},
		AppIDs:     []string{"eu.wallet"},
		StoreLinks: []string{},
	}, output)

	replace.Slot = "other"
	output, err = check(replace)
	require.NoError(t, err)
	require.Equal(t, problems("replaces: "+onboarding+
		" is a onboarding action; describe it with the slot of that category"), output)

	// Without the session's app the plan has no apps or store pages.
	a := NewCheckActionAuthorPlanActivity(app)
	a.authorSessionLookup = buildSessionLookup(t, app, session).lookup()
	output, err = a.check(t.Context(), caller, CheckActionAuthorPlanInput{
		Plan: actionauthor.Spec{Slot: "onboarding"},
	})
	require.NoError(t, err)
	require.Empty(t, output.Problems)
	encoded, err = json.Marshal(output)
	require.NoError(t, err)
	require.Contains(t, string(encoded), `"app_ids":[],"store_links":[],"header_app_id":""`)

	// Candidate prerequisites are checked against the session's candidates.
	candidates := map[string][]string{"a1": {}, "a2": {"a1"}}
	unordered := plan
	unordered.Prerequisites = []actionauthor.PrerequisiteSpec{{Candidate: "a2"}}
	for key, want := range map[string]string{
		"a3": "prerequisite a2 starts from a1: list it before a2",
		"a1": "prerequisite a2 starts from this action",
	} {
		a := NewCheckActionAuthorPlanActivity(app)
		a.authorSessionLookup = buildSessionLookup(t, app, session).lookup()
		output, err = a.check(t.Context(), caller, CheckActionAuthorPlanInput{
			Plan:       unordered,
			PackageID:  "eu.wallet",
			Key:        key,
			Candidates: candidates,
		})
		require.NoError(t, err)
		require.Equal(t, problems(want), output, key)
	}

	// An FCAF plan names the package its header appId must name.
	serveTestCaptureTwins(t)
	scope := testFCAFScope(t)
	fcafCheck := func(role string) CheckActionAuthorPlanOutput {
		t.Helper()
		described, err := describeFCAFRole(t.Context(), scope, role, "")
		require.NoError(t, err)
		rolePlan := described.Plan
		if rolePlan == nil {
			rolePlan = &described.Fixtures[0].Plan
		}
		a := NewCheckActionAuthorPlanActivity(app)
		a.authorSessionLookup = fcafSessionLookup(t, app, session).lookup()
		output, err := a.check(t.Context(), caller, CheckActionAuthorPlanInput{
			Plan:       withStarts(*rolePlan, described.StartsFrom),
			PackageID:  "eu.wallet",
			Key:        "a3",
			Candidates: candidates,
		})
		require.NoError(t, err)
		require.Empty(t, output.Problems)
		return output
	}
	require.Equal(t, "com.android.chrome", fcafCheck("fcaf-dc-api-present").HeaderAppID)
	require.Equal(t, "eu.wallet", fcafCheck("fcaf-reset-and-onboard").HeaderAppID)
}

func TestResolveActionAuthorReference(t *testing.T) {
	setFCAFTestEnv(t)
	app, session, _ := authorSaveFixture(t)
	caller := authorTestCaller()
	credential := seedDynamicCredential(t, app, session)
	offer, err := json.Marshal(map[string]any{
		"credential_issuer":            "https://issuer.example.test",
		"credential_configuration_ids": []string{"Authoring PID"},
	})
	require.NoError(t, err)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(offer)
	}))
	t.Cleanup(server.Close)
	a := NewResolveActionAuthorReferenceActivity(app)
	a.authorSessionLookup = buildSessionLookup(t, app, session).lookup()
	a.transport = server.Client().Transport

	resolution, err := a.resolve(t.Context(), caller, ResolveActionAuthorReferenceInput{
		Text: "openid-credential-offer://?" +
			url.Values{"credential_offer_uri": {server.URL + "/offer"}}.Encode(),
	})
	require.NoError(t, err)
	require.Equal(t, actionauthor.ReferenceResolution{
		Kind: actionauthor.ReferenceCredentialOffer,
		Sources: []actionauthor.ReferenceSource{{
			Label: "Authoring PID",
			Source: actionauthor.SourceSpec{
				Kind:       actionauthor.SourceCredentialOffer,
				Identifier: credential,
			},
		}},
		Decoded: map[string]string{
			"credential_issuer":            "https://issuer.example.test",
			"credential_configuration_ids": "Authoring PID",
		},
	}, resolution)
}

func TestActionAuthorPlanActivitiesRejectCallersOutsideASession(t *testing.T) {
	for name, a := range map[string]workflowengine.ExecutableActivity{
		"list":      NewListActionAuthorWalletActionsActivity(nil),
		"check":     NewCheckActionAuthorPlanActivity(nil),
		"code":      NewCheckActionAuthorCodeActivity(nil),
		"reference": NewResolveActionAuthorReferenceActivity(nil),
	} {
		// The test environment's caller is a workflow of another type.
		_, err := executeActivity(t, a, map[string]any{})
		requireActivityError(t, err, errorcodes.RecordNotAccessible, true)
		require.ErrorContains(t, err, "caller is not an action author session agent", name)

		_, err = executeActivity(t, a, "not a request")
		requireActivityError(t, err, errorcodes.MissingOrInvalidPayload, false)
	}
}

func TestCheckActionAuthorCode(t *testing.T) {
	setFCAFTestEnv(t)
	app, session, _ := authorSaveFixture(t)
	check := func(payload CheckActionAuthorCodeInput) CheckActionAuthorCodeOutput {
		t.Helper()
		a := NewCheckActionAuthorCodeActivity(app)
		a.authorSessionLookup = buildSessionLookup(t, app, session).lookup()
		output, err := a.check(t.Context(), authorTestCaller(), payload)
		require.NoError(t, err)
		return output
	}
	other := actionauthor.Spec{Slot: "other"}
	const valid = "appId: eu.wallet\n---\n- launchApp\n- assertVisible: \"Welcome\"\n"

	output := check(CheckActionAuthorCodeInput{Plan: other, PackageID: "eu.wallet", Code: valid})
	require.Equal(t, CheckActionAuthorCodeOutput{Problems: []string{}}, output)
	encoded, err := json.Marshal(output)
	require.NoError(t, err)
	require.JSONEq(t, `{"problems": []}`, string(encoded))

	require.Equal(t, []string{"commands[1]: command `runScript` is not allowed"}, check(
		CheckActionAuthorCodeInput{
			Plan:      other,
			PackageID: "eu.wallet",
			Code: "appId: eu.wallet\n---\n- launchApp\n- runScript: x.js\n" +
				"- assertVisible: \"Welcome\"\n",
		},
	).Problems)

	// An invalid plan is the single problem.
	problems := check(CheckActionAuthorCodeInput{
		Plan:      actionauthor.Spec{Slot: "bogus"},
		PackageID: "eu.wallet",
		Code:      valid,
	}).Problems
	require.Len(t, problems, 1)
	require.True(t, strings.HasPrefix(problems[0], "slot: must be one of"), problems[0])
	require.Equal(t, []string{"fcaf_role needs an FCAF session"}, check(CheckActionAuthorCodeInput{
		Plan: actionauthor.Spec{
			Slot:     "other",
			FCAFRole: "fcaf-expect-no-matching-document",
		},
		PackageID: "eu.wallet",
		Code:      valid,
	}).Problems)

	// Exploring without an action, a flow may target only the session's app,
	// and needs no final assertion.
	require.Equal(t, []string{}, check(CheckActionAuthorCodeInput{
		PackageID:   "eu.wallet",
		Code:        "appId: eu.wallet\n---\n- tapOn: Next\n",
		Exploration: true,
	}).Problems)
	require.Equal(t, []string{"header appId must be 'eu.wallet', found 'com.example.other'"},
		check(CheckActionAuthorCodeInput{
			PackageID:   "eu.wallet",
			Code:        "appId: com.example.other\n---\n- tapOn: Next\n",
			Exploration: true,
		}).Problems)
}
