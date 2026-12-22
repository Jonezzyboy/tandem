#!/usr/bin/env sh
# Builds desktop/build/bin/Tandem.app as a universal bundle. Release CI runs
# this, so a local run produces the same bundle.
#
# Default: td inside it (Contents/MacOS/td), which the Homebrew cask links
# onto PATH, ad-hoc signed.
# MAS=1: the App Store flavour, sandboxed, with git in Contents/Helpers/git and
# no td. GITHUB_CLIENT_ID is the OAuth app it signs in to GitHub with.
#   SIGN_IDENTITY       certificate to sign with; "-" (ad-hoc) runs locally
#   TEAM_ID             Apple team, for the app identifier the profile grants
#   PROVISION_PROFILE   Mac App Store profile to embed
#   INSTALLER_IDENTITY  installer certificate; set, it also builds Tandem.pkg
#   BUILD_NUMBER        CFBundleVersion, which must rise with every upload
set -e

VERSION="${1:-dev}"
SIGN_IDENTITY="${SIGN_IDENTITY:--}"
cd "$(dirname "$0")/.."
ldflags="-s -w -X github.com/jonezzyboy/tandem/internal/cli.Version=$VERSION"
ents=desktop/build/darwin

# wails builds into an existing bundle, which would keep the last flavour's files.
app=desktop/build/bin/Tandem.app
rm -rf "$app"
(cd desktop && wails build -platform darwin/universal -trimpath -ldflags "-X main.version=$VERSION -X main.githubClientID=$GITHUB_CLIENT_ID")

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

if [ "$MAS" != 1 ]; then
  for arch in arm64 amd64; do
    GOOS=darwin GOARCH=$arch CGO_ENABLED=0 go build -trimpath -ldflags "$ldflags" -o "$tmp/td-$arch" ./cmd/td
  done
  lipo -create -output "$app/Contents/MacOS/td" "$tmp/td-arm64" "$tmp/td-amd64"
  # Adding td breaks the seal wails build applied; re-sign the whole bundle.
  codesign --force --deep --sign - "$app"
  codesign --verify --deep --strict "$app"
  echo "Built $app with td $VERSION"
  exit 0
fi

scripts/build-git.sh desktop/build/git
mkdir -p "$app/Contents/Helpers"
cp -R desktop/build/git "$app/Contents/Helpers/git"
# macOS moves the pre-sandbox settings folder into the container on first sandboxed launch.
cp "$ents/container-migration.plist" "$app/Contents/Resources/"
# App Store validation wants every icns size, 512x512 included; wails writes only the @2x ones.
iconset="$tmp/icon.iconset"
mkdir "$iconset"
for px in 16 32 128 256 512; do
  sips -z $px $px desktop/build/appicon.png --out "$iconset/icon_${px}x${px}.png" >/dev/null
  sips -z $((px * 2)) $((px * 2)) desktop/build/appicon.png --out "$iconset/icon_${px}x${px}@2x.png" >/dev/null
done
iconutil -c icns -o "$app/Contents/Resources/iconfile.icns" "$iconset"
if [ -n "$BUILD_NUMBER" ]; then
  /usr/libexec/PlistBuddy -c "Set :CFBundleVersion $BUILD_NUMBER" "$app/Contents/Info.plist"
fi
if [ -n "$PROVISION_PROFILE" ]; then
  cp "$PROVISION_PROFILE" "$app/Contents/embedded.provisionprofile"
fi
app_ents="$tmp/Tandem.entitlements"
cp "$ents/Tandem.entitlements" "$app_ents"
if [ -n "$TEAM_ID" ]; then
  # Must match what the embedded profile grants, or the upload is refused.
  /usr/libexec/PlistBuddy \
    -c "Add :com.apple.application-identifier string $TEAM_ID.com.openbyte.tandem" \
    -c "Add :com.apple.developer.team-identifier string $TEAM_ID" "$app_ents"
fi

# Sign inside-out. Strict verification counts every file under Helpers as
# code, git's scripts and data included, so each one gets a signature.
find "$app/Contents/Helpers" -type f | while read -r f; do
  if file -b "$f" | grep -q Mach-O; then
    codesign --force --timestamp=none --options runtime --sign "$SIGN_IDENTITY" --entitlements "$ents/helper.entitlements" "$f"
  else
    codesign --force --timestamp=none --sign "$SIGN_IDENTITY" "$f"
  fi
done
codesign --force --timestamp=none --options runtime --sign "$SIGN_IDENTITY" --entitlements "$app_ents" "$app"
codesign --verify --deep --strict "$app"
echo "Built $app (App Store flavour) $VERSION"
if [ -n "$INSTALLER_IDENTITY" ]; then
  productbuild --component "$app" /Applications --sign "$INSTALLER_IDENTITY" desktop/build/bin/Tandem.pkg
  echo "Built desktop/build/bin/Tandem.pkg"
fi
