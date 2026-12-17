#!/bin/sh
# Signs desktop/bin/orch.app (from `wails3 task darwin:package:universal`)
# with a Developer ID Application certificate, notarizes it and staples the
# ticket, then zips it to bin/orch-macos.zip:
#   sh desktop/scripts/sign-macos.sh
# With --dmg <path> (relative to desktop/), it signs, notarizes and staples
# that disk image instead: the release workflow makes the DMG from the signed
# app, then runs this on it (.github/workflows/release-desktop.yml):
#   sh desktop/scripts/sign-macos.sh --dmg bin/orch.dmg
# Runs on macOS in CI, with these repository secrets (desktop/README.md,
# docs/RELEASING.md):
#   MACOS_CERT_P12         the certificate and its key, .p12, base64
#   MACOS_CERT_PASSWORD    the .p12's password
#   MACOS_SIGN_IDENTITY    e.g. "Developer ID Application: Name (TEAMID)"
#   APPLE_API_KEY_P8       an App Store Connect API key, .p8, base64
#   APPLE_API_KEY_ID       its key id
#   APPLE_API_ISSUER       its issuer id
set -eu
cd "$(dirname "$0")/.."
APP=bin/orch.app
ZIP=bin/orch-macos.zip
TMP="${RUNNER_TEMP:-$(mktemp -d)}"
KEYCHAIN="$TMP/orch-signing.keychain-db"
KEYCHAIN_PW="$(uuidgen)"

cleanup() {
	rm -f "$TMP/cert.p12" "$TMP/key.p8"
	security delete-keychain "$KEYCHAIN" 2>/dev/null || true
}
trap cleanup EXIT

# The certificate goes into a keychain of this run's own, deleted on exit.
security create-keychain -p "$KEYCHAIN_PW" "$KEYCHAIN"
security set-keychain-settings -lut 3600 "$KEYCHAIN"
security unlock-keychain -p "$KEYCHAIN_PW" "$KEYCHAIN"
printf '%s' "$MACOS_CERT_P12" | base64 --decode > "$TMP/cert.p12"
security import "$TMP/cert.p12" -k "$KEYCHAIN" -P "$MACOS_CERT_PASSWORD" -T /usr/bin/codesign
rm -f "$TMP/cert.p12"
# shellcheck disable=SC2046 # one argument per keychain already listed
security list-keychains -d user -s "$KEYCHAIN" $(security list-keychains -d user | tr -d '"')
security set-key-partition-list -S apple-tool:,apple: -s -k "$KEYCHAIN_PW" "$KEYCHAIN" >/dev/null

# notarize submits $1 to Apple's notary service and waits for its verdict.
notarize() {
	printf '%s' "$APPLE_API_KEY_P8" | base64 --decode > "$TMP/key.p8"
	xcrun notarytool submit "$1" --key "$TMP/key.p8" --key-id "$APPLE_API_KEY_ID" \
		--issuer "$APPLE_API_ISSUER" --wait
	rm -f "$TMP/key.p8"
}

if [ "${1:-}" = --dmg ]; then
	DMG=$2
	codesign --force --timestamp --sign "$MACOS_SIGN_IDENTITY" "$DMG"
	codesign --verify --strict --verbose=2 "$DMG"
	notarize "$DMG"
	xcrun stapler staple "$DMG"
	xcrun stapler validate "$DMG"
	spctl --assess --type open --context context:primary-signature --verbose "$DMG"
	echo "signed and notarized $DMG"
	exit 0
fi

codesign --force --options runtime --timestamp --sign "$MACOS_SIGN_IDENTITY" "$APP"
codesign --verify --strict --verbose=2 "$APP"

rm -f "$ZIP"
ditto -c -k --keepParent "$APP" "$ZIP"
notarize "$ZIP"
xcrun stapler staple "$APP"
spctl --assess --type execute --verbose "$APP"

rm -f "$ZIP"
ditto -c -k --keepParent "$APP" "$ZIP"
echo "signed and notarized $APP"
