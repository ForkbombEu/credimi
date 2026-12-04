// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package claudebillingkeys exposes the Claude linked billing JWKS to the
// credimi CLI, which cannot import pkg/internal.
package claudebillingkeys

import (
	"errors"

	"github.com/forkbombeu/credimi/pkg/internal/claudebilling"
)

// JWKS returns the public key of CREDIMI_CLAUDE_JWT_KEY as a JSON Web Key Set,
// or the configuration error.
func JWKS() ([]byte, error) {
	cfg, enabled, err := claudebilling.LoadConfig()
	if err != nil {
		return nil, err
	}
	if !enabled {
		return nil, errors.New(
			"claude billing is not configured: CREDIMI_CLAUDE_CLIENT_ID is not set",
		)
	}
	return cfg.JWKS()
}
