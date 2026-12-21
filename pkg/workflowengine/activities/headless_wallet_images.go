// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package activities

import (
	"encoding/json"
	"strings"
)

// Only drop fields whose value is an inline Base64 image. In particular,
// credential strings, signed metadata and remote logo URLs are not images.
func omitWalletImages(value any) bool {
	changed := false
	switch v := value.(type) {
	case []any:
		for _, item := range v {
			if omitWalletImages(item) {
				changed = true
			}
		}
	case map[string]any:
		for key, item := range v {
			text, ok := item.(string)
			if !ok {
				if omitWalletImages(item) {
					changed = true
				}
				continue
			}
			if inlineWalletImage(text) {
				delete(v, key)
				changed = true
			} else if key == "body" {
				if body, ok := walletBodyWithoutImages(text); ok {
					v[key] = body
					changed = true
				}
			}
		}
	}
	return changed
}

func inlineWalletImage(text string) bool {
	const prefix = "data:image/"
	if len(text) <= len(prefix) || !strings.EqualFold(text[:len(prefix)], prefix) {
		return false
	}
	header, _, found := strings.Cut(text, ",")
	return found && strings.HasSuffix(strings.ToLower(header), ";base64")
}

// Medusa records HTTP bodies as strings. Preserve their type and leave
// non-JSON bodies and JSON without inline images byte-for-byte unchanged.
func walletBodyWithoutImages(text string) (string, bool) {
	trimmed := strings.TrimSpace(text)
	if len(trimmed) == 0 || (trimmed[0] != '{' && trimmed[0] != '[') {
		return "", false
	}
	dec := json.NewDecoder(strings.NewReader(trimmed))
	dec.UseNumber()
	var body any
	if dec.Decode(&body) != nil || strings.TrimSpace(trimmed[dec.InputOffset():]) != "" ||
		!omitWalletImages(body) {
		return "", false
	}
	data, err := json.Marshal(body)
	return string(data), err == nil
}
