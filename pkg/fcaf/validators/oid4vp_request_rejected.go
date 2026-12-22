// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package validators

import (
	"context"
	"fmt"
	"slices"
)

// OID4VPRequestRejectedValidator verifies, on a Capture verifier session, that
// the Wallet refused a request it must not process: it sent no presentation,
// and what else it sent stays within what the source allows. A Wallet that
// answers with an error (with or without details) or discontinues the
// interaction after retrieving the request is compliant, so silence passes;
// a session the Wallet never engaged with is blocked, not passed.
//
//   - discontinue_before_retrieval: the source lets the Wallet refuse from the
//     link alone, so a session whose Request Object was never fetched passes.
//   - allowed_errors: when the Wallet sent an error code, it must be one of these.
//   - no_encrypted_response: the Wallet must not post an encrypted (direct_post.jwt)
//     response, which would mean it used a verifier key the source makes unusable.
//   - no_response: the Wallet must not send any Authorization Response, error included.
type OID4VPRequestRejectedValidator struct{}

func (OID4VPRequestRejectedValidator) ID() string { return "oid4vp.request_rejected" }

func (OID4VPRequestRejectedValidator) Validate(_ context.Context, input Input) Result {
	params, err := DecodeParams[struct {
		AllowedErrors       []string `json:"allowed_errors"`
		NoEncryptedResponse bool     `json:"no_encrypted_response"`
		NoResponse          bool     `json:"no_response"`
		// The defect is visible in the link, so fetching it is not required.
		DiscontinueBeforeRetrieval bool `json:"discontinue_before_retrieval"`
		// A Wallet that supports this format is outside the source's applicability.
		NotApplicableWhenWalletSupportsFormat string `json:"not_applicable_when_wallet_supports_format"`
	}](input.Params)
	if err != nil {
		return Result{Status: StatusError, Message: err.Error()}
	}
	session, ok := normalizeJSONObject(input.Value)
	if !ok {
		return Result{Status: StatusFail, Message: sessionNotObjectMessage}
	}
	if params.NotApplicableWhenWalletSupportsFormat != "" {
		if reason, supports := walletSupportsCredentialFormat(
			session,
			params.NotApplicableWhenWalletSupportsFormat,
		); supports {
			return Result{Status: StatusNotApplicable, Message: reason}
		}
	}
	result := withWalletOutcome(
		session,
		judgeRequestRejected(
			session,
			params.AllowedErrors,
			params.NoEncryptedResponse,
			params.NoResponse,
		),
	)
	if params.DiscontinueBeforeRetrieval {
		return result
	}
	return guardWalletEngagement(session, result)
}

func judgeRequestRejected(
	session map[string]any,
	allowedErrors []string,
	noEncryptedResponse, noResponse bool,
) Result {
	if presentation, _ := findObjectKey(session, "vp_token"); !isEmptyDCQLValue(presentation) {
		return Result{
			Status:  StatusFail,
			Message: "wallet returned a vp_token, expected the request to be rejected",
		}
	}
	if noResponse && sessionWalletResponseCaptured(session) {
		return Result{
			Status:  StatusFail,
			Message: "wallet sent an Authorization Response, expected none",
		}
	}
	if noEncryptedResponse {
		if response, err := presentationResponseHTTP(session); err == nil {
			if form, err := responseForm(response); err == nil && len(form["response"]) > 0 {
				return Result{
					Status:  StatusFail,
					Message: "wallet sent an encrypted Authorization Response, expected none",
				}
			}
		}
	}
	if code := normalizeString(findWalletError(session)); code != "" &&
		len(allowedErrors) > 0 && !slices.Contains(allowedErrors, code) {
		return Result{
			Status: StatusFail,
			Message: fmt.Sprintf(
				"wallet returned error %q, expected one of %v",
				code,
				allowedErrors,
			),
		}
	}
	return Result{Status: StatusPass, Message: "wallet rejected the request without a presentation"}
}
