// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package cli

import (
	"fmt"

	"github.com/forkbombeu/credimi/pkg/claudebillingkeys"
	"github.com/spf13/cobra"
)

// NewClaudeBillingCommand groups the Claude linked billing operations.
func NewClaudeBillingCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "claude-billing",
		Short: "Claude linked billing operations",
	}
	cmd.AddCommand(&cobra.Command{
		Use:   "jwks",
		Short: "Print the JWKS to upload in the Claude Console as the issuer's inline JWKS",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			jwks, err := claudebillingkeys.JWKS()
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), string(jwks))
			return err
		},
	})
	return cmd
}
