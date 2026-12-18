// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package validators

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"sort"
	"strings"

	"github.com/forkbombeu/credimi/pkg/fcaf/evidence"
)

// SDJWTPresentationShapeValidator checks how one SD-JWT VC presentation is
// built: which claims arrive through Disclosures, what they hold, whether the
// issuer payload is selectively disclosable at all and whether a Key Binding
// JWT follows. The compact framing is sdjwt.compact_serialization's.
// Every param is optional; a definition states only the facts its source names.
//
// Params:
//   - disclosed_claims: the exact set of top-level claims revealed through
//     Disclosures (a claim of the reconstructed payload the issuer-signed JWT
//     does not carry), so "no other Disclosure" is stated as a list;
//   - claim_values: claims that must equal the given values in the presentation;
//   - clear_claims: claims the issuer-signed payload carries itself, not behind
//     a Disclosure, so "not selectively disclosable" is read off the presentation;
//   - selectively_disclosable: false requires no `_sd`, no array-element
//     digest ("...") in the issuer payload and no Disclosure;
//   - key_binding: "present" or "absent".
type SDJWTPresentationShapeValidator struct{}

func (SDJWTPresentationShapeValidator) ID() string { return "sdjwt.presentation_shape" }

func (SDJWTPresentationShapeValidator) Validate(_ context.Context, input Input) Result {
	params, err := DecodeParams[struct {
		DisclosedClaims        *[]string      `json:"disclosed_claims"`
		ClaimValues            map[string]any `json:"claim_values"`
		ClearClaims            []string       `json:"clear_claims"`
		SelectivelyDisclosable *bool          `json:"selectively_disclosable"`
		KeyBinding             string         `json:"key_binding"`
	}](input.Params)
	if err != nil {
		return Result{Status: StatusError, Message: err.Error()}
	}
	if params.KeyBinding != "" && params.KeyBinding != "present" && params.KeyBinding != "absent" {
		return Result{Status: StatusError, Message: "key_binding must be present or absent"}
	}
	if params.DisclosedClaims == nil && params.ClaimValues == nil && params.ClearClaims == nil &&
		params.SelectivelyDisclosable == nil && params.KeyBinding == "" {
		return Result{
			Status:  StatusError,
			Message: "a definition states at least one fact to check",
		}
	}
	presentation, err := sdjwtPresentation(input.Value)
	if err != nil {
		return sdjwtEvidenceFailure(err, "SD-JWT presentation evidence is missing")
	}
	if params.DisclosedClaims != nil {
		got := disclosedClaimNames(presentation)
		want := slices.Clone(*params.DisclosedClaims)
		sort.Strings(want)
		if !slices.Equal(got, want) || presentation.DisclosureCount != len(want) {
			return Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					"the presentation discloses %s, expected exactly %s",
					quoteList(got),
					quoteList(want),
				),
			}
		}
	}
	for _, name := range sortedKeys(params.ClaimValues) {
		// Claim() splits on dots; a URI claim name is one top-level key.
		got, found := presentation.Claims[name]
		if !found {
			return Result{
				Status:  StatusFail,
				Message: fmt.Sprintf("claim %q is not presented", name),
			}
		}
		if !jsonEqual(got, params.ClaimValues[name]) {
			return Result{
				Status:  StatusFail,
				Message: fmt.Sprintf("claim %q is not presented as issued", name),
				Details: map[string]any{"presented": got, "expected": params.ClaimValues[name]},
			}
		}
	}
	for _, name := range params.ClearClaims {
		if _, signed := presentation.IssuerPayload[name]; !signed {
			return Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					"claim %q is not in the issuer-signed payload: it is selectively disclosable or missing",
					name,
				),
			}
		}
	}
	if params.SelectivelyDisclosable != nil && !*params.SelectivelyDisclosable {
		if presentation.DisclosureCount != 0 {
			return Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					"the presentation carries %d Disclosure(s), expected none",
					presentation.DisclosureCount,
				),
			}
		}
		if member := sdMember(presentation.IssuerPayload); member != "" {
			return Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					"the issuer-signed payload contains %q, expected no digests",
					member,
				),
			}
		}
	}
	switch params.KeyBinding {
	case "present":
		if presentation.KeyBindingJWT == "" {
			return Result{
				Status:  StatusFail,
				Message: "the presentation carries no Key Binding JWT",
			}
		}
	case "absent":
		if presentation.KeyBindingJWT != "" {
			return Result{Status: StatusFail, Message: "the presentation carries a Key Binding JWT"}
		}
	}
	return Result{Status: StatusPass, Message: "the presentation has the expected shape"}
}

// disclosedClaimNames lists, sorted, the top-level claims of the presentation
// that the issuer-signed payload does not carry itself.
func disclosedClaimNames(presentation *evidence.SDJWTPresentation) []string {
	names := make([]string, 0, len(presentation.Claims))
	for name := range presentation.Claims {
		if _, signed := presentation.IssuerPayload[name]; !signed {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}

// sdMember returns the first `_sd` or `...` member found anywhere in an issuer
// payload, or "".
func sdMember(value any) string {
	switch typed := value.(type) {
	case map[string]any:
		for _, name := range []string{"_sd", "..."} {
			if _, found := typed[name]; found {
				return name
			}
		}
		for _, name := range sortedKeys(typed) {
			if member := sdMember(typed[name]); member != "" {
				return member
			}
		}
	case []any:
		for _, item := range typed {
			if member := sdMember(item); member != "" {
				return member
			}
		}
	}
	return ""
}

func quoteList(names []string) string {
	if len(names) == 0 {
		return "no claim"
	}
	return `"` + strings.Join(names, `", "`) + `"`
}

// jsonEqual compares two decoded JSON values by their canonical encoding, so a
// claim read from a token equals the same value written in a definition.
func jsonEqual(a, b any) bool {
	encode := func(value any) any {
		raw, err := json.Marshal(value)
		if err != nil {
			return nil
		}
		var decoded any
		_ = json.Unmarshal(raw, &decoded)
		return decoded
	}
	return reflect.DeepEqual(encode(a), encode(b))
}
