#!/bin/sh
# Builds desktop/dist/orch.app (arm64 + amd64) and desktop/dist/orch-macos.zip.
# Needs Go and the dashboard's SPA built first (`make web`); no C toolchain:
# Wails builds with -tags purego. On macOS the binary is universal (lipo);
# elsewhere it is arm64 only, for a quick check.
set -eu
VERSION="${1:-0.0.0}"
cd "$(dirname "$0")/.."
rm -rf dist && mkdir -p dist
for arch in arm64 amd64; do
	CGO_ENABLED=0 GOOS=darwin GOARCH="$arch" go build -tags purego,production -trimpath \
		-ldflags "-s -w -X main.version=$VERSION" -o "dist/orch-desktop-$arch" .
done
APP=dist/orch.app
mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Resources"
if command -v lipo >/dev/null 2>&1; then
	lipo -create -output "$APP/Contents/MacOS/orch-desktop" dist/orch-desktop-arm64 dist/orch-desktop-amd64
else
	cp dist/orch-desktop-arm64 "$APP/Contents/MacOS/orch-desktop"
fi
sed "s/@VERSION@/$VERSION/g" Info.plist > "$APP/Contents/Info.plist"
rm -f dist/orch-desktop-arm64 dist/orch-desktop-amd64
if command -v ditto >/dev/null 2>&1; then
	ditto -c -k --keepParent "$APP" dist/orch-macos.zip
else
	(cd dist && python3 -I -m zipfile -c orch-macos.zip orch.app)
fi
echo "built $APP ($VERSION)"
