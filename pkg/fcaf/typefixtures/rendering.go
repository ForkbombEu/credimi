// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package typefixtures

import (
	"fmt"
	"slices"
)

// renderingIDs are the display cases: what the Wallet draws is judged by hand on the
// screenshot of the credential, so their documents are the whole fixture.
var renderingIDs = []string{
	"WS_AP_MS_Metadata_044a", "WS_AP_MS_Metadata_044b", "WS_AP_MS_Metadata_050",
	"WS_AP_MS_Metadata_051", "WS_AP_MS_Metadata_052", "WS_AP_MS_Metadata_053",
	"WS_AP_MS_Metadata_054", "WS_AP_MS_Metadata_058", "WS_AP_MS_Metadata_059",
	"WS_AP_MS_Metadata_061", "WS_AP_MS_Metadata_063", "WS_AP_MS_Metadata_065",
	"WS_AP_MS_Metadata_065a", "WS_AP_MS_Metadata_066", "WS_AP_MS_Metadata_067",
	"WS_AP_MS_Metadata_068", "WS_AP_MS_Metadata_069", "WS_AP_MS_Metadata_070",
	"WS_AP_MS_Metadata_076", "WS_AP_MS_Metadata_080", "WS_AP_MS_Metadata_087",
	"WS_AP_MS_Metadata_099",
}

func isRendering(id string) bool { return slices.Contains(renderingIDs, id) }

// renderEnv is the part of Request a display case edits.
type renderEnv struct {
	base      map[string]any
	documents map[string]any
	claims    []any
	child     func() map[string]any
	set       func(name string, value any, sd bool)
}

// svgDocument is a small SVG on a colour with one line of text per argument.
func svgDocument(fill string, lines ...string) map[string]any {
	text := `<svg xmlns="http://www.w3.org/2000/svg" width="480" height="200"><rect width="480" height="200" fill="` + fill + `"/>`
	for i, line := range lines {
		text += fmt.Sprintf(
			`<text x="12" y="%d" font-size="16" fill="#ffffff">%s</text>`,
			32+i*24,
			line,
		)
	}
	return map[string]any{"body": text + `</svg>`, "content_type": "image/svg+xml"}
}

// reference points at a hosted asset by URL and digest.
func reference(name string) map[string]any {
	return map[string]any{
		"uri":           "{{url:" + name + "}}",
		"uri#integrity": "{{integrity:" + name + "}}",
	}
}

// localeEntries makes one display entry per locale; apply fills it and hosts its assets.
func localeEntries(e renderEnv, apply func(locale, suffix, fill string, entry map[string]any)) {
	entries := make([]any, 0, 2)
	for _, l := range []struct{ locale, suffix, fill string }{
		{"en-US", "en", "#aa2222"}, {"de-DE", "de", "#2222aa"},
	} {
		entry := map[string]any{"locale": l.locale, "name": "FCAF " + l.locale}
		apply(l.locale, l.suffix, l.fill, entry)
		entries = append(entries, entry)
	}
	e.base["display"] = entries
}

// templates hosts one SVG per set of properties and lists them in the display's svg_templates.
func templates(e renderEnv, properties ...map[string]any) {
	list := make([]any, 0, len(properties))
	for i, props := range properties {
		name := fmt.Sprintf("tpl_%d", i)
		label := ""
		for _, key := range []string{"orientation", "color_scheme", "contrast"} {
			if value, ok := props[key]; ok {
				label += fmt.Sprintf(" %v", value)
			}
		}
		e.documents[name] = svgDocument("#225522", "FCAF template", label)
		item := reference(name)
		item["properties"] = props
		list = append(list, item)
	}
	e.base["display"].([]any)[0].(map[string]any)["rendering"] = map[string]any{
		"svg_templates": list,
	}
}

// claimMetadata sets the label (and description) of every claim, per locale.
func claimMetadata(e renderEnv, locales []string, description bool) {
	for _, raw := range e.claims {
		claim := raw.(map[string]any)
		name := claim["path"].([]any)[0].(string)
		display := make([]any, 0, len(locales))
		for _, locale := range locales {
			entry := map[string]any{"locale": locale, "label": "FCAF " + locale + " " + name}
			if description {
				entry["description"] = "FCAF " + locale + " description of " + name
			}
			display = append(display, entry)
		}
		claim["display"] = display
	}
}

// svgIDs gives the claims the identifiers an SVG template refers to. They contain a
// digit so that Capture's own {{name}} variable syntax does not match them.
func svgIDs(e renderEnv) {
	for i, raw := range e.claims[:3] {
		raw.(map[string]any)["svg_id"] = fmt.Sprintf("claim_%c1", 'a'+i)
	}
}

