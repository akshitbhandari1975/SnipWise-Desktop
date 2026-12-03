#!/usr/bin/env bash
# Builds a SnipWise.exe that runs by double-click: the hosted API address and
# the Google Desktop OAuth client are baked in, and no local API, launcher
# script, or database credential is bundled. Values come from your
# environment and are never committed:
#   SNIPWISE_RELEASE_API_URL=https://snipwise-api.fly.dev
#   SNIPWISE_RELEASE_GOOGLE_CLIENT_ID=...apps.googleusercontent.com
#   SNIPWISE_RELEASE_GOOGLE_CLIENT_SECRET=...
#   SNIPWISE_RELEASE_VERSION=0.2.1   (optional)
# For a clipboard-only beta while Google consent is pending, set
# SNIPWISE_RELEASE_LOCAL_ONLY=1 and omit the API/OAuth values.
set -euo pipefail
repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$repo_root"
: "${SNIPWISE_UPDATE_PUBLIC_KEY:?generate and set SNIPWISE_UPDATE_PUBLIC_KEY before packaging an updater-enabled release}"
: "${SNIPWISE_UPDATE_REPOSITORY:?set SNIPWISE_UPDATE_REPOSITORY to a publicly readable GitHub owner/repo}"
[[ "$SNIPWISE_UPDATE_PUBLIC_KEY" =~ ^[A-Za-z0-9+/]{43}=$ ]] || { echo "Invalid Ed25519 update public key" >&2; exit 1; }
[[ "$SNIPWISE_UPDATE_REPOSITORY" =~ ^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$ ]] || { echo "Invalid GitHub update repository" >&2; exit 1; }
update_feed_url="https://api.github.com/repos/$SNIPWISE_UPDATE_REPOSITORY/releases?per_page=20"
if command -v curl >/dev/null 2>&1; then
  curl --fail --silent --show-error --location --output /dev/null "$update_feed_url" || { echo "Update release feed is not publicly readable: $update_feed_url" >&2; exit 1; }
fi
local_only="${SNIPWISE_RELEASE_LOCAL_ONLY:-0}"
[[ "$local_only" == 0 || "$local_only" == 1 ]] || { echo "SNIPWISE_RELEASE_LOCAL_ONLY must be 0 or 1" >&2; exit 1; }
if [[ "$local_only" == 1 ]]; then
  release_api_url=""
  google_client_id=""
  google_client_secret=""
else
  : "${SNIPWISE_RELEASE_API_URL:?set SNIPWISE_RELEASE_API_URL to the hosted API (https://...)}"
  : "${SNIPWISE_RELEASE_GOOGLE_CLIENT_ID:?set SNIPWISE_RELEASE_GOOGLE_CLIENT_ID}"
  : "${SNIPWISE_RELEASE_GOOGLE_CLIENT_SECRET:?set SNIPWISE_RELEASE_GOOGLE_CLIENT_SECRET}"
  release_api_url="$SNIPWISE_RELEASE_API_URL"
  google_client_id="$SNIPWISE_RELEASE_GOOGLE_CLIENT_ID"
  google_client_secret="$SNIPWISE_RELEASE_GOOGLE_CLIENT_SECRET"
  [[ "$release_api_url" =~ ^https://[^/@[:space:]]+/?$ ]] || { echo "Release API must be a public HTTPS origin with no credentials or path" >&2; exit 1; }
  case "$release_api_url" in
    *localhost*|*127.0.0.1*|*0.0.0.0*|*.local|*.local/) echo "Release API cannot point to a local test server" >&2; exit 1 ;;
  esac
  [[ "$google_client_id" =~ ^[A-Za-z0-9_-]+\.apps\.googleusercontent\.com$ ]] || { echo "Invalid Google Desktop OAuth client ID" >&2; exit 1; }
fi
version="${SNIPWISE_RELEASE_VERSION:-0.2.0}"
[[ "$version" =~ ^[0-9]{1,9}\.[0-9]{1,9}\.[0-9]{1,9}$ ]] || { echo "Invalid release version" >&2; exit 1; }
if command -v bun >/dev/null 2>&1; then bun_cmd=bun
elif command -v bun.exe >/dev/null 2>&1; then bun_cmd=bun.exe
else echo "Bun is required to build the UI" >&2; exit 1
fi
# WSL forwards custom variables to Windows executables only through WSLENV.
# Without this, bun.exe silently builds account/sync UI into a local-only bundle.
if [[ "$bun_cmd" == *.exe ]]; then
  export WSLENV="${WSLENV:+$WSLENV:}VITE_SNIPWISE_LOCAL_ONLY"
fi
VITE_SNIPWISE_LOCAL_ONLY="$local_only" "$bun_cmd" run --cwd apps/agent-ui build
bundle="$repo_root/dist/SnipWise-$version"
[[ ! -e "$bundle" ]] || { echo "Release bundle already exists: $bundle (choose a new version or move it yourself)" >&2; exit 1; }
mkdir -p "$repo_root/dist"
stage="$(mktemp -d "$repo_root/dist/.snipwise-release.XXXXXX")"
trap 'rm -rf "$stage"' EXIT
mkdir -p "$stage/www"
cp -a apps/agent-ui/dist/. "$stage/www/"
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -tags snipwise_release -trimpath \
  -ldflags="-s -w -H windowsgui \
    -X github.com/snipwise/agent/internal/app.Version=$version \
    -X main.releaseAPIURL=$release_api_url \
    -X main.releaseGoogleClientID=$google_client_id \
    -X main.releaseGoogleClientSecret=$google_client_secret \
    -X main.releaseUpdatePublicKey=$SNIPWISE_UPDATE_PUBLIC_KEY \
    -X main.releaseUpdateFeedURL=$update_feed_url \
    -X main.releaseLocalOnly=$local_only" \
  -o "$stage/SnipWise.exe" ./agent/cmd/snipwise-agent
[[ -s "$stage/SnipWise.exe" && -s "$stage/www/index.html" ]] || { echo "Release bundle is incomplete" >&2; exit 1; }
if rg -a -q 'postgres(ql)?://|SNIPWISE_DATABASE_URL|neon\.tech' "$stage"; then
  echo "Release bundle contains a database-related string; inspect locally before packaging" >&2
  exit 1
fi
mv "$stage" "$bundle"
trap - EXIT
echo "Local production bundle: $bundle (portable, unsigned)"
