#!/usr/bin/env bash
# Screenshots of the normal and compact views, and a resize that must be
# remembered. Screenshots land in $OUT_DIR (shot-normal.png, shot-compact.png).
set -u
APP="$1"
source "$(dirname "$0")/lib.sh"
exec > "$OUT/look.log" 2>&1

shot() { spectacle -b -n -f -o "$OUT/shot-$1.png"; sleep 3; }

write_config '{"settings":{"refreshMinutes":3,"alwaysOnTop":true,"allDesktops":true},"window":{"visible":true,"hasState":true,"x":80,"y":60}}'
"$APP" > "$OUT/app.log" 2>&1 &
APP_PID=$!
sleep 9
inspect normal
shot normal

# Drag-resize the window: the new size must be saved for the normal mode.
resize_to 420 300
sleep 2
inspect resized
kill "$APP_PID"; wait "$APP_PID" 2>/dev/null
echo "sizes after resize: $(grep -A8 '"sizes"' "$XDG_CONFIG_HOME/usage-stats/config.json" | tr -d ' \n')"

# Start again: the size and position come back.
"$APP" >> "$OUT/app.log" 2>&1 &
APP_PID=$!
sleep 8
inspect restored
kill "$APP_PID"; wait "$APP_PID" 2>/dev/null

# Compact mode, fitted to its content.
sed -i 's/"compact": false/"compact": true/' "$XDG_CONFIG_HOME/usage-stats/config.json"
"$APP" >> "$OUT/app.log" 2>&1 &
APP_PID=$!
sleep 9
inspect compact
shot compact
kill "$APP_PID"; wait "$APP_PID" 2>/dev/null
echo done
