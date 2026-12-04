// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package pb

import (
	"net/http"
	"strings"
	"testing"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"
	"github.com/stretchr/testify/require"
)

func TestClaudeBillingOrganizationFieldsProtectedFromOwners(t *testing.T) {
	setup, err := tests.NewTestApp(testDataDir)
	require.NoError(t, err)
	owner, err := setup.FindAuthRecordByEmail("users", "userA@example.org")
	require.NoError(t, err)
	token, err := owner.NewAuthToken()
	require.NoError(t, err)
	org, err := setup.FindFirstRecordByData("organizations", "name", "userA's organization")
	require.NoError(t, err)
	orgID := org.Id
	setup.Cleanup()

	(&tests.ApiScenario{
		Name:   "owner patches the Claude link of their organization",
		Method: http.MethodPatch,
		URL:    "/api/collections/organizations/records/" + orgID,
		Body: strings.NewReader(`{
			"description": "patched",
			"claude_user_profile_id": "uprof_other",
			"claude_link_status": "linked",
			"claude_connection_id": "conn_other",
			"claude_daily_tokens": 5
		}`),
		Headers:         map[string]string{"Authorization": token},
		ExpectedStatus:  http.StatusOK,
		ExpectedContent: []string{`"description":"patched"`},
		TestAppFactory: func(t testing.TB) *tests.TestApp {
			app, err := tests.NewTestApp(testDataDir)
			require.NoError(t, err)
			registerOrganizationProtectedFieldsHooks(app)
			org, err := app.FindRecordById("organizations", orgID)
			require.NoError(t, err)
			org.Set("claude_user_profile_id", "uprof_own")
			org.Set("claude_link_status", "unlinked")
			require.NoError(t, app.Save(org))
			return app
		},
		AfterTestFunc: func(t testing.TB, app *tests.TestApp, _ *http.Response) {
			org, err := app.FindRecordById("organizations", orgID)
			require.NoError(t, err)
			require.Equal(t, "patched", org.GetString("description"))
			require.Equal(t, "uprof_own", org.GetString("claude_user_profile_id"))
			require.Equal(t, "unlinked", org.GetString("claude_link_status"))
			require.Empty(t, org.GetString("claude_connection_id"))
			require.Zero(t, org.GetInt("claude_daily_tokens"))
		},
	}).Test(t)
}

func TestClaudeBillingOrganizationFieldsClearedOnUserCreate(t *testing.T) {
	app, err := tests.NewTestApp(testDataDir)
	require.NoError(t, err)
	defer app.Cleanup()
	registerOrganizationProtectedFieldsHooks(app)

	record := core.NewRecord(mustFindCollection(t, app, "organizations"))
	record.Set("claude_user_profile_id", "uprof_other")
	record.Set("claude_link_status", "linked")
	record.Set("claude_daily_tokens", 5)
	userAuth := core.NewRecord(mustFindCollection(t, app, "users"))
	event := newOrganizationUpdateRequestEvent(app, record, userAuth)

	err = app.OnRecordCreateRequest("organizations").Trigger(
		event,
		func(_ *core.RecordRequestEvent) error { return nil },
	)
	require.NoError(t, err)
	require.Empty(t, record.GetString("claude_user_profile_id"))
	require.Empty(t, record.GetString("claude_link_status"))
	require.Zero(t, record.GetInt("claude_daily_tokens"))
}
