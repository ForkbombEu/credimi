// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package claudebilling

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/pocketbase/pocketbase/core"
)

// Collection holds one row per organization: its user profile and, while
// linked, its connection and refresh token. Only this file reads or writes it.
const Collection = "claude_links"

// ErrNotLinked is returned when an organization has no Claude link.
var ErrNotLinked = errors.New("organization is not linked to Claude")

// refreshBefore is how long before expiry a cached access token is replaced.
const refreshBefore = 5 * time.Minute

// AccessToken is a customer access token of a linked organization.
type AccessToken struct {
	Token   string
	Expires time.Time
}

// Billing keeps the Claude links of Credimi organizations.
type Billing struct {
	client    *Client
	profileMu sync.Mutex // serializes user profile creation
	mu        sync.Mutex // guards locks and tokens
	locks     map[string]*sync.Mutex
	tokens    map[string]AccessToken
}

// New returns the link store for cfg.
func New(cfg Config) *Billing {
	return &Billing{
		client: newClient(cfg),
		locks:  map[string]*sync.Mutex{},
		tokens: map[string]AccessToken{},
	}
}

// Client returns the Anthropic client.
func (b *Billing) Client() *Client {
	return b.client
}

// orgLock returns the lock of orgID. Locks are never deleted: there is one
// per organization that ever used the feature.
func (b *Billing) orgLock(orgID string) *sync.Mutex {
	b.mu.Lock()
	defer b.mu.Unlock()
	lock, ok := b.locks[orgID]
	if !ok {
		lock = &sync.Mutex{}
		b.locks[orgID] = lock
	}
	return lock
}

func (b *Billing) cached(orgID string) (AccessToken, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	tok, ok := b.tokens[orgID]
	return tok, ok
}

func (b *Billing) cache(orgID string, tok AccessToken) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.tokens[orgID] = tok
}

func (b *Billing) forget(orgID string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.tokens, orgID)
}

// findLink returns the row of orgID, or nil when there is none.
func findLink(app core.App, orgID string) (*core.Record, error) {
	row, err := app.FindFirstRecordByData(Collection, "organization", orgID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("find claude link: %w", err)
	}
	return row, nil
}

// Linked reports whether orgID holds a connection.
func (b *Billing) Linked(app core.App, orgID string) (bool, error) {
	row, err := findLink(app, orgID)
	if err != nil || row == nil {
		return false, err
	}
	return row.GetString("connection_id") != "", nil
}

// Status is what members may see of a link.
type Status struct {
	Linked   bool
	LinkedBy string // user id
	LinkedAt time.Time
}

// Status returns the link of orgID.
func (b *Billing) Status(app core.App, orgID string) (Status, error) {
	row, err := findLink(app, orgID)
	if err != nil || row == nil || row.GetString("connection_id") == "" {
		return Status{}, err
	}
	return Status{
		Linked:   true,
		LinkedBy: row.GetString("linked_by"),
		LinkedAt: row.GetDateTime("linked_at").Time(),
	}, nil
}

// ProfileID returns the user profile of org, creating it once.
func (b *Billing) ProfileID(ctx context.Context, app core.App, org *core.Record) (string, error) {
	b.profileMu.Lock()
	defer b.profileMu.Unlock()
	row, err := findLink(app, org.Id)
	if err != nil {
		return "", err
	}
	if row != nil && row.GetString("profile_id") != "" {
		return row.GetString("profile_id"), nil
	}
	profileID, err := b.client.CreateUserProfile(
		context.WithoutCancel(ctx),
		org.GetString("name"),
		org.Id,
	)
	if err != nil {
		return "", err
	}
	if row == nil {
		collection, err := app.FindCollectionByNameOrId(Collection)
		if err != nil {
			return "", fmt.Errorf("find %s: %w", Collection, err)
		}
		row = core.NewRecord(collection)
		row.Set("organization", org.Id)
	}
	row.Set("profile_id", profileID)
	if err := app.Save(row); err != nil {
		return "", fmt.Errorf("save claude link: %w", err)
	}
	return profileID, nil
}

