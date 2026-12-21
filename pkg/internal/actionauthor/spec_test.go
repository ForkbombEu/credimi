// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package actionauthor

import (
	"encoding/json"
	"path"
	"strings"
	"testing"

	"github.com/forkbombeu/credimi/pkg/internal/canonify"
	"github.com/pocketbase/pocketbase/core"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func httpSource() SourceSpec {
	return SourceSpec{
		Kind: SourceHTTP,
		Request: &HTTPSourceRequest{
			Method:  "POST",
			URL:     "https://test-issuer-verifier.credimi.io/sessions",
			Headers: map[string]string{"Content-Type": "application/json"},
			Body:    map[string]any{"credential_configuration_id": "pid"},
		},
		ValuePath: "deeplink",
		Captures:  map[string]string{"session_id": "session_id"},
		Status: &StatusSpec{
			URL:       "https://test-issuer-verifier.credimi.io/sessions/${session_id}",
			Path:      "status",
			Success:   []string{"done"},
			Rejection: []string{"refused"},
		},
	}
}

func validSpec() Spec {
	return Spec{
		Slot:          "get-credential",
		Prerequisites: []PrerequisiteSpec{{Action: "org/wallet/onboarding"}},
		Parameters:    []ParameterSpec{{Name: "deeplink", Source: httpSource()}},
	}
}

func TestSpecNormalize(t *testing.T) {
	tests := []struct {
		name    string
		edit    func(*Spec)
		message string
	}{
		{name: "valid", edit: func(*Spec) {}},
		{
			name: "onboarding",
			edit: func(s *Spec) { *s = Spec{Slot: "onboarding"} },
		},
		{
			name: "install-app",
			edit: func(s *Spec) { *s = Spec{Slot: "install-app"} },
		},
		{
			name:    "install-app prerequisites",
			edit:    func(s *Spec) { s.Slot = "install-app"; s.Parameters = nil },
			message: "prerequisites: the install-app slot takes no prerequisites",
		},
		{
			name:    "unknown slot",
			edit:    func(s *Spec) { s.Slot = "uninstall-app" },
			message: "slot: must be one of get-credential, get-credential-specific, install-app, onboarding, other, verify-credential",
		},
		{
			name:    "unknown outcome",
			edit:    func(s *Spec) { s.Outcome = "maybe" },
			message: "outcome: must be success, rejection, wait or tolerant",
		},
		{
			name:    "tolerant without fcaf_role",
			edit:    func(s *Spec) { s.Outcome = OutcomeTolerant },
			message: "outcome: tolerant is only for FCAF roles",
		},
		{
			name: "tolerant FCAF role",
			edit: func(s *Spec) { s.Outcome = OutcomeTolerant; s.FCAFRole = " fcaf-observe-request " },
		},
		{
			name:    "fcaf_role not a role name",
			edit:    func(s *Spec) { s.FCAFRole = "FCAF Role" },
			message: "fcaf_role: must be an FCAF role name",
		},
		{
			name:    "onboarding rejection",
			edit:    func(s *Spec) { *s = Spec{Slot: "onboarding", Outcome: OutcomeRejection} },
			message: "outcome: the onboarding slot has no rejection outcome",
		},
		{
			name: "wait",
			edit: func(s *Spec) {
				*s = Spec{Slot: "other", Outcome: OutcomeWait, WaitSeconds: 240,
					Prerequisites: []PrerequisiteSpec{{Action: "org/wallet/onboarding"}}}
			},
		},
		{
			name:    "wait on another slot",
			edit:    func(s *Spec) { s.Outcome = OutcomeWait; s.WaitSeconds = 20; s.Parameters = nil },
			message: "outcome: the get-credential slot has no wait outcome",
		},
		{
			name:    "wait without a duration",
			edit:    func(s *Spec) { *s = Spec{Slot: "other", Outcome: OutcomeWait} },
			message: "wait_seconds: must be 1-600 for the wait outcome",
		},
		{
			name: "wait too long",
			edit: func(s *Spec) {
				*s = Spec{Slot: "other", Outcome: OutcomeWait, WaitSeconds: 601}
			},
			message: "wait_seconds: must be 1-600 for the wait outcome",
		},
		{
			name: "wait with parameters",
			edit: func(s *Spec) {
				s.Slot, s.Outcome, s.WaitSeconds = "other", OutcomeWait, 20
			},
			message: "parameters: a wait action takes no parameters",
		},
		{
			name:    "wait seconds without the wait outcome",
			edit:    func(s *Spec) { s.WaitSeconds = 20 },
			message: "wait_seconds: only the wait outcome takes a wait",
		},
		{
			name: "wait with an invalid prerequisite parameter",
			edit: func(s *Spec) {
				*s = Spec{Slot: "other", Outcome: OutcomeWait, WaitSeconds: 20,
					Prerequisites: []PrerequisiteSpec{
						{
							Action: "org/wallet/onboarding",
							Parameters: []ParameterSpec{
								{Name: "1x", Source: SourceSpec{Kind: SourceLiteral, Value: "x"}},
							},
						},
					}}
			},
			message: "prerequisites[0].parameters[0].name: must match ^[A-Za-z][A-Za-z0-9_]{0,63}$",
		},
		{
			name: "onboarding prerequisites",
			edit: func(s *Spec) {
				*s = Spec{Slot: "onboarding", Prerequisites: []PrerequisiteSpec{{Action: "a/b/c"}}}
			},
			message: "prerequisites: the onboarding slot takes no prerequisites",
		},
		{
			name:    "missing prerequisites",
			edit:    func(s *Spec) { s.Prerequisites = nil },
			message: "prerequisites: the get-credential slot needs at least one prerequisite",
		},
		{
			name: "optional prerequisites",
			edit: func(s *Spec) { s.Slot = "other"; s.Prerequisites = nil },
		},
		{
			name: "too many prerequisites",
			edit: func(s *Spec) {
				s.Prerequisites = make([]PrerequisiteSpec, 6)
				for i := range s.Prerequisites {
					s.Prerequisites[i].Action = "a/b/c"
				}
			},
			message: "prerequisites: at most 5",
		},
		{
			name:    "empty prerequisite",
			edit:    func(s *Spec) { s.Prerequisites[0].Action = " " },
			message: "prerequisites[0].action: required",
		},
		{
			name:    "bad parameter name",
			edit:    func(s *Spec) { s.Parameters[0].Name = "1deeplink" },
			message: "parameters[0].name: must match ^[A-Za-z][A-Za-z0-9_]{0,63}$",
		},
		{
			name: "duplicate parameter",
			edit: func(s *Spec) {
				s.Parameters = append(s.Parameters, ParameterSpec{
					Name:   "deeplink",
					Source: SourceSpec{Kind: SourceLiteral, Value: "x"},
				})
			},
			message: "parameters[1].name: duplicate name deeplink",
		},
		{
			name: "too many parameters",
			edit: func(s *Spec) {
				for i := range 8 {
					s.Parameters = append(s.Parameters, ParameterSpec{
						Name:   "p" + strings.Repeat("x", i),
						Source: SourceSpec{Kind: SourceLiteral, Value: "x"},
					})
				}
			},
			message: "parameters: at most 8",
		},
		{
			name: "prerequisite parameter name",
			edit: func(s *Spec) {
				s.Prerequisites[0].Parameters = []ParameterSpec{
					{Name: "", Source: SourceSpec{Kind: SourceLiteral, Value: "x"}},
				}
			},
			message: "prerequisites[0].parameters[0].name: must match ^[A-Za-z][A-Za-z0-9_]{0,63}$",
		},
		{
			name: "credential offer without identifier",
			edit: func(s *Spec) {
				s.Parameters[0].Source = SourceSpec{Kind: SourceCredentialOffer}
			},
			message: "parameters[0].source.identifier: required",
		},
		{
			name: "credential offer with extra field",
			edit: func(s *Spec) {
				s.Parameters[0].Source = SourceSpec{
					Kind:       SourceUseCaseVerification,
					Identifier: "org/verifier/use-case",
					Value:      "x",
				}
			},
			message: "parameters[0].source: kind use_case_verification takes only an identifier",
		},
		{
			name: "valid credential offer",
			edit: func(s *Spec) {
				s.Parameters[0].Source = SourceSpec{
					Kind:       SourceCredentialOffer,
					Identifier: "org/issuer/credential",
				}
			},
		},
		{
			name: "empty literal",
			edit: func(s *Spec) {
				s.Parameters[0].Source = SourceSpec{Kind: SourceLiteral}
			},
			message: "parameters[0].source.value: must be 1-1000 characters",
		},
		{
			name: "long literal",
			edit: func(s *Spec) {
				s.Parameters[0].Source = SourceSpec{
					Kind:  SourceLiteral,
					Value: strings.Repeat("a", 1001),
				}
			},
			message: "parameters[0].source.value: must be 1-1000 characters",
		},
		{
			name:    "unknown kind",
			edit:    func(s *Spec) { s.Parameters[0].Source.Kind = "env" },
			message: "parameters[0].source.kind: must be credential_offer, use_case_verification, http or literal",
		},
		{
			name:    "http without request",
			edit:    func(s *Spec) { s.Parameters[0].Source.Request = nil },
			message: "parameters[0].source.request: required",
		},
		{
			name:    "http method",
			edit:    func(s *Spec) { s.Parameters[0].Source.Request.Method = "PUT" },
			message: "parameters[0].source.request.method: must be GET or POST",
		},
		{
			name:    "http url",
			edit:    func(s *Spec) { s.Parameters[0].Source.Request.URL = "http://example.org" },
			message: "parameters[0].source.request.url: must be an https URL",
		},
		{
			name:    "http url without host",
			edit:    func(s *Spec) { s.Parameters[0].Source.Request.URL = "https://" },
			message: "parameters[0].source.request.url: must be an https URL",
		},
		{
			name: "credential header",
			edit: func(s *Spec) {
				s.Parameters[0].Source.Request.Headers = map[string]string{"X-Api-Key": "k"}
			},
			message: "parameters[0].source.request.headers: only Content-Type, Accept and " +
				"Accept-Language are allowed; credentials must not be stored in Temporal history",
		},
		{
			name: "header outside the allowlist",
			edit: func(s *Spec) {
				s.Parameters[0].Source.Request.Headers = map[string]string{"X-Session": "s"}
			},
			message: "parameters[0].source.request.headers: only Content-Type, Accept and " +
				"Accept-Language are allowed; credentials must not be stored in Temporal history",
		},
		{
			name: "allowed headers, any case",
			edit: func(s *Spec) {
				s.Parameters[0].Source.Request.Headers = map[string]string{
					"content-type":    "application/json",
					"ACCEPT":          "application/json",
					"Accept-Language": "en",
				}
			},
		},
		{
			name: "large body",
			edit: func(s *Spec) {
				s.Parameters[0].Source.Request.Body = strings.Repeat("a", 16*1024)
			},
			message: "parameters[0].source.request.body: must be at most 16 KiB",
		},
		{
			name:    "missing value path",
			edit:    func(s *Spec) { s.Parameters[0].Source.ValuePath = "" },
			message: "parameters[0].source.value_path: required",
		},
		{
			name: "bad capture name",
			edit: func(s *Spec) {
				s.Parameters[0].Source.Captures = map[string]string{"9x": "id"}
				s.Parameters[0].Source.Status = nil
			},
			message: "parameters[0].source.captures.9x: name must match ^[A-Za-z][A-Za-z0-9_]{0,63}$",
		},
		{
			name: "empty capture path",
			edit: func(s *Spec) {
				s.Parameters[0].Source.Captures = map[string]string{"session_id": ""}
			},
			message: "parameters[0].source.captures.session_id: path required",
		},
		{
			name: "status on prerequisite",
			edit: func(s *Spec) {
				s.Prerequisites[0].Parameters = []ParameterSpec{
					{Name: "deeplink", Source: httpSource()},
				}
			},
			message: "prerequisites[0].parameters[0].source.status: only the new action's parameters can check a protocol status",
		},
		{
			name:    "status url",
			edit:    func(s *Spec) { s.Parameters[0].Source.Status.URL = "http://x/${session_id}" },
			message: "parameters[0].source.status.url: must be an https URL",
		},
		{
			name:    "status url unknown capture",
			edit:    func(s *Spec) { s.Parameters[0].Source.Status.URL = "https://x/${other}" },
			message: "parameters[0].source.status.url: ${other} is not a capture",
		},
		{
			name:    "status url host capture",
			edit:    func(s *Spec) { s.Parameters[0].Source.Status.URL = "https://${session_id}/s" },
			message: "parameters[0].source.status.url: the host must not use captures",
		},
		{
			name: "status url host suffix capture",
			edit: func(s *Spec) {
				s.Parameters[0].Source.Status.URL = "https://x.test${session_id}/s"
			},
			message: "parameters[0].source.status.url: the host must not use captures",
		},
		{
			name: "status url port capture",
			edit: func(s *Spec) {
				s.Parameters[0].Source.Status.URL = "https://x.test:${session_id}/s"
			},
			message: "parameters[0].source.status.url: must be an https URL",
		},
		{
			name:    "status path",
			edit:    func(s *Spec) { s.Parameters[0].Source.Status.Path = "" },
			message: "parameters[0].source.status.path: required",
		},
		{
			name:    "status success list",
			edit:    func(s *Spec) { s.Parameters[0].Source.Status.Success = nil },
			message: "parameters[0].source.status.success: required for a success outcome",
		},
		{
			name: "status rejection list",
			edit: func(s *Spec) {
				s.Outcome = OutcomeRejection
				s.Parameters[0].Source.Status.Rejection = nil
			},
			message: "parameters[0].source.status.rejection: required for a rejection outcome",
		},
		{
			name: "rejection outcome",
			edit: func(s *Spec) {
				s.Outcome = OutcomeRejection
				s.Parameters[0].Source.Status.Success = nil
			},
		},
		{
			name: "candidate prerequisite",
			edit: func(s *Spec) {
				s.Prerequisites = append(s.Prerequisites, PrerequisiteSpec{Candidate: "a12"})
			},
		},
		{
			name: "candidate and action",
			edit: func(s *Spec) {
				s.Prerequisites = append(s.Prerequisites,
					PrerequisiteSpec{Action: "org/wallet/pid", Candidate: "a1"})
			},
			message: "prerequisites[1]: give action or candidate, not both",
		},
		{
			name: "candidate with parameters",
			edit: func(s *Spec) {
				s.Prerequisites = append(s.Prerequisites, PrerequisiteSpec{
					Candidate:  "a1",
					Parameters: []ParameterSpec{{Name: "pin", Source: httpSource()}},
				})
			},
			message: "prerequisites[1].parameters: a candidate's parameters come from its own plan",
		},
		{
			name: "candidate bad key",
			edit: func(s *Spec) {
				s.Prerequisites = append(s.Prerequisites, PrerequisiteSpec{Candidate: "a0"})
			},
			message: "prerequisites[1].candidate: must match a<number>",
		},
		{
			name: "candidate key too long",
			edit: func(s *Spec) {
				s.Prerequisites = append(s.Prerequisites, PrerequisiteSpec{Candidate: "a1000"})
			},
			message: "prerequisites[1].candidate: must match a<number>",
		},
		{
			name: "duplicate candidate",
			edit: func(s *Spec) {
				s.Prerequisites = append(s.Prerequisites,
					PrerequisiteSpec{Candidate: "a1"}, PrerequisiteSpec{Candidate: "a1"})
			},
			message: "prerequisites[2].candidate: duplicate a1",
		},
		{
			name: "candidates count toward the prerequisite limit",
			edit: func(s *Spec) {
				for _, key := range []string{"a1", "a2", "a3", "a4", "a5"} {
					s.Prerequisites = append(s.Prerequisites, PrerequisiteSpec{Candidate: key})
				}
			},
			message: "prerequisites: at most 5",
		},
		{
			name:    "replaces without action",
			edit:    func(s *Spec) { s.Replaces = &ReplaceSpec{Action: " / "} },
			message: "replaces.action is required",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			spec := validSpec()
			tc.edit(&spec)
			err := spec.Normalize()
			if tc.message == "" {
				require.NoError(t, err)
				assert.NotEmpty(t, spec.Outcome)
				return
			}
			require.ErrorIs(t, err, ErrInvalid)
			assert.Equal(t, ErrInvalid.Error()+": "+tc.message, err.Error())
		})
	}
}

