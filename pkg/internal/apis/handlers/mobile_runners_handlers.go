// SPDX-FileCopyrightText: 2025 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/forkbombeu/credimi/pkg/internal/apierror"
	"github.com/forkbombeu/credimi/pkg/internal/middlewares"
	"github.com/forkbombeu/credimi/pkg/internal/mobilerunner"
	"github.com/forkbombeu/credimi/pkg/internal/pbutils"
	"github.com/forkbombeu/credimi/pkg/internal/routing"
	"github.com/forkbombeu/credimi/pkg/internal/temporalclient"
	"github.com/forkbombeu/credimi/pkg/workflowengine"
	"github.com/forkbombeu/credimi/pkg/workflowengine/workflows"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/hook"
	"go.temporal.io/api/serviceerror"
)

type ListMobileRunnersPublicResponseSchema struct {
	Runners []MobileRunnerListItem `json:"runners"`
}

type ListMobileDevicesPublicResponseSchema struct {
	Devices []MobileDeviceListItem `json:"devices"`
}

// MobileDeviceListItem is the public execution-target catalog entry. Runner
// fields are deliberately limited to host context; all scheduling state belongs
// to the device itself.
type MobileDeviceListItem struct {
	Name        string `json:"name"`
	Path        string `json:"path"`
	RunnerID    string `json:"runner_id"`
	RunnerName  string `json:"runner_name"`
	Description string `json:"description,omitempty"`
	Type        string `json:"type,omitempty"`
	Serial      string `json:"serial,omitempty"`
	IsPublished bool   `json:"is_published"`
	IsOwned     bool   `json:"is_owned"`
	IsOnline    bool   `json:"is_online"`
	RunsAhead   *int   `json:"runs_ahead,omitempty"`
	// Platform is android or ios (ios_simulator), the platform Credimi
	// authors and runs FCAF pipelines on for the device's type
	// (actionAuthorPlatform); empty for other types.
	Platform string `json:"platform,omitempty"`
}

type MobileRunnerListItem struct {
	Name         string                     `json:"name"`
	Path         string                     `json:"path"`
	URL          string                     `json:"url,omitempty"`
	Description  string                     `json:"description,omitempty"`
	Type         string                     `json:"type,omitempty"`
	IsPublished  bool                       `json:"is_published"`
	IsOwned      bool                       `json:"is_owned"`
	HealthStatus string                     `json:"health_status"`
	Devices      []MobileRunnerHealthDevice `json:"devices,omitempty"`
	RunsAhead    *int                       `json:"runs_ahead,omitempty"`
}

type MobileRunnerHealthDevice struct {
	Serial      string `json:"serial,omitempty"`
	State       string `json:"state,omitempty"`
	Product     string `json:"product,omitempty"`
	Model       string `json:"model,omitempty"`
	Device      string `json:"device,omitempty"`
	TransportID string `json:"transport_id,omitempty"`
}

type mobileRunnerHealthResponse struct {
	Status  string                     `json:"status"`
	Devices []MobileRunnerHealthDevice `json:"devices,omitempty"`
}

var MobileRunnersPublicRoutes routing.RouteGroup = routing.RouteGroup{
	BaseURL:                "/api/mobile-runners",
	AuthenticationRequired: false,
	Middlewares: []*hook.Handler[*core.RequestEvent]{
		{Func: middlewares.ErrorHandlingMiddleware},
	},
	Routes: []routing.RouteDefinition{
		{
			Method:         http.MethodGet,
			Path:           "",
			OperationID:    "listMobileRunners",
			Handler:        HandleListMobileRunners,
			ResponseSchema: ListMobileRunnersPublicResponseSchema{},
			Summary:        "List available mobile runners",
			Description:    "Lists mobile runners visible to the caller: the caller's own runners and published runners of other organizations, with health and, for online runners, runs_ahead (the runs on the runner's semaphore, running or waiting). url and devices are given only for the caller's own runners (every runner for superusers).",
			QuerySearchAttributes: []routing.QuerySearchAttribute{
				{
					Name:        "view",
					Required:    false,
					Description: "Optional response view. Use \"selector\" to return the lightweight runner selector shape and skip queue/device details.",
				},
			},
			Middlewares: []*hook.Handler[*core.RequestEvent]{
				middlewares.RequireInternalAdminOrAuth(),
			},
		},
	},
}

