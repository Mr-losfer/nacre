#!/usr/bin/env bash
# Materialises the packaged icons from the checked-in base64 copies so the
# repository stays free of binary blobs.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
DEST="${1:-$ROOT/fpk}"

decode() {
  if base64 -d </dev/null >/dev/null 2>&1; then base64 -d; else base64 -D; fi
}

mkdir -p "$DEST/app/ui/images"
decode < "$ROOT/assets/icon-256.png.b64" > "$DEST/ICON_256.PNG"
decode < "$ROOT/assets/icon-64.png.b64" > "$DEST/ICON.PNG"
cp "$DEST/ICON_256.PNG" "$DEST/app/ui/images/icon_256.png"
cp "$DEST/ICON.PNG" "$DEST/app/ui/images/icon_64.png"
