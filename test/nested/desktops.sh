#!/usr/bin/env bash
# Adds a second virtual desktop, then checks where KWin puts the window in
# "all desktops" mode and in "one desktop" mode.
set -u
APP="$1"
source "$(dirname "$0")/lib.sh"
exec > "$OUT/desktops.log" 2>&1

kw --object-path /VirtualDesktopManager --method org.kde.KWin.VirtualDesktopManager.createDesktop 1 "Desktop 2" >/dev/null
sleep 1

run() { # allDesktops desktop-number-to-switch-to-first
  write_config "{\"settings\":{\"refreshMinutes\":3,\"alwaysOnTop\":true,\"allDesktops\":$1},\"window\":{\"visible\":true,\"hasState\":true,\"x\":300,\"y\":120}}"
  if [ -n "$2" ]; then kw --object-path /KWin --method org.kde.KWin.setCurrentDesktop "$2" >/dev/null; sleep 0.5; fi
  "$APP" >> "$OUT/app.log" 2>&1 &
  APP_PID=$!
  sleep 8
  inspect "all-$1"
  kill "$APP_PID"; wait "$APP_PID" 2>/dev/null
}

run true ""
run false 2
echo "pinned desktop saved: $(grep -o '"desktopId": "[^"]*"' "$XDG_CONFIG_HOME/usage-stats/config.json")"

# Restart while on desktop 1: the window goes back to desktop 2, where it
# was pinned (the config keeps the saved desktop id).
kw --object-path /KWin --method org.kde.KWin.setCurrentDesktop 1 >/dev/null; sleep 0.5
"$APP" >> "$OUT/app.log" 2>&1 &
APP_PID=$!
sleep 8
inspect restart-on-desktop-1
kill "$APP_PID"; wait "$APP_PID" 2>/dev/null
echo done
