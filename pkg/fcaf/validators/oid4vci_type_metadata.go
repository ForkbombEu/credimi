// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package validators

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"reflect"
	"regexp"
	"sort"
	"strings"

	"github.com/forkbombeu/credimi/pkg/fcaf/typefixtures"
)

// OID4VCITypeMetadataValidator checks the issued document and the wallet's
// session-attributed GET, after a valid document was stored as a control.
type OID4VCITypeMetadataValidator struct{}

func (OID4VCITypeMetadataValidator) ID() string { return "oid4vci.type_metadata" }

//nolint:gocyclo // The modes of one registry validator share decoding and the control checks.
func (OID4VCITypeMetadataValidator) Validate(ctx context.Context, input Input) Result {
	params, err := DecodeParams[struct {
		Defect string `json:"defect"`
		TestID string `json:"test_id"`
		Fetch  string `json:"fetch"`
	}](input.Params)
	if err != nil {
		return Result{Status: StatusError, Message: err.Error()}
	}
	if params.Defect == "" {
		params.Defect = "non_object"
	}
	if params.Defect == "accept_doc" || params.Defect == "reject_doc" ||
		params.Defect == "observe_doc" {
		return typeMetadataDocCase(ctx, input.Value, params.Defect, params.TestID, params.Fetch)
	}
	if params.Defect != "non_object" && params.Defect != "vct_mismatch" &&
		params.Defect != "missing_path" &&
		params.Defect != "claim_path" &&
		params.Defect != "accept_path" &&
		params.Defect != "reject_policy" &&
		params.Defect != "accept_inheritance" &&
		params.Defect != "reject_inheritance" {
		return Result{Status: StatusError, Message: "unknown Type Metadata defect"}
	}
	if params.Defect == "claim_path" || params.Defect == "accept_path" ||
		params.Defect == "reject_policy" ||
		params.Defect == "accept_inheritance" ||
		params.Defect == "reject_inheritance" {
		if metadataFixtureMode(params.TestID) != params.Defect {
			return Result{
				Status:  StatusError,
				Message: "test ID does not match the expected wallet outcome",
			}
		}
	}
	value, ok := normalizeJSONObject(input.Value)
	if !ok {
		return Result{Status: StatusBlocked, Message: "missing Type Metadata evidence"}
	}
	control, ok := normalizeJSONObject(value["control"])
	if !ok {
		return Result{Status: StatusBlocked, Message: "missing valid Type Metadata control"}
	}
	controlSession, ok := normalizeJSONObject(control["issuer_session"])
	if !ok {
		return Result{Status: StatusBlocked, Message: "missing control issuer session"}
	}
	testSession, _ := normalizeJSONObject(value["issuer_session"])
	controlEdits, controlOK := normalizeJSONObject(controlSession["claim_edits"])
	testEdits, testOK := normalizeJSONObject(testSession["claim_edits"])
	if !controlOK || !testOK || !reflect.DeepEqual(controlEdits, testEdits) ||
		!metadataProbeClaim(testEdits) {
		return Result{
			Status:  StatusBlocked,
			Message: "control and test do not have the same probe claim",
		}
	}
	stored := fixtureStorage(
		ctx,
		"control",
		controlSession,
		control["wallet_screenshots"],
		"credential-added",
	)
	if stored.status != StatusPass {
		return Result{
			Status:  StatusBlocked,
			Message: "valid Type Metadata control was not stored: " + stored.message,
		}
	}
	if result := typeMetadataExchange(control, ""); result.Status != StatusPass {
		return Result{
			Status:  StatusBlocked,
			Message: "valid Type Metadata control: " + result.Message,
		}
	}
	result := typeMetadataExchange(value, params.Defect)
	if result.Status != StatusPass || params.Defect == "non_object" {
		return result
	}
	if params.Defect == "accept_inheritance" || params.Defect == "reject_inheritance" {
		fixture, err := typefixtures.Control(params.TestID)
		if err != nil {
			return Result{Status: StatusError, Message: err.Error()}
		}
		if result := metadataFixtureMatches(control, fixture); result.Status != StatusPass {
			return Result{Status: StatusBlocked, Message: "invalid control: " + result.Message}
		}
		if result := metadataTestFixture(value, params.TestID); result.Status != StatusPass {
			return result
		}
		if params.Defect == "reject_inheritance" {
			return result
		}
	}
	if params.Defect == "accept_path" || params.Defect == "accept_inheritance" {
		if params.Defect == "accept_path" {
			if result := metadataTestFixture(value, params.TestID); result.Status != StatusPass {
				return result
			}
		}
		stored := fixtureStorage(
			ctx,
			"test",
			testSession,
			value["wallet_screenshots"],
			"credential-added",
		)
		if stored.status != StatusPass {
			return Result{Status: stored.status, Message: stored.message}
		}
		return Result{
			Status:  StatusPass,
			Message: "wallet retrieved the metadata and stored the credential",
		}
	}
	controlDoc := metadataDocumentBody(control)
	testDoc := metadataDocumentBody(value)
	delete(controlDoc, "vct")
	delete(testDoc, "vct")
	if params.Defect == "claim_path" || params.Defect == "reject_policy" {
		if result := metadataTestFixture(value, params.TestID); result.Status != StatusPass {
			return result
		}
		testClaims, ok := testDoc["claims"].([]any)
		if !ok || len(testClaims) == 0 {
			return Result{Status: StatusBlocked, Message: "test claim metadata is missing"}
		}
		switch params.TestID {
		case "WS_AP_MS_Metadata_074":
			delete(testClaims[0].(map[string]any), "mandatory")
		case "WS_AP_MS_Metadata_093", "WS_AP_MS_Metadata_098":
			delete(testClaims[0].(map[string]any), "sd")
		default:
			testDoc["claims"] = testClaims[:len(testClaims)-1]
		}
	}
	if params.Defect == "missing_path" {
		controlClaims, controlOK := controlDoc["claims"].([]any)
		testClaims, testOK := testDoc["claims"].([]any)
		if !controlOK || !testOK || len(controlClaims) == 0 || len(testClaims) == 0 {
			return Result{Status: StatusBlocked, Message: "claim metadata is missing"}
		}
		controlClaim, controlOK := normalizeJSONObject(controlClaims[0])
		testClaim, testOK := normalizeJSONObject(testClaims[0])
		if !controlOK || !testOK || !reflect.DeepEqual(controlClaim["path"], []any{"attribute_A"}) {
			return Result{Status: StatusBlocked, Message: "control does not describe attribute_A"}
		}
		if _, exists := testClaim["path"]; exists {
			return Result{Status: StatusBlocked, Message: "test claim still has a path"}
		}
		delete(controlClaim, "path")
	}
	if !reflect.DeepEqual(controlDoc, testDoc) {
		return Result{
			Status:  StatusBlocked,
			Message: "control and test metadata differ beyond the intended defect",
		}
	}
	return result
}

