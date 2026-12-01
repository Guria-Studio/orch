#!/bin/sh
# Signs desktop/bin/orch.app (from `wails3 task darwin:package:universal`)
# with a Developer ID Application certificate, notarizes it and staples the
# ticket, then zips it to bin/orch-macos.zip. Runs on macOS in CI,
# with these repository secrets (see desktop/README.md):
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

security create-keychain -p "$KEYCHAIN_PW" "$KEYCHAIN"
security set-keychain-settings -lut 3600 "$KEYCHAIN"
security unlock-keychain -p "$KEYCHAIN_PW" "$KEYCHAIN"
printf '%s' "$MACOS_CERT_P12" | base64 --decode > "$TMP/cert.p12"
security import "$TMP/cert.p12" -k "$KEYCHAIN" -P "$MACOS_CERT_PASSWORD" -T /usr/bin/codesign
rm -f "$TMP/cert.p12"
security list-keychains -d user -s "$KEYCHAIN" $(security list-keychains -d user | tr -d '"')
security set-key-partition-list -S apple-tool:,apple: -s -k "$KEYCHAIN_PW" "$KEYCHAIN" >/dev/null

codesign --force --options runtime --timestamp --sign "$MACOS_SIGN_IDENTITY" "$APP"
codesign --verify --strict --verbose=2 "$APP"

rm -f "$ZIP"
ditto -c -k --keepParent "$APP" "$ZIP"
printf '%s' "$APPLE_API_KEY_P8" | base64 --decode > "$TMP/key.p8"
xcrun notarytool submit "$ZIP" --key "$TMP/key.p8" --key-id "$APPLE_API_KEY_ID" \
	--issuer "$APPLE_API_ISSUER" --wait
rm -f "$TMP/key.p8"
xcrun stapler staple "$APP"
spctl --assess --type execute --verbose "$APP"

rm -f "$ZIP"
ditto -c -k --keepParent "$APP" "$ZIP"
security delete-keychain "$KEYCHAIN"
echo "signed and notarized $APP"
