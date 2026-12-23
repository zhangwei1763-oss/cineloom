#!/usr/bin/env bash
set -euo pipefail

# Build CineLoom Commercial macOS desktop binary (with -tags "desktop,production,commercial")
# and package it into dist/CineLoom-Commercial.app by cloning the existing CineLoom.app bundle
# structure (so open-source /Users/liuyanbo/Applications/CineLoom.app stays untouched).

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
TEMPLATE_APP="${CINELOOM_TEMPLATE_APP:-$HOME/Applications/CineLoom.app}"
OUT_APP="${1:-$ROOT_DIR/dist/CineLoom-Commercial.app}"

VERSION_VALUE="$(tr -d '[:space:]' < "$ROOT_DIR/VERSION")"
COMMIT_VALUE="$(git -C "$ROOT_DIR" rev-parse --short HEAD 2>/dev/null || echo unknown)"
BUILD_TIME="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
UPDATER_PUB="$(tr -d '[:space:]' < "$ROOT_DIR/desktop-update.pub")"

LICENSE_SERVER_URL="${CINELOOM_LICENSE_SERVER_URL:-https://jiying.work/cl-license}"
LICENSE_PUB_KEY="${CINELOOM_LICENSE_PUB_KEY:-JZwaOnlIMNgaREeGaDfUUsBgeKKGBYIZXkJ7Bvtw6Mw=}"
LICENSE_WECHAT="${CINELOOM_LICENSE_WECHAT:-FNjj_11}"
COMMERCIAL_FEED_URL="${CINELOOM_COMMERCIAL_FEED_URL:-https://jiying.work/cl-license/updates/darwin-arm64/desktop-update.json}"

echo "[1/3] Building frontend (web/dist -> backend/cmd/desktop/frontend/dist)..."
(cd "$ROOT_DIR/web" && bun run build:desktop)
rm -rf "$ROOT_DIR/backend/cmd/desktop/frontend/dist"
mkdir -p "$ROOT_DIR/backend/cmd/desktop/frontend/dist"
cp -R "$ROOT_DIR/web/dist/." "$ROOT_DIR/backend/cmd/desktop/frontend/dist/"

echo "[2/3] Compiling commercial macOS desktop binary..."
LDFLAGS="-s -w"
LDFLAGS="$LDFLAGS -X infinite-canvas/backend/internal/buildinfo.Version=$VERSION_VALUE"
LDFLAGS="$LDFLAGS -X infinite-canvas/backend/internal/buildinfo.Commit=$COMMIT_VALUE"
LDFLAGS="$LDFLAGS -X infinite-canvas/backend/internal/buildinfo.BuildTime=$BUILD_TIME"
LDFLAGS="$LDFLAGS -X infinite-canvas/backend/internal/license.ServerURL=$LICENSE_SERVER_URL"
LDFLAGS="$LDFLAGS -X infinite-canvas/backend/internal/license.PublicKeyBase64=$LICENSE_PUB_KEY"
LDFLAGS="$LDFLAGS -X infinite-canvas/backend/internal/license.WeChatID=$LICENSE_WECHAT"
if [[ -n "$UPDATER_PUB" ]]; then
  LDFLAGS="$LDFLAGS -X infinite-canvas/backend/internal/desktopupdate.FeedURL=$COMMERCIAL_FEED_URL"
  LDFLAGS="$LDFLAGS -X infinite-canvas/backend/internal/desktopupdate.PublicKey=$UPDATER_PUB"
fi

TMP_BIN="$ROOT_DIR/dist/.CineLoom-commercial-bin"
mkdir -p "$ROOT_DIR/dist"
(
  cd "$ROOT_DIR/backend"
  CGO_ENABLED=1 \
  CGO_LDFLAGS="-framework UniformTypeIdentifiers" \
  GOTOOLCHAIN=auto \
  go build -trimpath -tags "desktop,production,commercial" -ldflags "$LDFLAGS" -o "$TMP_BIN" ./cmd/desktop
)

if [[ -d "$TEMPLATE_APP" ]]; then
  echo "[3/3] Packaging $OUT_APP from template $TEMPLATE_APP..."
  rm -rf "$OUT_APP"
  cp -R "$TEMPLATE_APP" "$OUT_APP"
  cp "$TMP_BIN" "$OUT_APP/Contents/MacOS/CineLoom"
  chmod +x "$OUT_APP/Contents/MacOS/CineLoom"
  rm -f "$TMP_BIN"
  codesign --force --deep --sign - "$OUT_APP" >/dev/null 2>&1 || true
  echo "Done! Commercial app ready at: $OUT_APP"
else
  echo "[3/3] Template app not found ($TEMPLATE_APP); keeping standalone binary at: $TMP_BIN"
fi
