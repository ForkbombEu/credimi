// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package aggregate

import (
	"testing"

	"github.com/forkbombeu/credimi/pkg/fcaf/walletroles"
	"github.com/stretchr/testify/require"
)

// TestWalletActionShareConsumption pins the generator's rule that a Share tap
// spends a credential instance, whatever outcome the action expects. The
// negative actions keep a conditional Share: a tolerant Wallet that shows the
// consent screen answers it, and the presentation it then records is what makes
// the source's negative assertion fail on evidence. Counting that Share as zero
// models the instance as unspent, so a single tolerant share would starve every
// later presentation of the same scenario, whose no-match or rejection evidence
// would then only prove an empty Wallet.
func TestWalletActionShareConsumption(t *testing.T) {
	roles := testWalletRoles(t)

	for _, testCase := range []struct {
		name   string
		with   map[string]any
		want   int
		errMsg string
	}{
		{
			name: "conditional consent share of a refused request",
			with: actionID(roles, "fcaf-expect-request-rejected"),
			want: 1,
		},
		{
			name: "request observation never presents",
			with: actionID(roles, "fcaf-observe-request"),
			want: 0,
		},
		{
			name: "conditional consent share of a no-match request",
			with: actionID(roles, "fcaf-expect-no-matching-document"),
			want: 1,
		},
		{
			name: "multi-line Share tap of a presentation that must complete",
			with: actionID(roles, "fcaf-engagement-haip-vp"),
			want: 1,
		},
		{
			name: "consent share of an accepted DC API request",
			with: actionID(roles, "fcaf-dc-api-present"),
			want: 1,
		},
		{
			name: "DC API refusal never shares",
			with: actionID(roles, "fcaf-dc-api-expect-rejected"),
			want: 0,
		},
		{
			name: "credential refusal never presents",
			with: actionID(roles, "fcaf-expect-credential-rejected"),
			want: 0,
		},
		{
			name: "issuance never presents",
			with: actionID(roles, "getcredential-generic-credential-without-authentication"),
			want: 0,
		},
		{
			name: "injected issuance never presents",
			with: map[string]any{"action_id": roles.issuanceActionID},
			want: 0,
		},
		{
			name:   "an action outside the contract is refused",
			with:   actionID(roles, "not-a-role"),
			errMsg: "is not a role of fcaf-roles.yaml",
		},
		{
			name:   "inline action code is refused",
			with:   map[string]any{"action_code": "appId: x\n---\n- launchApp\n"},
			errMsg: "inline action_code is not supported",
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			consumed, err := credentialInstancesConsumed(
				map[string]any{"use": mobileAutomationTask, "with": testCase.with},
				roles,
			)
			if testCase.errMsg != "" {
				require.ErrorContains(t, err, testCase.errMsg)
				return
			}
			require.NoError(t, err)
			require.Equal(t, testCase.want, consumed)
		})
	}
}

// actionID is the `with` of a step running a reference wallet action.
func actionID(roles walletRoles, role string) map[string]any {
	return map[string]any{"action_id": roles.prefix + role}
}

// testWalletRoles loads the repository's FCAF role contract.
func testWalletRoles(t *testing.T) walletRoles {
	t.Helper()
	roles, err := loadWalletRoles(testFCAFRoot)
	require.NoError(t, err)
	return roles
}

// TestMultipleTruePresentationSpendsEveryHeldInstance pins that a Share of a
// multiple: true query spends every instance of its format: the wallet returns
// all of them, so a later presentation in the same scenario holds none unless
// one is issued for it. Counting such a Share as one instance once let an
// inventory query empty the wallet before the query it was meant to prepare.
func TestMultipleTruePresentationSpendsEveryHeldInstance(t *testing.T) {
	roles := testWalletRoles(t)
	session := func(multiple bool) map[string]any {
		credential := map[string]any{"id": "pid", "format": "dc+sd-jwt"}
		if multiple {
			credential["multiple"] = true
		}
		return map[string]any{"with": map[string]any{"body": map[string]any{
			"presentation_request": map[string]any{
				"dcql_query": map[string]any{"credentials": []any{credential}},
			},
		}}}
	}
	present := map[string]any{"id": "present", "use": mobileAutomationTask}

	for _, testCase := range []struct {
		name          string
		multiple      bool
		wantRemaining int
	}{
		{name: "single presentation spends one of three", multiple: false, wantRemaining: 2},
		{name: "multiple: true spends all three", multiple: true, wantRemaining: 0},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			available := map[credentialFormat]int{formatSDJWT: 3}
			sessions, _, issuances, err := pidIssuancesBefore(
				present,
				session(testCase.multiple),
				1,
				available,
				nil,
				roles,
			)
			require.NoError(t, err)
			require.Empty(t, sessions)
			require.Empty(t, issuances)
			require.Equal(t, testCase.wantRemaining, available[formatSDJWT])

			_, _, next, err := pidIssuancesBefore(present, session(false), 1, available, nil, roles)
			require.NoError(t, err)
			if testCase.wantRemaining == 0 {
				require.NotEmpty(t, next, "a later Share must get a freshly issued PID")
			} else {
				require.Empty(t, next)
			}
		})
	}
}

