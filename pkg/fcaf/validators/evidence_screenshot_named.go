// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package validators

import (
	"context"
	"fmt"
	"strings"

	"github.com/pocketbase/pocketbase/tools/inflector"
)

// screenshotStemLimit mirrors the cap Credimi's screenshot storage applies to a
// file name. A stored name is
// `Snakecase(<pipeline step id>-<Maestro screenshot name>)_<random>.<ext>`, and
// PocketBase keeps only the first 100 characters of the snake-cased stem before
// appending the random part (tools/filesystem/file.go). A screenshot name that
// does not fit in the room its step id leaves behind is cut off in the stored
// name and cannot be proven by name, so a name this validator is asked for must
// satisfy `len(Snakecase(stepID)) + 1 + len(Snakecase(name)) <= 100`. When a
// stored stem reaches the cap and does not carry the wanted name, the name may
// have been truncated away, so the validator reports blocked rather than fail.
const screenshotStemLimit = 100

// ScreenshotEvidenceMissingMessage is the verdict for screenshot evidence that
// holds nothing. A flow output that was never captured decodes as nil and a
// step that ran no screenshot command stores an empty list; neither is evidence
// that the Wallet failed, so both report blocked. The engine applies the same
// message when it finds the gap before the validator runs.
const ScreenshotEvidenceMissingMessage = "the mobile step stored no screenshots"

// EvidenceScreenshotNamedValidator proves that a flow stored a screenshot under
// a given name, which is how a source requirement that a particular screen was
// shown is evidenced: the flow takes that screenshot only while the screen is
// up, and the stored file name carries the name.
//
// The evidence is the mobile step's `maestro_screenshot_urls`, so the check is
// on the file names of those URLs. The name is normalised with the same
// Snakecase PocketBase applies when it stores the file, so `no-match-notice`
// matches `..._no_match_notice_<random>.png`.
type EvidenceScreenshotNamedValidator struct{}

// ID returns the validator identifier.
func (EvidenceScreenshotNamedValidator) ID() string {
	return "evidence.screenshot_named"
}

// DetailScreenshot is the detail of a failed or truncation-blocked
// evidence.screenshot_named result that names the screenshot it looked for.
const DetailScreenshot = "screenshot"

type evidenceScreenshotNamedParams struct {
	Name string `json:"name"`
	// ForReview marks a screenshot whose content decides the test and that no
	// validator reads: a stored one is inconclusive, never a pass.
	ForReview bool `json:"for_review"`
	// MayBeRefused marks a screen the source does not require: a missing one is
	// inconclusive, as the Wallet may have refused what leads to it.
	MayBeRefused bool `json:"may_be_refused"`
}

// Validate requires at least one stored screenshot whose file name carries the
// given name.
func (EvidenceScreenshotNamedValidator) Validate(_ context.Context, input Input) Result {
	params, err := DecodeParams[evidenceScreenshotNamedParams](input.Params)
	if err != nil {
		return Result{Status: StatusError, Message: err.Error()}
	}
	if strings.TrimSpace(params.Name) == "" {
		return Result{Status: StatusError, Message: "name param is required"}
	}

	names, result := screenshotFileNames(input.Value)
	if result != nil {
		return *result
	}

	wanted := inflector.Snakecase(params.Name)
	truncated := false
	for _, name := range names {
		if strings.Contains(name, wanted) {
			if params.ForReview {
				return Result{
					Status: StatusInconclusive,
					Message: fmt.Sprintf(
						"the screenshot %q was stored (%s) and awaits visual review: "+
							"nothing judged what it shows",
						params.Name,
						name,
					),
				}
			}
			return Result{
				Status: StatusPass,
				Message: fmt.Sprintf(
					"a screenshot named %q was stored (%s)",
					params.Name,
					name,
				),
			}
		}
		if stem, ok := screenshotStoredStem(name); ok && len(stem) >= screenshotStemLimit {
			truncated = true
		}
	}

	// A stored name whose stem is exactly the cap may have lost the name to
	// truncation, so the screen cannot be disproven by name. That is a storage
	// limitation, not a Wallet breach, and reports blocked.
	if truncated {
		return Result{
			Status: StatusBlocked,
			Message: fmt.Sprintf(
				"cannot tell whether a screenshot named %q was stored: the stem of %s "+
					"is cut off at PocketBase's %d-character cap, which is where the "+
					"name would have been",
				params.Name,
				strings.Join(names, ", "),
				screenshotStemLimit,
			),
			Details: map[string]any{DetailScreenshot: params.Name},
		}
	}

	// No stored stem reached the cap, so the name was not truncated away: the
	// flow never took that screenshot.
	status := StatusFail
	if params.MayBeRefused {
		status = StatusInconclusive
	}
	return Result{
		Status: status,
		Message: fmt.Sprintf(
			"no screenshot named %q was stored; the %d screenshot(s) are %s",
			params.Name,
			len(names),
			strings.Join(names, ", "),
		),
		Details: map[string]any{DetailScreenshot: params.Name},
	}
}

// screenshotStoredStem returns the stem PocketBase kept of a stored screenshot
// file name. A stored name is `<stem>_<10 random characters><extension>`, so the
// extension and the random part are stripped; a stem of screenshotStemLimit
// characters is one that reached PocketBase's cap and may have been truncated.
func screenshotStoredStem(fileName string) (string, bool) {
	stem := fileName
	if index := strings.LastIndexByte(stem, '.'); index >= 0 {
		stem = stem[:index]
	}
	index := strings.LastIndexByte(stem, '_')
	if index < 0 {
		return "", false
	}
	return stem[:index], true
}

// screenshotFileNames returns the file names of the screenshot URLs in the
// evidence. A single URL is accepted as a one-screenshot list. Evidence that was
// never captured (nil) or that holds no screenshot reports blocked: the step
// stored nothing, which is a harness gap rather than a Wallet verdict. A
// non-URL value is still a failure to prove the screen.
func screenshotFileNames(value any) ([]string, *Result) {
	if value == nil {
		return nil, &Result{
			Status:  StatusBlocked,
			Message: ScreenshotEvidenceMissingMessage,
		}
	}
	var urls []string
	switch typed := value.(type) {
	case []any:
		urls = make([]string, 0, len(typed))
		for index, item := range typed {
			url, ok := item.(string)
			if !ok {
				return nil, &Result{
					Status: StatusFail,
					Message: fmt.Sprintf(
						"evidence[%d] is %T, expected a screenshot URL",
						index,
						item,
					),
				}
			}
			urls = append(urls, url)
		}
	case []string:
		urls = typed
	case string:
		urls = []string{typed}
	default:
		return nil, &Result{
			Status: StatusFail,
			Message: fmt.Sprintf(
				"evidence value is %T, expected a list of screenshot URLs",
				value,
			),
		}
	}
	if len(urls) == 0 {
		return nil, &Result{
			Status:  StatusBlocked,
			Message: ScreenshotEvidenceMissingMessage,
		}
	}

	names := make([]string, 0, len(urls))
	for _, url := range urls {
		names = append(names, screenshotURLFileName(url))
	}
	return names, nil
}

// screenshotURLFileName returns the stored file name of a screenshot URL,
// ignoring a query string or fragment the way the workflow's own URL handling
// does.
func screenshotURLFileName(rawURL string) string {
	name := rawURL
	if index := strings.IndexAny(name, "?#"); index >= 0 {
		name = name[:index]
	}
	if index := strings.LastIndexByte(name, '/'); index >= 0 {
		name = name[index+1:]
	}
	return name
}
