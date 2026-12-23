// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/forkbombeu/credimi/pkg/internal/actionauthor"
	"github.com/forkbombeu/credimi/pkg/internal/canonify"
	"github.com/forkbombeu/credimi/pkg/internal/mobilerunner"
	"github.com/forkbombeu/credimi/pkg/workflowengine/mobiledevicesemaphore"
	"github.com/forkbombeu/credimi/pkg/workflowengine/semaphoreclient"
	"github.com/forkbombeu/credimi/pkg/workflowengine/workflows"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"
	"github.com/pocketbase/pocketbase/tools/filesystem"
	"github.com/pocketbase/pocketbase/tools/types"
	"github.com/stretchr/testify/require"
	taskqueuepb "go.temporal.io/api/taskqueue/v1"
	"go.temporal.io/api/workflowservice/v1"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/temporal"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	authoringAndroidVersion = "usera-s-organization/authoring-handler-wallet/android-only"
	authoringBothVersion    = "usera-s-organization/authoring-handler-wallet/both-platforms"
	authoringAdminRunner    = "usera-s-organization/admin-runner"
	authoringTenantRunner   = "usera-s-organization/tenant-runner"
	authoringForeignRunner  = "userb-s-organization/foreign-admin-runner"
	authoringDisabledRunner = "usera-s-organization/disabled-runner"
	authoringNamespace      = "usera-s-organization"
	authoringForeignNS      = "userb-s-organization"
)

// setupActionAuthorApp seeds userA's organization with an Android-only build,
// a build with both installers, an admin-managed runner with one device of
// each type, a tenant runner, a disabled admin-managed runner, and an
// admin-managed runner of userB's organization.
func setupActionAuthorApp(t testing.TB) *tests.TestApp {
	app, err := tests.NewTestApp(testDataDir)
	require.NoError(t, err)
	canonify.RegisterCanonifyHooks(app)
	ActionAuthorRoutes.Add(app)
	org, err := app.FindFirstRecordByData("organizations", "name", "userA's organization")
	require.NoError(t, err)
	foreignOrg, err := app.FindFirstRecordByData("organizations", "name", "userB's organization")
	require.NoError(t, err)
	wallets, err := app.FindCollectionByNameOrId("wallets")
	require.NoError(t, err)
	wallet := core.NewRecord(wallets)
	wallet.Set("owner", org.Id)
	wallet.Set("name", "Authoring handler wallet")
	require.NoError(t, app.Save(wallet))
	versions, err := app.FindCollectionByNameOrId("wallet_versions")
	require.NoError(t, err)
	for tag, installers := range map[string][]string{
		"android-only":   {"android_installer"},
		"both-platforms": {"android_installer", "ios_installer"},
	} {
		version := core.NewRecord(versions)
		version.Set("owner", org.Id)
		version.Set("wallet", wallet.Id)
		version.Set("tag", tag)
		for _, field := range installers {
			file, err := filesystem.NewFileFromBytes([]byte(field), field+".zip")
			require.NoError(t, err)
			version.Set(field, []*filesystem.File{file})
		}
		require.NoError(t, app.Save(version))
	}

	adminRunner := createAuthoringRunner(t, app, org.Id, "admin-runner", true)
	for _, deviceType := range []string{
		"android_phone",
		"android_emulator",
		"redroid",
		"ios_simulator",
		"ios_phone",
	} {
		createAuthoringDevice(t, app, adminRunner, deviceType)
	}
	createAuthoringDevice(
		t,
		app,
		createAuthoringRunner(t, app, org.Id, "tenant-runner", false),
		"android_phone",
	)
	disabledRunner := createAuthoringRunner(t, app, org.Id, "disabled-runner", true)
	disabledRunner.Set("disabled", true)
	require.NoError(t, app.Save(disabledRunner))
	createAuthoringDevice(t, app, disabledRunner, "android_emulator")
	createAuthoringDevice(
		t,
		app,
		createAuthoringRunner(t, app, foreignOrg.Id, "foreign-admin-runner", true),
		"android_emulator",
	)
	// Credimi prepared the namespaces of the enabled fixture runners.
	for _, name := range []string{"admin-runner", "tenant-runner", "foreign-admin-runner"} {
		runner, err := app.FindFirstRecordByData("mobile_runners", "name", name)
		require.NoError(t, err)
		require.NoError(t, mobilerunner.MarkRunnerNamespaceReady(app, runner.Id))
	}
	return app
}

func createAuthoringRunner(
	t testing.TB,
	app *tests.TestApp,
	orgID string,
	name string,
	adminManaged bool,
) *core.Record {
	t.Helper()
	collection, err := app.FindCollectionByNameOrId("mobile_runners")
	require.NoError(t, err)
	runner := core.NewRecord(collection)
	runner.Set("owner", orgID)
	runner.Set("name", name)
	runner.Set("ip", "https://"+name+".example.test")
	runner.Set("admin_managed", adminManaged)
	runner.Set("agent_enabled", true)
	runner.Set("online", true)
	runner.Set("last_heartbeat_at", types.NowDateTime())
	require.NoError(t, app.Save(runner))
	return runner
}

func createAuthoringDevice(
	t testing.TB,
	app *tests.TestApp,
	runner *core.Record,
	deviceType string,
) {
	t.Helper()
	collection, err := app.FindCollectionByNameOrId("mobile_devices")
	require.NoError(t, err)
	device := core.NewRecord(collection)
	device.Set("owner", runner.GetString("owner"))
	device.Set("runner", runner.Id)
	name := strings.ReplaceAll(deviceType, "_", "-")
	device.Set("name", name)
	device.Set("canonified_name", name)
	device.Set("type", deviceType)
	// Only the emulator reports itself online.
	device.Set("online", deviceType == "android_emulator")
	if deviceType == "ios_phone" {
		// Runners may report it, but the collection does not list it yet.
		require.NoError(t, app.SaveNoValidate(device))
		return
	}
	require.NoError(t, app.Save(device))
}

