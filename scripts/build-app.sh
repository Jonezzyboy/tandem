#!/usr/bin/env sh
# Builds desktop/build/bin/Tandem.app as a universal bundle. Release CI runs
# this, so a local run produces the same bundle.
#
# Default: td inside it (Contents/MacOS/td), which the Homebrew cask links
# onto PATH, ad-hoc signed.
# MAS=1: the App Store flavour, sandboxed, with git in Contents/Helpers/git and
# no td. SIGN_IDENTITY picks the certificate; "-" (ad-hoc) runs locally.
# GITHUB_CLIENT_ID is the OAuth app the sandboxed app signs in to GitHub with.
set -e

VERSION="${1:-dev}"
SIGN_IDENTITY="${SIGN_IDENTITY:--}"
cd "$(dirname "$0")/.."
ldflags="-s -w -X github.com/jonezzyboy/tandem/internal/cli.Version=$VERSION"
ents=desktop/build/darwin

(cd desktop && wails build -clean -platform darwin/universal -trimpath -ldflags "-X main.version=$VERSION -X main.githubClientID=$GITHUB_CLIENT_ID")

app=desktop/build/bin/Tandem.app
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

# Sign inside-out. Strict verification counts every file under Helpers as
# code, git's scripts and data included, so each one gets a signature.
find "$app/Contents/Helpers" -type f | while read -r f; do
  if file -b "$f" | grep -q Mach-O; then
    codesign --force --timestamp=none --options runtime --sign "$SIGN_IDENTITY" --entitlements "$ents/helper.entitlements" "$f"
  else
    codesign --force --timestamp=none --sign "$SIGN_IDENTITY" "$f"
  fi
done
codesign --force --timestamp=none --options runtime --sign "$SIGN_IDENTITY" --entitlements "$ents/Tandem.entitlements" "$app"
codesign --verify --deep --strict "$app"
echo "Built $app (App Store flavour) $VERSION"
