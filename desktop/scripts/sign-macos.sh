#!/bin/sh
# Signs desktop/bin/orch.app (from `wails3 task darwin:package:universal`)
# with a Developer ID Application certificate, notarizes it and staples the
# ticket, then zips it to bin/orch-macos.zip:
#   sh desktop/scripts/sign-macos.sh
# With --dmg <path> (relative to desktop/), it signs, notarizes and staples
# that disk image instead: the release workflow makes the DMG from the signed
# app, then runs this on it (.github/workflows/release-desktop.yml):
#   sh desktop/scripts/sign-macos.sh --dmg bin/orch.dmg
# Before the app is signed, the two darwin orch builds the app carries
# (Contents/Resources/server/orch_darwin_<arch>.gz) are unpacked, signed with
# the same identity (hardened runtime, secure timestamp) and gzipped again,
# and SHA256SUMS is rewritten for the signed bytes: Apple's notary service
# unpacks the .gz and rejects unsigned code inside it, and the app checks the
# unpacked binary against SHA256SUMS. The linux builds are left as they are.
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
	rm -f "$TMP/cert.p12" "$TMP/key.p8" "$TMP/notary.json"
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

# A certificate of the wrong kind signs fine and is only refused by the
# notary service, ten minutes later. Only "Developer ID Application" passes
# Gatekeeper outside the App Store; the identity's name says which kind it is
# (names are not secret, so the ones found are printed).
IDS="$(security find-identity -v -p codesigning "$KEYCHAIN" | sed -n 's/^.*"\(.*\)"$/\1/p')"
wrong_cert() {
	echo "::error::$1 The certificate must be a \"Developer ID Application\" certificate (not Apple Development, Apple Distribution or Mac App Distribution): see docs/RELEASING.md, Desktop app."
	echo "Code-signing identities in the imported .p12 (valid or not):"
	security find-identity -p codesigning "$KEYCHAIN" || true
	exit 1
}
case "$MACOS_SIGN_IDENTITY" in
"Developer ID Application:"*) ;;
*) wrong_cert "MACOS_SIGN_IDENTITY does not start with \"Developer ID Application:\"." ;;
esac
if ! printf '%s\n' "$IDS" | grep -Fqx "$MACOS_SIGN_IDENTITY"; then
	wrong_cert "MACOS_SIGN_IDENTITY is not a valid code-signing identity in MACOS_CERT_P12."
fi
echo "signing as: $MACOS_SIGN_IDENTITY"