// authoringRunnerNamespace is the runner namespace of the fixture runner name.
func authoringRunnerNamespace(t testing.TB, app core.App, name string) string {
	t.Helper()
	runner, err := app.FindFirstRecordByData("mobile_runners", "name", name)
	require.NoError(t, err)
	return mobilerunner.RunnerNamespace(runner.Id)
}

func authoringToken(t *testing.T, user string) string {
	t.Helper()
	record, err := getUserRecordFromName(user)
	require.NoError(t, err)
	token, err := record.NewAuthToken()
	require.NoError(t, err)
	return token
}

// stubActionAuthorQueue makes runners reachable as given and records the
// enqueued ticket.
func stubActionAuthorQueue(
	t *testing.T,
	reachable bool,
) *mobiledevicesemaphore.MobileDeviceSemaphoreEnqueueRunRequest {
	t.Helper()
	origReachable := checkRunnerReachable
	origClient := queueTemporalClient
	origEnqueue := enqueueActionAuthorTicket
	origQuerySemaphore := queryMobileDeviceSemaphoreState
	t.Cleanup(func() {
		checkRunnerReachable = origReachable
		queueTemporalClient = origClient
		enqueueActionAuthorTicket = origEnqueue
		queryMobileDeviceSemaphoreState = origQuerySemaphore
	})
	// No device has a queue yet.
	queryMobileDeviceSemaphoreState = func(
		context.Context,
		string,
	) (workflows.MobileDeviceSemaphoreStateView, error) {
		return workflows.MobileDeviceSemaphoreStateView{}, errSemaphoreNotFound
	}
	checkRunnerReachable = func(context.Context, *core.Record) (bool, error) { return reachable, nil }
	queueTemporalClient = func(string) (client.Client, error) { return nil, nil }
	enqueued := &mobiledevicesemaphore.MobileDeviceSemaphoreEnqueueRunRequest{}
	enqueueActionAuthorTicket = func(
		_ context.Context,
		_ client.Client,
		_ string,
		req mobiledevicesemaphore.MobileDeviceSemaphoreEnqueueRunRequest,
	) (mobiledevicesemaphore.MobileDeviceSemaphoreEnqueueRunResponse, error) {
		*enqueued = req
		return mobiledevicesemaphore.MobileDeviceSemaphoreEnqueueRunResponse{
			TicketID: req.TicketID,
			Status:   mobiledevicesemaphore.MobileDeviceSemaphoreRunQueued,
			Position: 1,
		}, nil
	}
	stubActionAuthorAgent(t, func(string) (*workflowservice.DescribeTaskQueueResponse, error) {
		return freshActionAuthorPoller(), nil
	})
	return enqueued
}

// stubActionAuthorAgent answers task queue descriptions with describe.
func stubActionAuthorAgent(
	t *testing.T,
	describe func(taskQueue string) (*workflowservice.DescribeTaskQueueResponse, error),
) {
	t.Helper()
	orig := describeActionAuthorTaskQueue
	t.Cleanup(func() { describeActionAuthorTaskQueue = orig })
	describeActionAuthorTaskQueue = func(
		_ context.Context,
		_ client.Client,
		taskQueue string,
	) (*workflowservice.DescribeTaskQueueResponse, error) {
		return describe(taskQueue)
	}
}

func actionAuthorPollerAt(at time.Time) *workflowservice.DescribeTaskQueueResponse {
	return &workflowservice.DescribeTaskQueueResponse{
		Pollers: []*taskqueuepb.PollerInfo{{LastAccessTime: timestamppb.New(at)}},
	}
}

func freshActionAuthorPoller() *workflowservice.DescribeTaskQueueResponse {
	return actionAuthorPollerAt(time.Now().Add(-10 * time.Second))
}

func startSessionBody(deviceID, version string) string {
	return `{"device_id":"` + deviceID + `","wallet_version_identifier":"` + version + `"}`
}

func TestActionAuthorStartRejectsInvalidDevicesAndRunners(t *testing.T) {
	token := authoringToken(t, "userA")
	scenarios := []struct {
		name       string
		reachable  bool
		body       string
		status     int
		expected   []string
		unexpected []string
	}{
		{
			name:     "missing device",
			body:     `{"wallet_version_identifier":"` + authoringAndroidVersion + `"}`,
			status:   http.StatusBadRequest,
			expected: []string{"ActionAuthorStartRequest.DeviceID", "'required' tag"},
		},
		{
			name:     "unknown device",
			body:     startSessionBody(authoringAdminRunner+"/missing", authoringAndroidVersion),
			status:   http.StatusNotFound,
			expected: []string{`"device_not_found"`},
		},
		{
			name:   "iOS phone",
			body:   startSessionBody(authoringAdminRunner+"/ios-phone", authoringBothVersion),
			status: http.StatusUnprocessableEntity,
			expected: []string{
				`"device_type_not_supported"`,
				"the action author supports Android devices and iOS simulators",
			},
		},
		{
			name: "iOS simulator with an Android-only version",
			body: startSessionBody(
				authoringAdminRunner+"/ios-simulator",
				authoringAndroidVersion,
			),
			status:   http.StatusBadRequest,
			expected: []string{"selected version has no iOS app"},
		},
		{
			name: "device of another organization's unpublished runner",
			body: startSessionBody(
				authoringForeignRunner+"/android-emulator",
				authoringAndroidVersion,
			),
			status:     http.StatusNotFound,
			expected:   []string{`"device_not_found"`},
			unexpected: []string{"android_emulator"},
		},
		{
			name:      "disabled runner",
			reachable: true,
			body: startSessionBody(
				authoringDisabledRunner+"/android-emulator",
				authoringAndroidVersion,
			),
			status:   http.StatusServiceUnavailable,
			expected: []string{"device runner is offline"},
		},
		{
			name:      "offline runner",
			reachable: false,
			body: startSessionBody(
				authoringAdminRunner+"/android-phone",
				authoringAndroidVersion,
			),
			status:   http.StatusServiceUnavailable,
			expected: []string{"device runner is offline"},
		},
		{
			name: "FCAF session on an iOS simulator",
			body: `{"device_id":"` + authoringAdminRunner + `/ios-simulator",` +
				`"wallet_version_identifier":"` + authoringBothVersion + `","mode":"fcaf"}`,
			status: http.StatusUnprocessableEntity,
			expected: []string{
				`"fcaf_not_supported"`,
				"FCAF sessions run on Android devices only",
			},
		},
		{
			name: "unknown mode",
			body: `{"device_id":"` + authoringAdminRunner + `/android-emulator",` +
				`"wallet_version_identifier":"` + authoringAndroidVersion + `","mode":"x"}`,
			status:   http.StatusBadRequest,
			expected: []string{"ActionAuthorStartRequest.Mode", "'oneof' tag"},
		},
	}
	for _, scenario := range scenarios {
		enqueued := stubActionAuthorQueue(t, scenario.reachable)
		(&tests.ApiScenario{
			Name:               scenario.name,
			Method:             http.MethodPost,
			URL:                "/api/action-author/sessions",
			Body:               strings.NewReader(scenario.body),
			Headers:            map[string]string{"Authorization": "Bearer " + token},
			ExpectedStatus:     scenario.status,
			ExpectedContent:    scenario.expected,
			NotExpectedContent: scenario.unexpected,
			TestAppFactory:     setupActionAuthorApp,
		}).Test(t)
		require.Empty(t, enqueued.TicketID, scenario.name)
	}
}

