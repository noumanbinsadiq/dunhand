#!/bin/sh
# Install Dunhand for the current macOS user: the binary, and Chrome's native-messaging host manifest.
# It changes nothing outside your home folder and needs no sudo.
set -eu
cd "$(dirname "$0")/.."
[ "$(uname -s)" = Darwin ] || { echo "Dunhand is macOS-only."; exit 1; }
EXT_ID=ihphajbkolhigclhmamkeefkdmkhbleb
DEST="$HOME/.dunhand/bin"
HOSTS="$HOME/Library/Application Support/Google/Chrome/NativeMessagingHosts"
mkdir -p "$DEST"
if [ -d cmd/dunhand ] && command -v go >/dev/null 2>&1; then
  echo "Building from source with $(go version | cut -d' ' -f3)…"
  CGO_ENABLED=0 go build -trimpath -o "$DEST/dunhand.new" ./cmd/dunhand
elif [ -f dist/dunhand ]; then
  echo "Using the prebuilt dist/dunhand (unsigned developer preview)."
  cp dist/dunhand "$DEST/dunhand.new"
else
  echo "Install Go 1.24+ (https://go.dev/dl/) or run scripts/build.sh first."; exit 1
fi
chmod 755 "$DEST/dunhand.new"
# Downloaded files carry macOS's quarantine flag; clear it on the one binary we install so Claude can start it.
xattr -d com.apple.quarantine "$DEST/dunhand.new" 2>/dev/null || true
mv "$DEST/dunhand.new" "$DEST/dunhand"
mkdir -p "$HOSTS"
cat > "$HOSTS/com.dunhand.host.json" <<JSON
{
  "name": "com.dunhand.host",
  "description": "Dunhand",
  "path": "$DEST/dunhand",
  "type": "stdio",
  "allowed_origins": ["chrome-extension://$EXT_ID/"]
}
JSON
chmod 644 "$HOSTS/com.dunhand.host.json"
"$DEST/dunhand" version
cat <<STEPS

Installed: $DEST/dunhand
Chrome host: $HOSTS/com.dunhand.host.json

Three steps left:
 1. Chrome: open chrome://extensions, turn on Developer mode, click "Load unpacked" and pick
    $(pwd)/extension
    (extension id must read $EXT_ID). Do this in each Chrome profile Dunhand should use.
 2. Claude Desktop: double-click dunhand.mcpb (in the release folder, or dist/dunhand.mcpb after scripts/build.sh) and click Install.
    Claude Code / Cowork instead: add this folder as a plugin (it has .claude-plugin/plugin.json).
 3. Test with one prompt: "Use Dunhand to open https://example.com and tell me what links are on the page."
    Approve the dialog. To stop everything at any time: $DEST/dunhand stop
STEPS
