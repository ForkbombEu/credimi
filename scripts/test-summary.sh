#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Forkbomb BV
#
# SPDX-License-Identifier: AGPL-3.0-or-later
set -euo pipefail

TMP_JSON="$(mktemp -t credimi-go-test-json-XXXXXX)"
trap 'rm -f "$TMP_JSON"' EXIT

TEST_TARGETS=("$@")
if [ "${#TEST_TARGETS[@]}" -eq 0 ]; then
	TEST_TARGETS=(./...)
fi

SHORT_FLAGS=(-short)
TEST_MODE="-race, -short"
case "${TEST_SHORT:-1}" in
0 | false | FALSE | no | NO)
	SHORT_FLAGS=()
	TEST_MODE="-race"
	;;
esac

printf '\033[36mRunning unit tests (%s)...\033[0m\n' "$TEST_MODE"

# -race also turns on checkptr, which checks every unsafe.Pointer operation.
# The pure-Go SQLite (modernc.org) is C translated to Go and full of them:
# checking it costs about 28% of the handlers tests. Our own code and every
# other dependency keep checkptr; race detection is unchanged.
set +e
go test -json -tags=unit -race -gcflags=modernc.org/...=-d=checkptr=0 -timeout 30m "${SHORT_FLAGS[@]}" -buildvcs=false "${TEST_TARGETS[@]}" 2>&1 | while IFS= read -r line; do
	printf '%s\n' "$line" >>"$TMP_JSON"

	if [[ "$line" == *'"Action":"'* ]] && [[ "$line" == *'"Test":"'* ]]; then
		action=""
		test_name=""
		package_name=""

		if [[ "$line" =~ \"Action\":\"([^\"]+)\" ]]; then
			action="${BASH_REMATCH[1]}"
		fi
		if [[ "$line" =~ \"Test\":\"([^\"\\]+)\" ]]; then
			test_name="${BASH_REMATCH[1]}"
		fi
		if [[ "$line" =~ \"Package\":\"([^\"\\]+)\" ]]; then
			package_name="${BASH_REMATCH[1]}"
		fi

		if [[ -n "$test_name" && "$test_name" != */* ]]; then
			case "$action" in
			pass)
				printf '\033[32m[PASS]\033[0m %s :: %s\n' "$package_name" "$test_name"
				;;
			fail)
				printf '\033[31m[FAIL]\033[0m %s :: %s\n' "$package_name" "$test_name"
				;;
			skip)
				printf '\033[33m[SKIP]\033[0m %s :: %s\n' "$package_name" "$test_name"
				;;
			esac
		fi
	fi
done
GO_TEST_STATUS=${PIPESTATUS[0]}
set -e

awk '
function extract(field, line, prefix, rest, i, ch, escaped, value) {
	prefix = "\"" field "\":\""
	if (!match(line, prefix)) {
		return ""
	}

	rest = substr(line, RSTART + RLENGTH)
	value = ""
	escaped = 0

	for (i = 1; i <= length(rest); i++) {
		ch = substr(rest, i, 1)
		if (ch == "\"" && !escaped) {
			return value
		}
		value = value ch
		if (escaped) {
			escaped = 0
		} else if (ch == "\\") {
			escaped = 1
		}
	}

	return ""
}

function extract_file(line, pattern, match_text) {
	if (match(line, pattern)) {
		match_text = substr(line, RSTART, RLENGTH)
		sub(/:[0-9]+:?$/, "", match_text)
		return match_text
	}
	return ""
}

function top_test_name(test_name, parts) {
	split(test_name, parts, "/")
	return parts[1]
}

function test_key(pkg, test_name) {
	return pkg SUBSEP test_name
}

function normalize_file(file_path) {
	gsub(/\\\//, "/", file_path)
	sub(/^t\//, "/", file_path)
	return file_path
}

function decode_output_text(text) {
	gsub(/\\n/, "\n", text)
	gsub(/\\t/, "\t", text)
	gsub(/\\r/, "", text)
	gsub(/\\"/, "\"", text)
	gsub(/\\\//, "/", text)
	return text
}

BEGIN {
	C_RESET = "\033[0m"
	C_GREEN = "\033[32m"
	C_RED = "\033[31m"
	C_YELLOW = "\033[33m"
	C_CYAN = "\033[36m"
}

{
	action = extract("Action", $0)
	pkg = extract("Package", $0)
	test_name = extract("Test", $0)
	output = extract("Output", $0)

	if (action == "run" && test_name != "" && index(test_name, "/") == 0) {
		key = test_key(pkg, test_name)
		if (!(key in seen_tests)) {
			seen_tests[key] = 1
			total_tests++
		}
		if (!(key in test_status)) {
			test_status[key] = "run"
		}
	}

	if ((action == "pass" || action == "fail" || action == "skip") &&
		test_name != "" && index(test_name, "/") == 0) {
		key = test_key(pkg, test_name)
		if (!(key in seen_tests)) {
			seen_tests[key] = 1
			total_tests++
		}
		test_status[key] = action
		if (action == "fail") {
			failed_tests[key] = 1
			packages_with_test_failures[pkg] = 1
		}
	}

	if (action == "output" && test_name != "") {
		top = top_test_name(test_name)
		key = test_key(pkg, top)
		decoded_output = decode_output_text(output)
		if (decoded_output != "") {
			test_output[key] = test_output[key] decoded_output
		}
		if (!(key in test_file)) {
			file = extract_file(output, "[A-Za-z0-9_./-]+_test\\.go:[0-9]+:")
			if (file != "") {
				test_file[key] = file
			}
		}
	}

	if (action == "output" && test_name == "" && pkg != "") {
		decoded_output = decode_output_text(output)
		if (decoded_output != "") {
			package_output[pkg] = package_output[pkg] decoded_output
		}
		if (!(pkg in package_file)) {
			file = extract_file(output, "[A-Za-z0-9_./-]+\\.go:[0-9]+:")
			if (file != "") {
				package_file[pkg] = file
			}
		}
	}

	raw_file = extract_file($0, "[A-Za-z0-9_./-]+_test\\.go:[0-9]+")
	if (raw_file != "") {
		if (test_name != "") {
			top = top_test_name(test_name)
			key = test_key(pkg, top)
			if (!(key in test_file)) {
				test_file[key] = raw_file
			}
		} else if (pkg != "" && !(pkg in package_file)) {
			package_file[pkg] = raw_file
		}
	}

	if (action == "fail" && test_name == "" && pkg != "") {
		package_failures[pkg] = 1
	}
}

END {
	for (key in seen_tests) {
		if (test_status[key] == "pass") {
			passed_tests++
		} else if (test_status[key] == "skip") {
			skipped_tests++
		} else if (test_status[key] == "fail") {
			failed_test_count++
		}
	}

	for (pkg in package_failures) {
		if (!(pkg in packages_with_test_failures)) {
			package_only_failures++
		}
	}

	if (failed_test_count == 0 && package_only_failures == 0) {
		printf("%sPASS%s ", C_GREEN, C_RESET)
	} else {
		printf("%sFAIL%s ", C_RED, C_RESET)
	}

	printf("%sTop-level tests:%s %d/%d passed", C_CYAN, C_RESET, passed_tests, total_tests)
	if (skipped_tests > 0) {
		printf(" (%d skipped)", skipped_tests)
	}
	printf("\n")

	if (failed_test_count > 0) {
		printf("%sFailed tests:%s\n", C_RED, C_RESET)
		for (key in failed_tests) {
			split(key, parts, SUBSEP)
			pkg = parts[1]
			test_name = parts[2]
			if (key in test_file) {
				file = test_file[key]
			} else if (pkg in package_file) {
				file = package_file[pkg]
			} else {
				file = "<unknown>"
			}
			printf("  - %s (%s) [%s]\n", test_name, normalize_file(file), pkg)
			if (key in test_output) {
				n = split(test_output[key], lines, "\n")
				for (i = 1; i <= n; i++) {
					if (lines[i] == "") {
						continue
					}
					printf("      %s\n", lines[i])
				}
			}
		}
	}

	if (package_only_failures > 0) {
		printf("%sPackage failures (non-test errors):%s\n", C_YELLOW, C_RESET)
		for (pkg in package_failures) {
			if (pkg in packages_with_test_failures) {
				continue
			}
			file = (pkg in package_file) ? package_file[pkg] : "<unknown>"
			printf("  - %s [%s]\n", pkg, normalize_file(file))
			if (pkg in package_output) {
				n = split(package_output[pkg], lines, "\n")
				for (i = 1; i <= n; i++) {
					if (lines[i] == "") {
						continue
					}
					printf("      %s\n", lines[i])
				}
			}
		}
	}
}
' "$TMP_JSON"

exit "$GO_TEST_STATUS"
