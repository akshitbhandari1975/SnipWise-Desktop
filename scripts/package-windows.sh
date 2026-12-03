#!/usr/bin/env bash
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$repo_root"

if [ -n "${BUN_BIN:-}" ]; then
  bun_bin="$BUN_BIN"
elif command -v bun >/dev/null 2>&1; then
  bun_bin=bun
elif command -v bun.exe >/dev/null 2>&1; then
  bun_bin=bun.exe
else
  echo "Bun is required to build the embedded UI (set BUN_BIN if needed)" >&2
  exit 1
fi

"$bun_bin" run --cwd apps/agent-ui build
bundle_name="${SNIPWISE_BUNDLE_NAME:-SnipWise-Windows-Test}"
case "$bundle_name" in
  ""|*[!A-Za-z0-9_-]*) echo "Invalid bundle name" >&2; exit 1 ;;
esac
bundle="$repo_root/dist/$bundle_name"
rm -rf "$bundle/www"
mkdir -p "$bundle/www"
cp -a apps/agent-ui/dist/. "$bundle/www/"
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath \
  -ldflags="-s -w -H windowsgui -X github.com/snipwise/agent/internal/app.Version=0.1.1-test -X github.com/snipwise/agent/internal/platform/paths.DataDirName=SnipWise-Test" \
  -o "$bundle/SnipWise.exe" ./agent/cmd/snipwise-agent
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath \
  -ldflags="-s -w -X main.version=0.2.2-test" \
  -o "$bundle/SnipWise-API.exe" ./services/api/cmd/api
cp scripts/windows/Start-SnipWise-Test.ps1 scripts/windows/Start-SnipWise-Test.cmd scripts/windows/Reset-SnipWise-Test.cmd "$bundle/"
cp docs/WINDOWS-TEST-BUILD.md "$bundle/README.md"

if command -v zip >/dev/null 2>&1; then
  rm -f "$repo_root/dist/$bundle_name.zip"
  (cd "$repo_root/dist" && zip -qr "$bundle_name.zip" "$bundle_name")
fi
echo "Bundle: $bundle"
echo "ZIP: $repo_root/dist/$bundle_name.zip"