var MobileDevicesPublicRoutes = routing.RouteGroup{
	BaseURL:                "/api/mobile-devices",
	AuthenticationRequired: false,
	Middlewares: []*hook.Handler[*core.RequestEvent]{
		{Func: middlewares.ErrorHandlingMiddleware},
	},
	Routes: []routing.RouteDefinition{
		{
			Method:         http.MethodGet,
			Path:           "",
			OperationID:    "listMobileDevices",
			Handler:        HandleListMobileDevices,
			ResponseSchema: ListMobileDevicesPublicResponseSchema{},
			Summary:        "List available mobile devices",
			Description:    "Lists independently schedulable mobile devices visible to the caller, grouped by their hosting runner through runner context fields. Online devices report runs_ahead: the runs on the device's semaphore, running or waiting, that a new run waits for. serial is given only for the caller's own devices (every device for superusers). platform (android or ios) is given for the device types Credimi authors actions and runs FCAF pipelines on.",
			Middlewares: []*hook.Handler[*core.RequestEvent]{
				middlewares.RequireInternalAdminOrAuth(),
			},
		},
	},
}

var checkMobileRunnerHealth = checkMobileRunnerHealthHTTP

var errMalformedMobileRunnerURL = errors.New("malformed mobile runner URL")

// Selector lists must stay responsive, so they probe with a much shorter
// deadline than the wallet-APK CI path and probe runners concurrently.
const (
	mobileRunnerListHealthTimeout    = 2 * time.Second
	mobileRunnerListProbeConcurrency = 8
)

type mobileRunnerHealth struct {
	online  bool
	devices []MobileRunnerHealthDevice
	err     error
}

// probeMobileRunnerHealths probes every record concurrently and returns
// results index-aligned with records.
func probeMobileRunnerHealths(
	ctx context.Context,
	records []*core.Record,
) []mobileRunnerHealth {
	results := make([]mobileRunnerHealth, len(records))
	slots := make(chan struct{}, mobileRunnerListProbeConcurrency)
	var wg sync.WaitGroup

	for i, record := range records {
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()

			probeCtx, cancel := context.WithTimeout(ctx, mobileRunnerListHealthTimeout)
			defer cancel()

			online, devices, err := checkMobileRunnerHealth(probeCtx, record)
			results[i] = mobileRunnerHealth{online: online, devices: devices, err: err}
		}()
	}
	wg.Wait()

	return results
}

func enabledMobileRunnerRecords(records []*core.Record) []*core.Record {
	enabled := make([]*core.Record, 0, len(records))
	for _, record := range records {
		// Disabled runners are hidden from every catalog surface, and probing
		// them would cost a health timeout each.
		if record.GetBool("disabled") {
			continue
		}
		enabled = append(enabled, record)
	}

	return enabled
}

func HandleListMobileRunners() func(*core.RequestEvent) error {
	return func(e *core.RequestEvent) error {
		callerOrgID := ""
		if e.Auth == nil {
			return apierror.New(
				http.StatusUnauthorized,
				"auth",
				"authentication_required",
				"authentication is required",
			)
		}
		if !isSuperuserAuth(e.Auth) {
			orgRecord, err := pbutils.GetUserOrganization(e.App, e.Auth.Id)
			if err != nil {
				return apierror.New(
					http.StatusInternalServerError,
					"organization",
					"failed_to_find_user_organization",
					err.Error(),
				)
			}
			callerOrgID = orgRecord.Id
		}

		records, err := listMobileRunnerRecords(e.App, callerOrgID)
		if err != nil {
			return apierror.New(
				http.StatusInternalServerError,
				"mobile_runners",
				"failed_to_list_mobile_runners",
				err.Error(),
			)
		}

		response := ListMobileRunnersPublicResponseSchema{
			Runners: make([]MobileRunnerListItem, 0, len(records)),
		}
		includeDetails := e.Request.URL.Query().Get("view") != "selector"
		enabled := enabledMobileRunnerRecords(records)
		healths := probeMobileRunnerHealths(e.Request.Context(), enabled)
		for i, record := range enabled {
			item, apiErr := mobileRunnerListItem(
				e.Request.Context(),
				e.App,
				record,
				callerOrgID,
				includeDetails,
				healths[i],
			)
			if apiErr != nil {
				return apiErr
			}
			response.Runners = append(response.Runners, item)
		}

		sort.SliceStable(response.Runners, func(i, j int) bool {
			left := response.Runners[i]
			right := response.Runners[j]
			if left.IsOwned != right.IsOwned {
				return left.IsOwned
			}
			if left.HealthStatus != right.HealthStatus {
				return left.HealthStatus == "online"
			}
			return left.Path < right.Path
		})

		return e.JSON(http.StatusOK, response)
	}
}

