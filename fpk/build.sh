#!/usr/bin/env bash
# Builds a fnOS .fpk package. Requires Go; fnpack is used when available so the
# package gets the official layout, and signed when a developer certificate is
# present in ./certs (or via CERT / KEY).
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
VERSION="${VERSION:-$(cat "$ROOT/VERSION" 2>/dev/null || echo 0.0.0)}"
ARCH="${ARCH:-amd64}"
PLATFORM="${PLATFORM:-}"
if [ -z "$PLATFORM" ]; then
  case "$ARCH" in
    amd64) PLATFORM=x86 ;;
    arm64) PLATFORM=arm ;;
    *) PLATFORM=x86 ;;
  esac
fi

OUT="$ROOT/dist"
WORK="$ROOT/.build/fpk-$ARCH"

rm -rf "$WORK"
mkdir -p "$WORK" "$OUT"
cp -a "$ROOT/fpk/." "$WORK/"
rm -rf "$WORK/build.sh"
bash "$ROOT/scripts/gen-icons.sh" "$WORK"

# manifest placeholders (portable: avoid sed -i differences between GNU/BSD)
sed -e "s/@@VERSION@@/$VERSION/g" -e "s/@@PLATFORM@@/$PLATFORM/g" "$WORK/manifest" > "$WORK/manifest.tmp"
mv "$WORK/manifest.tmp" "$WORK/manifest"

mkdir -p "$WORK/app/bin"
echo "→ building ls-ssh $VERSION for linux/$ARCH"
( cd "$ROOT" && CGO_ENABLED=0 GOOS=linux GOARCH="$ARCH" \
  go build -trimpath -ldflags "-s -w -X main.version=$VERSION" \
  -o "$WORK/app/bin/ls-ssh" ./cmd/ls-ssh )
chmod +x "$WORK/app/bin/ls-ssh" "$WORK"/cmd/*

PKG_NAME="$(sed -n 's/^appname=//p' "$WORK/manifest" | head -1 | tr -d '[:space:]')"
FPK="$OUT/${PKG_NAME:-ls-ssh}_${VERSION}_${PLATFORM}.fpk"
CERT="${CERT:-$ROOT/certs/developer.crt}"
KEY="${KEY:-$ROOT/certs/developer.key}"

if command -v fnpack >/dev/null 2>&1; then
  if [ "${NOSIGN:-0}" != "1" ] && [ -f "$CERT" ] && [ -f "$KEY" ]; then
    echo "→ signing with $(basename "$CERT")"
    ( cd "$WORK" && fnpack build --key "$KEY" --cert "$CERT" )
  else
    [ "${NOSIGN:-0}" = "1" ] || echo "！未找到证书（certs/developer.crt|key），改为无签名打包"
    ( cd "$WORK" && fnpack build --nosign )
  fi
  found="$(find "$WORK" -maxdepth 3 -name '*.fpk' -print -quit)"
  if [ -n "$found" ]; then
    mv "$found" "$FPK"
    echo "✓ $FPK"
  else
    echo "✗ fnpack 没有产出 .fpk" >&2
    exit 1
  fi
else
  ( cd "$WORK" && tar -czf "$FPK" . )
  echo "✓ $FPK"
  echo
  echo "注意：当前机器未安装 fnpack，生成的是未签名归档，仅供本地检查。"
  echo "正式安装包请安装 fnpack 后重新执行本脚本。"
fi