func metadataFixtureMode(id string) string {
	switch id {
	case "WS_AP_MS_CredentialFormats_011", "WS_AP_MS_CredentialFormats_012",
		"WS_AP_MS_CredentialFormats_014", "WS_AP_MS_CredentialFormats_015",
		"WS_AP_MS_CredentialFormats_016", "WS_AP_MS_CredentialFormats_017",
		"WS_AP_MS_CredentialFormats_018":
		return "claim_path"
	case "WS_AP_MS_CredentialFormats_013", "WS_AP_MS_CredentialFormats_019",
		"WS_AP_MS_Metadata_072", "WS_AP_MS_Metadata_094", "WS_AP_MS_Metadata_095",
		"WS_AP_MS_Metadata_096", "WS_AP_MS_Metadata_097":
		return "accept_path"
	case "WS_AP_MS_Metadata_073", "WS_AP_MS_Metadata_074",
		"WS_AP_MS_Metadata_093", "WS_AP_MS_Metadata_098":
		return "reject_policy"
	case "WS_AP_MS_Metadata_100", "WS_AP_MS_Metadata_104", "WS_AP_MS_Metadata_105":
		return "accept_inheritance"
	case "WS_AP_MS_Metadata_101", "WS_AP_MS_Metadata_102", "WS_AP_MS_Metadata_103",
		"WS_AP_MS_Metadata_106", "WS_AP_MS_Metadata_107":
		return "reject_inheritance"
	default:
		return ""
	}
}

var sriPattern = regexp.MustCompile(`^sha(256|384|512)-[A-Za-z0-9+/]+={0,2}$`)