func TestActionAuthorStartRejectsSuperusers(t *testing.T) {
	app, err := tests.NewTestApp(testDataDir)
	require.NoError(t, err)
	superuser, err := app.FindAuthRecordByEmail(core.CollectionNameSuperusers, "admin@example.org")
	require.NoError(t, err)
	token, err := superuser.NewAuthToken()
	require.NoError(t, err)
	app.Cleanup()
	enqueued := stubActionAuthorQueue(t, true)

	(&tests.ApiScenario{
		Name:   "superuser",
		Method: http.MethodPost,
		URL:    "/api/action-author/sessions",
		Body: strings.NewReader(startSessionBody(
			authoringAdminRunner+"/android-emulator",
			authoringAndroidVersion,
		)),
		Headers:        map[string]string{"Authorization": "Bearer " + token},
		ExpectedStatus: http.StatusForbidden,
		ExpectedContent: []string{
			`"forbidden"`,
			"the action author is for organization members",
		},
		TestAppFactory: setupActionAuthorApp,
	}).Test(t)
	require.Empty(t, enqueued.TicketID)
}

// demoteToMember makes the user a member, not an owner, of its organization.
func demoteToMember(t testing.TB, app *tests.TestApp, email string) {
	t.Helper()
	user, err := app.FindAuthRecordByEmail("users", email)
	require.NoError(t, err)
	authorization, err := app.FindFirstRecordByData("orgAuthorizations", "user", user.Id)
	require.NoError(t, err)
	member, err := app.FindFirstRecordByData("orgRoles", "name", "member")
	require.NoError(t, err)
	authorization.Set("role", member.Id)
	require.NoError(t, app.Save(authorization))
}

func TestActionAuthorStartQueuesSessionForMember(t *testing.T) {
	token := authoringToken(t, "userA")
	enqueued := stubActionAuthorQueue(t, true)
	(&tests.ApiScenario{
		Name:   "member who is not an owner",
		Method: http.MethodPost,
		URL:    "/api/action-author/sessions",
		Body: strings.NewReader(startSessionBody(
			authoringAdminRunner+"/android-emulator",
			authoringAndroidVersion,
		)),
		Headers:         map[string]string{"Authorization": "Bearer " + token},
		ExpectedStatus:  http.StatusAccepted,
		ExpectedContent: []string{`"status":"queued"`},
		TestAppFactory: func(t testing.TB) *tests.TestApp {
			app := setupActionAuthorApp(t)
			demoteToMember(t, app, "userA@example.org")
			return app
		},
	}).Test(t)
	require.NotEmpty(t, enqueued.TicketID)
	require.Equal(t, authoringNamespace, enqueued.OwnerNamespace)
}

func TestActionAuthorStartQueuesFCAFSession(t *testing.T) {
	token := authoringToken(t, "userA")
	enqueued := stubActionAuthorQueue(t, true)
	deviceID := authoringAdminRunner + "/android-emulator"
	var response ActionAuthorStartResponse
	(&tests.ApiScenario{
		Name:   "FCAF session on an Android device",
		Method: http.MethodPost,
		URL:    "/api/action-author/sessions",
		Body: strings.NewReader(
			`{"device_id":"` + deviceID + `","wallet_version_identifier":"` +
				authoringAndroidVersion + `","mode":"fcaf",` +
				`"fcaf_guidance":"  Double tap the PIN pad  "}`,
		),
		Headers:         map[string]string{"Authorization": "Bearer " + token},
		ExpectedStatus:  http.StatusAccepted,
		ExpectedContent: []string{`"status":"queued"`},
		TestAppFactory:  setupActionAuthorApp,
		AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
			body, err := io.ReadAll(res.Body)
			require.NoError(t, err)
			require.NoError(t, json.Unmarshal(body, &response))
			runnerNamespace := authoringRunnerNamespace(t, app, path.Base(authoringAdminRunner))
			user, err := app.FindAuthRecordByEmail("users", "userA@example.org")
			require.NoError(t, err)
			want := actionauthor.SessionGrant{
				SessionWorkflowID: actionauthor.SessionWorkflowID(
					strings.TrimPrefix(runnerNamespace, "runner-"),
					response.TicketID,
				),
				Namespace:               runnerNamespace,
				Organization:            "usera-s-organization",
				DeviceID:                deviceID,
				Platform:                "android",
				WalletVersionIdentifier: authoringAndroidVersion,
				ActorID:                 user.Id,
				Mode:                    actionauthor.SessionModeFCAF,
				FCAFSuite:               actionauthor.FCAFRelyingPartySuite,
			}
			ticketGrant, _ := enqueued.ActionAuthor["ticket_grant"].(string)
			require.NoError(t, actionauthor.VerifyTicket(app, ticketGrant, want))
			chat := want
			chat.Mode = ""
			chat.FCAFSuite = ""
			require.ErrorIs(
				t,
				actionauthor.VerifyTicket(app, ticketGrant, chat),
				actionauthor.ErrForbidden,
			)
		},
	}).Test(t)
	require.Equal(t, actionauthor.SessionModeFCAF, enqueued.ActionAuthor["mode"])
	require.Equal(t, actionauthor.FCAFRelyingPartySuite, enqueued.ActionAuthor["fcaf_suite"])
	require.Equal(t, "Double tap the PIN pad", enqueued.ActionAuthor["fcaf_guidance"])
}

