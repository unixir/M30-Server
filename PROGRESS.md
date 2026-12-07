# M30 Home Cloud: Progress and Handoff

> Last updated: 2026-12-07. Read this together with [PLAN.md](PLAN.md), which has the approved design and the step table in §7.
> **For Claude on the new PC:** this file replaces the old chat. The user approved PLAN.md, including fully wiping the phone and installing Linux. Work autonomously and stop only at the 👤 steps.

## TL;DR: where we are right now

- **The app is done and tested locally:** Go backend, React frontend, Docker.
- **The phone is stuck.**
  - Its bootloader is unlocked.
  - A Magisk-patched stock boot image was flashed. The phone booted once, and `/sbin/su` existed.
  - Then the Magisk app's "additional setup" rebooted it, and it now **hangs at the Samsung logo**.
- **Recovery in progress:** flash the **stock boot image** with Odin. The file is `firmware/stock/stock_boot_AP.tar`, to be loaded in the AP slot.
- **The blocker:** Windows shows the phone as `Unknown USB Device (Device Descriptor Request Failed)`, and Odin never sees a COM port.
  - Earlier the same day, Odin worked on COM5, so the drivers are fine.
  - The cause is a flaky USB-C cable or port, or the phone's USB stuck in Download mode after a hung Odin session (it froze at `SetupConnection`).
  - The next things to try: force-restart the phone, restart the PC, try another port or cable, and check the phone's USB-C port.

## The phone (facts found over ADB)

| | |
|---|---|
| Model | Samsung Galaxy M30, **SM-M305F**, Exynos 7904, serial `320060fe4f89c56f` |
| Firmware | **M305FDDU8CVK1**, region INS, Android 10 |
| Kernel | 4.4.177. Lacks overlayfs, veth, bridge and full namespaces, so it needs a custom kernel for Docker |
| Bootloader | **Unlocked** (`ro.boot.verifiedbootstate=orange`). Knox tripped. Data wiped twice |
| Partitions | **No vbmeta partition.** `/` is on dm-0: system-as-root, but *not* legacy SAR for Magisk. FDE encryption, `/data` is f2fs |
| Boot image | Header v0, page size 2048, gzip ramdisk (`init`, `fstab.exynos7904`), Samsung SEANDROID footer |
| Buttons | **The volume rocker is very stiff.** Power still works. Use `adb reboot download` whenever ADB is up. Recovery → "Reboot to bootloader" also reaches Download mode |
| USB | **Unreliable:** ADB dropped several times. Use a good cable and a rear motherboard port |

## Done ✅ (PLAN.md §7 steps)

