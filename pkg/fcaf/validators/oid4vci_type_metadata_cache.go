// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package validators

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/forkbombeu/credimi/pkg/fcaf/typefixtures"
)

// OID4VCITypeMetadataRefetchValidator judges WS_AP_IA_MetadataExchange_004 and
// _005: a second credential of the same type, issued after the first one's
// Type Metadata stopped being cacheable, makes the Wallet fetch it again.
//
// The input is {first, second, requests_before, requests_after}. first and
// second are {issuer_session, wallet_screenshots}. The second session serves
// nothing (`reuse_session`), so the Wallet's fetches stay on the first
// session's ledger: requests_before is read between the two issuances and
// requests_after after the second one. Params: test_id (its fixture carries
// the Cache-Control) and min_gap_seconds, how long the second fetch must
// come after the first (the max-age of the fixture; 0 for no-store).
type OID4VCITypeMetadataRefetchValidator struct{}

func (OID4VCITypeMetadataRefetchValidator) ID() string { return "oid4vci.type_metadata_refetch" }

func (OID4VCITypeMetadataRefetchValidator) Validate(ctx context.Context, input Input) Result {
	params, err := DecodeParams[struct {
		TestID        string `json:"test_id"`
		MinGapSeconds int    `json:"min_gap_seconds"`
	}](input.Params)
	if err != nil {
		return Result{Status: StatusError, Message: err.Error()}
	}
	fixture, err := typefixtures.Request(params.TestID)
	if err != nil {
		return Result{Status: StatusError, Message: err.Error()}
	}
	value, ok := normalizeJSONObject(input.Value)
	if !ok {
		return Result{Status: StatusBlocked, Message: "missing Type Metadata cache evidence"}
	}
	first, _ := normalizeJSONObject(value["first"])
	second, _ := normalizeJSONObject(value["second"])
	if result := typeMetadataIssued(
		asObject(first["issuer_session"]),
	); result.Status != StatusPass {
		return Result{Status: StatusBlocked, Message: "first credential: " + result.Message}
	}
	if result := typeMetadataIssued(
		asObject(second["issuer_session"]),
	); result.Status != StatusPass {
		return Result{Status: StatusBlocked, Message: "second credential: " + result.Message}
	}
	if result := metadataFixtureMatches(first, fixture); result.Status != StatusPass {
		return Result{Status: StatusBlocked, Message: "first credential: " + result.Message}
	}
	if result := typeMetadataIntegrity(
		asObject(first["issuer_session"]),
		fixture,
	); result.Status != StatusPass {
		return Result{Status: StatusBlocked, Message: "first credential: " + result.Message}
	}
	firstMetadata := asObject(asObject(first["issuer_session"])["type_metadata"])
	primary := asObject(asObject(firstMetadata["documents"])["base"])
	primaryURL, _ := primary["url"].(string)
	parsed, err := url.Parse(primaryURL)
	if err != nil || primaryURL == "" {
		return Result{Status: StatusBlocked, Message: "the first session recorded no document URL"}
	}
	// The path is /type-metadata/{first session}/base.
	firstID := strings.Split(strings.TrimPrefix(parsed.Path, "/type-metadata/"), "/")[0]
	secondMetadata := asObject(asObject(second["issuer_session"])["type_metadata"])
	if secondMetadata["reused_from"] != firstID || secondMetadata["vct"] != firstMetadata["vct"] ||
		secondMetadata["vct_integrity"] != firstMetadata["vct_integrity"] || len(asObject(secondMetadata["documents"])) != 0 {
		return Result{
			Status:  StatusBlocked,
			Message: "the second credential does not reuse the first session's Type Metadata",
		}
	}
	before := metadataGETs(value["requests_before"], parsed.EscapedPath())
	after := metadataGETs(value["requests_after"], parsed.EscapedPath())
	for _, request := range append(append([]capturedRequest{}, before...), after...) {
		if status, _ := request.response["status"].(float64); status != 200 {
			return Result{
				Status:  StatusBlocked,
				Message: fmt.Sprintf("a Type Metadata GET was answered with HTTP %v", status),
			}
		}
	}
	if len(before) == 0 {
		return Result{
			Status:  StatusFail,
			Message: "the Wallet did not request the Type Metadata for the first credential",
		}
	}
	if len(after) < len(before) {
		return Result{
			Status:  StatusBlocked,
			Message: "the ledger after the second issuance lacks requests of the one before it",
		}
	}
	if len(after) == len(before) {
		return Result{
			Status:  StatusFail,
			Message: "the Wallet did not request the Type Metadata again for the second credential",
		}
	}
	if gap := after[len(before)].at.Sub(
		before[0].at,
	); gap < time.Duration(
		params.MinGapSeconds,
	)*time.Second {
		return Result{Status: StatusBlocked, Message: fmt.Sprintf(
			"the second request came %s after the first, before the %d s the fixture's max-age needs",
			gap.Round(time.Second),
			params.MinGapSeconds,
		)}
	}
	for label, issuance := range map[string]map[string]any{"first": first, "second": second} {
		stored := fixtureStorage(
			ctx,
			label,
			asObject(issuance["issuer_session"]),
			issuance["wallet_screenshots"],
			"credential-added",
		)
		if stored.status != StatusPass {
			return Result{Status: stored.status, Message: stored.message}
		}
	}
	return Result{
		Status:  StatusPass,
		Message: "the Wallet requested the Type Metadata for each credential and stored both",
	}
}

func asObject(value any) map[string]any {
	object, _ := normalizeJSONObject(value)
	return object
}

// metadataGETs lists the GETs of one document path in a ledger, oldest first.
func metadataGETs(ledger any, path string) []capturedRequest {
	listing := asObject(ledger)
	var gets []capturedRequest
	for _, request := range decodeCapturedRequests(listing["requests"]) {
		if request.method == "GET" && request.path == path {
			gets = append(gets, request)
		}
	}
	return gets
}
