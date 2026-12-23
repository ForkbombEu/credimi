// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

// Command fcaf-type-metadata prints the Capture session request for an FCAF test.
package main

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/forkbombeu/credimi/pkg/fcaf/typefixtures"
)

func main() {
	if len(os.Args) == 2 && os.Args[1] == "--write-path-scenarios" {
		if err := writePathScenarios(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) == 2 && os.Args[1] == "--write-cache-scenarios" {
		if err := writeCacheScenarios(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) != 2 {
		fmt.Fprintln(
			os.Stderr,
			"usage: fcaf-type-metadata <FCAF test ID>|--write-path-scenarios|--write-cache-scenarios",
		)
		os.Exit(2)
	}
	fixture, err := typefixtures.Request(os.Args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(fixture); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
