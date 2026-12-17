# M30 Cloud

Go server (`server/`) + React/Vite UI (`web/`, embedded in the binary), running on a rooted Samsung M30 in a Debian
chroot. Read [PROGRESS.md](PROGRESS.md) first: it holds the setup, decisions and gotchas.

## Rules
- **This repo is public:** never commit credentials, Tailscale (100.x) IPs, `data/`, or contents of the phone's logs.
- Commit and push to master when a piece is finished and tested.
- The app is opened over plain HTTP: no `crypto.randomUUID`, `navigator.clipboard` or other secure-context-only API
  without a fallback.

## Deploying: push to master
`.github/workflows/phone-build.yml` runs `go test`, builds the arm64 binary and publishes it to the `phone` release.
Within about 5 minutes the phone installs it (`deploy/phone/m30-sync`), restarts the app, and rolls back if
`/healthz` doesn't pass within 3 minutes (that build is then not retried).
Before pushing, if Go and Node are available: `cd web && npm ci && npm run build`, then `cd server && go test ./...`.
Only the `m30cloud` binary updates this way. Changes to `deploy/phone/*` (m30-start, m30-boot.sh, m30-sync, ...)
reach the phone only through `./deploy/deploy.sh` from the PC over USB: tell the owner when a change needs that.

## Reading the phone's logs
Every 5 minutes (when something changed; otherwise every 30) the phone force-pushes one commit to the **private**
repo `unixir/m30-logs`: `status.txt` (running build commit, failed build, healthz, memory, disk, processes) and the
last 400 lines of `m30cloud.log`, `tailscaled.log`, `jobhunter.log`, `boot.log`, `mini.log`, `m30-sync.log`.
Add that repo to the session, then `git clone --depth 1 https://github.com/unixir/m30-logs` (re-clone or
`git fetch && git reset --hard origin/main` for a newer snapshot; history is rewritten each time).
To confirm a change is live, wait until `status.txt` shows your commit as the running build.
