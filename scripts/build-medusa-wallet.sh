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
# The Askar release the pinned medusa's @openwallet-foundation/askar-nodejs
# loads; the build checks the two agree.
ASKAR_VERSION=v0.5.0

mkdir -p "$1"
BIN_DIR="$(cd "$1" && pwd)"
LIB_DIR="$BIN_DIR/medusa-wallet-lib"
BUILD_REF="$MEDUSA_WALLET_REF askar $ASKAR_VERSION"

if [ -x "$BIN_DIR/medusa-wallet" ] &&
	[ "$(cat "$BIN_DIR/medusa-wallet.ref" 2>/dev/null || true)" = "$BUILD_REF" ] &&
	compgen -G "$LIB_DIR/libaries_askar.*" >/dev/null; then
	echo "medusa-wallet $BUILD_REF is up to date"
	exit 0
fi

# Askar library archives and their sha256 (the digests GitHub lists for the release).
case "$(uname -s) $(uname -m)" in
"Linux x86_64")
	target=bun-linux-x64
	askar_asset=library-linux-x86_64.tar.gz
	askar_sha256=dc243dbfce814905810532885b21945fd62ed5ae3fb006f38c3ecd7c698a2adb
	;;
"Linux aarch64" | "Linux arm64")
	target=bun-linux-arm64
	askar_asset=library-linux-aarch64.tar.gz
	askar_sha256=0f5bb24d397b7c329523059d7243f6d0dbcdf419c2a40b4164ce4607ad45dbf5
	;;
"Darwin arm64" | "Darwin x86_64")
	if [ "$(uname -m)" = arm64 ]; then target=bun-darwin-arm64; else target=bun-darwin-x64; fi
	askar_asset=library-darwin-universal.tar.gz
	askar_sha256=249f70967fe529433efa135689fedd9d4413a672a2ccca11be6b7ca8161d846d
	;;
*)
	echo "medusa-wallet: unsupported platform $(uname -s) $(uname -m)" >&2
	exit 1
	;;
esac

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
cd "$work"

echo "medusa-wallet: building $BUILD_REF"
git init -q
git fetch -q --depth 1 https://github.com/ForkbombEu/medusa-wallet "$MEDUSA_WALLET_REF"
git checkout -q FETCH_HEAD

# No install scripts: the only one that matters downloads the Askar library
# without checking it, and the build fetches that library itself below. The
# store stays in the work directory, so nothing is left behind.
pnpm install --frozen-lockfile --ignore-scripts --store-dir "$work/pnpm-store"
pnpm exec tsc --build

askar_pkg="$work/$(find node_modules/.pnpm -path '*/node_modules/@openwallet-foundation/askar-nodejs/package.json' -print -quit)"
askar_wanted="$(node -p 'require(process.argv[1]).binary.version' "$askar_pkg")"
if [ "$askar_wanted" != "$ASKAR_VERSION" ]; then
	echo "medusa-wallet: askar-nodejs loads Askar $askar_wanted, the script pins $ASKAR_VERSION; update ASKAR_VERSION and the digests" >&2
	exit 1
fi
curl -fsSL -o "$work/askar.tar.gz" \
	"https://github.com/openwallet-foundation/askar/releases/download/$ASKAR_VERSION/$askar_asset"
echo "$askar_sha256  $work/askar.tar.gz" | sha256sum -c --quiet -
mkdir -p "$work/askar"
tar -xzf "$work/askar.tar.gz" -C "$work/askar"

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

# A missing Askar library makes the CLI hang, so bound the smoke test.
smoke=(env LIB_ASKAR_PATH="$work/askar" MEDUSA_WALLET_KEY=smoke "$work/medusa-wallet" --wallet-dir "$work/smoke" credentials list)
if command -v timeout >/dev/null; then
	smoke=(timeout 60 "${smoke[@]}")
fi
out="$("${smoke[@]}")"
if [ "$out" != "[]" ]; then
	echo "medusa-wallet: smoke test printed '$out', expected []" >&2
	exit 1
fi

rm -rf "$LIB_DIR"
mkdir -p "$LIB_DIR"
install -m 0755 "$work/medusa-wallet" "$BIN_DIR/medusa-wallet"
cp "$work"/askar/libaries_askar.* "$LIB_DIR/"
printf '%s' "$BUILD_REF" >"$BIN_DIR/medusa-wallet.ref"
echo "medusa-wallet $BUILD_REF installed in $BIN_DIR"
