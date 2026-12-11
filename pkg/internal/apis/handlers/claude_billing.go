// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package handlers

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/forkbombeu/credimi/pkg/internal/apierror"
	"github.com/forkbombeu/credimi/pkg/internal/claudebilling"
	"github.com/forkbombeu/credimi/pkg/internal/middlewares"
	"github.com/forkbombeu/credimi/pkg/internal/pbutils"
	"github.com/forkbombeu/credimi/pkg/internal/routing"
	"github.com/forkbombeu/credimi/pkg/internal/signedtoken"
	"github.com/forkbombeu/credimi/pkg/workflowengine"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/hook"
)

const (
	// claudeLinkCookie binds a pending link to the browser that started it;
	// it is sent only to the callback.
	claudeLinkCookie = "credimi_claude_link"
	// claudeLinkCookieLabel is the signedtoken label of that cookie.
	claudeLinkCookieLabel = "credimi/claude-billing/link/v1"
	// claudeCallbackPath is the redirect URI's path, registered in the
	// Claude Console under Credimi's Application URL.
	claudeCallbackPath = "/api/claude-billing/callback"
	// claudeCallbackIssuer is the iss Anthropic sends to the callback.
	claudeCallbackIssuer = "https://identity.anthropic.com/users"
	// claudeLinkTTL is how long an owner has to approve a link.
	claudeLinkTTL = 10 * time.Minute
)

// claudeBilling is the Claude linked billing service, nil when this Credimi
// has none. Tests replace it.
var claudeBilling = sync.OnceValue(func() *claudebilling.Billing {
	cfg, on, err := claudebilling.LoadConfig()
	if err != nil {
		slog.Error("claude billing disabled: invalid configuration", "error", err)
		return nil
	}
	if !on {
		return nil
	}
	return claudebilling.New(cfg)
})

// ClaudeBillingRoutes link an organization to its Claude organization.
var ClaudeBillingRoutes = routing.RouteGroup{
	BaseURL:                "/api/claude-billing",
	AuthenticationRequired: true,
	Middlewares: []*hook.Handler[*core.RequestEvent]{
		{Func: middlewares.ErrorHandlingMiddleware},
	},
	Routes: []routing.RouteDefinition{
		{
			Method:         http.MethodGet,
			Path:           "",
			Handler:        HandleClaudeBillingStatus,
			OperationID:    "claudeBilling.status",
			Summary:        "Read the caller's organization Claude link",
			Description:    "Whether the caller's organization is linked to a Claude organization, who linked it and when. 404 not_enabled when this Credimi has no Claude linked billing.",
			ResponseSchema: ClaudeBillingStatusResponse{},
		},
		{
			Method:         http.MethodPost,
			Path:           "/link",
			Handler:        HandleClaudeBillingLink,
			OperationID:    "claudeBilling.link",
			Summary:        "Start linking the caller's organization to a Claude organization",
			Description:    "Owners only. Answers the Claude page (redirect) where the owner approves billing the organization's action author sessions to their Claude organization; Claude then returns to GET /api/claude-billing/callback.",
			ResponseSchema: ClaudeBillingLinkResponse{},
		},
		{
			Method:         http.MethodPost,
			Path:           "/unlink",
			Handler:        HandleClaudeBillingUnlink,
			OperationID:    "claudeBilling.unlink",
			Summary:        "Unlink the caller's organization from its Claude organization",
			Description:    "Owners only. Revokes the organization's Claude connection. Answers as GET /api/claude-billing.",
			ResponseSchema: ClaudeBillingStatusResponse{},
		},
	},
}

