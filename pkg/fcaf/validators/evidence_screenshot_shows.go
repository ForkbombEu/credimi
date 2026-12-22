// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package validators

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"

	"github.com/pocketbase/pocketbase/tools/inflector"
)

// EvidenceScreenshotShowsValidator judges what a Wallet drew, by reading the
// text of its stored screenshots with tesseract.
type EvidenceScreenshotShowsValidator struct{}

// ID returns the validator identifier.
func (EvidenceScreenshotShowsValidator) ID() string {
	return "evidence.screenshot_shows"
}

type evidenceScreenshotShowsParams struct {
	// Name is the screenshot that must show Text.
	Name string   `json:"name"`
	Text []string `json:"text"`
	// NoText must appear on none of the stored screenshots, so that a Wallet
	// that never reached the screen Name shows nothing forbidden either.
	NoText []string `json:"no_text"`
}

// Validate requires the screenshot Name to show every Text and no stored
// screenshot to show a NoText.
func (EvidenceScreenshotShowsValidator) Validate(ctx context.Context, input Input) Result {
	params, err := DecodeParams[evidenceScreenshotShowsParams](input.Params)
	if err != nil {
		return Result{Status: StatusError, Message: err.Error()}
	}
	if len(params.Text) == 0 && len(params.NoText) == 0 {
		return Result{Status: StatusError, Message: "text or no_text param is required"}
	}
	if len(params.Text) > 0 && params.Name == "" {
		return Result{Status: StatusError, Message: "name param is required with text"}
	}
	names, result := screenshotFileNames(input.Value)
	if result != nil {
		return *result
	}
	if input.ReadScreenshot == nil {
		return Result{Status: StatusError, Message: "no screenshot reader is configured"}
	}
	urls := screenshotURLs(input.Value)

	wanted := inflector.Snakecase(params.Name)
	named := false
	for i, name := range names {
		isNamed := len(params.Text) > 0 && strings.Contains(name, wanted)
		if !isNamed && len(params.NoText) == 0 {
			continue
		}
		image, err := input.ReadScreenshot(ctx, urls[i])
		if err != nil {
			return Result{Status: StatusError, Message: fmt.Sprintf("read %s: %v", name, err)}
		}
		text, err := screenshotText(ctx, image)
		if err != nil {
			return Result{Status: StatusError, Message: fmt.Sprintf("read %s: %v", name, err)}
		}
		for _, forbidden := range params.NoText {
			if strings.Contains(text, normalizeScreenText(forbidden)) {
				return Result{
					Status:  StatusFail,
					Message: fmt.Sprintf("the screenshot %s shows %q", name, forbidden),
				}
			}
		}
		if !isNamed {
			continue
		}
		named = true
		for _, expected := range params.Text {
			if !strings.Contains(text, normalizeScreenText(expected)) {
				return Result{
					Status:  StatusFail,
					Message: fmt.Sprintf("the screenshot %s does not show %q", name, expected),
				}
			}
		}
	}
	if len(params.Text) > 0 && !named {
		return Result{
			Status:  StatusFail,
			Message: fmt.Sprintf("no screenshot named %q was stored", params.Name),
		}
	}
	return Result{Status: StatusPass, Message: "the screenshots show what the test expects"}
}

// screenshotURLs returns the evidence screenshotFileNames already accepted.
func screenshotURLs(value any) []string {
	switch typed := value.(type) {
	case []string:
		return typed
	case string:
		return []string{typed}
	}
	items, _ := value.([]any)
	urls := make([]string, len(items))
	for i, item := range items {
		urls[i], _ = item.(string)
	}
	return urls
}

// screenshotText returns the normalized text tesseract reads on the image.
func screenshotText(ctx context.Context, image []byte) (string, error) {
	command := exec.CommandContext(ctx, "tesseract", "stdin", "stdout")
	command.Stdin = bytes.NewReader(image)
	var stderr bytes.Buffer
	command.Stderr = &stderr
	out, err := command.Output()
	if err != nil {
		return "", fmt.Errorf("tesseract: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return normalizeScreenText(string(out)), nil
}

// normalizeScreenText ignores case and line wrapping.
func normalizeScreenText(text string) string {
	return strings.ToLower(strings.Join(strings.Fields(text), " "))
}
