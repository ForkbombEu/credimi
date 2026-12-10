// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package claudebillingkeys exposes the Claude linked billing JWKS to the
// credimi CLI, which cannot import pkg/internal.
package claudebillingkeys

import (
	"github.com/forkbombeu/credimi/pkg/internal/claudebilling"
)

// JWKS returns the public key of CREDIMI_CLAUDE_JWT_KEY as a JSON Web Key Set,
// or the key's loading error.
func JWKS() ([]byte, error) {
	signer, err := claudebilling.LoadSigner()
	if err != nil {
		return nil, err
	}
	return signer.JWKS()
}