// TestRefusedOfferAnswersItsOwnProbe pins that a credential offer the Wallet
// must refuse counts as the credential its probe targets: a probe that shares
// when the Wallet kept that credential gets no injected PID, which could never
// match the probe's pinned value. Without the offer the same probe gets one.
func TestRefusedOfferAnswersItsOwnProbe(t *testing.T) {
	roles := testWalletRoles(t)
	offer := map[string]any{
		"id":  "offer-malformed-credential",
		"use": mobileAutomationTask,
		"with": map[string]any{
			"action_id": roles.prefix + "fcaf-expect-credential-rejected",
		},
	}
	offerSession := map[string]any{"with": map[string]any{
		"body": walletroles.PIDIssuance("sd-jwt").Body,
	}}
	probeSession := map[string]any{"with": map[string]any{"body": map[string]any{
		"presentation_request": map[string]any{"dcql_query": map[string]any{
			"credentials": []any{map[string]any{"id": "pid", "format": "dc+sd-jwt"}},
		}},
	}}}
	probe := map[string]any{"id": "probe-malformed-credential", "use": mobileAutomationTask}

	available := map[credentialFormat]int{}
	sessions, _, _, err := pidIssuancesBefore(offer, offerSession, 0, available, nil, roles)
	require.NoError(t, err)
	require.Empty(t, sessions, "the refused offer needs no injected PID")
	sessions, _, _, err = pidIssuancesBefore(probe, probeSession, 1, available, nil, roles)
	require.NoError(t, err)
	require.Empty(t, sessions, "the refused offer is the credential the probe targets")

	sessions, fetches, _, err := pidIssuancesBefore(
		probe,
		probeSession,
		1,
		map[credentialFormat]int{},
		nil,
		roles,
	)
	require.NoError(t, err)
	require.Len(t, sessions, 1, "a probe with no earlier offer gets an injected PID")
	require.Len(t, fetches, 1, "the injected issuer session is read back")
}

// TestPresentationsSpendTheirOwnCredentialType pins that a Share of a
// non-PID SD-JWT VC the scenario issued spends that type, never a PID, and
// that running out of it stops generation instead of injecting a PID no query
// for that type can match. A type the scenario never issued is a near-miss
// request, answered by the PID the wallet holds.
func TestPresentationsSpendTheirOwnCredentialType(t *testing.T) {
	roles := testWalletRoles(t)
	const degree = "urn:credimi:degree:1"
	issuanceActionID := roles.prefix +
		"getcredential-generic-credential-without-authentication"
	issueDegree := map[string]any{
		"id":   "obtain-degree",
		"use":  mobileAutomationTask,
		"with": map[string]any{"action_id": issuanceActionID},
	}
	degreeOffer := map[string]any{"with": map[string]any{"body": map[string]any{
		"credential_configuration_id": degree + ".sd-jwt.key-attestation-required",
	}}}
	request := func(vct string) map[string]any {
		return map[string]any{"with": map[string]any{"body": map[string]any{
			"presentation_request": map[string]any{"dcql_query": map[string]any{
				"credentials": []any{map[string]any{
					"id":     "credential",
					"format": "dc+sd-jwt",
					"meta":   map[string]any{"vct_values": []any{vct}},
				}},
			}},
		}}}
	}
	present := map[string]any{"id": "present", "use": mobileAutomationTask}

	available := map[credentialFormat]int{}
	sessions, fetches, _, err := pidIssuancesBefore(
		issueDegree,
		degreeOffer,
		0,
		available,
		nil,
		roles,
	)
	require.NoError(t, err)
	require.Len(t, fetches, len(sessions), "every issuer session is read back")

	sessions, _, _, err = pidIssuancesBefore(present, request(degree), 1, available, nil, roles)
	require.NoError(t, err)
	require.Empty(t, sessions, "the issued degree answers the first degree presentation")

	sessions, _, _, err = pidIssuancesBefore(present, request(degree), 1, available, nil, roles)
	require.Empty(t, sessions)
	require.ErrorContains(t, err, degree, "a spent degree must not be replaced by a PID")

	sessions, _, _, err = pidIssuancesBefore(
		present,
		request("urn:credimi:unissued:1"),
		1,
		available,
		nil,
		roles,
	)
	require.NoError(t, err)
	require.Len(t, sessions, 1, "a type the scenario never issued falls back to a PID")
}
