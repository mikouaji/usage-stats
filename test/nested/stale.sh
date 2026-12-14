#!/usr/bin/env bash
# Claude rate limited: the previous numbers stay, marked with their age.
# Run with USAGE_STATS_FAKE=ratelimited. Screenshot: shot-stale.png
set -u
APP="$1"
source "$(dirname "$0")/lib.sh"
exec > "$OUT/stale.log" 2>&1
write_config '{"settings":{"refreshMinutes":3,"alwaysOnTop":true,"allDesktops":true},"window":{"visible":true,"hasState":true,"x":80,"y":60}}'
"$APP" > "$OUT/app.log" 2>&1 &
APP_PID=$!
sleep 8
spectacle -b -n -f -o "$OUT/shot-stale.png"; sleep 3
kill "$APP_PID"; wait "$APP_PID" 2>/dev/null
echo done
