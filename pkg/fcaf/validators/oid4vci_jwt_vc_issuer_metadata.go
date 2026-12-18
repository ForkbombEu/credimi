// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package validators

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
)

// OID4VCIJWTVCIssuerMetadataValidator judges the Wallet's use of JWT VC Issuer
// Metadata (SD-JWT VC 3.5) from Capture's session and request ledger.
//
// The input is {issuer_session, session_requests, wallet_screenshots, control}.
// Rejection cases also need a control: a valid issuance of the same mechanism
// that the Wallet stored, else a rejection could mean the Wallet does not
// support the mechanism at all. Params.case is one of:
//
//   - well_known, trailing_slash, jwks_uri: the credential is accepted and the
//     Wallet's requests are exactly those the source lists.
//   - no_matching_key, issuer_mismatch, bad_signature, no_key_source,
//     unrelated_jwks_uri, no_content: the credential is rejected after the
//     Wallet resolved the metadata; each served document must carry exactly
//     the defect, and nothing else.
//
// Absence from the Wallet or its screen is judged by the probe validators.
type OID4VCIJWTVCIssuerMetadataValidator struct{}

func (OID4VCIJWTVCIssuerMetadataValidator) ID() string { return "oid4vci.jwt_vc_issuer_metadata" }

func (OID4VCIJWTVCIssuerMetadataValidator) Validate(ctx context.Context, input Input) Result {
	params, err := DecodeParams[struct {
		Case string `json:"case"`
	}](input.Params)
	if err != nil {
		return Result{Status: StatusError, Message: err.Error()}
	}
	accepted := map[string]bool{"well_known": true, "trailing_slash": true, "jwks_uri": true}
	rejected := map[string]bool{
		"no_matching_key": true, "issuer_mismatch": true, "bad_signature": true,
		"no_key_source": true, "unrelated_jwks_uri": true, "no_content": true,
	}
	if !accepted[params.Case] && !rejected[params.Case] {
		return Result{Status: StatusError, Message: "unknown JWT VC Issuer Metadata case"}
	}
	value, ok := normalizeJSONObject(input.Value)
	if !ok {
		return Result{Status: StatusBlocked, Message: "missing JWT VC Issuer Metadata evidence"}
	}
	if rejected[params.Case] {
		if result := jwtIssuerControl(ctx, value); result.Status != StatusPass {
			return result
		}
	}
	session, _ := normalizeJSONObject(value["issuer_session"])
	ledger, _ := normalizeJSONObject(value["session_requests"])
	exchange, result := jwtIssuerExchange(session, decodeCapturedRequests(ledger["requests"]))
	if result.Status != StatusPass {
		return result
	}
	if result := exchange.checkDocuments(params.Case); result.Status != StatusPass {
		return result
	}
	if result := exchange.checkRequests(params.Case); result.Status != StatusPass {
		return result
	}
	if rejected[params.Case] {
		return Result{
			Status:  StatusPass,
			Message: "the Wallet resolved the issuer metadata that carries the defect",
		}
	}
	stored := fixtureStorage(
		ctx,
		"issuance",
		session,
		value["wallet_screenshots"],
		"credential-added",
	)
	if stored.status != StatusPass {
		return Result{Status: stored.status, Message: stored.message}
	}
	return Result{
		Status:  StatusPass,
		Message: "the Wallet resolved the issuer metadata as the source lists and stored the credential",
	}
}

// jwtIssuerControl requires a stored, well-formed default issuance.
func jwtIssuerControl(ctx context.Context, value map[string]any) Result {
	control, _ := normalizeJSONObject(value["control"])
	session, _ := normalizeJSONObject(control["issuer_session"])
	if session == nil {
		return Result{
			Status:  StatusBlocked,
			Message: "missing the valid JWT VC Issuer Metadata control",
		}
	}
	ledger, _ := normalizeJSONObject(control["session_requests"])
	exchange, result := jwtIssuerExchange(session, decodeCapturedRequests(ledger["requests"]))
	if result.Status != StatusPass {
		return Result{Status: StatusBlocked, Message: "control: " + result.Message}
	}
	if exchange.signingKey != "issuer" || exchange.kidMode != "match" {
		return Result{Status: StatusBlocked, Message: "control is not a valid issuance"}
	}
	if result := exchange.checkRequests("well_known"); result.Status != StatusPass {
		return Result{Status: StatusBlocked, Message: "control: " + result.Message}
	}
	stored := fixtureStorage(
		ctx,
		"control",
		session,
		control["wallet_screenshots"],
		"credential-added",
	)
	if stored.status != StatusPass {
		return Result{
			Status:  StatusBlocked,
			Message: "valid JWT VC Issuer Metadata control was not stored: " + stored.message,
		}
	}
	return Result{Status: StatusPass}
}