func TestActionAuthorStartRefusesInvalidFCAFGuidance(t *testing.T) {
	token := authoringToken(t, "userA")
	enqueued := stubActionAuthorQueue(t, true)
	for _, scenario := range []struct {
		name     string
		mode     string
		guidance string
		content  []string
	}{
		{
			name:     "guidance for a chat",
			mode:     "chat",
			guidance: "Double tap the PIN pad",
			content:  []string{`"invalid_request"`, "fcaf_guidance needs mode fcaf"},
		},
		{
			name:     "guidance over 2000 characters",
			mode:     actionauthor.SessionModeFCAF,
			guidance: strings.Repeat("é", 2001),
			content:  []string{"FCAFGuidance", "max"},
		},
	} {
		(&tests.ApiScenario{
			Name:   scenario.name,
			Method: http.MethodPost,
			URL:    "/api/action-author/sessions",
			Body: strings.NewReader(
				`{"device_id":"` + authoringAdminRunner + `/android-emulator",` +
					`"wallet_version_identifier":"` + authoringAndroidVersion + `",` +
					`"mode":"` + scenario.mode + `","fcaf_guidance":"` + scenario.guidance + `"}`,
			),
			Headers:         map[string]string{"Authorization": "Bearer " + token},
			ExpectedStatus:  http.StatusBadRequest,
			ExpectedContent: scenario.content,
			TestAppFactory:  setupActionAuthorApp,
		}).Test(t)
	}
	require.Empty(t, enqueued.TicketID)
}

func TestActionAuthorStartQueuesSessionWithDevicePlatform(t *testing.T) {
	token := authoringToken(t, "userA")
	scenarios := []struct {
		runner   string
		device   string
		version  string
		platform string
	}{
		{device: "android-phone", version: authoringAndroidVersion, platform: "android"},
		{device: "android-emulator", version: authoringAndroidVersion, platform: "android"},
		{device: "redroid", version: authoringAndroidVersion, platform: "android"},
		{device: "ios-simulator", version: authoringBothVersion, platform: "ios"},
		// Tenant runners of the organization run the agent too.
		{
			runner:   authoringTenantRunner,
			device:   "android-phone",
			version:  authoringAndroidVersion,
			platform: "android",
		},
	}
	for _, scenario := range scenarios {
		enqueued := stubActionAuthorQueue(t, true)
		runner := scenario.runner
		if runner == "" {
			runner = authoringAdminRunner
		}
		deviceID := runner + "/" + scenario.device
		var response ActionAuthorStartResponse
		var runnerNamespace string
		(&tests.ApiScenario{
			Name:   deviceID,
			Method: http.MethodPost,
			URL:    "/api/action-author/sessions",
			Body: strings.NewReader(
				`{"device_id":"` + deviceID + `","wallet_version_identifier":"` + scenario.version + `"}`,
			),
			Headers:         map[string]string{"Authorization": "Bearer " + token},
			ExpectedStatus:  http.StatusAccepted,
			ExpectedContent: []string{`"ticket_id"`},
			TestAppFactory:  setupActionAuthorApp,
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
				body, err := io.ReadAll(res.Body)
				require.NoError(t, err)
				require.NoError(t, json.Unmarshal(body, &response))
				// Credimi signs the ticket it enqueues for the ticket's
				// session workflow in the runner's namespace, for the
				// caller's organization; the start activity signs the
				// session, so the ticket has no grant.
				require.NotContains(t, enqueued.ActionAuthor, "grant")
				runnerNamespace = authoringRunnerNamespace(t, app, path.Base(runner))
				ticketGrant, _ := enqueued.ActionAuthor["ticket_grant"].(string)
				user, err := app.FindAuthRecordByEmail("users", "userA@example.org")
				require.NoError(t, err)
				want := actionauthor.SessionGrant{
					SessionWorkflowID:       actionauthor.SessionWorkflowID(strings.TrimPrefix(runnerNamespace, "runner-"), response.TicketID),
					Namespace:               runnerNamespace,
					Organization:            "usera-s-organization",
					DeviceID:                deviceID,
					Platform:                scenario.platform,
					WalletVersionIdentifier: scenario.version,
					ActorID:                 user.Id,
				}
				require.NoError(t, actionauthor.VerifyTicket(app, ticketGrant, want))
				require.ErrorIs(
					t,
					actionauthor.VerifySession(app, ticketGrant, want),
					actionauthor.ErrForbidden,
				)
				delete(enqueued.ActionAuthor, "ticket_grant")
			},
		}).Test(t)

		require.NotEmpty(t, response.TicketID)
		require.Equal(t, ActionAuthorStartResponse{
			SessionID: actionauthor.SessionWorkflowID(
				strings.TrimPrefix(runnerNamespace, "runner-"),
				response.TicketID,
			),
			TicketID:                response.TicketID,
			DeviceID:                deviceID,
			Status:                  "queued",
			Position:                1,
			WalletVersionIdentifier: scenario.version,
		}, response)
		require.Equal(t, response.TicketID, enqueued.TicketID)
		require.Equal(t, "usera-s-organization", enqueued.OwnerNamespace)
		require.Equal(t, deviceID, enqueued.DeviceID)
		require.Equal(t, []string{deviceID}, enqueued.RequiredDeviceIDs)
		require.Equal(t, deviceID, enqueued.LeaderDeviceID)
		require.False(t, enqueued.EnqueuedAt.IsZero())
		require.Equal(t, mobiledevicesemaphore.RunKindActionAuthor, enqueued.RunKind)
		require.Empty(t, enqueued.YAML)
		user, err := getUserRecordFromName("userA")
		require.NoError(t, err)
		require.Equal(t, map[string]any{
			"device_id":                 deviceID,
			"platform":                  scenario.platform,
			"wallet_version_identifier": scenario.version,
			"actor_id":                  user.Id,
			"namespace":                 runnerNamespace,
			"organization":              "usera-s-organization",
		}, enqueued.ActionAuthor)
	}
}

