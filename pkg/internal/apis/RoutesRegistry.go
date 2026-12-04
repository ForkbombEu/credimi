// SPDX-FileCopyrightText: 2025 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package apis

import (
	"github.com/forkbombeu/credimi/pkg/internal/apis/handlers"
	"github.com/forkbombeu/credimi/pkg/internal/routing"
	"github.com/pocketbase/pocketbase/core"
)

var RouteGroups []routing.RouteGroup = []routing.RouteGroup{
	handlers.WorkflowsRoutes,
	handlers.ApiKeyRoutes,
	handlers.SchedulesRoutes,
	handlers.CustomIntegrationsRoutes,
	handlers.MobileRunnersPublicRoutes,
	handlers.MobileDevicesPublicRoutes,
	handlers.ActionAuthorRoutes,
	// handlers.ScoreboardRoutes,
}

var RouteGroupsNotExported []routing.RouteGroup = []routing.RouteGroup{
	handlers.ConformanceRoutes,
	handlers.TemplateRoutes,
	handlers.IssuersRoutes,
	handlers.WalletRoutes,
	handlers.WalletInternalRoutes,
	handlers.DeepLinkRoutes,
	handlers.WorkflowListingRoutes,
	handlers.PipelineRoutes,
	handlers.PipelineInternalRoutes,
	handlers.CanonifyRoutes,
	handlers.ConformanceCheckRoutes,
	handlers.OrganizationRoutes,
	// handlers.ScoreboardPublicRoutes,
	handlers.CloneRecord,
	handlers.MobileRunnerRegistrationRoutes,
	handlers.MobileDeviceRegistrationRoutes,
	handlers.MobileRunnerLifecycleRoutes,
	handlers.MobileRunnerDashboardSignInRoutes,
	handlers.WebPushRoutes,
	handlers.ConformanceCatalogRoutes,
	handlers.ConformanceChecksRecordsRoutes,
	handlers.ConformanceSuitesRecordsRoutes,
	handlers.ClaudeBillingRoutes,
	handlers.ClaudeBillingCallbackRoutes,
}

func RegisterMyRoutes(app core.App) {
	for _, group := range RouteGroups {
		group.Add(app)
	}
	for _, group := range RouteGroupsNotExported {
		group.Add(app)
	}
}
