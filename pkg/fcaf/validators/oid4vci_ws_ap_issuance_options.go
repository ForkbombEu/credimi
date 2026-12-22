// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package validators

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Proof types a Credential Request conveys its key attestation with.
const (
	proofTypeJWT         = "jwt"
	proofTypeAttestation = "attestation"
)

// OID4VCICredentialDeliveredValidator proves that Capture issued to the Wallet
// the credential a test needs, with the option the test set actually applied.
// It judges the issuer side only: whether the Wallet accepted or refused the
// credential is for the test's other assertions.
//
// A Capture build that ignores an unknown session option still answers 201, so
// the session echo and the event Capture records when it applies the option
// are the evidence; anything missing is blocked, because the test then cannot
// tell the Wallet's verdict on the defect from its verdict on an untouched
// credential (missing_fcaf_test_answer.md, "Before changing assertions").
//
// The input is the issuer session (GET /sessions/{id}), or an object holding
// it as issuer_session or capture_session. Params, all optional:
//
//   - defect: credential_mutation.defect, plus a credential_mutation_applied
//     event for it that mutated at least one credential;
//   - signing_chain: signing_chain.variant, plus a credential_resigned event
//     that re-issued at least one credential;
//   - claim_edits: the session records claim_edits;
//   - resigned: a credential_resigned event for the claim edits, i.e. an edit
//     Credo-TS refuses to sign (registered claims in a Disclosure, a missing
//     vct) and Capture re-issued with @sd-jwt/core;
//   - control_screenshot: the input also holds control, an issuance entry
//     ({issuer_session, wallet_screenshots}) of the same credential without
//     the defect, which the Wallet must have stored (this screenshot). A
//     Wallet that refuses even the control refuses for another reason, so the
//     result is blocked rather than crediting it with detecting the defect.
type OID4VCICredentialDeliveredValidator struct{}

func (OID4VCICredentialDeliveredValidator) ID() string { return "oid4vci.credential_delivered" }

func (OID4VCICredentialDeliveredValidator) Validate(ctx context.Context, input Input) Result {
	params, err := DecodeParams[struct {
		Defect            string `json:"defect"`
		SigningChain      string `json:"signing_chain"`
		ClaimEdits        bool   `json:"claim_edits"`
		Resigned          bool   `json:"resigned"`
		ControlScreenshot string `json:"control_screenshot"`
	}](input.Params)
	if err != nil {
		return Result{Status: StatusError, Message: err.Error()}
	}
	session, ok := issuerSessionOf(input.Value)
	if !ok {
		return Result{
			Status: StatusFail,
			Message: fmt.Sprintf(
				"input is %s, expected an issuer session",
				jsonTypeName(input.Value),
			),
		}
	}
	if status, _ := session["status"].(string); status != issuanceCompletedStatus {
		return Result{
			Status: StatusBlocked,
			Message: fmt.Sprintf(
				"the issuer session status is %q: Capture never delivered the credential, so the test can't judge the Wallet",
				status,
			),
		}
	}
	if params.ControlScreenshot != "" {
		if result := controlStored(ctx, input.Value, params.ControlScreenshot); result != nil {
			return *result
		}
	}
	var applied []string
	if params.Defect != "" {
		if result := requireEcho(
			session,
			"credential_mutation",
			"defect",
			params.Defect,
		); result != nil {
			return *result
		}
		event := findSessionEvent(
			session,
			"credential_mutation_applied",
			func(detail map[string]any) bool {
				count, _ := detail["credentials_mutated"].(float64)
				return detail["defect"] == params.Defect && count >= 1
			},
		)
		if event == nil {
			return Result{
				Status: StatusBlocked,
				Message: fmt.Sprintf(
					"the session records no credential_mutation_applied event for %q with credentials_mutated >= 1: "+
						"the defect never reached a delivered credential",
					params.Defect,
				),
			}
		}
		applied = append(applied, "defect "+params.Defect)
	}
	if params.SigningChain != "" {
		if result := requireEcho(
			session,
			"signing_chain",
			"variant",
			params.SigningChain,
		); result != nil {
			return *result
		}
		if !credentialResigned(session, nil) {
			return Result{
				Status: StatusBlocked,
				Message: "the session records no credential_resigned event that re-issued a credential, " +
					"so the signing chain was never applied",
			}
		}
		applied = append(applied, "signing chain "+params.SigningChain)
	}
	if params.ClaimEdits {
		if edits, _ := session["claim_edits"].(map[string]any); len(edits) == 0 {
			return Result{
				Status: StatusBlocked,
				Message: "the session does not echo claim_edits: the deployment ignored the option, " +
					"so the credential is the untouched fixture",
			}
		}
		applied = append(applied, "claim edits")
	}
	if params.Resigned {
		if !credentialResigned(session, func(detail map[string]any) bool {
			return detail["claim_edits"] == "sd-jwt-core"
		}) {
			return Result{
				Status: StatusBlocked,
				Message: "the session records no credential_resigned event for the claim edits: " +
					"the edit that needs @sd-jwt/core was never applied",
			}
		}
		applied = append(applied, "re-signed claim edits")
	}
	message := "Capture issued the credential"
	if len(applied) > 0 {
		message += " with " + strings.Join(applied, ", ")
	}
	return Result{Status: StatusPass, Message: message}
}

