// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package pb

import (
	"encoding/json"
	"regexp"
	"time"

	"github.com/forkbombeu/credimi/pkg/internal/actionauthor"
	validation "github.com/pocketbase/ozzo-validation/v4"
	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"
)

const (
	walletActionsCollectionName                        = "wallet_actions"
	validationWalletActionMarketLinkRequiresInstallApp = "validation_wallet_action_market_link_requires_install_app"
	// agentAuthoredField tells clients the action author agent validated the stored code,
	// without exposing the hidden provenance.
	agentAuthoredField = "__agent_authored__"
)

var playStoreDetailsLinkPattern = regexp.MustCompile(
	`(?m)^\s*-\s*openLink:\s*["']market://details\?id=[^"']+["']\s*$`,
)

// RegisterWalletActionHooks validates wallet action categories, marks authoring
// provenance whose code a person edited, and marks agent-authored actions.
func RegisterWalletActionHooks(app core.App) {
	app.OnRecordCreate(walletActionsCollectionName).BindFunc(validateWalletActionCategory)
	app.OnRecordUpdate(walletActionsCollectionName).BindFunc(validateWalletActionCategory)
	app.OnRecordUpdate(walletActionsCollectionName).BindFunc(markHandEditedProvenance)
	app.OnRecordEnrich(walletActionsCollectionName).BindFunc(markAgentAuthored)
}

// markAgentAuthored sets agentAuthoredField when the record keeps provenance of an
// action author session. A hand edit of the code clears the session's workflow ID
// (markHandEditedProvenance), so the mark disappears once a human rewrites the action.
func markAgentAuthored(e *core.RecordEnrichEvent) error {
	var provenance actionauthor.Provenance
	authored := json.Unmarshal(
		[]byte(e.Record.GetString("authoring_provenance")),
		&provenance,
	) == nil && provenance.WorkflowID != ""
	e.Record.WithCustomData(true)
	e.Record.Set(agentAuthoredField, authored)
	return e.Next()
}

func validateWalletActionCategory(e *core.RecordEvent) error {
	if !playStoreDetailsLinkPattern.MatchString(e.Record.GetString("code")) ||
		e.Record.GetString("category") == "install-app" {
		return e.Next()
	}

	return apis.NewBadRequestError(
		validationWalletActionMarketLinkRequiresInstallApp,
		validation.Errors{
			"category": validation.NewError(
				validationWalletActionMarketLinkRequiresInstallApp,
				validationWalletActionMarketLinkRequiresInstallApp,
			),
		},
	)
}

// markHandEditedProvenance records a person's edit of the code in the provenance, so
// the action keeps its FCAF role but no longer counts as written by a session. Every
// authoring save writes the hash of the code it stores, so it is never touched here.
// Provenance that cannot be read is dropped.
func markHandEditedProvenance(e *core.RecordEvent) error {
	raw := e.Record.GetString("authoring_provenance")
	if raw == "" || raw == "null" {
		return e.Next()
	}
	var provenance actionauthor.Provenance
	if json.Unmarshal([]byte(raw), &provenance) != nil {
		e.Record.Set("authoring_provenance", nil)
		return e.Next()
	}
	hash := actionauthor.CodeSHA256(e.Record.GetString("code"))
	if provenance.YAMLSHA256 == hash {
		return e.Next()
	}
	provenance.YAMLSHA256 = hash
	provenance.HandEdited = true
	provenance.HandEditedAt = time.Now().UTC().Format(time.RFC3339Nano)
	provenance.WorkflowID, provenance.RunID, provenance.BatchKey = "", "", ""
	provenance.ReplacedCodeSHA256, provenance.ApproverID, provenance.ApprovedAt = "", "", ""
	e.Record.Set("authoring_provenance", provenance)
	return e.Next()
}
