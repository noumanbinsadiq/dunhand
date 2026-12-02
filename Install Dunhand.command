#!/bin/sh
# Double-click to install Dunhand.
cd "$(dirname "$0")" || exit 1
./scripts/install.sh
echo
printf "Press Enter to close this window. "
read _