// CompleteLink exchanges an authorization code of orgID and stores the
// connection. An *OAuthError stays reachable with errors.As.
func (b *Billing) CompleteLink(
	ctx context.Context,
	app core.App,
	orgID, userID, code, verifier, redirectURI string,
) error {
	toks, err := b.client.ExchangeCode(ctx, code, verifier, redirectURI)
	if err != nil {
		return fmt.Errorf("complete claude link: %w", err)
	}
	lock := b.orgLock(orgID)
	lock.Lock()
	defer lock.Unlock()
	row, err := findLink(app, orgID)
	if err != nil {
		return err
	}
	if row == nil {
		return errors.New("complete claude link: the organization has no user profile")
	}
	row.Set("connection_id", toks.ConnectionID)
	row.Set("refresh_token", toks.RefreshToken)
	row.Set("linked_by", userID)
	row.Set("linked_at", time.Now().UTC())
	if err := app.Save(row); err != nil {
		// The connection exists at Anthropic but its tokens are lost: end it,
		// so that the owner can link again.
		if revokeErr := b.client.Revoke(
			context.WithoutCancel(ctx),
			toks.ConnectionID,
		); revokeErr != nil {
			slog.Error(
				"claude connection left without tokens; unlink it in the Claude Console",
				"organization", orgID,
				"error", revokeErr,
			)
		}
		return fmt.Errorf("save claude link: %w", err)
	}
	b.cache(orgID, AccessToken{Token: toks.AccessToken, Expires: toks.Expires})
	return nil
}

// clearLink removes the connection of row and forgets its access token.
func (b *Billing) clearLink(app core.App, orgID string, row *core.Record) error {
	row.Set("connection_id", "")
	row.Set("refresh_token", "")
	row.Set("linked_by", "")
	row.Set("linked_at", "")
	b.forget(orgID)
	if err := app.Save(row); err != nil {
		return fmt.Errorf("clear claude link: %w", err)
	}
	return nil
}

// Unlink revokes the connection of orgID and removes it. Any revoke error
// keeps the link: Anthropic answers success for a connection that already
// ended, so an error means the connection may still be alive.
func (b *Billing) Unlink(ctx context.Context, app core.App, orgID string) error {
	lock := b.orgLock(orgID)
	lock.Lock()
	defer lock.Unlock()
	row, err := findLink(app, orgID)
	if err != nil {
		return err
	}
	if row == nil || row.GetString("connection_id") == "" {
		return ErrNotLinked
	}
	if err := b.client.Revoke(ctx, row.GetString("connection_id")); err != nil {
		return err
	}
	return b.clearLink(app, orgID, row)
}

// AccessToken returns a customer access token of orgID, refreshing it when
// it expires within refreshBefore or when it is refused, the token Anthropic
// refused to a runner. Refreshes of one organization run one at a time: the
// refresh token is single use, and reusing it ends the connection.
func (b *Billing) AccessToken(
	ctx context.Context,
	app core.App,
	orgID, refused string,
) (AccessToken, error) {
	lock := b.orgLock(orgID)
	lock.Lock()
	defer lock.Unlock()
	if tok, ok := b.cached(orgID); ok && tok.Token != refused &&
		time.Until(tok.Expires) > refreshBefore {
		return tok, nil
	}
	row, err := findLink(app, orgID)
	if err != nil {
		return AccessToken{}, err
	}
	if row == nil || row.GetString("refresh_token") == "" {
		return AccessToken{}, ErrNotLinked
	}
	toks, err := b.client.Refresh(context.WithoutCancel(ctx), row.GetString("refresh_token"))
	if err != nil {
		var oauthErr *OAuthError
		if errors.As(err, &oauthErr) && oauthErr.Code == "invalid_grant" {
			slog.Warn("claude link ended", "organization", orgID, "error", err)
			if err := b.clearLink(app, orgID, row); err != nil {
				return AccessToken{}, err
			}
			return AccessToken{}, ErrNotLinked
		}
		return AccessToken{}, err
	}
	row.Set("refresh_token", toks.RefreshToken)
	if err := app.Save(row); err != nil {
		slog.Error(
			"claude refresh token not saved; the organization must link again",
			"organization", orgID,
			"error", err,
		)
		b.forget(orgID)
		return AccessToken{}, fmt.Errorf("save claude refresh token: %w", err)
	}
	tok := AccessToken{Token: toks.AccessToken, Expires: toks.Expires}
	b.cache(orgID, tok)
	return tok, nil
}