// typeMetadataDocCase judges a case whose whole delta is the Type Metadata
// documents the issuer serves (the fixture of typefixtures.Request(testID)).
// A rejection needs a stored control: default_type_metadata_A served as it is.
// An observation (observe_doc) judges only what the Wallet requested: the source
// leaves open whether the credential is stored, and what the Wallet draws is
// judged on the stored screenshot.
//
// fetch says which GETs the source lists, in order: "primary" (the vct URL),
// "chain" (the vct URL, then each extended document), "assets" (the vct URL, then
// the documents its body points at) or "none".
func typeMetadataDocCase(ctx context.Context, raw any, defect, testID, fetch string) Result {
	reject := defect == "reject_doc"
	if fetch != "primary" && fetch != "chain" && fetch != "assets" && fetch != "none" {
		return Result{Status: StatusError, Message: "fetch must be primary, chain, assets or none"}
	}
	fixture, err := typefixtures.Request(testID)
	if err != nil {
		return Result{Status: StatusError, Message: err.Error()}
	}
	value, ok := normalizeJSONObject(raw)
	if !ok {
		return Result{Status: StatusBlocked, Message: "missing Type Metadata evidence"}
	}
	if reject {
		control, _ := normalizeJSONObject(value["control"])
		controlFixture, err := typefixtures.Control(testID)
		if err != nil {
			return Result{Status: StatusError, Message: err.Error()}
		}
		session, _ := normalizeJSONObject(control["issuer_session"])
		if result := typeMetadataIssued(session); result.Status != StatusPass {
			return Result{Status: StatusBlocked, Message: "control: " + result.Message}
		}
		if result := metadataFixtureMatches(control, controlFixture); result.Status != StatusPass {
			return Result{
				Status:  StatusBlocked,
				Message: "control is not the valid default metadata: " + result.Message,
			}
		}
		if result := typeMetadataFetches(control, "chain"); result.Status != StatusPass {
			return Result{Status: StatusBlocked, Message: "control: " + result.Message}
		}
		if stored := fixtureStorage(
			ctx,
			"control",
			session,
			control["wallet_screenshots"],
			"credential-added",
		); stored.status != StatusPass {
			return Result{
				Status:  StatusBlocked,
				Message: "valid Type Metadata control was not stored: " + stored.message,
			}
		}
	}
	session, _ := normalizeJSONObject(value["issuer_session"])
	if result := typeMetadataIssued(session); result.Status != StatusPass {
		return result
	}
	if result := metadataFixtureMatches(value, fixture); result.Status != StatusPass {
		return result
	}
	if result := typeMetadataIntegrity(session, fixture); result.Status != StatusPass {
		return result
	}
	if result := typeMetadataFetches(value, fetch); result.Status != StatusPass {
		return result
	}
	if reject || defect == "observe_doc" {
		return Result{
			Status:  StatusPass,
			Message: "the Wallet received the Type Metadata and requested the documents the source lists",
		}
	}
	stored := fixtureStorage(ctx, "test", session, value["wallet_screenshots"], "credential-added")
	if stored.status != StatusPass {
		return Result{Status: stored.status, Message: stored.message}
	}
	return Result{
		Status:  StatusPass,
		Message: "the Wallet retrieved the Type Metadata as the source lists and stored the credential",
	}
}

func typeMetadataIssued(session map[string]any) Result {
	if session == nil || session["status"] != issuanceCompletedStatus ||
		session["fixture_id"] != "fcaf_metadata_e" {
		return Result{Status: StatusBlocked, Message: "the intended credential was not issued"}
	}
	if !credentialResigned(session, nil) {
		return Result{Status: StatusBlocked, Message: "no credential_resigned event"}
	}
	return Result{Status: StatusPass}
}

// typeMetadataIntegrity checks every served document's digest against its bytes
// and the credential's vct#integrity against what the fixture asks for.
func typeMetadataIntegrity(session, fixture map[string]any) Result {
	metadata, _ := normalizeJSONObject(session["type_metadata"])
	documents, _ := normalizeJSONObject(metadata["documents"])
	for name, rawDocument := range documents {
		document, _ := normalizeJSONObject(rawDocument)
		body, _ := document["body"].(string)
		sum := sha256.Sum256([]byte(body))
		if document["integrity"] != "sha256-"+base64.StdEncoding.EncodeToString(sum[:]) {
			return Result{
				Status:  StatusBlocked,
				Message: "the integrity of document " + name + " does not match its bytes",
			}
		}
	}
	primary, _ := normalizeJSONObject(
		documents[fixture["type_metadata"].(map[string]any)["vct"].(string)],
	)
	integrity, _ := metadata["vct_integrity"].(string)
	if fixture["type_metadata"].(map[string]any)["vct_integrity"] == "malformed" {
		if integrity == "" || sriPattern.MatchString(integrity) {
			return Result{Status: StatusBlocked, Message: "vct#integrity is not a malformed value"}
		}
	} else if integrity != primary["integrity"] {
		return Result{
			Status:  StatusBlocked,
			Message: "vct#integrity is not the digest of the primary document",
		}
	}
	return Result{Status: StatusPass}
}

