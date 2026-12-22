#!/usr/bin/env sh
# Builds a relocatable, universal git into $1 (bin/, libexec/git-core/,
# share/), for Tandem.app/Contents/Helpers/git. The App Store build runs
# sandboxed, where neither the Xcode git shim nor Homebrew's git can run.
set -e

GIT_VERSION=2.56.1
GIT_SHA256=f0b0bf89264b9bd2e1c640363e7529643989da76281600473c50745cd34a607f

out=$(cd "$(dirname "$1")" && pwd)/$(basename "$1")

# A server, mail and Scalar tools the app never runs, each a full copy of git's code.
prune() {
  for f in git-daemon git-http-backend git-http-fetch git-imap-send git-shell scalar; do
    rm -f "$out/bin/$f" "$out/libexec/git-core/$f"
  done
}

if [ -x "$out/bin/git" ] && "$out/bin/git" --version | grep -q " $GIT_VERSION\$"; then
  prune
  echo "git $GIT_VERSION already built in $out"
  exit 0
fi

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
tarball="$tmp/git-$GIT_VERSION.tar.xz"
curl -fsSL -o "$tarball" "https://mirrors.edge.kernel.org/pub/software/scm/git/git-$GIT_VERSION.tar.xz"
echo "$GIT_SHA256  $tarball" | shasum -a 256 -c -
tar -xf "$tarball" -C "$tmp"

arch="-arch arm64 -arch x86_64 -mmacosx-version-min=11.0"
rm -rf "$out"
# RUNTIME_PREFIX finds libexec/ and share/ relative to the binary, so the tree
# works from wherever the bundle is installed.
make -C "$tmp/git-$GIT_VERSION" -j"$(sysctl -n hw.ncpu)" \
  prefix=/ DESTDIR="$out" \
  CFLAGS="-O2 $arch" LDFLAGS="$arch" \
  RUNTIME_PREFIX=YesPlease \
  NO_GETTEXT=YesPlease NO_TCLTK=YesPlease NO_PERL=YesPlease NO_PYTHON=YesPlease \
  NO_RUST=YesPlease NO_EXPAT=YesPlease NO_INSTALL_HARDLINKS=YesPlease INSTALL_SYMLINKS=YesPlease \
  SKIP_DASHED_BUILT_INS=YesPlease \
  install >/dev/null
rm -rf "$out/share/man" "$out/share/perl5" "$out/share/gitweb" "$out/share/git-gui" "$out/share/gitk"
prune
echo "Built git $GIT_VERSION in $out"
