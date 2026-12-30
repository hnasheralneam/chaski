#!/bin/sh
# Builds Chaski.dmg on a Mac: macos.sh VERSION OUTPUT_FOLDER. Needs Go and Xcode's command line tools.
# With MACOS_IDENTITY, a "Developer ID Application" certificate in the keychain, the app is signed for distribution.
# With APPLE_ID, APPLE_TEAM_ID, and APPLE_APP_PASSWORD as well, Apple also notarizes it.
set -eu
cd "$(dirname "$0")/../.."
version="${1#v}" out="$2"
mkdir -p "$out"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
app="$work/dmg/Chaski.app/Contents"
mkdir -p "$app/MacOS" "$app/Resources" "$work/chaski.iconset"

for arch in amd64 arm64; do
  CGO_ENABLED=0 GOOS=darwin GOARCH="$arch" go build -trimpath -ldflags="-s -w -X main.version=v$VERSION" -o "$work/$arch" ./cmd/chaski-client
done
lipo -create -output "$app/MacOS/chaski-client" "$work/amd64" "$work/arm64"

for size in 16 32 128 256 512; do
  sips -z $size $size web/public/icon-512.png --out "$work/chaski.iconset/icon_${size}x$size.png" >/dev/null
done
for size in 16 32 128 256; do
  sips -z $((size * 2)) $((size * 2)) web/public/icon-512.png --out "$work/chaski.iconset/icon_${size}x$size@2x.png" >/dev/null
done
iconutil -c icns -o "$app/Resources/chaski.icns" "$work/chaski.iconset"
cp LICENSE "$app/Resources/"
# Apple wants plain numbers, so the end of a version such as 1.2.0-rc.1 is left out.
sed "s/@VERSION@/${version%%-*}/g" packaging/client/Info.plist >"$app/Info.plist"
plutil -lint "$app/Info.plist"

if [ -n "${MACOS_IDENTITY:-}" ]; then
  codesign --force --options runtime --timestamp --sign "$MACOS_IDENTITY" "$work/dmg/Chaski.app"
else
  codesign --force --sign - "$work/dmg/Chaski.app" # Apple silicon runs nothing without a signature
fi
codesign --verify --strict "$work/dmg/Chaski.app"

ln -s /Applications "$work/dmg/Applications"
hdiutil create -volname Chaski -srcfolder "$work/dmg" -format UDZO -ov "$out/Chaski.dmg"
if [ -n "${MACOS_IDENTITY:-}" ]; then
  codesign --timestamp --sign "$MACOS_IDENTITY" "$out/Chaski.dmg"
  if [ -n "${APPLE_ID:-}" ]; then
    xcrun notarytool submit "$out/Chaski.dmg" --wait --apple-id "$APPLE_ID" --team-id "$APPLE_TEAM_ID" --password "$APPLE_APP_PASSWORD"
    xcrun stapler staple "$out/Chaski.dmg"
  fi
fi
