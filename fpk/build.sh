#!/usr/bin/env bash
# Builds a fnOS .fpk package. Requires Go; fnpack is used when available so the
# package gets the official layout (and signature support).
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
VERSION="${VERSION:-1.0.0}"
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
echo "→ building nacre $VERSION for linux/$ARCH"
( cd "$ROOT" && CGO_ENABLED=0 GOOS=linux GOARCH="$ARCH" \
  go build -trimpath -ldflags "-s -w -X main.version=$VERSION" \
  -o "$WORK/app/bin/nacre" ./cmd/nacre )
chmod +x "$WORK/app/bin/nacre" "$WORK"/cmd/*

FPK="$OUT/nacre_${VERSION}_${PLATFORM}.fpk"
if command -v fnpack >/dev/null 2>&1; then
  ( cd "$WORK" && fnpack build --nosign )
  find "$WORK" -maxdepth 3 -name '*.fpk' -print0 | while IFS= read -r -d '' f; do mv "$f" "$FPK"; done
  echo "✓ $FPK"
else
  ( cd "$WORK" && tar -czf "$FPK" . )
  echo "✓ $FPK"
  echo
  echo "注意：当前机器未安装 fnpack，生成的是未签名归档，仅供本地检查。"
  echo "正式安装包请安装 fnpack 后重新执行本脚本："
  echo "  fnpack build --nosign"
  echo "发布到应用中心前需要用开发者证书签名（fnpack build）。"
fi