type jwtIssuerEvidence struct {
	iss        string
	wellKnown  string
	signingKey string
	kidMode    string
	kidHeader  string
	documents  map[string]map[string]any
	requests   []capturedRequest
}

func jwtIssuerExchange(
	session map[string]any,
	requests []capturedRequest,
) (jwtIssuerEvidence, Result) {
	blocked := func(message string) (jwtIssuerEvidence, Result) {
		return jwtIssuerEvidence{}, Result{Status: StatusBlocked, Message: message}
	}
	if session == nil || session["status"] != issuanceCompletedStatus {
		return blocked("the credential was not issued")
	}
	metadata, ok := normalizeJSONObject(session["jwt_vc_issuer_metadata"])
	if !ok || !credentialResigned(session, nil) {
		return blocked(
			"issuer recorded no JWT VC Issuer Metadata: the deployment ignored the option",
		)
	}
	evidence := jwtIssuerEvidence{documents: map[string]map[string]any{}, requests: requests}
	evidence.iss, _ = metadata["iss"].(string)
	evidence.wellKnown, _ = metadata["well_known_url"].(string)
	evidence.signingKey, _ = metadata["signing_key"].(string)
	evidence.kidMode, _ = metadata["kid"].(string)
	evidence.kidHeader, _ = metadata["kid_header"].(string)
	iss, err := url.Parse(evidence.iss)
	if err != nil || iss.Scheme != "https" || iss.Host == "" {
		return blocked("the credential's iss is not an HTTPS URL")
	}
	// SD-JWT VC 3.5: the well-known segment goes between host and path, without a terminating slash.
	expected := iss.Scheme + "://" + iss.Host + "/.well-known/jwt-vc-issuer" + strings.TrimSuffix(
		iss.Path,
		"/",
	)
	if evidence.wellKnown != expected {
		return blocked("the recorded well-known URL is not the one derived from iss")
	}
	documents, _ := normalizeJSONObject(metadata["documents"])
	for name, raw := range documents {
		if document, ok := normalizeJSONObject(raw); ok {
			evidence.documents[name] = document
		}
	}
	if evidence.documents["metadata"] == nil {
		return blocked("issuer recorded no metadata document")
	}
	return evidence, Result{Status: StatusPass}
}

func (e jwtIssuerEvidence) path(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return parsed.EscapedPath()
}

// body decodes a served document as a JSON object; nil when it is not one.
func (e jwtIssuerEvidence) body(name string) map[string]any {
	text, _ := e.documents[name]["body"].(string)
	var object map[string]any
	if json.Unmarshal([]byte(text), &object) != nil {
		return nil
	}
	return object
}

// keys returns the kids of a JWK Set value; ok is false when it is not one.
func jwtIssuerKeyIDs(jwks any) (kids []string, ok bool) {
	set, ok := normalizeJSONObject(jwks)
	if !ok {
		return nil, false
	}
	keys, ok := set["keys"].([]any)
	if !ok {
		return nil, false
	}
	for _, entry := range keys {
		key, _ := normalizeJSONObject(entry)
		kid, _ := key["kid"].(string)
		kids = append(kids, kid)
	}
	return kids, true
}

func (e jwtIssuerEvidence) publishes(kids []string) bool {
	for _, kid := range kids {
		if kid != "" && kid == e.kidHeader {
			return true
		}
	}
	return false
}

