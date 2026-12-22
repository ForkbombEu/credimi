// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package validators

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os/exec"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

func textScreenshot(t *testing.T, lines ...string) []byte {
	t.Helper()
	parsed, err := opentype.Parse(goregular.TTF)
	require.NoError(t, err)
	face, err := opentype.NewFace(parsed, &opentype.FaceOptions{Size: 40, DPI: 72})
	require.NoError(t, err)
	canvas := image.NewRGBA(image.Rect(0, 0, 900, 100+60*len(lines)))
	draw.Draw(canvas, canvas.Bounds(), image.White, image.Point{}, draw.Src)
	for i, line := range lines {
		drawer := font.Drawer{Dst: canvas, Src: image.Black, Face: face, Dot: fixed.P(40, 80+60*i)}
		drawer.DrawString(line)
	}
	var out bytes.Buffer
	require.NoError(t, png.Encode(&out, canvas))
	return out.Bytes()
}

func TestEvidenceScreenshotShowsColors(t *testing.T) {
	patch := func(side int) []byte {
		canvas := image.NewRGBA(image.Rect(0, 0, 100, 100))
		draw.Draw(canvas, canvas.Bounds(), image.White, image.Point{}, draw.Src)
		draw.Draw(
			canvas,
			image.Rect(0, 0, side, side),
			image.NewUniform(
				color.RGBA{R: 0xaa, G: 0x22, B: 0x22, A: 0xff},
			),
			image.Point{},
			draw.Src,
		)
		var out bytes.Buffer
		require.NoError(t, png.Encode(&out, canvas))
		return out.Bytes()
	}
	screens := map[string][]byte{
		"offer_aaaaaaaaaa.png":            patch(20),
		"credential_added_bbbbbbbbbb.png": patch(5),
	}
	urls := []any{"/offer_aaaaaaaaaa.png", "/credential_added_bbbbbbbbbb.png"}
	for _, tc := range []struct {
		name   string
		params map[string]any
		want   Status
	}{
		{"too few pixels", map[string]any{"name": "credential-added", "color": "#aa2222"}, StatusFail},
		{"shown", map[string]any{"name": "offer", "color": "#a82424"}, StatusPass},
		{"another colour", map[string]any{"name": "offer", "color": "#2222aa"}, StatusFail},
		{"forbidden on another screen", map[string]any{"no_color": "#aa2222"}, StatusFail},
		{"forbidden absent", map[string]any{"no_color": "#225522"}, StatusPass},
		{"not a colour", map[string]any{"no_color": "red"}, StatusError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := EvidenceScreenshotShowsValidator{}.Validate(context.Background(), Input{
				Value:  urls,
				Params: tc.params,
				ReadScreenshot: func(_ context.Context, url string) ([]byte, error) {
					return screens[url[1:]], nil
				},
			})
			require.Equal(t, tc.want, result.Status, result.Message)
		})
	}
}

func TestEvidenceScreenshotShows(t *testing.T) {
	if _, err := exec.LookPath("tesseract"); err != nil {
		t.Skip("tesseract is not installed")
	}
	screens := map[string][]byte{
		"offer_aaaaaaaaaa.png":            textScreenshot(t, "Issuance request"),
		"credential_added_bbbbbbbbbb.png": textScreenshot(t, "FCAF name for", "en-US"),
	}
	urls := []any{"/f/offer_aaaaaaaaaa.png", "/f/credential_added_bbbbbbbbbb.png"}
	for _, tc := range []struct {
		name   string
		params map[string]any
		want   Status
	}{
		{"shown across a line break", map[string]any{"name": "credential-added", "text": []any{"FCAF name for en-US"}}, StatusPass},
		{"another text", map[string]any{"name": "credential-added", "text": []any{"FCAF name for de-DE"}}, StatusFail},
		{"shown on another screen only", map[string]any{"name": "credential-added", "text": []any{"Issuance request"}}, StatusFail},
		{"screen never taken", map[string]any{"name": "details", "text": []any{"FCAF"}}, StatusFail},
		{"forbidden text on any screen", map[string]any{"no_text": []any{"issuance"}}, StatusFail},
		{"forbidden text absent", map[string]any{"no_text": []any{"claim_x1"}}, StatusPass},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := EvidenceScreenshotShowsValidator{}.Validate(context.Background(), Input{
				Value:  urls,
				Params: tc.params,
				ReadScreenshot: func(_ context.Context, url string) ([]byte, error) {
					return screens[url[len("/f/"):]], nil
				},
			})
			require.Equal(t, tc.want, result.Status, result.Message)
		})
	}
}
