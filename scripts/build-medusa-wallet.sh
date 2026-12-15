#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Forkbomb BV
#
# SPDX-License-Identifier: AGPL-3.0-or-later
#
# Builds the medusa headless wallet CLI (https://github.com/ForkbombEu/medusa-wallet)
# from a pinned commit into a single binary, with the Askar library it loads.
# Usage: scripts/build-medusa-wallet.sh <bin dir>
set -euo pipefail

if [ "$#" -ne 1 ]; then
	echo "usage: $0 <bin dir>" >&2
	exit 2
fi

MEDUSA_WALLET_REF="${MEDUSA_WALLET_REF:-ea49a64abbef9f4f1553fff0e0b370352423fe67}"

mkdir -p "$1"
BIN_DIR="$(cd "$1" && pwd)"
LIB_DIR="$BIN_DIR/medusa-wallet-lib"

if [ -x "$BIN_DIR/medusa-wallet" ] &&
	[ "$(cat "$BIN_DIR/medusa-wallet.ref" 2>/dev/null || true)" = "$MEDUSA_WALLET_REF" ] &&
	compgen -G "$LIB_DIR/libaries_askar.*" >/dev/null; then
	echo "medusa-wallet $MEDUSA_WALLET_REF is up to date"
	exit 0
fi

case "$(uname -s) $(uname -m)" in
"Linux x86_64") target=bun-linux-x64 ;;
"Linux aarch64" | "Linux arm64") target=bun-linux-arm64 ;;
"Darwin arm64") target=bun-darwin-arm64 ;;
"Darwin x86_64") target=bun-darwin-x64 ;;
*)
	echo "medusa-wallet: unsupported platform $(uname -s) $(uname -m)" >&2
	exit 1
	;;
esac

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
cd "$work"

echo "medusa-wallet: building $MEDUSA_WALLET_REF"
git init -q
git fetch -q --depth 1 https://github.com/ForkbombEu/medusa-wallet "$MEDUSA_WALLET_REF"
git checkout -q FETCH_HEAD

pnpm install --frozen-lockfile
pnpm exec tsc --build

# Bun does not bundle JSON loaded through createRequire: load it with static imports.
perl -0pi -e '
	s{^import \{ createRequire \} from .node:module.;\n}{import medusaDefaults from \x27\@medusa-wallet/config/defaults.json\x27 with { type: \x27json\x27 };\n}m;
	s{^const require = createRequire\(import\.meta\.url\);\n}{}m;
	s{require\(.\@medusa-wallet/config/defaults\.json.\)}{medusaDefaults}g;
' packages/cli/dist/config.js
perl -0pi -e '
	s{^import \{ createRequire \} from .node:module.;\n}{import pkg from \x27../package.json\x27 with { type: \x27json\x27 };\nimport corePkg from \x27\@medusa-wallet/core/package.json\x27 with { type: \x27json\x27 };\n}m;
	s{^const require = createRequire\(import\.meta\.url\);\n}{}m;
	s{^const pkg = require\(.\.\./package\.json.\);\n}{}m;
	s{^const corePkg = require\(.\@medusa-wallet/core/package\.json.\);\n}{}m;
' packages/cli/dist/index.js
if grep -rl createRequire packages/cli/dist --include='*.js'; then
	echo "medusa-wallet: createRequire still present in the files above; update scripts/build-medusa-wallet.sh" >&2
	exit 1
fi

bun build --compile --target="$target" packages/cli/dist/bin.js --outfile "$work/medusa-wallet"

lib="$(find node_modules/.pnpm -path '*askar-nodejs*/native/*' -name 'libaries_askar.*' -print -quit)"
if [ -z "$lib" ]; then
	echo "medusa-wallet: libaries_askar not found under node_modules/.pnpm" >&2
	exit 1
fi

# A missing Askar library makes the CLI hang, so bound the smoke test.
smoke=(env LIB_ASKAR_PATH="$(dirname "$lib")" MEDUSA_WALLET_KEY=smoke "$work/medusa-wallet" --wallet-dir "$work/smoke" credentials list)
if command -v timeout >/dev/null; then
	smoke=(timeout 60 "${smoke[@]}")
fi
out="$("${smoke[@]}")"
if [ "$out" != "[]" ]; then
	echo "medusa-wallet: smoke test printed '$out', expected []" >&2
	exit 1
fi

mkdir -p "$LIB_DIR"
install -m 0755 "$work/medusa-wallet" "$BIN_DIR/medusa-wallet"
cp "$lib" "$LIB_DIR/"
printf '%s' "$MEDUSA_WALLET_REF" >"$BIN_DIR/medusa-wallet.ref"
echo "medusa-wallet $MEDUSA_WALLET_REF installed in $BIN_DIR"
