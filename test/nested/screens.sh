#!/usr/bin/env bash
# Screenshots for the README, with sample data: the full view, compact mode
# and a rate-limited Claude. Each is cropped to the window and saved as
# $OUT_DIR/readme-*.png. Run through `wails3 task screenshots`.
set -u
APP="$1"
source "$(dirname "$0")/lib.sh"
exec > "$OUT/screens.log" 2>&1

shoot() { # name compact fake-mode
  write_config "{\"settings\":{\"refreshMinutes\":3,\"alwaysOnTop\":true,\"allDesktops\":true,\"compact\":$2},\"window\":{\"visible\":true,\"hasState\":true,\"x\":40,\"y\":40}}"
  USAGE_STATS_FAKE="$3" "$APP" >> "$OUT/app.log" 2>&1 &
  local pid=$!
  sleep 8
  spectacle -b -n -f -o "$OUT/full-$1.png"
  sleep 3
  kill "$pid"; wait "$pid" 2>/dev/null
  # The desktop around the window is one flat colour, so trimming leaves
  # exactly the window.
  magick "$OUT/full-$1.png" -trim +repage "$OUT/readme-$1.png"
  echo "$1: $(magick identify -format '%wx%h' "$OUT/readme-$1.png")"
}

shoot full false 1
shoot compact true 1
shoot ratelimited false ratelimited
echo done
