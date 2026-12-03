#!/bin/bash
# GoReleaser build hook: sign the macOS binary with the Developer ID and notarize it with Apple, so a
# Homebrew cask install isn't blocked by Gatekeeper. Linux builds pass through untouched.
# Usage (from .goreleaser.yml): scripts/notarize-darwin.sh <binary path> <os>
# One-time setup on the releasing Mac: the Developer ID in the keychain, and a notary login:
#   xcrun notarytool store-credentials notary --apple-id <Apple ID> --team-id EP5JCD9CKW
set -euo pipefail
BIN="$1"; OS="$2"
[[ "$OS" == "darwin" ]] || exit 0

IDENTITY="${AGENT_DESK_SIGN_IDENTITY:-Developer ID Application: Eric Richey (EP5JCD9CKW)}"
PROFILE="${AGENT_DESK_NOTARY_PROFILE:-notary}"

codesign --force --options runtime --timestamp --sign "$IDENTITY" "$BIN"
codesign --verify --strict "$BIN"

ZIP="$(mktemp -d)/$(basename "$BIN").zip"
ditto -c -k --keepParent "$BIN" "$ZIP"
# A bare binary can't carry a stapled ticket; Gatekeeper looks the notarization up online.
OUT=$(xcrun notarytool submit "$ZIP" --keychain-profile "$PROFILE" --wait 2>&1) || { echo "$OUT" >&2; exit 1; }
echo "$OUT" >&2
[[ "$OUT" == *"status: Accepted"* ]] || { echo "notarization not accepted" >&2; exit 1; }
rm -rf "$(dirname "$ZIP")"
echo "notarized $BIN"
