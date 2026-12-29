#!/bin/sh
# Refresh NullRoute DNS filter lists from a cron job or by hand.
#
#   scripts/update-lists.sh                 # build into lists/dist
#   scripts/update-lists.sh /srv/lists/dist # custom directory
#
# The server hot-reloads lists/dist within LISTS_RELOAD_INTERVAL (default 2m),
# and reloads immediately on SIGHUP / `systemctl reload nullroutedns`. After a
# reload it bumps rules_version for every profile and notifies clients over SSE
# so their local DNS caches flush.
set -eu

cd "$(dirname "$0")/.."
DIST="${1:-lists/dist}"
PYTHON="${PYTHON:-python3}"

"$PYTHON" lists/build_lists.py --dist "$DIST" --allow-partial

# Optional: ask the systemd unit to reload now (ignore when not installed).
if command -v systemctl >/dev/null 2>&1; then
  systemctl reload nullroutedns 2>/dev/null || true
fi
