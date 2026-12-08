# M30 Home Cloud — Plan

> **Update 2026-12-08:** the Docker and custom-kernel parts of this plan were dropped. The app and Tailscale
> now run directly in the Debian chroot on the stock kernel (userspace networking). Everything else here
> (features, security, backups) still stands. For the current state read [PROGRESS.md](PROGRESS.md).

Turn the Samsung Galaxy M30 (SM-M305F) into an always-on Linux server: a personal Drive, a photo backup target for your iPhone 13 and S24 Ultra, a movie server for VLC, and a torrent queue. Everything runs as a Docker-based Go + React web app, reachable securely from anywhere.

> **Status (2026-12-06):** approved and in progress.
> - ✅ Step 0: no usable postmarketOS port (the A30 port is archived, uses the same downstream 4.4 kernel, and Wi-Fi is untested), so Option 2 it is.
> - ✅ Steps 1, 10, 11: Go backend (with tests) + React UI built, and tested end to end on the PC (`data/`).
> - ✅ Ready for the phone: `kernel/docker.config`, `kernel/build.sh`, `deploy/phone/*`, `Dockerfile`, `deploy/docker-compose.yml`.
> - ⏳ Waiting on you: stock firmware (step 2), Samsung kernel source (step 3), phone backup (step 5). Docker Desktop on the PC needs a reboot (it's stuck on stale socket files).
>
> **The phone will be completely wiped.** Back up anything you want to keep first (§8).

---

## 1. What I found on the phone (probed over ADB)

| Item | Value | What it means |
|---|---|---|
| Model / SoC | SM-M305F (`m30lte`, INS region), Exynos 7904, arm64 | 8 cores, fine for a server |
| RAM | 5.6 GB | Enough for Docker, the Go app and a torrent engine |
| Android / kernel | Android 10, firmware `M305FDDU8CVK1`, kernel **4.4.177** | Old kernel; we rebuild it (§2) |
| Storage | 111 GB, 48 GB used now. **No microSD card** | After the wipe, about 100 GB is usable. A microSD card is recommended for movies |
| Bootloader | Locked. `oem_unlock_supported=1` ✅, toggle currently off | **Can be unlocked** |
| Wi-Fi | 192.168.0.107 | |
| PC | Node 24 ✅, Git ✅, Go ❌ (I'll install it), Docker Desktop not verified | |

### Why the kernel has to change
The stock kernel (`/proc/config.gz`) is missing features Docker needs:

| Needed by Docker | Stock | | Already present ✅ |
|---|---|---|---|
| `OVERLAY_FS` (storage driver) | ❌ | | namespaces (pid/net/uts/ipc) |
| `VETH`, `BRIDGE` (container networking) | ❌ | | cgroups: memory, cpuset, freezer, sched, CFS bandwidth |
| `NETFILTER_XT_MATCH_ADDRTYPE` | ❌ | | iptables filter + NAT + masquerade, conntrack |
| `CGROUP_DEVICE`, `CGROUP_PIDS` | ❌ | | `TUN` (needed by Tailscale) |
| `POSIX_MQUEUE`, `USER_NS`, `DUMMY` | ❌ | | |

We build our own kernel from **Samsung's official open-source release for the SM-M305F** with these options turned on.

---

## 2. What "installing Linux" means on this phone

### Option 1: replace Android entirely (postmarketOS / mainline Linux) — ❌ not chosen
- I found **no postmarketOS port for the M30**. There is a [device package for the Galaxy A30](https://pkgs.postmarketos.org/package/main/postmarketos/aarch64/device-samsung-a30), which uses the same Exynos 7904 chip, but I couldn't confirm what works on it.
- On community ports for chips like this, **Wi-Fi, charging control and suspend are usually broken or unstable**. A server whose Wi-Fi drops, or whose battery charging isn't managed, is a dead server.
- **Step 0 below re-checks this.** If an A30/M30 port lists Wi-Fi and charging as working, I'll stop and ask whether you want to try it.

### Option 2: wipe, root, Docker kernel, Debian ⭐ (chosen)
The phone is wiped and its Android is stripped down to a **headless hardware layer**: it only provides the Wi-Fi, battery and storage drivers. A full **Debian 12 (arm64)** system runs on top with its own `apt`, `ssh` and **real Docker Engine + Docker Compose**. Every app runs in Debian and Docker. You never touch Android again.

```
┌───────────────────────── Samsung M30 ──────────────────────────┐
│  Debian 12 arm64 (chroot on /data, started at boot by Magisk)  │
│    sshd · Docker Engine · docker compose                       │
│      ├─ m30cloud   (Go + React app container)                  │
│      └─ tailscale  (container, remote access)                  │
├────────────────────────────────────────────────────────────────┤
│  Custom kernel 4.4 (Samsung OSS + Docker options) · Magisk root│
│  Android 10, debloated: no launcher apps, no Google/Samsung    │
│  services; Wi-Fi + charging drivers only                       │
└────────────────────────────────────────────────────────────────┘
```

**Consequences, permanently:**
- **All data on the phone is erased.**
- **Knox warranty bit is tripped forever:** Samsung Pay, Secure Folder and Samsung Pass stop working. That doesn't matter for a server.
- Warranty is void (the phone is out of warranty anyway).

**Risk:** a bad kernel build makes the phone boot-loop. This is recoverable: I download the stock firmware for your exact build (`M305FDDU8CVK1`, INS) **before touching anything**, so the phone can always be reflashed back to factory.

### How the flashing works (no unofficial recoveries)
- I avoid unofficial TWRP builds. The only things flashed are:
  1. **My own kernel**, built from Samsung's source
  2. **Magisk** (official GitHub) patching that kernel's boot image and Samsung's `vbmeta`, to get root and turn off boot verification
- Flashing tool: **Heimdall** (open source) from the PC. If Heimdall can't talk to this bootloader, **👤 you** download Samsung **Odin** yourself. Odin is only distributed through unofficial sites, so I won't download it for you.

---

## 3. Existing projects: what we reuse and what we build

| Need | Existing project | Verdict |
|---|---|---|
| Google Photos clone | **Immich** | Best in class, with native iOS/Android apps and background backup. Real Docker now makes it *possible*, but it needs Postgres plus an ML container (~3–4 GB RAM). **Optional add-on**, with ML turned off (§5.8) |
| Drive | Nextcloud (PHP), filebrowser (Go) | Nextcloud is too heavy. We build our own Drive in Go |
| Torrents | qBittorrent, Transmission | Would be a second UI. **`anacrolix/torrent`** (pure-Go library) is embedded directly ✅ |
| Movies to TV | Jellyfin | Needs transcoding the Exynos can't do well. VLC plays files directly ❌ |
| Phone photo upload | Own iOS app | ❌ needs a paid Apple developer account. We use **WebDAV** plus existing sync apps ✅ |

**Go libraries:** stdlib `net/http` + `embed`, `golang.org/x/net/webdav`, `anacrolix/torrent`, `fclairamb/ftpserverlib`, `modernc.org/sqlite` (no cgo), `rwcarlsen/goexif`, `x/crypto/bcrypt`. Inside the container: `ffmpeg` (video thumbnails) and `libheif` (iPhone HEIC).

---

## 4. App architecture

```
 iPhone 13 ─┐                          ┌─────────── M30 · Debian · Docker ───────────┐
 S24 Ultra ─┼── Tailscale (WireGuard) ─┤ m30cloud container                          │
 Android TV ┤   100.x.y.z, encrypted   │   :8080  /         React SPA (embedded)     │
 Laptop ────┘                          │          /api/*    REST + SSE progress      │
                                       │          /dav/*    WebDAV (photo backup)    │
                                       │          /stream/* HTTP range → VLC         │
                                       │   :2121  FTP read-only (movies) → VLC       │
                                       │   torrent engine → /data/movies             │
                                       │   SQLite: users, photo index, queue         │
                                       │ volumes: /srv/m30/{drive,photos,movies,db}  │
                                       └─────────────────────────────────────────────┘
```

**Repo layout:**
```
/server   Go module: cmd/m30cloud, internal/{auth,drive,photos,media,torrent,ftp,sysinfo}
/web      React + Vite + TypeScript
/kernel   defconfig fragment + build script (runs in a Docker build container on the PC)
/deploy   Dockerfile (multi-stage, linux/arm64), docker-compose.yml, Debian chroot boot script
Makefile  web, image, deploy (docker buildx → push over ssh → compose up)
```

---

## 5. Features (the version I'll build)

### 5.1 Auth and security
- An admin account created on first run, plus optional family accounts with separate Drive/Photos.
- bcrypt passwords, HttpOnly + SameSite=Strict cookies, login rate limiting, an Origin check.
- **Remote access via Tailscale** (running as a container on the phone; it has the apps for iPhone, S24, Android TV and Windows). Every device reaches the server at a fixed `100.x.y.z` address from anywhere, encrypted, with **no router ports opened**. This also gets around ISP CGNAT (common on Jio and Airtel), which would otherwise make "access by public IP" impossible.
- FTP and WebDAV are reachable only over the tailnet and LAN, never the raw internet.
- Debian SSH is key-only, root login is off, and `ufw` blocks everything except the tailnet and LAN.
- *Optional, later:* a Cloudflare Tunnel for a public HTTPS URL for the web UI only (video streaming isn't allowed through it).

### 5.2 Drive
- Browse, chunked upload, download, rename, move, trash, new folder, search, and previews (image, video, audio, PDF, text).

### 5.3 Photos (your "Google Photos")
- **Backup via WebDAV** at `/dav/photos/<user>`:
  - **iPhone 13:** **PhotoSync** (one-time purchase, ~₹300–500) auto-transfers to WebDAV and can convert HEIC → JPEG.
  - **S24 Ultra:** **FolderSync** (free) or PhotoSync, syncing DCIM to WebDAV automatically.
- **Viewing:** a monthly timeline (by EXIF date), thumbnails (Go, `heif-convert`, `ffmpeg`), a full-screen swipe viewer, video playback, folder albums, and SHA-256 duplicate detection.
- Installable as a **PWA** on both phones' home screens.

### 5.4 Movies and media
- A library page with posters.
- **VLC:** read-only **FTP** at `ftp://100.x.y.z:2121`, plus a "Copy VLC link" HTTP stream per movie, with seeking. No transcoding.

### 5.5 Torrents
- Paste a magnet link or drop a `.torrent` file. It's **queued** (2 active by default) into `movies/incoming/` and moved to `movies/` when finished.
- Live progress, speed, peers and ETA. Pause, resume, remove, a seed-ratio limit, speed limits, and auto-pause when free space runs low.
- *Legal note:* use it for content you have the right to download.

### 5.6 Dashboard
- Storage, CPU, RAM, **battery %, battery temperature and charging state** (read from `/sys/class/power_supply`, which works now that we have root), uptime, containers, active torrents, and recent uploads.

### 5.7 Frontend look
- React + Vite + TypeScript + **Tailwind + shadcn/ui**, **Framer Motion**, TanStack Query.
- Dark glassmorphism, an animated gradient background, a ⌘K command palette, drag-and-drop uploads anywhere, skeleton loaders, and a responsive layout for phone, TV browser and desktop.

### 5.8 Optional: Immich alongside (decide later)
- Since real Docker is available, Immich can run as a second compose stack with ML turned off, if you'd rather use its native iOS/Android backup apps than PhotoSync/FolderSync. **Not part of the first build.**

**Not building (yet):** face recognition and ML search, public share links, transcoding, a native app, RAID.

---

## 6. Phone hardening (24/7 operation)

- **Debloat Android:** disable every non-essential package with `pm disable-user` (Samsung apps, Google apps, launcher extras). Keep only the system UI, Wi-Fi, the telephony stack and Magisk.
- **Boot sequence:** a Magisk `service.d` script mounts the Debian chroot (`/proc`, `/sys`, `/dev`, cgroups), takes a wake lock, and starts `sshd`, then `dockerd`, then `docker compose up`.
- A watchdog restarts the chroot services if they die. A cron job checks connectivity and reconnects Wi-Fi.
- **Static DHCP lease** for the M30 on your router (👤 you).
- **Battery ⚠️:** with root I can try to **cap charging at about 80%** through the kernel's charging controls. If this kernel doesn't expose that, the dashboard alerts at 45 °C. Keep the phone ventilated and out of its case.
- **Single copy ⚠️:** keep the originals on your phones/iCloud too. This phone has no redundancy.

---

## 7. Execution steps (once you approve)

👤 = needs you; everything else I do autonomously.

| # | Step | Done when |
|---|---|---|
| 0 | **Gate:** re-check postmarketOS for an M30/A30 port with working Wi-Fi + charging. If one exists, stop and ask you | Decision recorded |
| 1 | Install Go on the PC. Scaffold the repo (Go module, Vite React app, `git init`) | `go build` and `npm run build` succeed |
| 2 | **Safety net:** download stock firmware `M305FDDU8CVK1` (INS) with the open-source `samloader`. Get Heimdall | Firmware zip verified on disk |
| 3 | 👤 Download the **SM-M305F kernel source** from opensource.samsung.com (it needs you to accept their terms) and drop it in `/kernel` | Source tarball present |
| 4 | Build the kernel in a Docker container on the PC (cross-compile toolchain + defconfig fragment with the Docker options). Verify with Docker's own `check-config.sh` | `boot.img` built; check-config shows all required options |
| 5 | 👤 **Back up the phone** (§8). Then: Developer options → **OEM unlocking ON** → boot into Download mode → long-press Vol-Up to **unlock. This wipes the phone** | Phone boots to the setup screen, bootloader unlocked |
| 6 | Skip setup (no Google account), enable ADB, install Magisk, patch **my** `boot.img` + `vbmeta`, flash with Heimdall (or 👤 Odin) | `adb shell su -c id` → `uid=0` |
| 7 | Debloat Android. Install the Debian 12 arm64 rootfs into `/data/debian`, boot script, sshd, keys | `ssh root@192.168.0.107` lands in Debian |
| 8 | Install Docker Engine + compose in Debian | `docker run hello-world` works on the phone |
| 9 | Tailscale container. 👤 sign in once with the link it prints. Install Tailscale on the iPhone, S24, TV and PC | Phone reachable on `100.x.y.z` from mobile data |
| 10 | Backend: config, SQLite, auth, sysinfo → Drive + WebDAV → Photos → Media/FTP → Torrents, each with Go tests | All APIs pass tests locally in Docker on the PC |
| 11 | Frontend: all pages, glass UI, PWA | Clicked through every page at desktop and mobile sizes |
| 12 | `make deploy`: `docker buildx --platform linux/arm64` → ship to the phone → `compose up` | App runs on the phone and survives a reboot |
| 13 | End to end: 👤 set up PhotoSync (iPhone) and FolderSync (S24) with the WebDAV URL; 👤 add the FTP server in VLC on the TV; I run a legal test torrent | Photos from both phones appear; a movie plays on the TV; the torrent completes |
| 14 | `README.md`: usage, deploy, recovery (including reflashing stock with step 2's firmware) | |

**Rollback at any point:** flash the stock firmware from step 2 and the phone is back to factory Android 10 (with the Knox bit still tripped).

---

## 8. Before you approve (👤)
- **Back up the phone now:** photos, WhatsApp, anything in the 48 GB currently used. Step 5 erases everything.
- Remove the Google account from the phone first (Settings → Accounts). Otherwise Factory Reset Protection may ask for it after the wipe.
- Optional: a **microSD card** (256–512 GB, A2/U3) for movies, **PhotoSync** for the iPhone, and a good charger that stays plugged in.

---

**To proceed, reply:** `Approve` (plus any changes to §5). I'll run steps 0–14 and only stop at the 👤 steps.