// ClaudeBillingPublicRoutes receive Claude's answer to a link, whose browser
// carries no Credimi auth header, and publish the client assertion keys.
var ClaudeBillingPublicRoutes = routing.RouteGroup{
	BaseURL:                "/api/claude-billing",
	AuthenticationRequired: false,
	Middlewares: []*hook.Handler[*core.RequestEvent]{
		{Func: middlewares.ErrorHandlingMiddleware},
	},
	Routes: []routing.RouteDefinition{
		{
			Method:      http.MethodGet,
			Path:        "/callback",
			Handler:     HandleClaudeBillingCallback,
			OperationID: "claudeBilling.callback",
			Summary:     "Complete a Claude link",
			Description: "Claude's OAuth redirect after an owner approved or refused a link. Redirects (303) to /my/organization?claude_link=linked, or claude_link=error with reason denied, expired, already_linked_elsewhere, invalid_callback or anthropic_error.",
		},
		{
			Method:              http.MethodGet,
			Path:                "/jwks",
			Handler:             HandleClaudeBillingJWKS,
			OperationID:         "claudeBilling.jwks",
			Summary:             "Read the public keys of Credimi's Claude client assertions",
			Description:         "The JWKS uploaded in the Claude Console as the identity provider's keys.",
			ResponseContentType: "application/json",
		},
	},
}

// ClaudeBillingStatusResponse is the Claude link of an organization.
type ClaudeBillingStatusResponse struct {
	Linked       bool   `json:"linked"`
	LinkedByName string `json:"linked_by_name"`
	LinkedAt     string `json:"linked_at"`
}

// ClaudeBillingLinkResponse is the Claude page that approves a link.
type ClaudeBillingLinkResponse struct {
	Redirect string `json:"redirect"`
}

// linkCookie is the signed state of a pending link.
type linkCookie struct {
	OrganizationID string `json:"organization_id"`
	UserID         string `json:"user_id"`
	State          string `json:"state"`
	Verifier       string `json:"verifier"`
	RedirectURI    string `json:"redirect_uri"`
	Expires        int64  `json:"expires"`
}

func claudeBillingNotEnabled() *apierror.APIError {
	return apierror.New(
		http.StatusNotFound,
		"claude_billing",
		"not_enabled",
		"Claude linked billing is not enabled on this Credimi",
	)
}

func claudeAnthropicUnavailable(message string) *apierror.APIError {
	return apierror.New(http.StatusBadGateway, "claude_billing", "anthropic_unavailable", message)
}

// claudeBillingOrganization returns the service and the caller's
// organization, refusing non-owners when owner is true.
func claudeBillingOrganization(
	e *core.RequestEvent,
	owner bool,
) (*claudebilling.Billing, *core.Record, *apierror.APIError) {
	b := claudeBilling()
	if b == nil {
		return nil, nil, claudeBillingNotEnabled()
	}
	if apiErr := requireAuthoringUser(e.Auth); apiErr != nil {
		return nil, nil, apiErr
	}
	org, err := pbutils.GetUserOrganization(e.App, e.Auth.Id)
	if err != nil {
		return nil, nil, apierror.New(
			http.StatusForbidden,
			"claude_billing",
			"forbidden",
			"you are not a member of any organization",
		)
	}
	if !owner {
		return b, org, nil
	}
	isOwner, err := isOrganizationOwner(e.App, e.Auth.Id, org.Id)
	if err != nil {
		return nil, nil, apierror.New(
			http.StatusInternalServerError,
			"claude_billing",
			"internal",
			"failed to check the organization role",
		)
	}
	if !isOwner {
		return nil, nil, apierror.New(
			http.StatusForbidden,
			"claude_billing",
			"forbidden",
			"only owners of the organization can change its Claude link",
		)
	}
	return b, org, nil
}

// claudeBillingStatus answers the Claude link of orgID.
func claudeBillingStatus(
	e *core.RequestEvent,
	b *claudebilling.Billing,
	orgID string,
) error {
	status, err := b.Status(e.App, orgID)
	if err != nil {
		e.App.Logger().Error("claude link status", "organization", orgID, "error", err)
		return apierror.New(
			http.StatusInternalServerError,
			"claude_billing",
			"internal",
			"failed to read the Claude link",
		)
	}
	response := ClaudeBillingStatusResponse{Linked: status.Linked}
	if status.Linked {
		response.LinkedAt = status.LinkedAt.UTC().Format(time.RFC3339)
		if user, err := e.App.FindRecordById("users", status.LinkedBy); err == nil {
			response.LinkedByName = user.GetString("name")
			if response.LinkedByName == "" {
				response.LinkedByName = user.GetString("email")
			}
		}
	}
	return e.JSON(http.StatusOK, response)
}