func TestSpecNormalizeDefaultsOutcome(t *testing.T) {
	spec := Spec{Slot: "onboarding"}
	require.NoError(t, spec.Normalize())
	assert.Equal(t, OutcomeSuccess, spec.Outcome)
}

func TestSpecNormalizeCanonifiesReplaces(t *testing.T) {
	spec := Spec{Slot: "onboarding", Replaces: &ReplaceSpec{Action: " /org/wallet/onboarding "}}
	require.NoError(t, spec.Normalize())
	assert.Equal(t, "org/wallet/onboarding", spec.Replaces.Action)
	var decoded Spec
	require.NoError(t, json.Unmarshal([]byte(`{"slot":"onboarding","replaces":null}`), &decoded))
	assert.Nil(t, decoded.Replaces)
	require.NoError(t, decoded.Normalize())
}

// seedWalletAction saves an action of the wallet owned by owner and returns
// it with its canonified path.
func seedWalletAction(
	t *testing.T,
	app core.App,
	owner string,
	wallet *core.Record,
	name, category, code string,
	published bool,
) (*core.Record, string) {
	t.Helper()
	actions, err := app.FindCollectionByNameOrId("wallet_actions")
	require.NoError(t, err)
	action := core.NewRecord(actions)
	action.Set("owner", owner)
	action.Set("wallet", wallet.Id)
	action.Set("name", name)
	action.Set("code", code)
	action.Set("category", category)
	action.Set("published", published)
	require.NoError(t, app.Save(action))
	path, err := canonify.BuildPath(
		app,
		action,
		canonify.CanonifyPaths["wallet_actions"],
		action.GetString("canonified_name"),
	)
	require.NoError(t, err)
	return action, path
}