//nolint:gocyclo // Each case of the source asserts its own combination of served documents.
func (e jwtIssuerEvidence) checkDocuments(caseID string) Result {
	blocked := func(message string) Result {
		return Result{Status: StatusBlocked, Message: message}
	}
	metadata := e.documents["metadata"]
	body := e.body("metadata")
	_, hasJWKS := body["jwks"]
	_, hasURI := body["jwks_uri"]
	signingKey, kidMode := e.signingKey, e.kidMode
	if caseID == "bad_signature" {
		if signingKey != "unrelated" {
			return blocked("the credential was not signed with an unrelated key")
		}
	} else if signingKey != "issuer" {
		return blocked("the credential was not signed with the published key")
	}
	if kidMode != "match" || e.kidHeader == "" {
		return blocked("the credential does not carry the published key's kid")
	}
	if caseID == "no_content" {
		if metadata["status"] != float64(204) || metadata["body"] != "" {
			return blocked("the metadata was not served as HTTP 204 without content")
		}
		return Result{Status: StatusPass}
	}
	if metadata["status"] != float64(200) || body == nil {
		return blocked("the metadata was not served as a JSON object with HTTP 200")
	}
	if caseID == "issuer_mismatch" {
		issuer, _ := body["issuer"].(string)
		if issuer == "" || issuer == e.iss {
			return blocked("the metadata issuer matches iss")
		}
	} else if body["issuer"] != e.iss {
		return blocked("the metadata issuer does not equal iss")
	}
	switch caseID {
	case "well_known", "trailing_slash", "issuer_mismatch", "bad_signature", "no_matching_key":
		kids, ok := jwtIssuerKeyIDs(body["jwks"])
		if !ok || hasURI || len(kids) == 0 {
			return blocked("the metadata does not carry an inline JWK Set")
		}
		switch caseID {
		case "no_matching_key":
			if e.publishes(kids) {
				return blocked("the JWK Set contains the signing key")
			}
			if u, _ := url.Parse(e.iss); u == nil || u.Port() == "" {
				return blocked("iss has no port number: the source requires host, port and path")
			}
		case "bad_signature":
			if !e.publishes(kids) {
				return blocked("the JWK Set does not publish the kid the credential carries")
			}
		default:
			if !e.publishes(kids) {
				return blocked("the JWK Set does not contain the signing key")
			}
		}
		if caseID == "trailing_slash" && !strings.HasSuffix(e.iss, "/") {
			return blocked("iss has no terminating slash")
		}
		if caseID == "well_known" && !strings.Contains(strings.TrimPrefix(e.iss, "https://"), "/") {
			return blocked("iss has no path component")
		}
	case "jwks_uri", "unrelated_jwks_uri":
		uri, _ := body["jwks_uri"].(string)
		document := e.documents["jwks"]
		if hasJWKS || uri == "" || document == nil || uri != document["url"] ||
			document["status"] != float64(200) {
			return blocked("the metadata does not reference a served JWK Set through jwks_uri")
		}
		var set any
		text, _ := document["body"].(string)
		if json.Unmarshal([]byte(text), &set) != nil {
			return blocked("the JWK Set is not JSON")
		}
		kids, ok := jwtIssuerKeyIDs(set)
		if !ok {
			return blocked("the jwks_uri document is not a JWK Set")
		}
		if caseID == "jwks_uri" && !e.publishes(kids) {
			return blocked("the JWK Set does not contain the signing key")
		}
		if caseID == "unrelated_jwks_uri" && e.publishes(kids) {
			return blocked("the JWK Set contains the signing key")
		}
	case "no_key_source":
		if hasJWKS || hasURI {
			return blocked("the metadata carries a key source")
		}
	}
	return Result{Status: StatusPass}
}

func (e jwtIssuerEvidence) checkRequests(caseID string) Result {
	var seen []capturedRequest
	for _, request := range e.requests {
		if strings.Contains(request.path, "jwt-vc-issuer") {
			seen = append(seen, request)
		}
	}
	expected := []string{e.path(e.wellKnown)}
	if caseID == "jwks_uri" || caseID == "unrelated_jwks_uri" {
		expected = append(expected, e.path(stringValue(e.documents["jwks"]["url"])))
	}
	statuses := map[string]float64{e.path(e.wellKnown): 200}
	if caseID == "no_content" {
		statuses[e.path(e.wellKnown)] = 204
	}
	if len(seen) == 0 {
		return Result{
			Status:  StatusFail,
			Message: "the Wallet sent no request for the JWT VC Issuer Metadata",
		}
	}
	strict := caseID == "well_known" || caseID == "trailing_slash" || caseID == "jwks_uri" ||
		caseID == "unrelated_jwks_uri"
	if strict && len(seen) != len(expected) {
		return Result{Status: StatusFail, Message: fmt.Sprintf(
			"the Wallet sent %d requests for the issuer metadata, expected %d",
			len(seen),
			len(expected),
		)}
	}
	for i, want := range expected {
		if i >= len(seen) || seen[i].method != "GET" || seen[i].path != want {
			got := "none"
			if i < len(seen) {
				got = seen[i].method + " " + seen[i].path
			}
			return Result{Status: StatusFail, Message: fmt.Sprintf(
				"request %d should be GET %s, got %s", i+1, want, got)}
		}
		if status, ok := statuses[want]; ok {
			if served, _ := seen[i].response["status"].(float64); served != status {
				return Result{Status: StatusBlocked, Message: fmt.Sprintf(
					"request %d was answered with HTTP %v, expected %v", i+1, served, status)}
			}
		}
	}
	return Result{Status: StatusPass}
}

func stringValue(value any) string {
	text, _ := value.(string)
	return text
}
