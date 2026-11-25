#!/bin/sh
set -eu

TARGET=${1:-/tmp/zapretify-openwrt}
LINK=/usr/bin/zapretify

if [ ! -x "$TARGET" ]; then
    echo "Zapretify executable not found: $TARGET" >&2
    exit 1
fi
if [ -L "$LINK" ] || [ ! -e "$LINK" ]; then
    ln -sfn "$TARGET" "$LINK"
else
    echo "$LINK already exists and is not a symlink; refusing to replace it" >&2
    exit 1
fi

echo "$LINK -> $TARGET"