const authoringStoreWallet = "usera-s-organization/authoring-store-wallet"

// setupActionAuthorStoreApp adds to the action author fixture a wallet of
// userA's organization on both the Play Store and the App Store.
func setupActionAuthorStoreApp(t testing.TB) *tests.TestApp {
	app := setupActionAuthorApp(t)
	org, err := app.FindFirstRecordByData(
		"organizations",
		"canonified_name",
		"usera-s-organization",
	)
	require.NoError(t, err)
	wallets, err := app.FindCollectionByNameOrId("wallets")
	require.NoError(t, err)
	wallet := core.NewRecord(wallets)
	wallet.Set("owner", org.Id)
	wallet.Set("name", "Authoring store wallet")
	wallet.Set("google_app_id", "com.credenco.wallet")
	wallet.Set("apple_app_id", "com.credenco.wallet")
	wallet.Set("appstore_url", "https://apps.apple.com/app/credenco/id1")
	require.NoError(t, app.Save(wallet))
	return app
}

func TestActionAuthorStartQueuesStoreWalletSession(t *testing.T) {
	token := authoringToken(t, "userA")
	t.Setenv(semaphoreclient.WaitTimeoutEnv, "1h")
	enqueued := stubActionAuthorQueue(t, true)
	deviceID := authoringAdminRunner + "/android-phone"
	(&tests.ApiScenario{
		Name:            "store wallet",
		Method:          http.MethodPost,
		URL:             "/api/action-author/sessions",
		Body:            strings.NewReader(startSessionBody(deviceID, authoringStoreWallet)),
		Headers:         map[string]string{"Authorization": "Bearer " + token},
		ExpectedStatus:  http.StatusAccepted,
		ExpectedContent: []string{`"wallet_version_identifier":"` + authoringStoreWallet + `"`},
		TestAppFactory:  setupActionAuthorStoreApp,
	}).Test(t)

	require.NotEmpty(t, enqueued.TicketID)
	require.Equal(t, deviceID, enqueued.DeviceID)
	require.Equal(t, authoringStoreWallet, enqueued.ActionAuthor["wallet_version_identifier"])
	require.Equal(t, "android", enqueued.ActionAuthor["platform"])
	require.Equal(t, 3600, enqueued.WaitTimeoutSeconds)
}

func TestActionAuthorStartRefusesStoreWalletOnIOSSimulator(t *testing.T) {
	token := authoringToken(t, "userA")
	enqueued := stubActionAuthorQueue(t, true)
	(&tests.ApiScenario{
		Name:   "store wallet on an iOS simulator",
		Method: http.MethodPost,
		URL:    "/api/action-author/sessions",
		Body: strings.NewReader(
			startSessionBody(authoringAdminRunner+"/ios-simulator", authoringStoreWallet),
		),
		Headers:        map[string]string{"Authorization": "Bearer " + token},
		ExpectedStatus: http.StatusBadRequest,
		ExpectedContent: []string{
			`"invalid_request"`,
			"the iOS simulator has no App Store: upload a simulator .app as a wallet version",
		},
		TestAppFactory: setupActionAuthorStoreApp,
	}).Test(t)
	require.Empty(t, enqueued.TicketID)
}

