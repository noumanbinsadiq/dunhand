#!/bin/sh
# Double-click to uninstall Dunhand.
cd "$(dirname "$0")" || exit 1
./scripts/uninstall.sh
echo
printf "Press Enter to close this window. "
read _