// controlStored returns a blocked result unless the input's control issuance
// was fetched and stored by the Wallet.
func controlStored(ctx context.Context, value any, screenshot string) *Result {
	object, _ := normalizeJSONObject(value)
	control, ok := normalizeJSONObject(object["control"])
	if !ok {
		return &Result{
			Status:  StatusBlocked,
			Message: "the exchange has no control issuance, so a refusal of the defect proves nothing",
		}
	}
	session, ok := issuerSessionOf(control)
	if !ok {
		return &Result{
			Status:  StatusBlocked,
			Message: "the control issuance holds no issuer session",
		}
	}
	outcome := fixtureStorage(ctx, "control", session, control["wallet_screenshots"], screenshot)
	if outcome.status == StatusPass {
		return nil
	}
	return &Result{
		Status: StatusBlocked,
		Message: "the Wallet did not store the control credential, which has no defect, so its refusal of " +
			"the defective one proves nothing: " + outcome.message,
	}
}

// issuerSessionOf returns the issuer session an input holds.
func issuerSessionOf(value any) (map[string]any, bool) {
	object, ok := normalizeJSONObject(value)
	if !ok {
		return nil, false
	}
	for _, key := range []string{"issuer_session", "capture_session"} {
		if session, ok := normalizeJSONObject(object[key]); ok {
			return session, true
		}
	}
	return object, true
}

// requireEcho returns a blocked result unless session[member][key] equals want.
func requireEcho(session map[string]any, member, key, want string) *Result {
	echo, _ := session[member].(map[string]any)
	if echo == nil {
		return &Result{
			Status: StatusBlocked,
			Message: fmt.Sprintf(
				"the session does not echo %s: the deployment ignored the option, so the credential is the untouched fixture",
				member,
			),
		}
	}
	if got, _ := echo[key].(string); got != want {
		return &Result{
			Status: StatusBlocked,
			Message: fmt.Sprintf(
				"the session records %s.%s %q, the test sets %q",
				member,
				key,
				got,
				want,
			),
		}
	}
	return nil
}

// findSessionEvent returns the detail of the first event of the type that
// match accepts, or nil.
func findSessionEvent(
	session map[string]any,
	eventType string,
	match func(map[string]any) bool,
) map[string]any {
	events, _ := session["events"].([]any)
	for _, entry := range events {
		event, _ := entry.(map[string]any)
		if event == nil || event["type"] != eventType {
			continue
		}
		detail, _ := event["detail"].(map[string]any)
		if detail != nil && (match == nil || match(detail)) {
			return detail
		}
	}
	return nil
}

// credentialResigned reports a credential_resigned event that re-issued at
// least one credential and that match, when given, accepts.
func credentialResigned(session map[string]any, match func(map[string]any) bool) bool {
	return findSessionEvent(session, "credential_resigned", func(detail map[string]any) bool {
		count, _ := detail["credentials"].(float64)
		return count >= 1 && (match == nil || match(detail))
	}) != nil
}

// OID4VCINoCredentialRequestValidator requires the Wallet to engage with an
// issuer whose metadata cannot be used and to abort before the Credential
// Request (WS_AP_IA_ProtocolFlow_010e_UF, _010f_UF and _010g_UF).
//
// The input is an issuance exchange (capture_session, session_requests,
// issuer_metadata). Params:
//
//   - advertised: the proof types the metadata must advertise for the session's
//     credential configuration (sorted compare); other metadata is the harness
//     setup, so the result is blocked.
//   - profile: jwt or attestation. The source applies to a Wallet that uses
//     that proof type and not the other; the Wallet's proof type is read from
//     the exchange's profile_control, an issuance of the same Wallet on an
//     issuer that advertises both. The test is not applicable to any other
//     Wallet, and blocked when the control shows no proof.
//   - observe_seconds: how long after the last engagement request the absence of a
//     Credential Request must have been observed (default 5).
//
// The Wallet engaged when Capture attributed a request to the session, such as
// its fetch of an offer sent by reference. A Credential Request that reached
// the issuer, even one refused there, fails the test. One found only among the
// unattributed requests is inconclusive, and so is engagement shown only by a
// metadata fetch there, as any ledger request may be another client's.
type OID4VCINoCredentialRequestValidator struct{}

