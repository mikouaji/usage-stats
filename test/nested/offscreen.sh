#!/usr/bin/env bash
# A saved position that is on no screen (an unplugged monitor, or an old
# XWayland-scaled value) is ignored and KWin places the window.
set -u
APP="$1"
source "$(dirname "$0")/lib.sh"
exec > "$OUT/offscreen.log" 2>&1
write_config '{"settings":{"refreshMinutes":3,"alwaysOnTop":true,"allDesktops":true},"window":{"visible":true,"hasState":true,"x":5776,"y":655}}'
"$APP" > "$OUT/app.log" 2>&1 &
APP_PID=$!
sleep 8
inspect offscreen
kill "$APP_PID"; wait "$APP_PID" 2>/dev/null
write_config '{"settings":{"refreshMinutes":3,"alwaysOnTop":true,"allDesktops":true},"window":{"visible":true,"hasState":true,"x":700,"y":400}}'
"$APP" >> "$OUT/app.log" 2>&1 &
APP_PID=$!
sleep 8
inspect onscreen
kill "$APP_PID"; wait "$APP_PID" 2>/dev/null
echo done
