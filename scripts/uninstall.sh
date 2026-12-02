#!/bin/sh
# Remove Dunhand's binary, Chrome host manifest and (with --all) its settings and activity log.
set -eu
rm -f "$HOME/Library/Application Support/Google/Chrome/NativeMessagingHosts/com.dunhand.host.json"
rm -f "$HOME/.dunhand/bin/dunhand"
rmdir "$HOME/.dunhand/bin" "$HOME/.dunhand" 2>/dev/null || true
if [ "${1:-}" = "--all" ]; then
  rm -rf "$HOME/Library/Application Support/Dunhand"
  echo "Removed settings, allowances and activity log."
else
  echo "Kept settings and activity log in ~/Library/Application Support/Dunhand (use --all to remove)."
fi
echo "Removed. Also remove the Dunhand extension in chrome://extensions and the extension in Claude Desktop."