# notarize submits $1 to Apple's notary service and waits for its verdict.
# Anything but Accepted prints the submission's log (the notary's list of
# what it rejected) and fails, so reading it needs no one's API key.
notarize() {
	printf '%s' "$APPLE_API_KEY_P8" | base64 --decode > "$TMP/key.p8"
	rc=0
	xcrun notarytool submit "$1" --key "$TMP/key.p8" --key-id "$APPLE_API_KEY_ID" \
		--issuer "$APPLE_API_ISSUER" --wait --output-format json > "$TMP/notary.json" || rc=$?
	cat "$TMP/notary.json"
	echo
	id="$(plutil -extract id raw -o - "$TMP/notary.json" 2>/dev/null || true)"
	status="$(plutil -extract status raw -o - "$TMP/notary.json" 2>/dev/null || true)"
	if [ "$rc" -ne 0 ] || [ "$status" != Accepted ]; then
		echo "::error::notarization of $1 ended ${status:-without a verdict} (notarytool exit $rc, submission ${id:-unknown})"
		if [ -n "$id" ]; then
			echo "notary log of submission $id:"
			xcrun notarytool log "$id" --key "$TMP/key.p8" --key-id "$APPLE_API_KEY_ID" \
				--issuer "$APPLE_API_ISSUER" || true
		fi
		rm -f "$TMP/key.p8"
		exit 1
	fi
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

SERVER="$APP/Contents/Resources/server"
DARWIN_ARCHS="amd64 arm64"
NATIVE="$(uname -m)"
[ "$NATIVE" = x86_64 ] && NATIVE=amd64

# check_signed fails unless the Mach-O at $1 is signed by MACOS_SIGN_IDENTITY
# with the hardened runtime and a secure timestamp, what the notary demands.
check_signed() {
	info="$(codesign -dvv "$1" 2>&1)" || {
		echo "::error::$2 is not signed: $info"
		exit 1
	}
	if ! printf '%s\n' "$info" | grep -Eq '^CodeDirectory .*flags=0x[0-9a-f]*\([^)]*runtime'; then
		echo "::error::$2 is signed without the hardened runtime (flags=0x10000(runtime)):"
		printf '%s\n' "$info"
		exit 1
	fi
	if ! printf '%s\n' "$info" | grep -q '^Timestamp='; then
		echo "::error::$2 is signed without a secure timestamp:"
		printf '%s\n' "$info"
		exit 1
	fi
	if ! printf '%s\n' "$info" | grep -Fqx "Authority=$MACOS_SIGN_IDENTITY"; then
		echo "::error::$2 is not signed by $MACOS_SIGN_IDENTITY:"
		printf '%s\n' "$info"
		exit 1
	fi
}

# The darwin server builds: unpack, sign, gzip again (gzip -n -9, as the
# Taskfile's build:server writes them). Signing changes the bytes, so the
# binary of this Mac's architecture must still answer the same version.
for arch in $DARWIN_ARCHS; do
	gz="$SERVER/orch_darwin_$arch.gz"
	bin="$TMP/orch_darwin_$arch"
	test -f "$gz" || {
		echo "::error::$gz is missing: the bundle has no darwin $arch server build"
		exit 1
	}
	gzip -dc "$gz" > "$bin"
	chmod +x "$bin"
	before=""
	[ "$arch" = "$NATIVE" ] && before="$("$bin" --version)"
	codesign --force --options runtime --timestamp --sign "$MACOS_SIGN_IDENTITY" "$bin"
	check_signed "$bin" "orch_darwin_$arch"
	if [ -n "$before" ]; then
		after="$("$bin" --version)"
		if [ "$after" != "$before" ]; then
			echo "::error::the signed orch_darwin_$arch says '$after', before signing '$before'"
			exit 1
		fi
	fi
	gzip -n -9 -c "$bin" > "$gz"
	rm -f "$bin"
	echo "signed orch_darwin_$arch"
done

# SHA256SUMS lists the uncompressed binaries (serverbin.go); the app checks
# what it unpacks against it, so it is rewritten for the signed bytes. Same
# format and order as build:server writes it.
(
	cd "$SERVER"
	: > SHA256SUMS
	for f in orch_*.gz; do
		n="${f%.gz}"
		d=$(gzip -dc "$f" | shasum -a 256 | cut -d' ' -f1)
		echo "$d  $n" >> SHA256SUMS
	done
	test "$(wc -l < SHA256SUMS | tr -d ' ')" = 4
	cat SHA256SUMS
)

codesign --force --options runtime --timestamp --sign "$MACOS_SIGN_IDENTITY" "$APP"
codesign --verify --strict --verbose=2 "$APP"

# Before a notary round trip, what it checks: the app and all nested code,
# and each darwin server build inside its .gz.
if ! codesign --verify --deep --strict --verbose=2 "$APP"; then
	echo "::error::codesign --verify --deep --strict fails on $APP"
	exit 1
fi
check_signed "$APP" "orch.app"
for arch in $DARWIN_ARCHS; do
	bin="$TMP/orch_darwin_$arch.check"
	gzip -dc "$SERVER/orch_darwin_$arch.gz" > "$bin"
	check_signed "$bin" "Contents/Resources/server/orch_darwin_$arch.gz"
	rm -f "$bin"
done

rm -f "$ZIP"
ditto -c -k --keepParent "$APP" "$ZIP"
notarize "$ZIP"
xcrun stapler staple "$APP"
spctl --assess --type execute --verbose "$APP"

rm -f "$ZIP"
ditto -c -k --norsrc --keepParent "$APP" "$ZIP"
echo "signed and notarized $APP"
