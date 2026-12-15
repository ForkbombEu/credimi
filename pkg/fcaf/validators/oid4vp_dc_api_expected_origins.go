// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package validators

import (
	"context"
	"fmt"
	"slices"
)

// OID4VPDCAPIExpectedOriginsValidator verifies the delivered Digital Credentials
// API request carries an expected_origins list with at least min_entries
// entries, none of which is the origin the presentation page really runs on
// (WS_RP_MS_ProtocolMessages_173). Capture keeps the unmutated origin in
// dc_api.expected_origin and the delivered Request Object in
// dc_api.request.data.request, so the precondition is proven from the same
// session the Wallet answered.
type OID4VPDCAPIExpectedOriginsValidator struct{}

func (OID4VPDCAPIExpectedOriginsValidator) ID() string { return "oid4vp.dc_api_expected_origins" }

func (OID4VPDCAPIExpectedOriginsValidator) Validate(_ context.Context, input Input) Result {
	params, err := DecodeParams[struct {
		MinEntries int `json:"min_entries"`
	}](input.Params)
	if err != nil {
		return Result{Status: StatusError, Message: err.Error()}
	}
	session, ok := normalizeJSONObject(input.Value)
	if !ok {
		return Result{Status: StatusFail, Message: sessionNotObjectMessage}
	}
	dcAPI, ok := normalizeJSONObject(session["dc_api"])
	if !ok {
		return Result{
			Status:  StatusFail,
			Message: "the session records no Digital Credentials API request",
		}
	}
	origin := normalizeString(dcAPI["expected_origin"])
	if origin == "" {
		return Result{
			Status:  StatusFail,
			Message: "the session records no origin of the presentation page",
		}
	}
	request, _ := normalizeJSONObject(dcAPI["request"])
	data, _ := normalizeJSONObject(request["data"])
	compact, _ := data["request"].(string)
	if compact == "" {
		return Result{
			Status:  StatusFail,
			Message: "the delivered request has no signed request member",
		}
	}
	token, err := decodeCompactJWT(compact)
	if err != nil {
		return Result{
			Status:  StatusFail,
			Message: "the delivered Request Object is not a JWT: " + err.Error(),
		}
	}
	entries, _ := token.payload["expected_origins"].([]any)
	if len(entries) == 0 || len(entries) < params.MinEntries {
		return Result{
			Status: StatusFail,
			Message: fmt.Sprintf(
				"the delivered expected_origins has %d entries, expected at least %d",
				len(entries),
				max(params.MinEntries, 1),
			),
		}
	}
	origins := make([]string, 0, len(entries))
	for _, entry := range entries {
		text, _ := entry.(string)
		origins = append(origins, text)
	}
	if slices.Contains(origins, origin) {
		return Result{
			Status: StatusFail,
			Message: fmt.Sprintf(
				"the delivered expected_origins %v contains the actual origin %q", origins, origin,
			),
		}
	}
	return Result{
		Status: StatusPass,
		Message: fmt.Sprintf(
			"the delivered expected_origins %v does not contain the actual origin %q",
			origins,
			origin,
		),
	}
}