- **Step 0:** postmarketOS gate. There's no usable M30 port, so we chose the "wipe, root, Docker kernel, Debian chroot" route.
- **Step 1:** repo scaffolded. Go and Node are installed on the old PC.
- **Step 2:** stock firmware downloaded with **Bifrost** (samloader didn't work) into `firmware/SM-M305F_..._INS/`. The boot and recovery images were extracted to `firmware/ap/` (`boot.img.lz4`, `recovery.img.lz4`).
- **Steps 10–11:** the app is built.
  - Backend: `server/`, Go module `m30cloud`. Packages: auth, drive and WebDAV, photos, media (stream and posters), ftpd, torrent, sysinfo, webui.
  - Frontend: `web/`, React 19, Vite 8, Tailwind 4.
  - The `Dockerfile`, `deploy/docker-compose.yml` and `deploy/deploy.sh` exist.
  - The phone boot scripts are in `deploy/phone/` (`m30-boot.sh`, `m30-start`, `setup-debian.sh`).
  - Committed as `8a8aaf4`.
- **Step 4 prep:**
  - `kernel/docker.config` is the Docker config fragment. It enables OVERLAY_FS, VETH, BRIDGE, namespaces and cgroups, and disables ANDROID_PARANOID_NETWORK.
  - `kernel/build.sh` exists.
  - `kernel/m30.config` is the phone's running kernel config, saved from `/proc/config.gz`. **Not committed yet.**
- **Step 5:** OEM unlock and bootloader unlock done (👤).
- **Step 6, partially:**
  - Magisk v31.1 patched the stock boot image on the phone with `boot_patch.sh` and `LEGACYSAR=false`, keeping encryption and dm-verity on.
  - The result is at `firmware/root/boot.img`, sha256 `0127894a…3053b3`. The Odin package is `firmware/root/magisk_boot_AP.tar`.
  - It flashed with Odin (PASS), then showed "Verification failed, reset". A factory reset fixed that (expected on Samsung).
  - The Magisk app was reinstalled with `adb install`, and `/sbin/su` was present.
  - `su -c id` was denied because the app wasn't set up yet. Then the app's **additional setup reboot hung the phone at the logo.** ⬅ we are here

## Next steps, in order

1. **Unbrick:**
   1. Get Odin to see the phone in Download mode.
   2. Flash `firmware/stock/stock_boot_AP.tar` in **AP** (this is the stock `boot.img.lz4`).
   3. If "Verification failed" appears, tap Reset. There's no data to lose.
   4. Fallback: flash the full stock `AP_*.tar.md5` from `firmware/SM-M305F_..._INS/`.
2. **Find out why the Magisk setup hung**, once the phone is on ADB again. Check `/cache/magisk.log`, `/sys/fs/pstore/` and `/proc/last_kmsg` if they exist.
   - Most likely fix: patch with the **Magisk app itself** (Install → Select and patch a file → stock `boot.img` pushed to `/sdcard/Download`) instead of `boot_patch.sh`, so its settings match what the app expects. Then it won't ask for "additional setup".
   - If it asks anyway, decline and test whether `su` prompts still work.
3. **Get root:** `adb shell su -c id` → `uid=0`. Grant "Shell" in the Magisk prompt (👤).
4. **Kernel (Step 3/4):**
   - 👤 The user downloads `SM-M205F_SWA_QQ_Opensource.zip` from opensource.samsung.com. The M205F (M20) shares the Exynos 7904. There's no M305F source listed for this region, and the M307F is a different SoC.
   - Put it in `kernel/`. Update `build.sh` to start from `m30.config` + `docker.config` (instead of searching for an m30 defconfig).
   - Cross-compile in Docker. Repack with `magiskboot`, replacing **only the kernel** and keeping the stock M30 DTB and ramdisk.
   - Magisk-patch it. Once root works, flash it with `dd` from the phone, which needs no Odin. Then check Docker's `check-config.sh`, boot and Wi-Fi.
5. **Debloat Android**, then the **Debian 12 arm64 chroot** (`deploy/phone/setup-debian.sh`), sshd with keys only, then `docker.io` + `docker-compose` v1, then the Magisk `service.d` boot script (`m30-boot.sh`).
6. **Deploy the app:** build the arm64 image and ship it with `deploy/deploy.sh`.
7. **Remote access:** 👤 sign in to the Tailscale container once.
8. **End to end:**
   - 👤 PhotoSync (iPhone 13) and FolderSync (S24 Ultra) → `http://<tailscale-ip>:8080/dav/photos/`.
   - 👤 VLC on the TV → FTP server `ftp://<ip>:2121`.
9. **README.md:** usage, deploy, and how to reflash stock.

## Gotchas learned the hard way

- **Git Bash rewrites `/data/...` paths** in adb arguments. Run `export MSYS_NO_PATHCONV=1` first.
- **Odin:** 👤 the user downloads it, never Claude. Restart Odin between flashes; a reused session hung at `SetupConnection`. Run it as admin. Install the Samsung USB driver.
- **Odin tar format:** `tar --format=ustar -cf X_AP.tar boot.img` (or `boot.img.lz4`).
- **After any boot image change**, Samsung may demand a factory reset ("Verification failed"). That's expected.
- **Samsung opensource site:** search by the bare model code. "SM-M305F" gave 0 results; "M20" found M205F.
- **Docker Desktop on the old PC had broken sockets** and needed a reboot. The kernel build runs in Docker, so check that Docker works on the new PC first.
- **Local test run of the app:**
  ```
  M30_DATA=./data/srv M30_ADDR=127.0.0.1:8080 M30_FTP_ADDR=127.0.0.1:2121 M30_SYSFS=nonexistent ./m30cloud.exe
  ```
  A throwaway test login is in `data/test-credentials.txt`, which is git-ignored.

## Moving to the new PC: what git does NOT carry

These are git-ignored or untracked. Copy them manually with a USB drive or network share, or download them again:

| Path | Size | What | If lost |
|---|---|---|---|
| `firmware/` | 7 GB | Stock firmware, `ap/` images, `root/` Magisk image + tar, `stock/` recovery tar | Download again with Bifrost (M305FDDU8CVK1 INS). **Copy at least `firmware/stock/` and `firmware/ap/`**: those are the unbrick files |
| `tools/` | 14 MB | `Magisk-v31.1.apk` and the extracted `mgk/` binaries (magiskboot, boot_patch.sh) | Download Magisk v31.1 again from github.com/topjohnwu/Magisk |
| `kernel/m30.config` | 145 KB | The phone's kernel config | **Commit it**: it can only be read off a running phone |
| `data/` | 308 MB | Local test data only | Not needed |

The repo has **no git remote** yet. Push it somewhere, such as a private GitHub repo, or copy the folder.

**Needed on the new PC:** Go, Node.js, adb (platform-tools), Docker Desktop, Samsung USB driver, Odin (👤).