func (OID4VCINoCredentialRequestValidator) ID() string { return "oid4vci.no_credential_request" }

func (OID4VCINoCredentialRequestValidator) Validate(_ context.Context, input Input) Result {
	params, err := DecodeParams[struct {
		Advertised     []string `json:"advertised"`
		Profile        string   `json:"profile"`
		ObserveSeconds *float64 `json:"observe_seconds"`
	}](input.Params)
	if err != nil {
		return Result{Status: StatusError, Message: err.Error()}
	}
	if len(params.Advertised) == 0 {
		return Result{Status: StatusError, Message: "advertised param is required"}
	}
	if params.Profile != "" && params.Profile != proofTypeJWT &&
		params.Profile != proofTypeAttestation {
		return Result{Status: StatusError, Message: "profile must be jwt or attestation"}
	}
	exchange, err := decodeOID4VCIExchange(input.Value)
	if err != nil {
		return Result{Status: StatusFail, Message: err.Error()}
	}
	if result := requireAdvertisedProofTypes(exchange, params.Advertised); result != nil {
		return *result
	}
	if params.Profile != "" {
		if result := walletProfileApplies(exchange, params.Profile); result != nil {
			return *result
		}
	}

	configuration, _ := exchange.session["issuer_configuration_id"].(string)
	metadataPath := "/.well-known/openid-credential-issuer/issuers/" + configuration
	engagedAt := time.Time{}
	for _, request := range exchange.requests {
		if request.at.After(engagedAt) &&
			!strings.HasPrefix(request.path, chainedAuthorizationServerPrefix) {
			engagedAt = request.at
		}
	}
	attributed := !engagedAt.IsZero()
	if !attributed {
		for _, request := range exchange.unattributed {
			if strings.HasSuffix(request.path, metadataPath) && request.at.After(engagedAt) {
				engagedAt = request.at
			}
		}
	}
	if engagedAt.IsZero() {
		return Result{
			Status: StatusBlocked,
			Message: "the Wallet sent no request to this issuer, not even for its metadata: " +
				"it never engaged, so its abort is not evidence",
		}
	}
	if credential := exchange.sessionRequestsEndingIn("/credential"); len(credential) > 0 {
		return Result{
			Status: StatusFail,
			Message: fmt.Sprintf(
				"the Wallet sent a Credential Request: %s",
				describeRequests(credential),
			),
		}
	}
	filter := requestFilter{PathSuffixes: []string{"/credential"}}
	if _, ledger := exchange.laterRequests(time.Time{}, nil, filter); len(ledger) > 0 {
		return unattributedMatch(engagedAt, ledger)
	}
	if !attributed {
		return Result{
			Status: StatusInconclusive,
			Message: "the only sign of the Wallet is a metadata fetch without a session, which may " +
				"be another client's, so its abort is not evidenced",
		}
	}
	if result := requireObservation(exchange, engagedAt, params.ObserveSeconds); result != nil {
		return *result
	}
	return Result{
		Status: StatusPass,
		Message: fmt.Sprintf(
			"the Wallet engaged at %s and sent no Credential Request",
			engagedAt.Format(time.RFC3339Nano),
		),
	}
}

// requireAdvertisedProofTypes returns a blocked result unless the metadata
// advertises exactly the want proof types for the session's configuration.
func requireAdvertisedProofTypes(exchange oid4vciExchange, want []string) *Result {
	metadata, known := exchange.metadata["issuer_metadata"]
	if !known {
		return &Result{
			Status:  StatusBlocked,
			Message: "the exchange has no issuer_metadata, so the advertised proof types are not evidenced",
		}
	}
	configurations, _ := metadata["credential_configurations_supported"].(map[string]any)
	configurationID, _ := exchange.session["credential_configuration_id"].(string)
	configuration, _ := configurations[configurationID].(map[string]any)
	proofTypes, _ := configuration["proof_types_supported"].(map[string]any)
	advertised := make([]string, 0, len(proofTypes))
	for name := range proofTypes {
		advertised = append(advertised, name)
	}
	slices.Sort(advertised)
	expected := slices.Clone(want)
	slices.Sort(expected)
	if !slices.Equal(advertised, expected) {
		return &Result{
			Status: StatusBlocked,
			Message: fmt.Sprintf(
				"the Credential Issuer Metadata advertises the proof types %v for configuration %q, "+
					"but the source applies when it advertises %v",
				advertised,
				configurationID,
				expected,
			),
		}
	}
	return nil
}