// typeMetadataFetches reads the Wallet's GETs of the session's documents from the
// issuer's request ledger. The chain is the vct document followed through
// `extends`; a repeated document ends it.
func typeMetadataFetches(value map[string]any, fetch string) Result {
	session, _ := normalizeJSONObject(value["issuer_session"])
	metadata, _ := normalizeJSONObject(session["type_metadata"])
	documents, _ := normalizeJSONObject(metadata["documents"])
	byURL := map[string]map[string]any{}
	for _, rawDocument := range documents {
		document, _ := normalizeJSONObject(rawDocument)
		if documentURL, _ := document["url"].(string); documentURL != "" {
			byURL[documentURL] = document
		}
	}
	var chain []map[string]any
	seen := map[string]bool{}
	next, _ := metadata["vct"].(string)
	for next != "" && !seen[next] && byURL[next] != nil {
		seen[next] = true
		document := byURL[next]
		chain = append(chain, document)
		body, _ := document["body"].(string)
		var object map[string]any
		_ = json.Unmarshal([]byte(body), &object)
		next, _ = object["extends"].(string)
	}
	if fetch == "none" {
		return Result{Status: StatusPass}
	}
	if (fetch == "primary" || fetch == "assets") && len(chain) > 1 {
		chain = chain[:1]
	}
	if fetch == "assets" && len(chain) == 1 {
		primaryBody, _ := chain[0]["body"].(string)
		var names []string
		for name := range documents {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			document, _ := normalizeJSONObject(documents[name])
			documentURL, _ := document["url"].(string)
			if documentURL != chain[0]["url"] && strings.Contains(primaryBody, documentURL) {
				chain = append(chain, document)
			}
		}
		if len(chain) == 1 {
			return Result{Status: StatusBlocked, Message: "the primary document points at no asset"}
		}
	}
	listing, ok := normalizeJSONObject(value["session_requests"])
	if !ok {
		return Result{Status: StatusBlocked, Message: "issuer request ledger is missing"}
	}
	var gets []capturedRequest
	for _, request := range decodeCapturedRequests(listing["requests"]) {
		if request.method == "GET" && strings.Contains(request.path, "/type-metadata/") {
			gets = append(gets, request)
		}
	}
	at := 0
	for _, document := range chain {
		documentURL, _ := document["url"].(string)
		parsed, err := url.Parse(documentURL)
		if err != nil {
			return Result{Status: StatusBlocked, Message: "issuer recorded an invalid document URL"}
		}
		found := false
		for ; at < len(gets); at++ {
			if gets[at].path != parsed.EscapedPath() {
				continue
			}
			if status, _ := gets[at].response["status"].(float64); status != document["status"] {
				return Result{Status: StatusBlocked, Message: fmt.Sprintf(
					"the GET of %s was answered with HTTP %v, not the %v the issuer recorded",
					parsed.Path,
					status,
					document["status"],
				)}
			}
			found = true
			at++
			break
		}
		if !found {
			return Result{Status: StatusFail, Message: fmt.Sprintf(
				"the Wallet did not request %s in the order the source lists", parsed.Path)}
		}
	}
	return Result{Status: StatusPass}
}

// renderFixtureBody encodes a fixture body as Capture serves it, substituting the
// {{url:name}} and {{integrity:name}} placeholders with what the session recorded.
func renderFixtureBody(body any, documents map[string]any) (string, error) {
	text, isText := body.(string)
	if !isText {
		encoded, err := json.Marshal(body)
		if err != nil {
			return "", err
		}
		text = string(encoded)
	}
	for name, raw := range documents {
		document, _ := normalizeJSONObject(raw)
		url, _ := document["url"].(string)
		integrity, _ := document["integrity"].(string)
		text = strings.ReplaceAll(text, "{{url:"+name+"}}", url)
		text = strings.ReplaceAll(text, "{{integrity:"+name+"}}", integrity)
	}
	return text, nil
}

// fixtureBodyEqual compares verbatim text exactly and JSON structurally.
func fixtureBodyEqual(body any, expected, actual string) bool {
	if _, isText := body.(string); isText {
		return expected == actual
	}
	var want, got any
	return json.Unmarshal([]byte(expected), &want) == nil &&
		json.Unmarshal([]byte(actual), &got) == nil &&
		reflect.DeepEqual(want, got)
}

