# Helpers for scenarios that run inside the nested KWin. Source this file.
# Needs OUT_DIR (set by run.sh) and the app path as $1 of the scenario.

OUT="${OUT_DIR:?}"

kw() { gdbus call --session --dest org.kde.KWin "$@"; }

# inspect TAG: prints the app window's KWin state into the journal as
# "INSPECT TAG ...", and "INSPECT TAG none" when no window is mapped.
inspect() {
  local js="$OUT/inspect-$1.js"
  cat > "$js" <<EOF
let n = 0;
for (const w of workspace.windowList()) {
  if (w.resourceName !== "usage-stats") continue;
  n++;
  const f = w.frameGeometry;
  print("INSPECT $1 desk=" + workspace.currentDesktop.name + " all=" + w.onAllDesktops +
        " on=" + w.desktops.map(d => d.name).join("+") + " above=" + w.keepAbove +
        " skipTaskbar=" + w.skipTaskbar + " skipSwitcher=" + w.skipSwitcher + " x=" + f.x + " y=" + f.y + " w=" + f.width + " h=" + f.height);
}
if (n === 0) print("INSPECT $1 none");
EOF
  local id
  id=$(kw --object-path /Scripting --method org.kde.kwin.Scripting.loadScript "$js" "inspect-$1" | tr -cd '0-9-')
  kw --object-path "/Scripting/Script$id" --method org.kde.kwin.Script.run >/dev/null
  sleep 0.3
  kw --object-path /Scripting --method org.kde.kwin.Scripting.unloadScript "inspect-$1" >/dev/null
}

# resize_to W H: resizes the app window the way a user drag would.
resize_to() {
  local js="$OUT/resize.js"
  cat > "$js" <<EOF
for (const w of workspace.windowList()) {
  if (w.resourceName !== "usage-stats") continue;
  const f = w.frameGeometry;
  w.frameGeometry = {x: f.x, y: f.y, width: $1, height: $2};
}
EOF
  local id
  id=$(kw --object-path /Scripting --method org.kde.kwin.Scripting.loadScript "$js" "resize" | tr -cd '0-9-')
  kw --object-path "/Scripting/Script$id" --method org.kde.kwin.Script.run >/dev/null
  sleep 0.3
  kw --object-path /Scripting --method org.kde.kwin.Scripting.unloadScript "resize" >/dev/null
}

# write_config JSON: the app's config.json for the next start.
write_config() {
  mkdir -p "$XDG_CONFIG_HOME/usage-stats"
  printf '%s' "$1" > "$XDG_CONFIG_HOME/usage-stats/config.json"
}

tray_item() { # sets SVC and ITEM_PATH of the first tray item
  local items item
  items=$(gdbus call --session --dest org.kde.StatusNotifierWatcher --object-path /StatusNotifierWatcher \
    --method org.freedesktop.DBus.Properties.Get org.kde.StatusNotifierWatcher RegisteredStatusNotifierItems)
  item=$(echo "$items" | grep -oE "[:.a-zA-Z0-9_-]+/[A-Za-z0-9_/]+" | head -1)
  SVC="${item%%/*}"; ITEM_PATH="/${item#*/}"
}
