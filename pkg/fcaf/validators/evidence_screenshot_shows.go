// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package validators

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg" // screenshot formats
	_ "image/png"
	"os/exec"
	"strconv"
	"strings"

	"github.com/pocketbase/pocketbase/tools/inflector"
)

// EvidenceScreenshotShowsValidator judges what a Wallet drew, by reading the
// text of its stored screenshots with tesseract and looking for the flat colours
// a test's fixture draws with.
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
	// Color (#rrggbb) must cover part of the screenshot Name; NoColor no stored
	// screenshot.
	Color   string `json:"color"`
	NoColor string `json:"no_color"`
}

// A colour is on screen when this many pixels, about a 14x14 patch, are within
// colorTolerance of it on every channel. Fixture colours are flat, so the
// tolerance only absorbs colour-space rounding.
const (
	colorMinPixels = 200
	colorTolerance = 8
)

// Validate requires the screenshot Name to show every Text and Color, and no
// stored screenshot to show a NoText or NoColor.
func (EvidenceScreenshotShowsValidator) Validate(ctx context.Context, input Input) Result {
	params, err := DecodeParams[evidenceScreenshotShowsParams](input.Params)
	if err != nil {
		return Result{Status: StatusError, Message: err.Error()}
	}
	positive := len(params.Text) > 0 || params.Color != ""
	negative := len(params.NoText) > 0 || params.NoColor != ""
	if !positive && !negative {
		return Result{Status: StatusError, Message: "text, color, no_text or no_color is required"}
	}
	if positive && params.Name == "" {
		return Result{Status: StatusError, Message: "name param is required with text or color"}
	}
	colors := map[string]color.RGBA{}
	for _, value := range []string{params.Color, params.NoColor} {
		if value == "" {
			continue
		}
		parsed, err := strconv.ParseUint(strings.TrimPrefix(value, "#"), 16, 32)
		if err != nil || len(value) != 7 || value[0] != '#' {
			return Result{Status: StatusError, Message: fmt.Sprintf("invalid colour %q", value)}
		}
		colors[value] = color.RGBA{
			R: uint8(parsed >> 16), G: uint8(parsed >> 8), B: uint8(parsed), A: 0xff,
		}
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
		isNamed := positive && strings.Contains(name, wanted)
		if !isNamed && !negative {
			continue
		}
		named = named || isNamed
		data, err := input.ReadScreenshot(ctx, urls[i])
		if err != nil {
			return Result{Status: StatusError, Message: fmt.Sprintf("read %s: %v", name, err)}
		}
		screen, err := readScreen(ctx, params, data)
		if err != nil {
			return Result{Status: StatusError, Message: fmt.Sprintf("read %s: %v", name, err)}
		}
		if broken := screen.breaks(params, colors, isNamed); broken != "" {
			return Result{
				Status:  StatusFail,
				Message: fmt.Sprintf("the screenshot %s %s", name, broken),
			}
		}
	}
	if positive && !named {
		return Result{
			Status:  StatusFail,
			Message: fmt.Sprintf("no screenshot named %q was stored", params.Name),
		}
	}
	return Result{Status: StatusPass, Message: "the screenshots show what the test expects"}
}

// screenContent is what one screenshot shows, read only as far as the test asks.
type screenContent struct {
	text  string
	image image.Image
}

func readScreen(
	ctx context.Context,
	params evidenceScreenshotShowsParams,
	data []byte,
) (screenContent, error) {
	var screen screenContent
	var err error
	if len(params.Text) > 0 || len(params.NoText) > 0 {
		if screen.text, err = screenshotText(ctx, data); err != nil {
			return screen, err
		}
	}
	if params.Color != "" || params.NoColor != "" {
		screen.image, _, err = image.Decode(bytes.NewReader(data))
	}
	return screen, err
}

// breaks says how the screenshot contradicts the test; empty when it does not.
// isNamed marks the screenshot that must show Text and Color.
func (s screenContent) breaks(
	params evidenceScreenshotShowsParams,
	colors map[string]color.RGBA,
	isNamed bool,
) string {
	if params.NoColor != "" && showsColor(s.image, colors[params.NoColor]) {
		return "shows the colour " + params.NoColor
	}
	for _, forbidden := range params.NoText {
		if strings.Contains(s.text, normalizeScreenText(forbidden)) {
			return fmt.Sprintf("shows %q", forbidden)
		}
	}
	if !isNamed {
		return ""
	}
	if params.Color != "" && !showsColor(s.image, colors[params.Color]) {
		return "does not show the colour " + params.Color
	}
	for _, expected := range params.Text {
		if !strings.Contains(s.text, normalizeScreenText(expected)) {
			return fmt.Sprintf("does not show %q", expected)
		}
	}
	return ""
}

func showsColor(screen image.Image, want color.RGBA) bool {
	near := func(channel uint32, target uint8) bool {
		diff := int(channel>>8) - int(target)
		return diff >= -colorTolerance && diff <= colorTolerance
	}
	found := 0
	bounds := screen.Bounds()
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			r, g, b, _ := screen.At(x, y).RGBA()
			if near(r, want.R) && near(g, want.G) && near(b, want.B) {
				if found++; found >= colorMinPixels {
					return true
				}
			}
		}
	}
	return false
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
