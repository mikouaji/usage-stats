#!/usr/bin/env bash
# Changes the scale of the screen while the app runs, as when the window is
# dragged to another monitor. The app must draw at the new scale, and must
# not take the sizes that KWin rounds for a resize by the user.
# Screenshots: shot-<scale>.png
set -u
APP="$1"
source "$(dirname "$0")/lib.sh"
exec > "$OUT/scale.log" 2>&1

write_config '{"settings":{"refreshMinutes":3,"alwaysOnTop":true,"allDesktops":true},"window":{"visible":true,"hasState":true,"x":20,"y":20}}'
"$APP" > "$OUT/app.log" 2>&1 &
APP_PID=$!
sleep 6
output=$(kscreen-doctor -o | sed 's/\x1b\[[0-9;]*m//g' | awk '/Output/ {print $3; exit}')
for scale in 1.75 1.25 2 1; do
  kscreen-doctor "output.$output.scale.$scale"
  sleep 2
  inspect "scale-$scale"
  spectacle -b -n -f -o "$OUT/full-$scale.png"
  sleep 3
  # The desktop around the window is one flat colour.
  magick "$OUT/full-$scale.png" -trim +repage "$OUT/shot-$scale.png"
  echo "$scale: $(magick identify -format '%wx%h' "$OUT/shot-$scale.png")"
done
echo "saved sizes (should be none): $(grep -c '"normal": {' "$XDG_CONFIG_HOME/usage-stats/config.json")"
kill "$APP_PID"; wait "$APP_PID" 2>/dev/null
echo done
