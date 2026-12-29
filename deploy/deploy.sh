#!/usr/bin/env bash
# Build on the PC and install on the phone over USB (adb, phone rooted, no network needed):
#   ./deploy/deploy.sh
# Needs: Node + npm, Go, adb. Restarts only m30cloud's supervisor; sshd and tailscaled keep running.
set -euo pipefail
export MSYS_NO_PATHCONV=1                       # Git Bash on Windows: don't rewrite /data/... paths
[ -d "/c/Program Files/Go/bin" ] && PATH="$PATH:/c/Program Files/Go/bin"
cd "$(dirname "$0")/.."
OUT=$(mktemp -d)
win() { cygpath -m "$1" 2>/dev/null || echo "$1"; }   # adb.exe wants Windows paths

(cd web && npm ci --silent && npm run build)        # writes server/internal/webui/dist, embedded in the binary
# The career coach's C# checker, embedded too; without the .NET SDK the app says C# can't be checked.
if command -v dotnet >/dev/null; then (cd server/cscheck && dotnet publish -c Release -o ../internal/career/cscheck --nologo -v q); else echo "No .NET SDK: building without the C# checker"; fi
(cd server && go test ./... && CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags="-s -w" -o "$(win "$OUT")/m30cloud" ./cmd/m30cloud)

# The GitHub build current now is older than this one (or the same): m30-sync must not swap it in.
REL_NOW=$(curl -sfL -m 20 https://github.com/unixir/M30-Server/releases/download/phone/version || true)
adb push "$(win "$OUT/m30cloud")" /data/local/tmp/m30cloud
adb push "$(win deploy/phone/m30-start)" /data/local/tmp/m30-start
adb push "$(win deploy/phone/m30-boot.sh)" /data/local/tmp/m30-boot.sh
adb push "$(win deploy/phone/m30-mini.sh)" /data/local/tmp/m30-mini.sh
adb push "$(win deploy/phone/m30-sync)" /data/local/tmp/m30-sync
adb push "$(win deploy/phone/m30-battery.sh)" /data/local/tmp/m30-battery.sh
adb push "$(win deploy/phone/low-battery.wav)" /data/local/tmp/low-battery.wav
# Stop first: the running binary can't be overwritten ("Text file busy"). The supervisor is killed with it.
adb shell 'su -c "
  pkill -x m30-start; pkill -x m30-sync; pkill -x m30cloud; sleep 3
  B=/data/debian/usr/local/bin
  # For rollback.sh: the app that ran until now and the database as it is with the app stopped.
  if [ -f \$B/m30cloud ]; then
    cp -p \$B/m30cloud \$B/m30cloud.usbprev && cp /data/srv/m30-version /data/srv/m30-version.usbprev
    mkdir -p /data/srv/m30/backup && rm -f /data/srv/m30/backup/m30cloud.db* && cp -p /data/srv/m30/m30cloud.db* /data/srv/m30/backup/ || {
      echo Backup failed, nothing was installed: starting the app as it was
      chroot /data/debian /bin/bash -c /usr/local/bin/m30-start >> /data/srv/boot.log 2>&1 &
      exit 1; }
  fi
  cp /data/local/tmp/m30cloud \$B/m30cloud && cp /data/local/tmp/m30-start \$B/m30-start && chmod 755 \$B/m30cloud \$B/m30-start
  cp /data/local/tmp/m30-sync \$B/m30-sync && chmod 755 \$B/m30-sync
  echo '"$(git rev-parse HEAD)"' > /data/srv/m30-version && echo '"$REL_NOW"' > /data/srv/m30-version.usb
  cp /data/local/tmp/m30-boot.sh /data/adb/service.d/m30-boot.sh && chmod 755 /data/adb/service.d/m30-boot.sh
  # US-1 Mini: restart its loop, and the model only when the launcher changed (reloading takes a while)
  cmp -s /data/local/tmp/m30-mini.sh /data/adb/m30-mini.sh || { kill \$(cat /data/srv/models/mini.pid 2>/dev/null) 2>/dev/null; pkill -x llama-server; }
  cp /data/local/tmp/m30-mini.sh /data/adb/m30-mini.sh && chmod 755 /data/adb/m30-mini.sh && mkdir -p /data/srv/models
  kill -0 \$(cat /data/srv/models/mini.pid 2>/dev/null) 2>/dev/null || { sh /data/adb/m30-mini.sh >/dev/null 2>&1 & }
  # low-battery alarm: restart its loop with the new script
  # ^sh: only the loop itself. This whole script is one su command line that names the file too, and must not kill itself.
  pkill -f ^sh./data/adb/m30-battery.sh; cp /data/local/tmp/m30-battery.sh /data/adb/m30-battery.sh && cp /data/local/tmp/low-battery.wav /data/adb/low-battery.wav && chmod 755 /data/adb/m30-battery.sh
  { sh /data/adb/m30-battery.sh >/dev/null 2>&1 & }
  rm /data/local/tmp/m30-battery.sh /data/local/tmp/low-battery.wav
  rm /data/local/tmp/m30cloud /data/local/tmp/m30-start /data/local/tmp/m30-boot.sh /data/local/tmp/m30-mini.sh /data/local/tmp/m30-sync
  chroot /data/debian /bin/bash -c /usr/local/bin/m30-start >> /data/srv/boot.log 2>&1 &"'
rm -rf "$OUT"
sleep 12
adb shell 'su -c "netstat -tlnp | grep m30cloud"' && echo "Deployed. Reach it over Tailscale at http://<tailscale-ip>:8080"
