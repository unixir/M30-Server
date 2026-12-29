#!/usr/bin/env bash
# Puts back the app that ran before the last USB deploy (deploy.sh keeps it), over USB. Run again to undo.
#   ./deploy/rollback.sh        the app only
#   ./deploy/rollback.sh --db   the app and the database as it was at that deploy (loses what was saved since)
# Without USB: GitHub > Actions > "Phone stable / rollback" > Run workflow.
set -euo pipefail
export MSYS_NO_PATHCONV=1
DB=0; [ "${1:-}" = --db ] && DB=1
adb shell 'su -c "
  B=/data/debian/usr/local/bin; S=/data/srv
  [ -f \$B/m30cloud.usbprev ] || { echo no earlier version is kept; exit 1; }
  pkill -x m30-start; pkill -x m30-sync; pkill -x m30cloud; sleep 3
  mv \$B/m30cloud \$B/m30cloud.swap && mv \$B/m30cloud.usbprev \$B/m30cloud && mv \$B/m30cloud.swap \$B/m30cloud.usbprev
  bad=\$(cat \$S/m30-version); cat \$S/m30-version.usbprev > \$S/m30-version; echo \$bad > \$S/m30-version.usbprev; echo \$bad > \$S/m30-version.bad
  if [ '"$DB"' = 1 ] && [ -f \$S/m30/backup/m30cloud.db ]; then
    mkdir -p \$S/m30/backup/replaced && mv \$S/m30/m30cloud.db* \$S/m30/backup/replaced/ && cp -p \$S/m30/backup/m30cloud.db* \$S/m30/
  fi
  chroot /data/debian /bin/bash -c /usr/local/bin/m30-start >> \$S/boot.log 2>&1 &"'
for _ in $(seq 20); do
  sleep 3
  if adb shell 'su -c "curl -s -m 5 http://127.0.0.1:8080/healthz || chroot /data/debian /usr/bin/curl -s -m 5 http://127.0.0.1:8080/healthz"' 2>/dev/null | grep -q '^ok'; then
    echo "Rolled back: the app is up on $(adb shell 'su -c "cat /data/srv/m30-version"')"; exit 0
  fi
done
echo "The app did not answer /healthz within a minute: see /data/srv/m30cloud.log" >&2; exit 1