// usedProofTypes returns the proof types of the Credential Request a session
// recorded, from raw.credential_request_proofs (evidence_mode "full").
func usedProofTypes(session map[string]any) map[string]bool {
	raw, _ := session["raw"].(map[string]any)
	proofs, _ := raw["credential_request_proofs"].(map[string]any)
	used := map[string]bool{}
	for _, name := range []string{proofTypeJWT, proofTypeAttestation} {
		if entries, _ := proofs[name].([]any); len(entries) > 0 {
			used[name] = true
		}
	}
	return used
}

// walletProfileApplies reads the Wallet's proof type from the exchange's
// profile_control: nil when the source applies to the Wallet, else the
// not_applicable or blocked result.
func walletProfileApplies(exchange oid4vciExchange, profile string) *Result {
	control, ok := issuerSessionOf(exchange.object["profile_control"])
	if !ok || exchange.object["profile_control"] == nil {
		return &Result{
			Status: StatusBlocked,
			Message: "the exchange has no profile_control, so the proof type the Wallet uses " +
				"is not evidenced and the source's profile applicability can't be decided",
		}
	}
	used := usedProofTypes(control)
	if len(used) == 0 {
		return &Result{
			Status: StatusBlocked,
			Message: "the profile control records no jwt or attestation proof: the Wallet never " +
				"sent a Credential Request to an issuer that supports both, so its profile is unknown",
		}
	}
	other := proofTypeAttestation
	if profile == proofTypeAttestation {
		other = proofTypeJWT
	}
	if !used[profile] || used[other] {
		return &Result{
			Status: StatusNotApplicable,
			Message: fmt.Sprintf(
				"the source applies to a Wallet that uses the %s proof type and not the %s proof type; "+
					"the profile control shows %v",
				profile,
				other,
				proofTypeNames(used),
			),
		}
	}
	return nil
}

func proofTypeNames(set map[string]bool) []string {
	keys := make([]string, 0, len(set))
	for key := range set {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

// OID4VCIWalletNotificationValidator judges what the Wallet reported to the
// issuer's Notification Endpoint after the Credential Response
// (credential_accepted, credential_failure, credential_deleted), for the
// cases whose outcome no later presentation can show, such as a credential
// without a usable `vct`, which no DCQL query can select either way.
//
// The report is the Wallet's own statement, not proof of what it stores, and
// a Wallet that sends none, or a deployment without
// OID4VCI_NOTIFICATIONS_ENABLED, leaves the case inconclusive: a missing
// report is never a refusal. Params: expect, "refused" (credential_failure or
// credential_deleted) or "accepted". The input is as for
// oid4vci.credential_delivered.
type OID4VCIWalletNotificationValidator struct{}

func (OID4VCIWalletNotificationValidator) ID() string { return "oid4vci.wallet_notification" }

func (OID4VCIWalletNotificationValidator) Validate(_ context.Context, input Input) Result {
	params, err := DecodeParams[struct {
		Expect string `json:"expect"`
	}](input.Params)
	if err != nil {
		return Result{Status: StatusError, Message: err.Error()}
	}
	if params.Expect != "refused" && params.Expect != "accepted" {
		return Result{Status: StatusError, Message: "expect must be refused or accepted"}
	}
	session, ok := issuerSessionOf(input.Value)
	if !ok {
		return Result{
			Status: StatusFail,
			Message: fmt.Sprintf(
				"input is %s, expected an issuer session",
				jsonTypeName(input.Value),
			),
		}
	}
	if status, _ := session["status"].(string); status != issuanceCompletedStatus {
		return Result{
			Status: StatusBlocked,
			Message: fmt.Sprintf(
				"the issuer session status is %q: Capture never delivered the credential, so the test can't judge the Wallet",
				status,
			),
		}
	}
	event := lastNotification(session)
	if event == "" {
		return Result{
			Status: StatusInconclusive,
			Message: "the Wallet sent no notification (or the deployment does not enable the Notification Endpoint), " +
				"and a missing report is not a refusal",
		}
	}
	refused := event == notificationCredentialFailure || event == notificationCredentialDeleted
	if refused != (params.Expect == "refused") {
		return Result{
			Status: StatusFail,
			Message: fmt.Sprintf(
				"the Wallet reported %s, the test expects it to be %s",
				event,
				params.Expect,
			),
		}
	}
	return Result{Status: StatusPass, Message: fmt.Sprintf("the Wallet reported %s", event)}
}