func metadataTestFixture(value map[string]any, id string) Result {
	fixture, err := typefixtures.Request(id)
	if err != nil {
		return Result{Status: StatusError, Message: err.Error()}
	}
	return metadataFixtureMatches(value, fixture)
}

func metadataFixtureMatches(value, fixture map[string]any) Result {
	session, _ := normalizeJSONObject(value["issuer_session"])
	metadata, _ := normalizeJSONObject(session["type_metadata"])
	documents, _ := normalizeJSONObject(metadata["documents"])
	expectedMetadata := fixture["type_metadata"].(map[string]any)
	expectedDocs := expectedMetadata["documents"].(map[string]any)
	if len(documents) != len(expectedDocs) {
		return Result{
			Status:  StatusBlocked,
			Message: "captured metadata documents do not match the fixture",
		}
	}
	primary, _ := normalizeJSONObject(documents[expectedMetadata["vct"].(string)])
	if metadata["vct"] != primary["url"] {
		return Result{Status: StatusBlocked, Message: "credential uses the wrong metadata document"}
	}
	for name, raw := range expectedDocs {
		document, ok := normalizeJSONObject(documents[name])
		if !ok {
			return Result{Status: StatusBlocked, Message: "a fixture metadata document is missing"}
		}
		spec := raw.(map[string]any)
		wantStatus := float64(200)
		if status, ok := spec["status"].(int); ok {
			wantStatus = float64(status)
		}
		if document["status"] != wantStatus {
			return Result{
				Status:  StatusBlocked,
				Message: "captured metadata document has another HTTP status than the fixture",
			}
		}
		if want, ok := spec["content_type"].(string); ok && document["content_type"] != want {
			return Result{
				Status:  StatusBlocked,
				Message: "captured metadata document has another content type than the fixture",
			}
		}
		if want, ok := spec["cache_control"].(string); ok && document["cache_control"] != want {
			return Result{
				Status:  StatusBlocked,
				Message: "captured metadata document has another Cache-Control than the fixture",
			}
		}
		expected, err := renderFixtureBody(spec["body"], documents)
		if err != nil {
			return Result{Status: StatusError, Message: err.Error()}
		}
		body, _ := document["body"].(string)
		if !fixtureBodyEqual(spec["body"], expected, body) {
			return Result{
				Status:  StatusBlocked,
				Message: "captured metadata does not match the fixture",
			}
		}
	}
	expectedEdits, _ := normalizeJSONObject(fixture["claim_edits"])
	actualEdits, _ := normalizeJSONObject(session["claim_edits"])
	actualSets, _ := actualEdits["set"].([]any)
	filtered := make([]any, 0, len(actualSets))
	for _, entry := range actualSets {
		item, _ := normalizeJSONObject(entry)
		if item["name"] != "document_number" {
			filtered = append(filtered, entry)
		}
	}
	actual := map[string]any{}
	if len(filtered) > 0 {
		actual["set"] = filtered
	}
	if omit, ok := actualEdits["omit"]; ok {
		actual["omit"] = omit
	}
	encoded, err := json.Marshal(expectedEdits)
	if err != nil {
		return Result{Status: StatusError, Message: err.Error()}
	}
	var expected map[string]any
	if err := json.Unmarshal(encoded, &expected); err != nil {
		return Result{Status: StatusError, Message: err.Error()}
	}
	if expected == nil {
		expected = map[string]any{}
	}
	if !reflect.DeepEqual(expected, actual) {
		return Result{
			Status:  StatusBlocked,
			Message: "captured credential edits do not match the test fixture",
		}
	}
	return Result{Status: StatusPass}
}

func metadataProbeClaim(edits map[string]any) bool {
	entries, _ := edits["set"].([]any)
	for _, entry := range entries {
		item, _ := normalizeJSONObject(entry)
		value, _ := item["value"].(string)
		if item["name"] == "document_number" && value != "" && item["sd"] == true {
			return true
		}
	}
	return false
}

func metadataDocumentBody(value map[string]any) map[string]any {
	session, _ := normalizeJSONObject(value["issuer_session"])
	metadata, _ := normalizeJSONObject(session["type_metadata"])
	documents, _ := normalizeJSONObject(metadata["documents"])
	document, _ := normalizeJSONObject(documents["base"])
	body, _ := document["body"].(string)
	var result map[string]any
	_ = json.Unmarshal([]byte(body), &result)
	return result
}