func TestActionAuthorStartMapsQueueFailures(t *testing.T) {
	token := authoringToken(t, "userA")
	for name, tc := range map[string]struct {
		clientErr  error
		enqueueErr error
		status     int
		expected   string
	}{
		"temporal unavailable": {
			clientErr: errors.New("dial failed"),
			status:    http.StatusServiceUnavailable,
			expected:  `"temporal_unavailable"`,
		},
		"queue limit": {
			enqueueErr: temporal.NewApplicationError(
				"queue limit exceeded for runner admin-runner: 1 of 1",
				mobiledevicesemaphore.ErrQueueLimitExceeded,
			),
			status:   http.StatusConflict,
			expected: "queue limit exceeded",
		},
		"enqueue failure": {
			enqueueErr: errors.New("update failed"),
			status:     http.StatusServiceUnavailable,
			expected:   `"start_failed"`,
		},
	} {
		stubActionAuthorQueue(t, true)
		origCancel := cancelRunTicket
		var canceled []string
		cancelRunTicket = func(
			_ context.Context,
			deviceID string,
			req mobiledevicesemaphore.MobileDeviceSemaphoreRunCancelRequest,
		) (mobiledevicesemaphore.MobileDeviceSemaphoreRunStatusView, error) {
			canceled = append(canceled, deviceID+"/"+req.TicketID)
			return mobiledevicesemaphore.MobileDeviceSemaphoreRunStatusView{}, nil
		}
		t.Cleanup(func() { cancelRunTicket = origCancel })
		if tc.clientErr != nil {
			queueTemporalClient = func(string) (client.Client, error) { return nil, tc.clientErr }
		}
		if tc.enqueueErr != nil {
			enqueueActionAuthorTicket = func(
				context.Context,
				client.Client,
				string,
				mobiledevicesemaphore.MobileDeviceSemaphoreEnqueueRunRequest,
			) (mobiledevicesemaphore.MobileDeviceSemaphoreEnqueueRunResponse, error) {
				return mobiledevicesemaphore.MobileDeviceSemaphoreEnqueueRunResponse{}, tc.enqueueErr
			}
		}
		(&tests.ApiScenario{
			Name:            name,
			Method:          http.MethodPost,
			URL:             "/api/action-author/sessions",
			Body:            strings.NewReader(startSessionBody(authoringAdminRunner+"/android-phone", authoringAndroidVersion)),
			Headers:         map[string]string{"Authorization": "Bearer " + token},
			ExpectedStatus:  tc.status,
			ExpectedContent: []string{tc.expected},
			TestAppFactory:  setupActionAuthorApp,
		}).Test(t)
		if name == "enqueue failure" {
			require.Len(t, canceled, 1, name)
		} else {
			require.Empty(t, canceled, name)
		}
	}
}

func TestActionAuthorStartRequiresRunningAgent(t *testing.T) {
	token := authoringToken(t, "userA")
	for _, tc := range []struct {
		name     string
		describe func() (*workflowservice.DescribeTaskQueueResponse, error)
		status   int
		expected []string
	}{
		{
			name: "no poller",
			describe: func() (*workflowservice.DescribeTaskQueueResponse, error) {
				return &workflowservice.DescribeTaskQueueResponse{}, nil
			},
			status: http.StatusServiceUnavailable,
			expected: []string{
				`"agent_unavailable"`,
				"this runner's action author is not enabled or not running",
			},
		},
		{
			name: "stale poller",
			describe: func() (*workflowservice.DescribeTaskQueueResponse, error) {
				return actionAuthorPollerAt(time.Now().Add(-3 * time.Minute)), nil
			},
			status:   http.StatusServiceUnavailable,
			expected: []string{`"agent_unavailable"`},
		},
		{
			name: "describe error",
			describe: func() (*workflowservice.DescribeTaskQueueResponse, error) {
				return nil, errors.New("consistent query buffer is full")
			},
			status:   http.StatusServiceUnavailable,
			expected: []string{`"agent_unavailable"`},
		},
		{
			name:     "fresh poller",
			describe: func() (*workflowservice.DescribeTaskQueueResponse, error) { return freshActionAuthorPoller(), nil },
			status:   http.StatusAccepted,
			expected: []string{`"ticket_id"`},
		},
	} {
		enqueued := stubActionAuthorQueue(t, true)
		var namespaces, taskQueues []string
		queueTemporalClient = func(namespace string) (client.Client, error) {
			namespaces = append(namespaces, namespace)
			return nil, nil
		}
		stubActionAuthorAgent(
			t,
			func(taskQueue string) (*workflowservice.DescribeTaskQueueResponse, error) {
				taskQueues = append(taskQueues, taskQueue)
				return tc.describe()
			},
		)
		(&tests.ApiScenario{
			Name:   tc.name,
			Method: http.MethodPost,
			URL:    "/api/action-author/sessions",
			Body: strings.NewReader(
				startSessionBody(authoringAdminRunner+"/android-emulator", authoringAndroidVersion),
			),
			Headers:         map[string]string{"Authorization": "Bearer " + token},
			ExpectedStatus:  tc.status,
			ExpectedContent: tc.expected,
			TestAppFactory:  setupActionAuthorApp,
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, _ *http.Response) {
				// The agent is described in the runner's namespace.
				require.Equal(
					t,
					authoringRunnerNamespace(t, app, "admin-runner"),
					namespaces[0],
					tc.name,
				)
			},
		}).Test(t)
		require.Equal(t, []string{authoringAdminRunner + "-ActionAuthor"}, taskQueues, tc.name)
		if tc.status == http.StatusAccepted {
			require.NotEmpty(t, enqueued.TicketID, tc.name)
		} else {
			require.Empty(t, enqueued.TicketID, tc.name)
		}
	}
}

func TestActionAuthorStartRefusesRunnerWithoutAgent(t *testing.T) {
	token := authoringToken(t, "userA")
	enqueued := stubActionAuthorQueue(t, true)
	var described []string
	stubActionAuthorAgent(
		t,
		func(taskQueue string) (*workflowservice.DescribeTaskQueueResponse, error) {
			described = append(described, taskQueue)
			return freshActionAuthorPoller(), nil
		},
	)
	(&tests.ApiScenario{
		Name:   "agent not enabled",
		Method: http.MethodPost,
		URL:    "/api/action-author/sessions",
		Body: strings.NewReader(
			startSessionBody(authoringAdminRunner+"/android-emulator", authoringAndroidVersion),
		),
		Headers:        map[string]string{"Authorization": "Bearer " + token},
		ExpectedStatus: http.StatusServiceUnavailable,
		ExpectedContent: []string{
			`"agent_unavailable"`,
			"this runner's action author is not enabled or not running",
		},
		TestAppFactory: func(t testing.TB) *tests.TestApp {
			app := setupActionAuthorApp(t)
			runner, err := app.FindFirstRecordByData("mobile_runners", "name", "admin-runner")
			require.NoError(t, err)
			runner.Set("agent_enabled", false)
			require.NoError(t, app.Save(runner))
			return app
		},
	}).Test(t)
	// An agent that is not enabled is unavailable: Temporal is not asked.
	require.Empty(t, described)
	require.Empty(t, enqueued.TicketID)
}

