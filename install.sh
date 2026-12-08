#!/bin/sh
# Install zqstack from GitHub Releases.
#   curl -fsSL https://raw.githubusercontent.com/zq-xu/zq-stack/main/install.sh | sh
# Env: VERSION (default: latest release tag), BINDIR (default: /usr/local/bin).
set -eu

REPO="zq-xu/zq-stack"
BINDIR="${BINDIR:-/usr/local/bin}"

os="$(uname -s | tr '[:upper:]' '[:lower:]')"
case "$os" in darwin | linux) ;; *) echo "unsupported OS: $os" >&2; exit 1 ;; esac

arch="$(uname -m)"
case "$arch" in
  x86_64 | amd64) arch=amd64 ;;
  arm64 | aarch64) arch=arm64 ;;
  *) echo "unsupported architecture: $arch" >&2; exit 1 ;;
esac

if [ -z "${VERSION:-}" ]; then
  # /releases/latest redirects to /releases/tag/<tag>; no API rate limit involved.
  VERSION="$(curl -fsSLI -o /dev/null -w '%{url_effective}' "https://github.com/$REPO/releases/latest")"
  VERSION="${VERSION##*/}"
fi
case "$VERSION" in v*) ;; *) VERSION="v$VERSION" ;; esac

name="zqstack_${VERSION}_${os}_${arch}"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

echo "Downloading zqstack $VERSION ($os/$arch)..."
base="https://github.com/$REPO/releases/download/$VERSION"
curl -fsSL -o "$tmp/$name.tar.gz" "$base/$name.tar.gz"
curl -fsSL -o "$tmp/checksums.txt" "$base/checksums.txt"

if command -v sha256sum >/dev/null 2>&1; then
  actual="$(sha256sum "$tmp/$name.tar.gz" | cut -d' ' -f1)"
else
  actual="$(shasum -a 256 "$tmp/$name.tar.gz" | cut -d' ' -f1)"
fi
expected="$(awk -v f="$name.tar.gz" '$2 == f || $2 == "*" f { print $1; exit }' "$tmp/checksums.txt")"
if [ -z "$expected" ] || [ "$actual" != "$expected" ]; then
  echo "checksum mismatch for $name.tar.gz" >&2
  exit 1
fi

tar -xzf "$tmp/$name.tar.gz" -C "$tmp"

mkdir -p "$BINDIR" 2>/dev/null || true
if [ -w "$BINDIR" ]; then
  install "$tmp/$name/zqstack" "$BINDIR/zqstack"
else
  echo "$BINDIR is not writable, using sudo..."
  sudo install "$tmp/$name/zqstack" "$BINDIR/zqstack"
fi

echo "Installed to $BINDIR/zqstack"
"$BINDIR/zqstack" version