// HandleClaudeBillingStatus answers the caller organization's Claude link.
func HandleClaudeBillingStatus() func(*core.RequestEvent) error {
	return func(e *core.RequestEvent) error {
		b, org, apiErr := claudeBillingOrganization(e, false)
		if apiErr != nil {
			return apiErr
		}
		return claudeBillingStatus(e, b, org.Id)
	}
}

func randomURLToken() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

// HandleClaudeBillingLink starts a link: it pushes the authorization request
// and binds it to the browser with a signed cookie.
func HandleClaudeBillingLink() func(*core.RequestEvent) error {
	return func(e *core.RequestEvent) error {
		b, org, apiErr := claudeBillingOrganization(e, true)
		if apiErr != nil {
			return apiErr
		}
		linked, err := b.Linked(e.App, org.Id)
		if err != nil {
			e.App.Logger().Error("claude link lookup", "organization", org.Id, "error", err)
			return apierror.New(
				http.StatusInternalServerError,
				"claude_billing",
				"internal",
				"failed to read the Claude link",
			)
		}
		if linked {
			return apierror.New(
				http.StatusConflict,
				"claude_billing",
				"already_linked",
				"your organization is already linked to a Claude organization",
			)
		}
		appURL := workflowengine.AppURL(e.App)
		if appURL == "" {
			return apierror.New(
				http.StatusServiceUnavailable,
				"claude_billing",
				"app_url_missing",
				"Credimi's Application URL is not set in its settings",
			)
		}
		redirectURI := strings.TrimRight(appURL, "/") + claudeCallbackPath
		ctx := e.Request.Context()
		profileID, err := b.ProfileID(ctx, e.App, org)
		if err != nil {
			e.App.Logger().Error("claude user profile", "organization", org.Id, "error", err)
			return claudeAnthropicUnavailable("Anthropic did not accept the link request")
		}
		state, err := randomURLToken()
		if err != nil {
			return err
		}
		verifier, err := randomURLToken()
		if err != nil {
			return err
		}
		sum := sha256.Sum256([]byte(verifier))
		challenge := base64.RawURLEncoding.EncodeToString(sum[:])
		requestURI, err := b.Client().
			PushAuthorization(ctx, redirectURI, profileID, state, challenge)
		if err != nil {
			e.App.Logger().Error("claude push authorization", "organization", org.Id, "error", err)
			return claudeAnthropicUnavailable("Anthropic did not accept the link request")
		}
		value, err := signedtoken.Sign(e.App, claudeLinkCookieLabel, linkCookie{
			OrganizationID: org.Id,
			UserID:         e.Auth.Id,
			State:          state,
			Verifier:       verifier,
			RedirectURI:    redirectURI,
			Expires:        time.Now().Add(claudeLinkTTL).Unix(),
		})
		if err != nil {
			return err
		}
		e.SetCookie(&http.Cookie{
			Name:     claudeLinkCookie,
			Value:    value,
			Path:     claudeCallbackPath,
			MaxAge:   int(claudeLinkTTL / time.Second),
			HttpOnly: true,
			Secure:   true,
			SameSite: http.SameSiteLaxMode,
		})
		return e.JSON(http.StatusOK, ClaudeBillingLinkResponse{
			Redirect: b.Client().AuthorizeURL(requestURI),
		})
	}
}