//nolint:gocyclo // One pass checks the served document, its integrity and the Wallet's GET for each defect.
func typeMetadataExchange(value map[string]any, defect string) Result {
	session, ok := normalizeJSONObject(value["issuer_session"])
	if !ok || session["status"] != issuanceCompletedStatus ||
		session["fixture_id"] != "fcaf_metadata_e" {
		return Result{Status: StatusBlocked, Message: "the intended credential was not issued"}
	}
	if !credentialResigned(session, nil) {
		return Result{Status: StatusBlocked, Message: "no credential_resigned event"}
	}
	metadata, ok := normalizeJSONObject(session["type_metadata"])
	if !ok {
		return Result{Status: StatusBlocked, Message: "issuer did not record Type Metadata"}
	}
	documents, _ := normalizeJSONObject(metadata["documents"])
	vct, _ := metadata["vct"].(string)
	listing, ok := normalizeJSONObject(value["session_requests"])
	if !ok {
		return Result{Status: StatusBlocked, Message: "issuer request ledger is missing"}
	}
	requests := decodeCapturedRequests(listing["requests"])
	primaryFound := false
	for _, name := range []string{"base", "child"} {
		raw, exists := documents[name]
		if !exists {
			continue
		}
		document, _ := normalizeJSONObject(raw)
		docURL, _ := document["url"].(string)
		integrity, _ := document["integrity"].(string)
		parsed, err := url.Parse(docURL)
		if err != nil || parsed.Scheme != "https" || parsed.Host == "" || integrity == "" {
			return Result{
				Status:  StatusBlocked,
				Message: "issuer did not record a valid Type Metadata URL and integrity",
			}
		}
		if docURL == vct {
			primaryFound = true
			if metadata["vct_integrity"] != integrity {
				return Result{
					Status:  StatusBlocked,
					Message: "credential Type Metadata integrity does not match",
				}
			}
		}
		if document["status"] != float64(200) || document["content_type"] != "application/json" {
			return Result{
				Status:  StatusBlocked,
				Message: "Type Metadata is not served as HTTP 200 application/json",
			}
		}
		body, ok := document["body"].(string)
		if !ok {
			return Result{
				Status:  StatusBlocked,
				Message: "issuer did not record Type Metadata bytes",
			}
		}
		sum := sha256.Sum256([]byte(body))
		if integrity != "sha256-"+base64.StdEncoding.EncodeToString(sum[:]) {
			return Result{
				Status:  StatusBlocked,
				Message: "metadata integrity does not match the served bytes",
			}
		}
		var decoded any
		if json.Unmarshal([]byte(body), &decoded) != nil {
			return Result{Status: StatusBlocked, Message: "issuer recorded invalid JSON"}
		}
		if defect == "non_object" && docURL == vct {
			if list, ok := decoded.([]any); !ok || len(list) != 0 {
				return Result{
					Status:  StatusBlocked,
					Message: "issuer did not serve the expected empty array",
				}
			}
		} else {
			obj, ok := decoded.(map[string]any)
			if !ok {
				return Result{
					Status:  StatusBlocked,
					Message: "issuer did not serve a metadata object",
				}
			}
			if defect == "vct_mismatch" && docURL == vct {
				docVCT, ok := obj["vct"].(string)
				_, hasExtends := obj["extends"]
				if !ok || docVCT == "" || docVCT == vct || hasExtends {
					return Result{
						Status:  StatusBlocked,
						Message: "metadata does not have the expected vct mismatch",
					}
				}
			} else if obj["vct"] != docURL {
				return Result{
					Status:  StatusBlocked,
					Message: "metadata does not identify its document",
				}
			}
		}
		found := false
		for _, request := range requests {
			if request.method == "GET" && request.path == parsed.EscapedPath() {
				status, _ := request.response["status"].(float64)
				contentType, _ := request.response["content_type"].(string)
				if status != 200 ||
					!strings.HasPrefix(strings.ToLower(contentType), "application/json") {
					return Result{
						Status:  StatusBlocked,
						Message: "metadata GET did not return HTTP 200 application/json",
					}
				}
				found = true
				break
			}
		}
		if !found {
			return Result{
				Status:  StatusFail,
				Message: fmt.Sprintf("wallet did not retrieve Type Metadata at %s", parsed.Path),
			}
		}
	}
	if !primaryFound {
		return Result{
			Status:  StatusBlocked,
			Message: "issuer did not record the credential's Type Metadata document",
		}
	}
	return Result{Status: StatusPass, Message: "wallet retrieved the intended Type Metadata"}
}
