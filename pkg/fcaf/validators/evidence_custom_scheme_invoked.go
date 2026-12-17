// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package validators

import (
	"context"
	"fmt"
	"strings"
)

// EvidenceCustomSchemeInvokedValidator proves that opening a link under a
// custom URL scheme invoked the Wallet. Like evidence.screenshot_named it
// passes on the screenshot the flow takes only while the Wallet shows the
// request opened from the link. When that screenshot is missing because
// Android reported that no app handles the scheme, the Wallet cannot be invoked
// through it, which is a failure of the Wallet rather than a missing piece of
// evidence. Every other outcome is the screenshot_named verdict, so a step
// that stored nothing for another reason still reports blocked.
//
// The evidence is an object pairing the mobile step's screenshots with the
// openLink its Maestro flow report says no app on the device handles:
//
//	wallet_screenshots: the step's flow_output.maestro_screenshot_urls
//	unhandled_link:     the step's flow_output.flow_report.unhandled_link
//	                    ({command, parameters, scheme}), absent when none
type EvidenceCustomSchemeInvokedValidator struct{}

// ID returns the validator identifier.
func (EvidenceCustomSchemeInvokedValidator) ID() string {
	return "evidence.custom_scheme_invoked"
}

type evidenceCustomSchemeInvokedParams struct {
	Name   string `json:"name"`
	Scheme string `json:"scheme"`
}

// Validate requires the named screenshot, and fails instead of blocking when
// Android could not resolve the intent of a link under params.scheme.
func (EvidenceCustomSchemeInvokedValidator) Validate(ctx context.Context, input Input) Result {
	params, err := DecodeParams[evidenceCustomSchemeInvokedParams](input.Params)
	if err != nil {
		return Result{Status: StatusError, Message: err.Error()}
	}
	scheme := strings.TrimSuffix(strings.TrimSpace(params.Scheme), "//")
	if scheme == "" || !strings.HasSuffix(scheme, ":") {
		return Result{
			Status:  StatusError,
			Message: "scheme param is required, as `<scheme>:` or `<scheme>://`",
		}
	}
	evidence, ok := normalizeJSONObject(input.Value)
	if !ok {
		return Result{
			Status:  StatusFail,
			Message: fmt.Sprintf("evidence value is %T, expected an object", input.Value),
		}
	}

	shown := EvidenceScreenshotNamedValidator{}.Validate(ctx, Input{
		Value:  evidence["wallet_screenshots"],
		Params: map[string]any{"name": params.Name},
	})
	if shown.Status == StatusPass || shown.Status == StatusError {
		return shown
	}
	if unhandled, ok := normalizeJSONObject(evidence["unhandled_link"]); ok {
		linkScheme, _ := unhandled["scheme"].(string)
		command, _ := unhandled["command"].(string)
		if strings.EqualFold(strings.TrimSuffix(scheme, ":"), linkScheme) {
			return Result{
				Status: StatusFail,
				Message: fmt.Sprintf(
					"the wallet registers no handler for %s//: Android could not resolve the intent of %s",
					scheme,
					command,
				),
			}
		}
	}
	return shown
}
