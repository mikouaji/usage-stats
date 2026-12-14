#!/usr/bin/env bash
# The tray tooltip lists each service's 5-hour usage, and a change is
# announced with a signal Plasma reacts to (NewTitle), not only a property.
set -u
APP="$1"
source "$(dirname "$0")/lib.sh"
exec > "$OUT/tooltip.log" 2>&1
kded6 > "$OUT/kded.log" 2>&1 &
sleep 3
dbus-monitor --session "type='signal',interface='org.kde.StatusNotifierItem'" > "$OUT/signals.log" 2>&1 &
MON=$!
"$APP" > "$OUT/app.log" 2>&1 &
APP_PID=$!
sleep 8
tray_item
gdbus call --session --dest "$SVC" --object-path "$ITEM_PATH" --method org.freedesktop.DBus.Properties.Get org.kde.StatusNotifierItem ToolTip
echo "NewTitle signals: $(grep -c 'member=NewTitle' "$OUT/signals.log")"
kill "$MON" "$APP_PID"; wait "$APP_PID" 2>/dev/null
echo done