func TestCheckReplaceTarget(t *testing.T) {
	app, request, namespace := authoringFixture(t)
	selection, err := Select(app, namespace, request)
	require.NoError(t, err)
	other, err := app.FindFirstRecordByData("organizations", "name", "userB's organization")
	require.NoError(t, err)
	wallets, err := app.FindCollectionByNameOrId("wallets")
	require.NoError(t, err)
	otherWallet := core.NewRecord(wallets)
	otherWallet.Set("owner", selection.Organization.Id)
	otherWallet.Set("name", "Replace other wallet")
	require.NoError(t, app.Save(otherWallet))
	const code = "appId: x\n---\n- launchApp\n"
	orgID := selection.Organization.Id
	_, own := seedWalletAction(t, app, orgID, selection.Wallet, "Replace onboarding",
		"onboarding", code, true)
	_, foreign := seedWalletAction(t, app, other.Id, selection.Wallet, "Replace foreign",
		"onboarding", code, true)
	_, elsewhere := seedWalletAction(t, app, orgID, otherWallet, "Replace elsewhere",
		"onboarding", code, false)
	_, starting := seedWalletAction(t, app, orgID, selection.Wallet, "Replace starting",
		"other", code, false)
	check := func(spec Spec) (*core.Record, Spec, error) {
		require.NoError(t, spec.Normalize())
		record, err := CheckReplaceTarget(app, selection, &spec)
		return record, spec, err
	}

	record, _, err := check(Spec{Slot: "onboarding"})
	require.NoError(t, err)
	assert.Nil(t, record)

	record, checked, err := check(Spec{Slot: "onboarding", Replaces: &ReplaceSpec{Action: own}})
	require.NoError(t, err)
	assert.Equal(t, CodeSHA256(code), checked.Replaces.CodeSHA256)
	assert.Equal(t, code, record.GetString("code"))
	_, _, err = check(checked)
	require.NoError(t, err)

	for _, path := range []string{foreign, elsewhere, namespace + "/missing/action"} {
		_, _, err = check(Spec{Slot: "onboarding", Replaces: &ReplaceSpec{Action: path}})
		require.ErrorIs(t, err, ErrInvalid)
		assert.Equal(t, ErrInvalid.Error()+": replaces: "+path+
			" is not an action of this wallet you can edit", err.Error())
	}

	_, _, err = check(Spec{Slot: "other", Replaces: &ReplaceSpec{Action: own}})
	require.ErrorIs(t, err, ErrInvalid)
	assert.Equal(t, ErrInvalid.Error()+": replaces: "+own+
		" is a onboarding action; describe it with the slot of that category", err.Error())

	// The target cannot also build the starting state.
	_, _, err = check(Spec{
		Slot:          "other",
		Replaces:      &ReplaceSpec{Action: starting},
		Prerequisites: []PrerequisiteSpec{{Action: "/" + starting}},
	})
	require.ErrorIs(t, err, ErrInvalid)
	assert.Equal(t, ErrInvalid.Error()+": replaces: "+starting+
		" cannot also be a starting action", err.Error())

	_, _, err = check(Spec{
		Slot:     "onboarding",
		Replaces: &ReplaceSpec{Action: own, CodeSHA256: CodeSHA256("older code")},
	})
	require.ErrorIs(t, err, ErrInvalid)
	assert.Equal(t, ErrInvalid.Error()+": replaces: "+own+
		" changed since the plan was checked; describe the action again", err.Error())

	// A save that replaced that code, whose write the record still holds,
	// keeps the old hash valid until Save recognizes its own retry.
	record.Set("authoring_provenance", Provenance{
		YAMLSHA256:         CodeSHA256(code),
		ReplacedCodeSHA256: CodeSHA256("older code"),
	})
	require.NoError(t, app.Save(record))
	_, _, err = check(Spec{
		Slot:     "onboarding",
		Replaces: &ReplaceSpec{Action: own, CodeSHA256: CodeSHA256("older code")},
	})
	require.NoError(t, err)
}

