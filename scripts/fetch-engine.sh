#!/bin/sh
set -eu

ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
. "$ROOT/engine.lock"
WORK="$ROOT/.engine"
ARCHIVE="$WORK/zapret.tar.gz"
mkdir -p "$WORK"

curl -fL "$ARCHIVE_URL" -o "$ARCHIVE"
if command -v shasum >/dev/null 2>&1; then
    actual=$(shasum -a 256 "$ARCHIVE" | awk '{print $1}')
else
    actual=$(sha256sum "$ARCHIVE" | awk '{print $1}')
fi
[ "$actual" = "$ARCHIVE_SHA256" ] || {
    echo "Zapret archive SHA-256 mismatch" >&2
    exit 1
}

tar -xzf "$ARCHIVE" -C "$WORK"
ENGINE=$(find "$WORK" -path '*/binaries/linux-arm64/nfqws' -type f | head -n 1)
[ -n "$ENGINE" ] || {
    echo "nfqws ARM64 was not found in the archive" >&2
    exit 1
}
if command -v shasum >/dev/null 2>&1; then
    actual=$(shasum -a 256 "$ENGINE" | awk '{print $1}')
else
    actual=$(sha256sum "$ENGINE" | awk '{print $1}')
fi
[ "$actual" = "$NFQWS_SHA256" ] || {
    echo "nfqws SHA-256 mismatch" >&2
    exit 1
}
cp "$ENGINE" "$WORK/nfqws-linux-arm64"
chmod 755 "$WORK/nfqws-linux-arm64"
echo "$WORK/nfqws-linux-arm64"