func TestActionAuthorDevicesListsOwnAndOfferedRunnerDevices(t *testing.T) {
	tenantPhone := authoringDevice("android-phone", "android_phone", "android", false)
	tenantPhone.Path = authoringTenantRunner + "/android-phone"
	tenantPhone.RunnerName = "tenant-runner"
	tenantPhone.Model = "openai_compatible"
	foreignEmulator := authoringDevice("android-emulator", "android_emulator", "android", true)
	foreignEmulator.Path = authoringForeignRunner + "/android-emulator"
	foreignEmulator.RunnerName = "foreign-admin-runner"
	foreignEmulator.RunnerOwner = "userB's organization"
	foreignEmulator.Model = ""
	own := []ActionAuthorDevice{
		authoringDevice("android-emulator", "android_emulator", "android", true),
		authoringDevice("android-phone", "android_phone", "android", false),
		authoringDevice("ios-simulator", "ios_simulator", "ios", false),
		authoringDevice("redroid", "redroid", "android", false),
	}
	for _, tc := range []struct {
		name   string
		user   string
		others int
		// expected devices; foreign-admin-runner is published in every case.
		expected []ActionAuthorDevice
	}{
		{
			name:     "foreign runner offers the agent only to its organization",
			user:     "userA",
			expected: append(append([]ActionAuthorDevice{}, own...), tenantPhone),
		},
		{
			name:     "foreign runner offers the agent to other organizations",
			user:     "userA",
			others:   1000,
			expected: append(append([]ActionAuthorDevice{}, own...), foreignEmulator, tenantPhone),
		},
		{name: "organization without runners", user: "userC", expected: []ActionAuthorDevice{}},
	} {
		stubActionAuthorQueue(t, true)
		var response ActionAuthorDevicesResponse
		(&tests.ApiScenario{
			Name:           tc.name,
			Method:         http.MethodGet,
			URL:            "/api/action-author/devices",
			Headers:        map[string]string{"Authorization": "Bearer " + authoringToken(t, tc.user)},
			ExpectedStatus: http.StatusOK,
			ExpectedContent: []string{
				`"devices"`,
			},
			TestAppFactory: func(t testing.TB) *tests.TestApp {
				app := setupActionAuthorApp(t)
				runner, err := app.FindFirstRecordByData("mobile_runners", "name", "foreign-admin-runner")
				require.NoError(t, err)
				runner.Set("published", true)
				runner.Set("agent_others_daily_tokens", tc.others)
				require.NoError(t, app.Save(runner))
				for name, agent := range map[string][2]string{
					"admin-runner":  {"anthropic", "claude-sonnet-5-5"},
					"tenant-runner": {"openai_compatible", ""},
				} {
					runner, err := app.FindFirstRecordByData("mobile_runners", "name", name)
					require.NoError(t, err)
					runner.Set("agent_provider", agent[0])
					runner.Set("agent_model", agent[1])
					require.NoError(t, app.Save(runner))
				}
				return app
			},
			AfterTestFunc: func(t testing.TB, _ *tests.TestApp, res *http.Response) {
				body, err := io.ReadAll(res.Body)
				require.NoError(t, err)
				require.NoError(t, json.Unmarshal(body, &response))
			},
		}).Test(t)
		require.Equal(t, tc.expected, response.Devices, tc.name)
	}
}

func TestActionAuthorDevicesReportsAgentPerRunner(t *testing.T) {
	token := authoringToken(t, "userA")
	for _, tc := range []struct {
		name      string
		clientErr error
		expected  map[string]bool
	}{
		{
			name:     "agent on the admin runner only",
			expected: map[string]bool{"admin-runner": true, "tenant-runner": false},
		},
		{
			name:      "temporal unreachable",
			clientErr: errors.New("dial failed"),
			expected:  map[string]bool{"admin-runner": false, "tenant-runner": false},
		},
	} {
		stubActionAuthorQueue(t, true)
		// Namespaces each task queue was described in; runners are checked in parallel.
		var mu sync.Mutex
		describes := map[string][]string{}
		queueTemporalClient = func(ns string) (client.Client, error) {
			return namespacedClient{namespace: ns}, tc.clientErr
		}
		describeActionAuthorTaskQueue = func(
			_ context.Context,
			c client.Client,
			taskQueue string,
		) (*workflowservice.DescribeTaskQueueResponse, error) {
			mu.Lock()
			describes[taskQueue] = append(describes[taskQueue], c.(namespacedClient).namespace)
			mu.Unlock()
			if taskQueue == authoringAdminRunner+"-ActionAuthor" {
				return freshActionAuthorPoller(), nil
			}
			return &workflowservice.DescribeTaskQueueResponse{}, nil
		}
		var response ActionAuthorDevicesResponse
		var adminNamespace, tenantNamespace string
		(&tests.ApiScenario{
			Name:            tc.name,
			Method:          http.MethodGet,
			URL:             "/api/action-author/devices",
			Headers:         map[string]string{"Authorization": "Bearer " + token},
			ExpectedStatus:  http.StatusOK,
			ExpectedContent: []string{`"agent_available"`},
			TestAppFactory:  setupActionAuthorApp,
			AfterTestFunc: func(t testing.TB, app *tests.TestApp, res *http.Response) {
				body, err := io.ReadAll(res.Body)
				require.NoError(t, err)
				require.NoError(t, json.Unmarshal(body, &response))
				adminNamespace = authoringRunnerNamespace(t, app, "admin-runner")
				tenantNamespace = authoringRunnerNamespace(t, app, "tenant-runner")
			},
		}).Test(t)

		available := map[string]bool{}
		for _, device := range response.Devices {
			available[device.RunnerName] = device.AgentAvailable
		}
		require.Equal(t, tc.expected, available, tc.name)
		if tc.clientErr != nil {
			require.Empty(t, describes, tc.name)
		} else {
			// Once per runner in its namespace, however many devices it has.
			require.Equal(t, map[string][]string{
				authoringAdminRunner + "-ActionAuthor":  {adminNamespace},
				authoringTenantRunner + "-ActionAuthor": {tenantNamespace},
			}, describes, tc.name)
		}
	}
}