func TestCheckCandidateStarts(t *testing.T) {
	candidates := map[string][]string{"a1": {}, "a2": {"a1"}}
	spec := func(refs ...string) *Spec {
		s := &Spec{}
		for _, ref := range refs {
			if IsCandidateKey(ref) {
				s.Prerequisites = append(s.Prerequisites, PrerequisiteSpec{Candidate: ref})
			} else {
				s.Prerequisites = append(s.Prerequisites, PrerequisiteSpec{Action: ref})
			}
		}
		return s
	}
	for name, tc := range map[string]struct {
		spec       *Spec
		key        string
		candidates map[string][]string
		want       string
	}{
		"in order":           {spec: spec("a1", "a2")},
		"stored action only": {spec: spec("org/wallet/reset")},
		"unknown candidate":  {spec: spec("a9"), want: "prerequisite a9 is not an action of this session"},
		"the action itself":  {spec: spec("a1"), key: "a1", want: "prerequisite a1 is not an action of this session"},
		"starts from it":     {spec: spec("a2"), key: "a1", want: "prerequisite a2 starts from this action"},
		"start missing":      {spec: spec("a2"), want: "prerequisite a2 starts from a1: list it before a2"},
		"start listed after": {spec: spec("a2", "a1"), want: "prerequisite a2 starts from a1: list it before a2"},
		"stored start missing": {
			spec:       spec("a3"),
			candidates: map[string][]string{"a3": {"org/wallet/reset"}},
			want:       "prerequisite a3 starts from org/wallet/reset: list it before a3",
		},
		"transitive": {
			spec:       spec("a2", "a3"),
			key:        "a1",
			candidates: map[string][]string{"a2": {}, "a3": {"a2", "a4"}, "a4": {"a1"}},
			want:       "prerequisite a3 starts from this action",
		},
		"cyclic input": {
			spec:       spec("a1"),
			key:        "a3",
			candidates: map[string][]string{"a1": {"a2"}, "a2": {"a1"}},
			want:       "prerequisite a1 starts from a2: list it before a1",
		},
	} {
		t.Run(name, func(t *testing.T) {
			if tc.candidates == nil {
				tc.candidates = candidates
			}
			err := CheckCandidateStarts(tc.spec, tc.key, tc.candidates)
			if tc.want == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, ErrInvalid)
			require.EqualError(t, err, ErrInvalid.Error()+": "+tc.want)
			var missing *MissingStartError
			require.NotErrorAs(t, err, &missing)
		})
	}
}

