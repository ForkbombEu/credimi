// SPDX-FileCopyrightText: 2025 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package workflowengine

import (
	"regexp"
	"sort"
	"strings"
)

// Keep short values such as "1" or "yes" from garbling unrelated text.
const minRedactedParameterLength = 4

// sensitiveLinkSchemes are the wallet deep links whose query carries the
// request or credential offer.
var sensitiveLinkSchemes = map[string]bool{
	"openid4vp":               true,
	"openid-credential-offer": true,
	"haip-vp":                 true,
	"haip":                    true,
	"eu-eaap":                 true,
}

var runStepLinkPattern = regexp.MustCompile(`[A-Za-z][A-Za-z0-9+.-]*://[^\s"'<>]*`)

// sensitiveQueryParameters are the query parameters, in lower case, that
// carry a wallet request or credential offer in any link.
var sensitiveQueryParameters = []string{
	"request",
	"request_uri",
	"credential_offer",
	"credential_offer_uri",
}

// RunStepRedactor returns a function that strips the query and fragment of
// wallet deep links and of links carrying a request or credential offer
// (also URL-encoded), then replaces the values of the step's Maestro
// `-e NAME=VALUE` arguments with ${NAME} (longest first, values of at least
// minRedactedParameterLength characters). Links are stripped first so that a
// value inside a link's scheme or query cannot hide the link.
func RunStepRedactor(args any) func(string) string {
	return runStepRedactorFor(runStepParameters(nil, args))
}

type runStepParameter struct{ name, value string }

// runStepParameters appends the redactable `-e NAME=VALUE` arguments of args
// to parameters.
func runStepParameters(parameters []runStepParameter, args any) []runStepParameter {
	var list []string
	switch typed := args.(type) {
	case []string:
		list = typed
	case []any:
		for _, arg := range typed {
			text, _ := arg.(string)
			list = append(list, text)
		}
	}
	for i := 0; i+1 < len(list); i++ {
		if list[i] != "-e" {
			continue
		}
		i++
		name, value, ok := strings.Cut(list[i], "=")
		if ok && name != "" && len(value) >= minRedactedParameterLength {
			parameters = append(parameters, runStepParameter{name, value})
		}
	}
	return parameters
}

func runStepRedactorFor(parameters []runStepParameter) func(string) string {
	sort.SliceStable(parameters, func(i, j int) bool {
		return len(parameters[i].value) > len(parameters[j].value)
	})
	return func(text string) string {
		text = runStepLinkPattern.ReplaceAllStringFunc(text, stripSensitiveLink)
		for _, p := range parameters {
			text = strings.ReplaceAll(text, p.value, "${"+p.name+"}")
		}
		return text
	}
}

// RedactFailureReason redacts a run's failure reason like its failed steps,
// with the `-e` arguments of the failure and of every step failure in it.
func RedactFailureReason(reason string, failure WorkflowError) string {
	return runStepRedactorFor(failureParameters(nil, failure))(reason)
}

func failureParameters(
	parameters []runStepParameter,
	failure WorkflowError,
) []runStepParameter {
	parameters = runStepParameters(parameters, failure.Details["args"])
	for _, child := range FailureErrors(failure) {
		parameters = failureParameters(parameters, child)
	}
	return parameters
}

// stripSensitiveLink replaces the query and fragment of a sensitive link with
// "?…", keeping trailing dots such as Maestro's "..." after a command.
func stripSensitiveLink(match string) string {
	link := strings.TrimRight(match, ".")
	scheme, _, _ := strings.Cut(link, "://")
	if !sensitiveLinkSchemes[strings.ToLower(scheme)] &&
		!carriesSensitiveQuery(strings.ToLower(link)) {
		return match
	}
	end := strings.IndexAny(link, "?#")
	for _, encoded := range []string{"%3F", "%3f"} {
		if at := strings.Index(link, encoded); at >= 0 && (end < 0 || at < end) {
			end = at
		}
	}
	if end < 0 {
		return match
	}
	return link[:end] + "?…" + match[len(link):]
}

// carriesSensitiveQuery reports whether a lower-cased link has one of the
// sensitiveQueryParameters, plain or URL-encoded.
func carriesSensitiveQuery(link string) bool {
	for _, name := range sensitiveQueryParameters {
		for _, separator := range []string{"?", "&", "#", "%3f", "%26", "%23"} {
			for _, equals := range []string{"=", "%3d"} {
				if strings.Contains(link, separator+name+equals) {
					return true
				}
			}
		}
	}
	return false
}