// renderingCase fills the display fixture of one case; false when id is not one.
func renderingCase(id string, e renderEnv) bool {
	switch id {
	case "WS_AP_MS_Metadata_044a", "WS_AP_MS_Metadata_044b":
		localeEntries(e, func(locale, suffix, fill string, entry map[string]any) {
			e.documents["tpl_"+suffix] = svgDocument(fill, "FCAF template", locale)
			entry["rendering"] = map[string]any{"svg_templates": []any{reference("tpl_" + suffix)}}
		})
	case "WS_AP_MS_Metadata_050":
		localeEntries(
			e,
			func(locale, _, _ string, entry map[string]any) { entry["name"] = "FCAF name for " + locale },
		)
	case "WS_AP_MS_Metadata_051", "WS_AP_MS_Metadata_052":
		kind := "logo"
		if id == "WS_AP_MS_Metadata_052" {
			kind = "background_image"
		}
		localeEntries(e, func(locale, suffix, fill string, entry map[string]any) {
			e.documents[kind+"_"+suffix] = svgDocument(fill, "FCAF "+kind, locale)
			ref := reference(kind + "_" + suffix)
			ref["alt_text"] = "FCAF " + kind + " " + locale
			entry["rendering"] = map[string]any{"simple": map[string]any{kind: ref}}
		})
	case "WS_AP_MS_Metadata_053":
		localeEntries(e, func(_, _, fill string, entry map[string]any) {
			entry["rendering"] = map[string]any{"simple": map[string]any{"background_color": fill}}
		})
	case "WS_AP_MS_Metadata_054":
		localeEntries(e, func(_, _, fill string, entry map[string]any) {
			entry["rendering"] = map[string]any{
				"simple": map[string]any{"background_color": "#ffffff", "text_color": fill},
			}
		})
	case "WS_AP_MS_Metadata_058":
		all := make([]map[string]any, 0, 8)
		for _, orientation := range []string{"landscape", "portrait"} {
			for _, scheme := range []string{"dark", "light"} {
				for _, contrast := range []string{"high", "normal"} {
					all = append(
						all,
						map[string]any{
							"orientation":  orientation,
							"color_scheme": scheme,
							"contrast":     contrast,
						},
					)
				}
			}
		}
		templates(e, all...)
	case "WS_AP_MS_Metadata_059":
		templates(
			e,
			map[string]any{"orientation": "landscape"},
			map[string]any{"orientation": "portrait"},
		)
	case "WS_AP_MS_Metadata_061":
		templates(
			e,
			map[string]any{"color_scheme": "light"},
			map[string]any{"color_scheme": "dark"},
		)
	case "WS_AP_MS_Metadata_063":
		templates(e, map[string]any{"contrast": "normal"}, map[string]any{"contrast": "high"})
	case "WS_AP_MS_Metadata_065",
		"WS_AP_MS_Metadata_065a",
		"WS_AP_MS_Metadata_066",
		"WS_AP_MS_Metadata_067":
		svgIDs(e)
		// Each line has its own prefix, so that reading "First Alpha" proves the value
		// was put into the template and not merely listed among the claims.
		e.set("attribute_A", "Alpha", true)
		e.set("attribute_C", "Charlie", true)
		lines := []string{
			"FCAF placeholders", "First {{claim_a1}}", "Second {{claim_b1}}", "Third {{claim_c1}}",
		}
		switch id {
		case "WS_AP_MS_Metadata_065":
			e.set("attribute_B", "Bravo", true)
		case "WS_AP_MS_Metadata_065a":
			e.set("attribute_B", `John <"Mad Dog"> Smith, 1&2 Bart's Avenue`, true)
		case "WS_AP_MS_Metadata_066":
			lines = append(lines, "{{missing_id1}}")
		case "WS_AP_MS_Metadata_067":
			// attribute_X is in the claim metadata with an svg_id, and not in the credential.
			e.base["claims"] = append(
				e.base["claims"].([]any),
				map[string]any{"path": []any{"attribute_X"}, "svg_id": "claim_x1"},
			)
			lines = append(lines, "{{claim_x1}}")
		}
		e.documents["tpl_0"] = svgDocument("#225522", lines...)
		e.base["display"].([]any)[0].(map[string]any)["rendering"] = map[string]any{
			"svg_templates": []any{reference("tpl_0")},
		}
	case "WS_AP_MS_Metadata_068":
		e.child() // B has neither display nor claims: it inherits A's.
	case "WS_AP_MS_Metadata_069":
		e.child()["display"] = []any{
			map[string]any{"locale": "en-US", "name": "FCAF name of the extending type"},
		}
	case "WS_AP_MS_Metadata_070":
		claimMetadata(e, []string{"en-US"}, false)
	case "WS_AP_MS_Metadata_076":
		claimMetadata(e, []string{"en", "de", "fr"}, false)
	case "WS_AP_MS_Metadata_080":
		claimMetadata(e, []string{"en", "de", "fr"}, true)
	case "WS_AP_MS_Metadata_087":
		e.base["display"] = []any{
			map[string]any{
				"locale":      "de-DE",
				"name":        "FCAF Name",
				"description": "FCAF Beschreibung des Typs",
			},
			map[string]any{
				"locale":      "en-US",
				"name":        "FCAF name",
				"description": "FCAF description of the type",
			},
			map[string]any{
				"locale":      "fr-FR",
				"name":        "Nom FCAF",
				"description": "Description FCAF du type",
			},
		}
	case "WS_AP_MS_Metadata_099":
		e.child()["claims"] = []any{
			map[string]any{
				"path": []any{attributeA},
				"display": []any{
					map[string]any{"locale": "en-US", "label": "FCAF label of the extending type"},
				},
			},
		}
	default:
		return false
	}
	return true
}

// RenderingIDs lists the display cases.
func RenderingIDs() []string { return append([]string(nil), renderingIDs...) }