func TestSlotCategory(t *testing.T) {
	assert.Equal(t, "get-credential-generic", SlotCategory("get-credential"))
	assert.Equal(t, "onboarding", SlotCategory("onboarding"))
	assert.Equal(t, "install-app", SlotCategory("install-app"))
	assert.Empty(t, SlotCategory("uninstall-app"))
}

func TestLookupPath(t *testing.T) {
	var body any
	require.NoError(t, json.Unmarshal(
		[]byte(`{"a":{"b":[{"c":"x"},{"n":12.5}],"i":3},"s":"top","t":true}`),
		&body,
	))
	for path, want := range map[string]string{"s": "top", "a.b.0.c": "x", "a.b.1.n": "12.5", "a.i": "3"} {
		got, ok := LookupPath(body, path)
		assert.True(t, ok, path)
		assert.Equal(t, want, got, path)
	}
	for _, path := range []string{"", "missing", "a.b.2", "a.b.x", "t", "a", "s.x"} {
		_, ok := LookupPath(body, path)
		assert.False(t, ok, path)
	}
}

func TestActionParameters(t *testing.T) {
	code := "appId: x\nenv:\n  LOCAL: v\n---\n- openLink: ${deeplink}\n- inputText: ${PIN}\n" +
		"- inputText: ${LOCAL}\n- inputText: ${deeplink}\n- evalScript: ${output.x}\n" +
		"- inputText: ${_private}\n- inputText: ${9lives}\n"
	assert.Equal(t, []string{"PIN", "deeplink"}, ActionParameters(code))
	assert.Equal(t, []string{}, ActionParameters("appId: x\n---\n- launchApp\n"))
	assert.Equal(
		t,
		[]string{"PIN"},
		ActionParameters(
			"appId: x\n---\n- inputText: ${CREDIMI_DEVICE_PIN}\n- inputText: ${PIN}\n",
		),
	)
}

