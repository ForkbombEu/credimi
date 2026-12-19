// SPDX-FileCopyrightText: 2026 Forkbomb BV
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package maestroflow

import (
	"regexp"
	"strings"
)

// OutputTailKey names, beside ReportKey, the tail of Maestro's stdout in a mobile flow's
// output and failure details, present whenever Maestro ran.
const OutputTailKey = "output_tail"

const (
	tailLines = 40
	tailChars = 4000
)

// noise matches the JVM warnings Maestro prints on every start and the lines of the
// framed Maestro Cloud box it prints after a failure, whose frame reaches the runner
// as box-drawing characters or, through a non-UTF-8 console, as '?'.
var noise = regexp.MustCompile(`^(WARNING:|kotlin-logging:|SLF4J)|^\s*[?│╭╰─].*[?│╮╯─]\s*$`)

// OutputTail returns the last 40 non-empty lines of console output that are not noise,
// at most 4000 characters, keeping the end.
func OutputTail(stdout string) string {
	kept := []string{}
	for _, line := range strings.Split(stdout, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" || noise.MatchString(line) {
			continue
		}
		kept = append(kept, line)
	}
	if len(kept) > tailLines {
		kept = kept[len(kept)-tailLines:]
	}
	tail := []rune(strings.Join(kept, "\n"))
	if len(tail) > tailChars {
		tail = tail[len(tail)-tailChars:]
	}
	return string(tail)
}
