#!/bin/sh
# Starts Dunhand's MCP server for Claude Code / Cowork plugins. The binary is installed by scripts/install.sh,
# because Chrome's native-messaging host must point at a fixed path outside the plugin folder.
if [ -x "$HOME/.dunhand/bin/dunhand" ]; then
  exec "$HOME/.dunhand/bin/dunhand" mcp
fi
echo "Dunhand is not installed yet: run scripts/install.sh from the Dunhand folder, then restart." >&2
exit 1