func TestCheckRecordAccess(t *testing.T) {
	app, request, namespace := authoringFixture(t)
	selection, err := Select(app, namespace, request)
	require.NoError(t, err)
	actions, err := app.FindCollectionByNameOrId("wallet_actions")
	require.NoError(t, err)
	action := core.NewRecord(actions)
	action.Set("owner", selection.Organization.Id)
	action.Set("wallet", selection.Wallet.Id)
	action.Set("name", "Spec onboarding")
	action.Set("code", "appId: x\n---\n- launchApp\n")
	action.Set("category", "onboarding")
	require.NoError(t, app.Save(action))
	path := namespace + "/" + selection.Wallet.GetString("canonified_name") + "/" +
		action.GetString("canonified_name")

	record, err := CheckRecordAccess(app, "wallet_actions", "/"+path, selection.Organization.Id)
	require.NoError(t, err)
	assert.Equal(t, action.Id, record.Id)

	_, err = CheckRecordAccess(app, "wallet_actions", path, "another-org")
	require.ErrorIs(t, err, ErrInvalid)
	assert.Contains(t, err.Error(), path+" not found")

	action.Set("published", true)
	require.NoError(t, app.Save(action))
	_, err = CheckRecordAccess(app, "wallet_actions", path, "another-org")
	require.NoError(t, err)

	_, err = CheckRecordAccess(app, "credentials", path, selection.Organization.Id)
	require.ErrorIs(t, err, ErrInvalid)
	_, err = CheckRecordAccess(
		app,
		"wallet_actions",
		namespace+"/missing/x",
		selection.Organization.Id,
	)
	require.ErrorIs(t, err, ErrInvalid)
}

func TestResolvePrerequisitesRequiresStartingActions(t *testing.T) {
	app, request, namespace := authoringFixture(t)
	selection, err := Select(app, namespace, request)
	require.NoError(t, err)
	actions, err := app.FindCollectionByNameOrId("wallet_actions")
	require.NoError(t, err)
	pathOf := func(record *core.Record) string {
		path, err := walletActionPath(app, record)
		require.NoError(t, err)
		return path
	}
	seed := func(name string, starts ...*core.Record) *core.Record {
		action := core.NewRecord(actions)
		action.Set("owner", selection.Organization.Id)
		action.Set("wallet", selection.Wallet.Id)
		action.Set("name", name)
		action.Set("code", "appId: x\n---\n- launchApp\n")
		action.Set("category", "other")
		if starts != nil {
			provenance := Provenance{}
			for _, start := range starts {
				provenance.Prerequisites = append(provenance.Prerequisites, pathOf(start))
				provenance.PrerequisiteIDs = append(provenance.PrerequisiteIDs, start.Id)
			}
			encoded, err := json.Marshal(provenance)
			require.NoError(t, err)
			action.Set("authoring_provenance", string(encoded))
		}
		require.NoError(t, app.Save(action))
		return action
	}
	onboarding := seed("Chain onboarding")
	handWritten := seed("Chain hand written")
	getPID := seed("Chain get PID", onboarding)
	present := seed("Chain present", onboarding, handWritten)
	resolve := func(prerequisites ...*core.Record) error {
		spec := Spec{Slot: "other"}
		for _, prerequisite := range prerequisites {
			spec.Prerequisites = append(spec.Prerequisites,
				PrerequisiteSpec{Action: pathOf(prerequisite)})
		}
		require.NoError(t, spec.Normalize())
		resolved, err := ResolvePrerequisites(app, selection, &spec)
		if err == nil {
			require.Len(t, resolved, len(prerequisites))
		}
		return err
	}

	err = resolve(getPID)
	require.ErrorIs(t, err, ErrInvalid)
	assert.Equal(t, "invalid authoring request: prerequisite "+pathOf(getPID)+" starts from "+
		pathOf(onboarding)+": list it before "+pathOf(getPID), err.Error())
	var missing *MissingStartError
	require.ErrorAs(t, err, &missing)
	assert.Equal(t, MissingStartError{Action: pathOf(getPID), Start: pathOf(onboarding)}, *missing)
	require.NoError(t, resolve(onboarding, getPID))
	require.NoError(t, resolve(onboarding, handWritten, getPID, present))
	err = resolve(handWritten, onboarding, present)
	require.ErrorIs(t, err, ErrInvalid)
	assert.Contains(t, err.Error(), "prerequisite "+pathOf(present)+" starts from "+
		pathOf(handWritten)+": list it before "+pathOf(present))
	require.NoError(t, resolve(handWritten))
	require.NoError(t, resolve(handWritten, onboarding))

	spec := Spec{Slot: "other", Prerequisites: []PrerequisiteSpec{
		{Action: pathOf(onboarding)}, {Candidate: "a1"}, {Action: pathOf(getPID)},
	}}
	require.NoError(t, spec.Normalize())
	resolved, err := ResolvePrerequisites(app, selection, &spec)
	require.NoError(t, err)
	require.Len(t, resolved, 3)
	assert.Equal(t, "Chain onboarding", resolved[0].Name)
	assert.Equal(t, ResolvedPrerequisite{Candidate: "a1", Parameters: []string{}}, resolved[1])
	assert.Equal(t, pathOf(getPID), resolved[2].Action)
	spec = Spec{Slot: "other", Prerequisites: []PrerequisiteSpec{
		{Candidate: "a1"}, {Action: pathOf(getPID)},
	}}
	require.NoError(t, spec.Normalize())
	_, err = ResolvePrerequisites(app, selection, &spec)
	require.ErrorIs(t, err, ErrInvalid)
	assert.Contains(
		t,
		err.Error(),
		"prerequisite "+pathOf(getPID)+" starts from "+pathOf(onboarding),
	)
}

