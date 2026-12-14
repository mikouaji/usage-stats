#!/usr/bin/env bash
# Uses the tray menu (dbusmenu): unticks "Show on all desktops" and "Always
# on top", ticks "Compact", then picks Quit and checks the autostart entry.
set -u
APP="$1"
source "$(dirname "$0")/lib.sh"
exec > "$OUT/menu.log" 2>&1

kded6 > "$OUT/kded.log" 2>&1 &
sleep 3
kw --object-path /VirtualDesktopManager --method org.kde.KWin.VirtualDesktopManager.createDesktop 1 "Desktop 2" >/dev/null
rm -rf "$XDG_CONFIG_HOME/usage-stats"

"$APP" > "$OUT/app.log" 2>&1 &
sleep 8
inspect start

tray_item
menu=$(gdbus call --session --dest "$SVC" --object-path "$ITEM_PATH" --method org.freedesktop.DBus.Properties.Get org.kde.StatusNotifierItem Menu | grep -oE "/[A-Za-z0-9_/]+")
layout=$(gdbus call --session --dest "$SVC" --object-path "$menu" --method com.canonical.dbusmenu.GetLayout 0 '@i -1' '@as []')
idof() { echo "$layout" | grep -oE "\(([0-9]+), \{[^}]*'label': <'$1'>" | grep -oE '^\(([0-9]+)' | tr -d '('; }
click() { gdbus call --session --dest "$SVC" --object-path "$menu" --method com.canonical.dbusmenu.Event "$(idof "$1")" clicked '<0>' 0 >/dev/null; sleep 2; }

kw --object-path /KWin --method org.kde.KWin.setCurrentDesktop 2 >/dev/null; sleep 0.5
click "Show on all desktops"; inspect untick-all
click "Always on top"; inspect untick-top
click "Compact"; inspect compact
echo "saved sizes after Compact (should be none): $(grep -c '"compact": {' "$XDG_CONFIG_HOME/usage-stats/config.json")"
click "Compact"; inspect normal-again
grep -E '"(alwaysOnTop|allDesktops|compact)"' "$XDG_CONFIG_HOME/usage-stats/config.json"

click "Quit"; sleep 1
echo "running after Quit: $(pgrep -fc "^$APP")"
echo "autostart after Quit: $(ls "$XDG_CONFIG_HOME/autostart/" 2>&1 | grep -c usage-stats)"
echo done