// HandleClaudeBillingUnlink revokes the caller organization's link.
func HandleClaudeBillingUnlink() func(*core.RequestEvent) error {
	return func(e *core.RequestEvent) error {
		b, org, apiErr := claudeBillingOrganization(e, true)
		if apiErr != nil {
			return apiErr
		}
		err := b.Unlink(e.Request.Context(), e.App, org.Id)
		if errors.Is(err, claudebilling.ErrNotLinked) {
			return apierror.New(
				http.StatusConflict,
				"claude_billing",
				"not_linked",
				"your organization is not linked to a Claude organization",
			)
		}
		if err != nil {
			e.App.Logger().Error("claude unlink", "organization", org.Id, "error", err)
			return claudeAnthropicUnavailable("Anthropic did not accept the unlink request")
		}
		return claudeBillingStatus(e, b, org.Id)
	}
}

// claudeLinkRedirect sends the browser back to the organization page with
// the link's result.
func claudeLinkRedirect(e *core.RequestEvent, reason string) error {
	query := url.Values{}
	if reason == "" {
		query.Set("claude_link", "linked")
	} else {
		query.Set("claude_link", "error")
		query.Set("reason", reason)
	}
	return e.Redirect(http.StatusSeeOther, "/my/organization?"+query.Encode())
}

// HandleClaudeBillingCallback completes a link approved or refused in Claude.
// It always redirects to the organization page.
func HandleClaudeBillingCallback() func(*core.RequestEvent) error {
	return func(e *core.RequestEvent) error {
		b := claudeBilling()
		if b == nil {
			return claudeBillingNotEnabled()
		}
		e.SetCookie(&http.Cookie{
			Name:     claudeLinkCookie,
			Path:     claudeCallbackPath,
			MaxAge:   -1,
			HttpOnly: true,
			Secure:   true,
			SameSite: http.SameSiteLaxMode,
		})
		var link linkCookie
		cookie, err := e.Request.Cookie(claudeLinkCookie)
		if err != nil ||
			signedtoken.Verify(e.App, claudeLinkCookieLabel, cookie.Value, &link) != nil ||
			time.Now().Unix() > link.Expires {
			return claudeLinkRedirect(e, "expired")
		}
		query := e.Request.URL.Query()
		code, oauthErr := query.Get("code"), query.Get("error")
		if subtle.ConstantTimeCompare([]byte(query.Get("state")), []byte(link.State)) != 1 ||
			query.Get("iss") != claudeCallbackIssuer ||
			(code == "" && oauthErr == "") {
			return claudeLinkRedirect(e, "invalid_callback")
		}
		switch oauthErr {
		case "":
		case "access_denied":
			return claudeLinkRedirect(e, "denied")
		case "user_profile_already_linked":
			return claudeLinkRedirect(e, "already_linked_elsewhere")
		default:
			e.App.Logger().Error(
				"claude link refused",
				"organization", link.OrganizationID,
				"error", oauthErr,
				"description", query.Get("error_description"),
			)
			return claudeLinkRedirect(e, "anthropic_error")
		}
		err = b.CompleteLink(
			context.WithoutCancel(e.Request.Context()),
			e.App,
			link.OrganizationID,
			link.UserID,
			code,
			link.Verifier,
			link.RedirectURI,
		)
		if err != nil {
			var anthropicErr *claudebilling.OAuthError
			if errors.As(err, &anthropicErr) && anthropicErr.Code == "user_profile_already_linked" {
				return claudeLinkRedirect(e, "already_linked_elsewhere")
			}
			e.App.Logger().Error(
				"claude link not completed",
				"organization", link.OrganizationID,
				"error", err,
			)
			return claudeLinkRedirect(e, "anthropic_error")
		}
		return claudeLinkRedirect(e, "")
	}
}

// HandleClaudeBillingJWKS answers the public keys of the client assertions.
func HandleClaudeBillingJWKS() func(*core.RequestEvent) error {
	return func(e *core.RequestEvent) error {
		b := claudeBilling()
		if b == nil {
			return claudeBillingNotEnabled()
		}
		jwks, err := b.Client().JWKS()
		if err != nil {
			return err
		}
		return e.Blob(http.StatusOK, "application/json", jwks)
	}
}