func TestResolvePrerequisitesMatchesStartsByRecord(t *testing.T) {
	app, request, namespace := authoringFixture(t)
	selection, err := Select(app, namespace, request)
	require.NoError(t, err)
	actions, err := app.FindCollectionByNameOrId("wallet_actions")
	require.NoError(t, err)
	seed := func(name string, provenance *Provenance) *core.Record {
		action := core.NewRecord(actions)
		action.Set("owner", selection.Organization.Id)
		action.Set("wallet", selection.Wallet.Id)
		action.Set("name", name)
		action.Set("code", "appId: x\n---\n- launchApp\n")
		action.Set("category", "other")
		if provenance != nil {
			encoded, err := json.Marshal(provenance)
			require.NoError(t, err)
			action.Set("authoring_provenance", string(encoded))
		}
		require.NoError(t, app.Save(action))
		return action
	}
	pathOf := func(record *core.Record) string {
		path, err := walletActionPath(app, record)
		require.NoError(t, err)
		return path
	}
	resolve := func(prerequisites ...*core.Record) error {
		spec := Spec{Slot: "other"}
		for _, prerequisite := range prerequisites {
			spec.Prerequisites = append(spec.Prerequisites,
				PrerequisiteSpec{Action: pathOf(prerequisite)})
		}
		require.NoError(t, spec.Normalize())
		_, err := ResolvePrerequisites(app, selection, &spec)
		return err
	}
	refused := func(err error, action *core.Record, start string) {
		t.Helper()
		require.ErrorIs(t, err, ErrInvalid)
		assert.Equal(t, "invalid authoring request: prerequisite "+pathOf(action)+
			" starts from "+start+": list it before "+pathOf(action), err.Error())
	}
	onboarding := seed("Record onboarding", nil)
	handWritten := seed("Record hand written", nil)
	savedOnboarding := pathOf(onboarding)
	getPID := seed("Record get PID", &Provenance{
		Prerequisites:   []string{savedOnboarding},
		PrerequisiteIDs: []string{onboarding.Id},
	})
	present := seed("Record present", &Provenance{
		Prerequisites:   []string{savedOnboarding, pathOf(handWritten)},
		PrerequisiteIDs: []string{onboarding.Id, handWritten.Id},
	})
	legacy := seed("Record legacy get PID", &Provenance{Prerequisites: []string{savedOnboarding}})

	selection.Wallet.Set("name", "Renamed record wallet")
	require.NoError(t, app.Save(selection.Wallet))
	require.NotEqual(t, savedOnboarding, pathOf(onboarding))
	require.NoError(t, resolve(onboarding, getPID))
	require.NoError(t, resolve(onboarding, handWritten, getPID, present))
	// Provenance saved without prerequisite_ids has unknown starting actions.
	err = resolve(onboarding, legacy)
	require.ErrorIs(t, err, ErrInvalid)
	assert.Equal(t, "invalid authoring request: prerequisite "+pathOf(legacy)+
		" was saved without the IDs of its starting actions, so later actions can't start from it:"+
		" write it again", err.Error())
	refused(resolve(getPID), getPID, pathOf(onboarding))
	refused(resolve(handWritten, onboarding, present), present, pathOf(handWritten))

	listedStarts := func(name string) []string {
		t.Helper()
		listed, err := ListWalletActions(app, selection, "other")
		require.NoError(t, err)
		for _, action := range listed {
			if action.Name == name {
				return action.StartsFrom
			}
		}
		require.Failf(t, "action not listed", "%s", name)
		return nil
	}
	assert.Equal(t, []string{pathOf(onboarding)}, listedStarts("Record get PID"))
	assert.Equal(t, []string{savedOnboarding}, listedStarts("Record legacy get PID"))

	// Another organization's unpublished action is not named.
	otherOrg, err := app.FindFirstRecordByData("organizations", "name", "userB's organization")
	require.NoError(t, err)
	private := seed("Record private start", nil)
	savedPrivate := pathOf(private)
	usesPrivate := seed("Record uses private", &Provenance{
		Prerequisites:   []string{savedPrivate},
		PrerequisiteIDs: []string{private.Id},
	})
	private.Set("owner", otherOrg.Id)
	private.Set("name", "Record private start renamed")
	require.NoError(t, app.Save(private))
	require.NotEqual(t, savedPrivate, pathOf(private))
	assert.Equal(t, []string{hiddenStartPath}, listedStarts("Record uses private"))
	refused(resolve(usesPrivate), usesPrivate, hiddenStartPath)
	private.Set("published", true)
	require.NoError(t, app.Save(private))
	assert.Equal(t, []string{pathOf(private)}, listedStarts("Record uses private"))
	refused(resolve(usesPrivate), usesPrivate, pathOf(private))

	onboarding.Set("name", "Record renamed onboarding")
	require.NoError(t, app.Save(onboarding))
	require.NoError(t, resolve(onboarding, getPID))
	refused(resolve(getPID), getPID, pathOf(onboarding))

	// An unsaved candidate never matches a saved ID.
	spec := Spec{Slot: "other", Prerequisites: []PrerequisiteSpec{
		{Candidate: "a1"}, {Action: pathOf(getPID)},
	}}
	require.NoError(t, spec.Normalize())
	_, err = ResolvePrerequisites(app, selection, &spec)
	refused(err, getPID, pathOf(onboarding))
	spec = Spec{Slot: "other", Prerequisites: []PrerequisiteSpec{
		{Action: pathOf(onboarding)}, {Candidate: "a1"}, {Action: pathOf(getPID)},
	}}
	require.NoError(t, spec.Normalize())
	_, err = ResolvePrerequisites(app, selection, &spec)
	require.NoError(t, err)

	// A starting action deleted and saved again has a new ID: the path rule
	// applies to the gone one.
	require.NoError(t, app.Delete(onboarding))
	recreated := seed("Record onboarding", nil)
	require.Equal(t, path.Base(savedOnboarding), recreated.GetString("canonified_name"))
	require.NoError(t, resolve(recreated, getPID))
	refused(resolve(getPID), getPID, savedOnboarding)
}

