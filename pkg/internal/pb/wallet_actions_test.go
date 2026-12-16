// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package pb

import (
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"github.com/forkbombeu/credimi/pkg/internal/actionauthor"
	"github.com/pocketbase/pocketbase"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/router"
	"github.com/stretchr/testify/require"
)

func TestWalletActionHooksRequireInstallCategoryForPlayStoreLink(t *testing.T) {
	app := pocketbase.NewWithConfig(pocketbase.Config{DefaultDataDir: t.TempDir()})
	RegisterWalletActionHooks(app)

	record := core.NewRecord(core.NewBaseCollection(walletActionsCollectionName))
	record.Set(
		"code",
		"appId: com.sphereon.ssi.wallet\n---\n- openLink: \"market://details?id=com.sphereon.ssi.wallet\"",
	)
	record.Set("category", "onboarding")

	event := &core.RecordEvent{App: app}
	event.Record = record
	err := app.OnRecordCreate(walletActionsCollectionName).Trigger(
		event,
		func(_ *core.RecordEvent) error { return nil },
	)
	apiErr := &router.ApiError{}
	ok := errors.As(err, &apiErr)
	require.True(t, ok)
	category := apiErr.Data["category"].(map[string]any)
	require.Equal(t, validationWalletActionMarketLinkRequiresInstallApp, category["code"])
}

func TestWalletActionHooksAllowInstallCategoryForPlayStoreLink(t *testing.T) {
	app := pocketbase.NewWithConfig(pocketbase.Config{DefaultDataDir: t.TempDir()})
	RegisterWalletActionHooks(app)

	record := core.NewRecord(core.NewBaseCollection(walletActionsCollectionName))
	record.Set("code", "- openLink: \"market://details?id=com.sphereon.ssi.wallet\"")
	record.Set("category", "install-app")

	event := &core.RecordEvent{App: app}
	event.Record = record
	err := app.OnRecordCreate(walletActionsCollectionName).Trigger(
		event,
		func(_ *core.RecordEvent) error { return nil },
	)
	require.NoError(t, err)
}

func TestWalletActionHooksRefuseToPublishAnUnreviewedAction(t *testing.T) {
	app := pocketbase.NewWithConfig(pocketbase.Config{DefaultDataDir: t.TempDir()})
	RegisterWalletActionHooks(app)

	code := "appId: eu.wallet\n---\n- launchApp\n"
	publish := func(unreviewed bool) error {
		provenance, err := json.Marshal(actionauthor.Provenance{
			WorkflowID: "session",
			YAMLSHA256: actionauthor.CodeSHA256(code),
			Unreviewed: unreviewed,
		})
		require.NoError(t, err)
		record := core.NewRecord(core.NewBaseCollection(walletActionsCollectionName))
		record.Set("code", code)
		record.Set("category", "onboarding")
		record.Set("authoring_provenance", string(provenance))
		record.Set("published", true)
		event := &core.RecordEvent{App: app}
		event.Record = record
		return app.OnRecordUpdate(walletActionsCollectionName).Trigger(
			event,
			func(_ *core.RecordEvent) error { return nil },
		)
	}

	err := publish(true)
	apiErr := &router.ApiError{}
	require.True(t, errors.As(err, &apiErr))
	require.Equal(t, http.StatusBadRequest, apiErr.Status)
	published := apiErr.Data["published"].(map[string]any)
	require.Equal(t, "unreviewed_action", published["code"])
	require.Equal(
		t,
		"Keep the action in the FCAF coverage before publishing it.",
		published["message"],
	)

	// Once an owner keeps it, the action can be published.
	require.NoError(t, publish(false))
}
