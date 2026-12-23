// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package validators

import "context"

// OID4VCICredentialRequestEncryptionAbsentValidator confirms the test
// precondition of WS_AP_IA_MainInteraction_030b: the Credential Issuer
// Metadata contains no credential_request_encryption parameter. Capture not
// advertising it is the harness setup, not the Wallet's behavior, so a metadata
// that advertises it is blocked rather than evaluated by a request-shape case
// the source does not cover.
type OID4VCICredentialRequestEncryptionAbsentValidator struct{}

func (OID4VCICredentialRequestEncryptionAbsentValidator) ID() string {
	return "oid4vci.credential_request_encryption_absent"
}

func (OID4VCICredentialRequestEncryptionAbsentValidator) Validate(
	_ context.Context,
	input Input,
) Result {
	exchange, err := decodeOID4VCIExchange(input.Value)
	if err != nil {
		return Result{Status: StatusBlocked, Message: err.Error()}
	}
	metadata, ok := exchange.metadata["issuer_metadata"]
	if !ok {
		return Result{
			Status:  StatusBlocked,
			Message: "the exchange has no issuer_metadata, so the Credential Issuer Metadata is not evidenced",
		}
	}
	if _, present := metadata["credential_request_encryption"]; present {
		return Result{
			Status: StatusBlocked,
			Message: "the Credential Issuer Metadata advertises credential_request_encryption; " +
				"the source applies only when the metadata contains no credential_request_encryption parameter",
		}
	}
	return Result{
		Status:  StatusPass,
		Message: "the Credential Issuer Metadata contains no credential_request_encryption parameter",
	}
}