// TestListWalletActionsHidesOtherOrganizationsPrivatePaths pins that a
// published action's starting action and parameter source that its
// organization keeps unpublished are hidden from other organizations.
func TestListWalletActionsHidesOtherOrganizationsPrivatePaths(t *testing.T) {
	app, request, namespace := authoringFixture(t)
	selection, err := Select(app, namespace, request)
	require.NoError(t, err)
	orgID := selection.Organization.Id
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
		"name":  "Private source issuer",
		"url":   "https://issuer.private-source.test/",
	})
	credential := save("credentials", map[string]any{
		"owner":             orgID,
		"credential_issuer": issuer.Id,
		"name":              "private-pid",
	})
	credentialPath, err := canonify.BuildPath(
		app,
		credential,
		canonify.CanonifyPaths["credentials"],
		credential.GetString("canonified_name"),
	)
	require.NoError(t, err)
	private, privatePath := seedWalletAction(t, app, orgID, selection.Wallet,
		"Private onboarding", "other", "appId: x\n---\n- launchApp\n", false)
	shared, _ := seedWalletAction(t, app, orgID, selection.Wallet,
		"Shared get PID", "other", "appId: x\n---\n- openLink: ${deeplink}\n", true)
	provenance, err := json.Marshal(Provenance{
		Prerequisites:   []string{privatePath},
		PrerequisiteIDs: []string{private.Id},
		Parameters: []ProvenanceParameter{
			{Name: "deeplink", Kind: SourceCredentialOffer, Source: credentialPath},
		},
	})
	require.NoError(t, err)
	shared.Set("authoring_provenance", string(provenance))
	require.NoError(t, app.Save(shared))

	listed := func(organization *core.Record) WalletAction {
		t.Helper()
		viewer := selection
		viewer.Organization = organization
		actions, err := ListWalletActions(app, viewer, "other")
		require.NoError(t, err)
		for _, action := range actions {
			if action.Name == "Shared get PID" {
				return action
			}
		}
		require.Fail(t, "action not listed")
		return WalletAction{}
	}
	source := ParameterSource{Name: "deeplink", Kind: SourceCredentialOffer, Source: credentialPath}
	owner := listed(selection.Organization)
	assert.Equal(t, []string{privatePath}, owner.StartsFrom)
	assert.Equal(t, []ParameterSource{source}, owner.ParameterSources)

	otherOrg, err := app.FindFirstRecordByData("organizations", "name", "userB's organization")
	require.NoError(t, err)
	other := listed(otherOrg)
	assert.Equal(t, []string{hiddenStartPath}, other.StartsFrom)
	assert.Equal(t, []ParameterSource{}, other.ParameterSources)

	credential.Set("published", true)
	require.NoError(t, app.SaveNoValidate(credential))
	assert.Equal(t, []ParameterSource{source}, listed(otherOrg).ParameterSources)

	// A start saved without its ID, or whose record is gone, is named by its
	// stored path only to an organization that may see the action there.
	for _, start := range []Provenance{
		{Prerequisites: []string{privatePath}},
		{Prerequisites: []string{privatePath}, PrerequisiteIDs: []string{"deletedrecord01"}},
	} {
		encoded, err := json.Marshal(start)
		require.NoError(t, err)
		shared.Set("authoring_provenance", string(encoded))
		require.NoError(t, app.Save(shared))
		assert.Equal(t, []string{privatePath}, listed(selection.Organization).StartsFrom)
		assert.Equal(t, []string{hiddenStartPath}, listed(otherOrg).StartsFrom)
	}
}

func TestSavedProvenanceIgnoresUndecodableProvenance(t *testing.T) {
	actions := core.NewBaseCollection("wallet_actions")
	actions.Fields.Add(&core.JSONField{Name: "authoring_provenance"})
	record := core.NewRecord(actions)
	assertStarts := func(want []savedStart, wantKnown bool) {
		t.Helper()
		starts, known := savedStarts(savedProvenance(record))
		assert.Equal(t, want, starts)
		assert.Equal(t, wantKnown, known)
	}
	assertStarts([]savedStart{}, true)
	sources, err := parameterSources(nil, "", savedProvenance(record))
	require.NoError(t, err)
	assert.Equal(t, []ParameterSource{}, sources)
	record.Set("authoring_provenance", `{"prerequisites": "not a list", "parameters": `+
		`[{"name": "deeplink", "kind": "credential_offer", "source": "org/creds/x"}]}`)
	assertStarts([]savedStart{}, true)
	sources, err = parameterSources(nil, "", savedProvenance(record))
	require.NoError(t, err)
	assert.Equal(t, []ParameterSource{}, sources)
	record.Set("authoring_provenance", `{"prerequisites": ["/org/wallet/onboarding"], `+
		`"prerequisite_ids": ["a", "b"]}`)
	assertStarts([]savedStart{{Path: "org/wallet/onboarding"}}, false)
	record.Set("authoring_provenance", `{"prerequisites": ["/org/wallet/onboarding"], `+
		`"prerequisite_ids": ["a"]}`)
	assertStarts([]savedStart{{ID: "a", Path: "org/wallet/onboarding"}}, true)
}
