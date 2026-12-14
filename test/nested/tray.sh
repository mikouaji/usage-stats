#!/usr/bin/env bash
# Clicks the tray icon the way the Plasma panel does (StatusNotifierItem
# Activate), launches a second instance, and checks the autostart entry.
set -u
APP="$1"
source "$(dirname "$0")/lib.sh"
exec > "$OUT/tray.log" 2>&1

kded6 > "$OUT/kded.log" 2>&1 &
sleep 3
write_config '{"settings":{"refreshMinutes":3,"alwaysOnTop":true,"allDesktops":true},"window":{"visible":true,"hasState":true,"x":200,"y":60}}'

"$APP" > "$OUT/app.log" 2>&1 &
APP_PID=$!
sleep 8
inspect start
tray_item
gdbus call --session --dest "$SVC" --object-path "$ITEM_PATH" --method org.freedesktop.DBus.Properties.Get org.kde.StatusNotifierItem ToolTip | cut -c1-120

click() { gdbus call --session --dest "$SVC" --object-path "$ITEM_PATH" --method org.kde.StatusNotifierItem.Activate 0 0 >/dev/null; sleep 2; }
click; inspect click1
echo "config after click 1: $(grep -o '"visible": [a-z]*' "$XDG_CONFIG_HOME/usage-stats/config.json")"
click; inspect click2
click; inspect click3

# A second launch exits and shows the running one.
"$APP" > "$OUT/app2.log" 2>&1
echo "second instance exit=$?"
sleep 2; inspect second-launch
echo "processes: $(pgrep -fc "^$APP")"

kill "$APP_PID"; wait "$APP_PID" 2>/dev/null
echo "autostart after SIGTERM (kept): $(ls "$XDG_CONFIG_HOME/autostart/" 2>&1)"
echo done