// namespacedClient tells task queue stubs which namespace a client is for.
type namespacedClient struct {
	client.Client
	namespace string
}

func TestActionAuthorDevicesChecksRunnersInParallel(t *testing.T) {
	token := authoringToken(t, "userA")

	const checkDuration = 200 * time.Millisecond
	stubActionAuthorQueue(t, true)
	stubActionAuthorAgent(
		t,
		func(taskQueue string) (*workflowservice.DescribeTaskQueueResponse, error) {
			time.Sleep(checkDuration)
			if taskQueue == authoringTenantRunner+"-ActionAuthor" {
				return &workflowservice.DescribeTaskQueueResponse{}, nil
			}
			return freshActionAuthorPoller(), nil
		},
	)
	var response ActionAuthorDevicesResponse
	var started time.Time
	var elapsed time.Duration
	(&tests.ApiScenario{
		Name:            "three runners",
		Method:          http.MethodGet,
		URL:             "/api/action-author/devices",
		Headers:         map[string]string{"Authorization": "Bearer " + token},
		ExpectedStatus:  http.StatusOK,
		ExpectedContent: []string{`"agent_available"`},
		TestAppFactory: func(t testing.TB) *tests.TestApp {
			app := setupActionAuthorApp(t)
			org, err := app.FindFirstRecordByData(
				"organizations",
				"name",
				"userA's organization",
			)
			require.NoError(t, err)
			createAuthoringDevice(
				t,
				app,
				createAuthoringRunner(t, app, org.Id, "second-admin-runner", true),
				"android_emulator",
			)
			return app
		},
		BeforeTestFunc: func(testing.TB, *tests.TestApp, *core.ServeEvent) {
			started = time.Now()
		},
		AfterTestFunc: func(t testing.TB, _ *tests.TestApp, res *http.Response) {
			elapsed = time.Since(started)
			body, err := io.ReadAll(res.Body)
			require.NoError(t, err)
			require.NoError(t, json.Unmarshal(body, &response))
		},
	}).Test(t)

	require.Less(t, elapsed, 3*checkDuration, "three runner checks must overlap")
	available := map[string]bool{}
	for _, device := range response.Devices {
		available[device.RunnerName] = device.AgentAvailable
	}
	require.Equal(t, map[string]bool{
		"admin-runner":        true,
		"second-admin-runner": true,
		"tenant-runner":       false,
	}, available)
}

// authoringDevice is a device of userA's admin-managed runner, which reports
// the anthropic provider and model.
func authoringDevice(name, deviceType, platform string, online bool) ActionAuthorDevice {
	var runsAhead *int
	if online {
		// Online devices report their runs ahead; stubActionAuthorQueue has none.
		runsAhead = new(int)
	}
	return ActionAuthorDevice{
		Path:           authoringAdminRunner + "/" + name,
		Name:           name,
		RunnerName:     "admin-runner",
		RunnerOwner:    "userA's organization",
		Model:          "anthropic / claude-sonnet-5-5",
		Type:           deviceType,
		Platform:       platform,
		IsOnline:       online,
		AgentAvailable: true,
		RunsAhead:      runsAhead,
	}
}

func TestActionAuthorDevicesReportsRunsAheadOfOnlineDevices(t *testing.T) {
	for _, tc := range []struct {
		name     string
		state    workflows.MobileDeviceSemaphoreStateView
		queueErr error
		// expected runs_ahead of the online emulator; nil when absent.
		expected *int
	}{
		{
			name:     "waiting runs",
			state:    workflows.MobileDeviceSemaphoreStateView{QueueLen: 2},
			expected: func() *int { runs := 2; return &runs }(),
		},
		{
			name:     "running and waiting runs",
			state:    workflows.MobileDeviceSemaphoreStateView{SlotsUsed: 1, QueueLen: 2},
			expected: func() *int { runs := 3; return &runs }(),
		},
		{name: "queue unreadable", queueErr: errors.New("temporal down")},
	} {
		stubActionAuthorQueue(t, true)
		queried := []string{}
		queryMobileDeviceSemaphoreState = func(
			_ context.Context,
			deviceID string,
		) (workflows.MobileDeviceSemaphoreStateView, error) {
			queried = append(queried, deviceID)
			return tc.state, tc.queueErr
		}
		var body map[string][]map[string]any
		(&tests.ApiScenario{
			Name:            tc.name,
			Method:          http.MethodGet,
			URL:             "/api/action-author/devices",
			Headers:         map[string]string{"Authorization": "Bearer " + authoringToken(t, "userA")},
			ExpectedStatus:  http.StatusOK,
			ExpectedContent: []string{`"devices"`},
			TestAppFactory:  setupActionAuthorApp,
			AfterTestFunc: func(t testing.TB, _ *tests.TestApp, res *http.Response) {
				raw, err := io.ReadAll(res.Body)
				require.NoError(t, err)
				require.NoError(t, json.Unmarshal(raw, &body))
			},
		}).Test(t)

		// Only online devices are queried: userA's admin runner emulator.
		require.Equal(t, []string{authoringAdminRunner + "/android-emulator"}, queried, tc.name)
		for _, device := range body["devices"] {
			runsAhead, reported := device["runs_ahead"]
			if device["path"] == authoringAdminRunner+"/android-emulator" && tc.expected != nil {
				require.Equal(t, float64(*tc.expected), runsAhead, tc.name)
				continue
			}
			require.False(t, reported, "%s: %v", tc.name, device)
		}
	}
}
