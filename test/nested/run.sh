#!/usr/bin/env bash
# Runs a scenario against bin/usage-stats inside a nested, headless KWin
# (virtual framebuffer, own XWayland, own D-Bus session, scratch config).
# Nothing appears on the real desktop, and the real config and autostart
# entry are not touched.
#
#   test/nested/run.sh desktops   # all desktops vs. one desktop pinning
#   test/nested/run.sh tray       # tray click toggles, second instance, autostart
#   test/nested/run.sh menu       # tray menu checkboxes and Quit
#   test/nested/run.sh look       # screenshots (normal, compact), resize is remembered
#   test/nested/run.sh offscreen  # a saved position on no screen is ignored
#   test/nested/run.sh tooltip    # tray tooltip lines and the NewTitle signal
#   test/nested/run.sh scale      # drawing at 125%, 175% and 200%
#   USAGE_STATS_FAKE=ratelimited test/nested/run.sh stale   # previous numbers while rate limited
#
# KWin script output (INSPECT lines) goes to the user journal:
#   journalctl --user --since -5min | grep INSPECT
set -euo pipefail
scenario="${1:?scenario: desktops, tray or menu}"
here="$(cd "$(dirname "$0")" && pwd)"
app="$(cd "$here/../.." && pwd)/bin/usage-stats"
[ -x "$app" ] || { echo "build first: make" >&2; exit 1; }

work="$(mktemp -d -t usage-stats-nested.XXXXXX)"
mkdir -p "$work/cfg" "$work/out"
cat > "$work/session.sh" <<EOF
#!/usr/bin/env bash
OUT_DIR="$work/out" exec "$here/$scenario.sh" "$app"
EOF
chmod +x "$work/session.sh"

# KDE services that start inside the session, such as ksecretd, outlive it. Each
# holds memory and inotify instances, so stop everything that has the mark.
export USAGE_STATS_NESTED="$work"
cleanup() {
  local pids
  pids=$(grep -lzsFx "USAGE_STATS_NESTED=$work" /proc/[0-9]*/environ | cut -d/ -f3 | grep -vx "$$") || true
  [ -z "$pids" ] || kill $pids 2>/dev/null || true
}
trap cleanup EXIT

timeout 180 dbus-run-session -- env XDG_CONFIG_HOME="$work/cfg" \
  QT_LOGGING_RULES="kwin_scripting.debug=true;js.debug=true" \
  USAGE_STATS_FAKE="${USAGE_STATS_FAKE:-1}" kwin_wayland --virtual --xwayland --no-lockscreen --socket "wl-usage-stats-$$" \
  --width 1280 --height 800 --exit-with-session "$work/session.sh" > "$work/out/kwin.log" 2>&1

cat "$work/out/$scenario.log"
echo "logs: $work/out"