func HandleListMobileDevices() func(*core.RequestEvent) error {
	return func(e *core.RequestEvent) error {
		callerOrgID, apiErr := mobileRunnerCatalogCaller(e)
		if apiErr != nil {
			return apiErr
		}

		runners, err := listMobileRunnerRecords(e.App, callerOrgID)
		if err != nil {
			return apierror.New(
				http.StatusInternalServerError,
				"mobile_runners",
				"failed_to_list_mobile_runners",
				err.Error(),
			)
		}

		response := ListMobileDevicesPublicResponseSchema{Devices: make([]MobileDeviceListItem, 0)}
		enabled := enabledMobileRunnerRecords(runners)
		now := time.Now()
		for _, runner := range enabled {
			// The selector reports recent heartbeats, not a live probe. A probe
			// answers for the instant the page renders, which is already stale
			// when the operator clicks, and it costs one timeout per runner on
			// every load. The run path decides availability for real.
			runnerOnline := mobilerunner.RecentlyAlive(runner, now) &&
				mobilerunner.URLUsable(mobilerunner.RunnerURL(runner))
			devices, err := e.App.FindRecordsByFilter(
				"mobile_devices",
				"runner = {:runner}",
				"name",
				-1,
				0,
				dbx.Params{"runner": runner.Id},
			)
			if err != nil {
				return apierror.New(
					http.StatusInternalServerError,
					"mobile_devices",
					"failed_to_list_mobile_devices",
					err.Error(),
				)
			}
			for _, device := range devices {
				item, itemErr := mobileDeviceListItem(
					e.Request.Context(),
					e.App,
					device,
					runner,
					runnerOnline,
					callerOrgID,
				)
				if itemErr != nil {
					return itemErr
				}
				response.Devices = append(response.Devices, item)
			}
		}

		sort.SliceStable(response.Devices, func(i, j int) bool {
			left, right := response.Devices[i], response.Devices[j]
			if left.IsOwned != right.IsOwned {
				return left.IsOwned
			}
			if left.IsOnline != right.IsOnline {
				return left.IsOnline
			}
			return left.Path < right.Path
		})
		return e.JSON(http.StatusOK, response)
	}
}

func mobileRunnerCatalogCaller(e *core.RequestEvent) (string, *apierror.APIError) {
	if e.Auth == nil {
		return "", apierror.New(
			http.StatusUnauthorized,
			"auth",
			"authentication_required",
			"authentication is required",
		)
	}
	if isSuperuserAuth(e.Auth) {
		return "", nil
	}
	orgRecord, err := pbutils.GetUserOrganization(e.App, e.Auth.Id)
	if err != nil {
		return "", apierror.New(
			http.StatusInternalServerError,
			"organization",
			"failed_to_find_user_organization",
			err.Error(),
		)
	}
	return orgRecord.Id, nil
}

func mobileDeviceListItem(
	ctx context.Context,
	app core.App,
	device, runner *core.Record,
	runnerOnline bool,
	callerOrgID string,
) (MobileDeviceListItem, *apierror.APIError) {
	deviceID, err := mobileDeviceIdentifier(app, device)
	if err != nil {
		return MobileDeviceListItem{}, apierror.New(
			http.StatusInternalServerError,
			"device_id",
			"failed_to_build_device_id",
			err.Error(),
		)
	}
	runnerID, err := mobilerunner.RunnerIdentifier(app, runner)
	if err != nil {
		return MobileDeviceListItem{}, apierror.New(
			http.StatusInternalServerError,
			"device_id",
			"failed_to_build_device_id",
			err.Error(),
		)
	}

	item := MobileDeviceListItem{
		Name:        device.GetString("name"),
		Path:        deviceID,
		RunnerID:    runnerID,
		RunnerName:  runner.GetString("name"),
		Description: device.GetString("description"),
		Type:        device.GetString("type"),
		IsPublished: runner.GetBool("published"),
		IsOwned:     callerOrgID != "" && device.GetString("owner") == callerOrgID,
		IsOnline:    runnerOnline && device.GetBool("online"),
		Platform:    actionAuthorPlatform(device.GetString("type")),
	}
	// Serials identify hardware: only the device's organization (and
	// superusers, with an empty callerOrgID) see them.
	if callerOrgID == "" || device.GetString("owner") == callerOrgID {
		item.Serial = device.GetString("serial")
	}
	if item.IsOnline {
		runsAhead, apiErr := mobileDeviceRunsAhead(ctx, deviceID)
		if apiErr != nil {
			return MobileDeviceListItem{}, apiErr
		}
		item.RunsAhead = &runsAhead
	}
	return item, nil
}

func listMobileRunnerRecords(app core.App, callerOrgID string) ([]*core.Record, error) {
	if callerOrgID == "" {
		return app.FindRecordsByFilter("mobile_runners", "", "name", -1, 0)
	}

	return app.FindRecordsByFilter(
		"mobile_runners",
		"owner = {:owner} || published = true",
		"name",
		-1,
		0,
		dbx.Params{"owner": callerOrgID},
	)
}

