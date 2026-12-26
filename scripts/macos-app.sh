#!/bin/sh
# Builds dist/YearCollage.app (universal) and a zip of it. macOS only.
# Usage: scripts/macos-app.sh [version]
set -eu
cd "$(dirname "$0")/.."

version=${1:-0.0.0}
version=${version#v}
min_macos=13.0
app=dist/YearCollage.app
zip=dist/YearCollage_${version}_macos_universal.zip

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

rm -rf "$app" "$zip"
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"

for arch in arm64 amd64; do
	CGO_ENABLED=1 GOOS=darwin GOARCH=$arch MACOSX_DEPLOYMENT_TARGET=$min_macos \
		go build -trimpath -ldflags "-s -w" -o "$tmp/$arch" ./cmd/yearcollage-gui
done
lipo -create -output "$app/Contents/MacOS/YearCollage" "$tmp/arm64" "$tmp/amd64"

iconset=$tmp/icon.iconset
mkdir "$iconset"
for size in 16 32 128 256 512; do
	sips -z $size $size build/macos/icon.png --out "$iconset/icon_${size}x${size}.png" >/dev/null
	double=$((size * 2))
	sips -z $double $double build/macos/icon.png --out "$iconset/icon_${size}x${size}@2x.png" >/dev/null
done
iconutil -c icns -o "$app/Contents/Resources/icon.icns" "$iconset"

cat >"$app/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>CFBundleExecutable</key><string>YearCollage</string>
	<key>CFBundleIconFile</key><string>icon</string>
	<key>CFBundleIdentifier</key><string>io.github.luceast.yearcollage</string>
	<key>CFBundleInfoDictionaryVersion</key><string>6.0</string>
	<key>CFBundleName</key><string>YearCollage</string>
	<key>CFBundlePackageType</key><string>APPL</string>
	<key>CFBundleShortVersionString</key><string>$version</string>
	<key>CFBundleVersion</key><string>$version</string>
	<key>LSApplicationCategoryType</key><string>public.app-category.photography</string>
	<key>LSMinimumSystemVersion</key><string>$min_macos</string>
	<key>NSHighResolutionCapable</key><true/>
</dict>
</plist>
PLIST
plutil -lint "$app/Contents/Info.plist"

# Ad-hoc signature: keeps the bundle intact, but does not replace notarization.
codesign --force --sign - "$app"
codesign --verify --strict "$app"

ditto -c -k --keepParent "$app" "$zip"
echo "$zip"
