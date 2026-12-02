#!/bin/sh
# Build Dunhand for macOS (arm64 + amd64, joined into one universal binary) and pack dist/dunhand.mcpb.
# Runs on macOS or Linux with Go 1.24+. Needs Node only to validate/pack the .mcpb with the official CLI.
set -eu
cd "$(dirname "$0")/.."
VERSION=$(sed -n 's/^[[:space:]]*Version[[:space:]]*= "\(.*\)"/\1/p' cmd/dunhand/main.go)
rm -rf dist && mkdir -p dist/mcpb/server
for arch in arm64 amd64; do
  CGO_ENABLED=0 GOOS=darwin GOARCH=$arch go build -trimpath -ldflags "-s -w" -o "dist/dunhand-darwin-$arch" ./cmd/dunhand
done
go run ./tools/fatmacho -o dist/dunhand dist/dunhand-darwin-arm64 dist/dunhand-darwin-amd64
cp dist/dunhand dist/mcpb/server/dunhand
chmod 755 dist/mcpb/server/dunhand
sed "s/__VERSION__/$VERSION/" packaging/mcpb/manifest.json > dist/mcpb/manifest.json
cp LICENSE dist/mcpb/LICENSE
if command -v npx >/dev/null 2>&1; then
  npx -y @anthropic-ai/mcpb@2.1.2 validate dist/mcpb/manifest.json
  npx -y @anthropic-ai/mcpb@2.1.2 pack dist/mcpb dist/dunhand.mcpb
else
  (cd dist/mcpb && zip -qrX ../dunhand.mcpb manifest.json LICENSE server)
  echo "npx not found: packed with zip, not validated with the mcpb CLI"
fi
echo "built dist/dunhand (universal) and dist/dunhand.mcpb, version $VERSION"