func mobileRunnerListItem(
	ctx context.Context,
	app core.App,
	record *core.Record,
	callerOrgID string,
	includeDetails bool,
	health mobileRunnerHealth,
) (MobileRunnerListItem, *apierror.APIError) {
	runnerID, err := mobilerunner.RunnerIdentifier(app, record)
	if err != nil {
		return MobileRunnerListItem{}, apierror.New(
			http.StatusInternalServerError,
			"device_id",
			"failed_to_build_device_id",
			err.Error(),
		)
	}

	runnerURL := mobilerunner.RunnerURL(record)
	online := health.err == nil && health.online
	devices := health.devices
	healthStatus := "offline"
	switch {
	case errors.Is(health.err, errMalformedMobileRunnerURL):
		healthStatus = "misconfigured"
	case online:
		healthStatus = "online"
	}

	item := MobileRunnerListItem{
		Name:         record.GetString("name"),
		Path:         runnerID,
		Description:  record.GetString("description"),
		IsPublished:  record.GetBool("published"),
		IsOwned:      callerOrgID != "" && record.GetString("owner") == callerOrgID,
		HealthStatus: healthStatus,
	}

	if includeDetails {
		item.Type = record.GetString("type")
		// The address and device details stay with the runner's organization
		// (and superusers, with an empty callerOrgID).
		if callerOrgID == "" || record.GetString("owner") == callerOrgID {
			item.URL = runnerURL
			item.Devices = devices
		}
	}

	if includeDetails && online {
		runsAhead, apiErr := mobileDeviceRunsAhead(ctx, runnerID)
		if apiErr != nil {
			return MobileRunnerListItem{}, apiErr
		}
		item.RunsAhead = &runsAhead
	}

	return item, nil
}

func checkMobileRunnerHealthHTTP(
	ctx context.Context,
	runner *core.Record,
) (bool, []MobileRunnerHealthDevice, error) {
	runnerURL := mobilerunner.RunnerURL(runner)
	if strings.TrimSpace(runnerURL) == "" {
		return false, nil, errMalformedMobileRunnerURL
	}

	healthURL, err := url.JoinPath(runnerURL, "health")
	if err != nil {
		return false, nil, errMalformedMobileRunnerURL
	}

	healthCtx, cancel := context.WithTimeout(ctx, runnerHealthTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(healthCtx, http.MethodGet, healthURL, nil)
	if err != nil {
		return false, nil, errMalformedMobileRunnerURL
	}

	resp, err := mobilerunner.HTTPClient(runner).Do(req)
	if err != nil {
		return false, nil, nil
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return false, nil, nil
	}

	var health mobileRunnerHealthResponse
	if err := json.NewDecoder(resp.Body).Decode(&health); err != nil {
		return true, nil, nil
	}

	return true, health.Devices, nil
}

// mobileDeviceRunsAhead counts the runs on the device's semaphore, running or
// waiting: the runs a new ticket waits for.
func mobileDeviceRunsAhead(ctx context.Context, deviceID string) (int, *apierror.APIError) {
	state, err := queryMobileDeviceSemaphoreState(ctx, deviceID)
	if err != nil {
		if errors.Is(err, errSemaphoreNotFound) {
			return 0, nil
		}
		return 0, apierror.New(
			http.StatusInternalServerError,
			"mobile_device",
			"failed_to_query_device_queue",
			err.Error(),
		)
	}

	return state.SlotsUsed + state.QueueLen, nil
}

var errSemaphoreNotFound = errors.New("semaphore not found")

var queryMobileDeviceSemaphoreState = queryMobileDeviceSemaphoreStateTemporal

func queryMobileDeviceSemaphoreStateTemporal(
	ctx context.Context,
	runnerID string,
) (workflows.MobileDeviceSemaphoreStateView, error) {
	client, err := temporalclient.GetTemporalClientWithNamespace(
		workflowengine.MobileDeviceSemaphoreDefaultNamespace,
	)
	if err != nil {
		return workflows.MobileDeviceSemaphoreStateView{}, err
	}

	workflowID := workflows.MobileDeviceSemaphoreWorkflowID(runnerID)
	encoded, err := client.QueryWorkflow(
		ctx,
		workflowID,
		"",
		workflows.MobileDeviceSemaphoreStateQuery,
	)
	if err != nil {
		var notFound *serviceerror.NotFound
		if errors.As(err, &notFound) {
			return workflows.MobileDeviceSemaphoreStateView{}, errSemaphoreNotFound
		}
		return workflows.MobileDeviceSemaphoreStateView{}, err
	}

	var state workflows.MobileDeviceSemaphoreStateView
	if err := encoded.Get(&state); err != nil {
		return workflows.MobileDeviceSemaphoreStateView{}, err
	}

	return state, nil
}
