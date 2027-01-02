# M30 Home Cloud: Progress and Handoff

> Last updated: 2026-12-09. Read this together with [PLAN.md](PLAN.md) (the approved design; its Docker and custom-kernel parts were dropped, see below).
> **For Claude:** this file replaces earlier chats. Work autonomously and stop only at the 👤 steps.

## TL;DR: where we are right now

- **The app runs on the phone, without Docker.** Go server + React UI as one arm64 binary, in a Debian 12 chroot on the **stock kernel**. Deploy with `./deploy/deploy.sh`.
- **Reachable only through Tailscale.** The app, FTP and sshd listen on `127.0.0.1`; a host firewall drops new inbound connections on Wi-Fi/mobile data. Tailscale runs in userspace-networking mode and hands tailnet traffic to localhost.
- **The phone is rooted** (Magisk v25.2, stable) and every critical partition is backed up.
- **Not yet confirmed: opening the web UI from another device over Tailscale.** The phone joined the tailnet as `m30`, but the S24 showed as offline when tested, so no device has reached the app that way yet. See "Next steps". If it truly fails, the planned fallback is Cloudflare (WARP / Zero Trust private network).
- **Decisions made:** no Docker (the Go server is light enough), no custom kernel (it was only for Docker), debloating was first skipped, then done on 2026-12-09 (see "Debloat" below); an SD card of about 128 GB comes later, WebDAV backup apps are paid so uploads go through the web page.

## The phone (facts)

| | |
|---|---|
| Model | Samsung Galaxy M30, **SM-M305F**, Exynos 7904, 8 GB RAM |
| Firmware | M305FDDU8CVK1, region INS, Android 10 |
| Kernel | 4.4.177, **stock**. Config saved in `kernel/m30.config`. No nftables; `CONFIG_TUN=y` but Android has no `/dev/net/tun` |
| Bootloader | Unlocked, Knox tripped |
| Root | **Magisk v25.2**, Ramdisk: Yes, Zygisk: No |
| Partitions | `/dev/block/platform/13500000.dwmmc0/by-name/` with **uppercase** names (`BOOT`=mmcblk0p12, `EFS`=p3, `CPEFS`=p4, `m9kefs1-3`=p6-8, `PERSISTENT`=p17, ...). No `/dev/block/by-name/`, no vbmeta |
| Storage | `/data` is f2fs, about 106 GB free. No microSD yet |
| Buttons | The volume rocker is very stiff. Use `adb reboot download` / `adb reboot recovery` |

## How it is laid out on the phone

| What | Where |
|---|---|
| Debian chroot | `/data/debian` |
| Server binary (web UI embedded) | `/data/debian/usr/local/bin/m30cloud` |
| Boot script (Magisk `service.d`): wake lock, firewall, chroot mounts, DNS | `/data/adb/service.d/m30-boot.sh` |
| Supervisor inside the chroot: sshd, tailscaled, m30cloud, restarted if they die | `/data/debian/usr/local/bin/m30-start` |
| All server data (inside the chroot: `/srv/m30`) | `/data/srv/m30` |
| Movies = also Drive → drive → Movies | `/data/srv/m30/users/<admin>/drive/Movies` (set by `M30_MOVIES` in `m30-start`) |
| Logs | `/data/srv/m30cloud.log`, `tailscaled.log`, `boot.log` |

All three scripts live in `deploy/phone/`. Ports: web + WebDAV `8080`, FTP `2121` (loopback only), torrent `42069` (firewalled from outside, so downloads work but with no incoming peers).

## What the app does now

- **Auth:** accounts, bcrypt, cookie sessions, login limiter (10 failures per IP per 15 min), Origin check.
- **Photo gallery (Dec 2026)**, `server/internal/photos`, `web/src/components/gallery`, looks like the iPhone's:
  - A `photos` row is only an index (deleted and made again when a file moves), so favourites, collections, hidden and deleted are stored by **(user, sha)**.
  - Hidden and deleted files live in `<data>/photos-vault/<user id>/`, outside the user's home, so Drive and WebDAV can't show them. `photo_vault.state` is written before each rename and unfinished moves are completed at the start (`recoverVault`). Recently deleted empties after 30 days, never in the first hour after a start (wrong clock).
  - Hidden folder: own password, cookie for 5 idle minutes, 5 tries then 15 minutes pause; the first password needs nothing else, a forgotten one is replaced with the account password. A hidden photo that a backup app uploads again is hidden again (same sha only).
  - Sharing: members only use `/api/collections/{id}/photos/{pid}/...`; they get a converted copy without the place unless the owner allows the original. Videos are sent as they are.
  - Map tiles come through the server (`cache/tiles`, at most 200 MB). Places are read 200 photos per scan.
  - Similar photos: `photos.print` (edges and colours of a 128 px version of the original) is made after each scan, up to 2 minutes at a time; the groups are worked out when the page is opened. The limits in `similar.go` were measured on the Windows wallpapers. Screenshots and PNGs must match almost exactly. Videos and byte-identical copies (shown once in the gallery) are not in it.
  - Photo grids (like Instagram's Layout) are made in the browser: `web/src/lib/layout.ts` has the arithmetic (check it with `node src/lib/layout.check.ts`), `Layouts.tsx` draws the preview and the finished picture with the same code. Saved to `photos/Layouts`; the scan puts new files named `Layouts/Grid_*` into the collection "Grid Maker" and makes it when it's missing.
  - **Video grids** (2 Jan 2027, `gridvideo.go`): a grid with 1 to 4 videos becomes an MP4 (short side 1080, as long as the longest video, at most 60 s, shorter ones repeat, sound of one video). The page sends everything that stands still as one JPEG and where the videos go; ffmpeg on the M30 lays them over it, one grid at a time, `nice 19`. Measured: 2 s per second of video for one Full HD video, 7 s and 1.3 GB for four in 4K. A restart of the app forgets a running one. `TestGridVideo` needs a real ffmpeg (skipped on the PC): build it with `GOOS=linux GOARCH=arm64 go test -c` and run it in the phone's chroot.
  - Each photo or video in a grid can be turned, tilted, and get one of 15 shapes with edge blur (`web/src/lib/masks.ts`; a new shape is one line there, `node src/lib/masks.check.ts` checks it). The border can be a photo.
  - Text on a grid: any number, with font, size, colour, tilt and style. For a video the page sends the shapes and the text as PNGs, so the phone draws nothing itself and preview = result.
  - **Fonts** (`web/src/lib/fonts.ts`): ten from Google Fonts are built in (all under the SIL Open Font License). Another one for everybody: put `Name.woff2` into `web/src/assets/fonts` (`Name.var.woff2` if it has all weights). For one user: "Add a font" in the text panel, or the file in Drive > Fonts.
  - Pictures are `private, no-cache`: a hidden or no longer shared photo must not stay in a browser.
  - **Opening a photo** loads `/small` (2048 px, about 0.55 instead of 3.4 MB; made once on the M30 in ~1.2 s and shared with the collections' copies); zooming in loads the original (`/view`). GIF and WebP stay as they are. Made copies are converted to sRGB before the colour profile is removed; the ones made before 2 Jan 2027 aren't.
  - **Photos kept in the browser** (2 Jan 2027, `web/src/lib/photocache.ts`, `<Photo>`): the user's own pictures go into two rings in IndexedDB (previews 150 MB, full size 600 MB, the oldest make room), so a second visit downloads nothing. Their addresses carry the start of the picture's sha (`v`), because ids are used again. Not the shared, hidden and deleted ones, and no videos. Hidden or deleted here = dropped at once; elsewhere = `POST /api/photos/kept` (at most every 6 hours) says which ones to drop; logout empties it. Service worker/CacheStorage need https.
  - **Backup apps must sync one way (phone to server).** With two-way sync, hiding or deleting here could delete the original on the phone.
- **Drive, Photos, Torrents, Settings, system page:** as in PLAN.md. Photos can be uploaded from the web page (`photos/Uploads`). Every upload collects its pieces under its own id (`&id=`), so two phones can send files of the same name at once; the later one becomes "name (2)".
- **Torrents:** a finished torrent **stops at once (no seeding)**. If the folder holds a video it moves into Movies; otherwise it stays in `incoming/` and the row says so. A torrent that is *paused* when it finishes still needs Resume. Leftover `<file>.part` names (the storage renames each file as it completes, but a torrent dropped right at completion can miss that) are renamed when it finishes, so the video is found (fixed 2026-12-12 after "We Live In Time" was left in `incoming/` as `.mkv.part`).
- **Movies:** library from `M30_MOVIES`. **Short VLC links** `http://<ip>:8080/v/<8-char code>` (HMAC of the path; the long `/stream/<token>/...` links still work). Seek works, no transcoding.
- **Subtitles:** `.srt`/`.vtt` next to a movie (or in its `Subs/` folder if it is alone in its folder) are found automatically, converted to WebVTT, and offered in the web player (English preferred, hearing-impaired last). "Upload subtitle file" adds one from the device.
- **Not possible over a plain VLC stream link:** VLC ignores subtitle options in playlists, only takes local `sub-file` paths, and does not scan the server folder over HTTP (tested in desktop VLC). The user's plan is to put the `.srt` on the TV's own FTP server.
- **Stocks: ask about your portfolio (added 2026-12-12, deployed):** a question box on the Stocks page (admin only). `POST /api/stocks/ask` sends Claude the same compact portfolio tables as the scheduled brief, plus the last brief and the last two exchanges, and allows web search for news. Answers are plain English, under 150 words. The newest 10 are kept in `settings.stocks_chat` and survive a reload; `DELETE /api/stocks/ask` clears them. Code: `server/internal/stocks/chat.go`, test `TestChatKeepsTen`.
- **Embed subtitles for TV (added 2026-12-12, deployed, not yet tried on the TV):** button in the movie's player window (write access only; pick the track when there are several). `POST /api/movies/embed` runs ffmpeg in the chroot: all streams copied, the subtitle added as the last track converted to SRT, titled, marked default (`-sub_charenc CP1252` when the file isn't UTF-8, which several of the library's .srt files aren't). Output goes to `<stem>.mkv.embed.part`, is checked with ffprobe (one more subtitle track, same length within 2 s, at least 95% of the size), then renamed over the original; an `.mp4` becomes `.mkv` and the `.mp4` is deleted only after that, and resume points, short links and single-file grants move to the new name. One job at a time; the tile shows "Adding subtitles…" and a failure shows in the player window. Code: `server/internal/media/embed.go`. Limits: a server restart mid-job leaves a `.embed.part` file behind; already-copied signed `/stream/` links of a renamed movie stop working; MP4s with `mov_text` subtitles would fail (copy into MKV is not supported), with the original kept.

## Remote changes without the PC (added 2026-12-17)
- Claude Code in the cloud (claude.ai/code or the Claude app → Code, on this GitHub repo) edits and pushes to master. `.github/workflows/phone-build.yml` tests, builds and publishes `m30cloud` to the `phone` release. `m30-sync` (chroot, started by `m30-start`) polls it every 5 min, installs, restarts the app and rolls back if `/healthz` fails for 3 min (`/srv/m30-version`, `/srv/m30-version.bad`, log `/srv/m30-sync.log`). `deploy.sh` writes the deployed commit to `/srv/m30-version`, so a USB deploy is replaced only when master moves on.
- Logs for Claude: `m30-sync` force-pushes one commit with log tails + `status.txt` to the **private** repo `unixir/m30-logs`, with a fine-grained token (that repo only, Contents read/write) in `/data/debian/root/.m30-logs-token` (mode 600). No token = no push; updates still work. See [CLAUDE.md](CLAUDE.md).
- Limits: only the binary self-updates; `deploy/phone/*` scripts still need `deploy.sh` over USB. An update stops the app like `deploy.sh` does (a running torrent, subtitle embed or stock answer is cut). Anyone who can push to master can run code on the phone.

## US-1 Mini on/off switch (added 2026-12-17)
- US-1 Mini (llama-server, Qwen3.5-2B Q4_0, on the Android side via `m30-mini.sh`) is **off unless switched on** in Settings → "US-1 Mini (on this phone)": idle it held about 1.2 GB of RAM. Checked before adding the switch: model loads in ~4 s, prompt ~11 tok/s, answers ~4.4 tok/s.
- The switch is the file `/data/srv/models/mini.on` (`/srv/models` in the chroot, `M30_LOCALAI_MINI_DIR`). m30cloud can't start Android processes, but shares their process table: off = remove the flag, SIGSTOP the launcher loop (pid in `mini.pid`, checked against its cmdline) and SIGTERM llama-server; on = write the flag and SIGCONT the loop, which starts the model within 30 s. A watcher repeats this every 30 s, which also covers boot (`m30-boot.sh` starts the loop before m30cloud). Code: `server/internal/localai/mini.go`.
- While off, `/api/localai/mini/*` answers 409 and the chat page's picker shows Mini as switched off. The updated `m30-mini.sh` also reads the flag itself (reaches the phone only with `deploy.sh`; not needed for the switch to work).

## Usage limit for the local models (added 2026-12-22)
- Settings → "Usage limit" slider (10-100%), one value for the PC and one for this phone (`/api/localai/limit`, kept in `data/us1/limit.json`, `internal/localai/limit.go`). The model is paused for the rest of each second, so CPU and GPU both rest and it can change mid-answer.
- PC: `D:\LLM\Limit.ps1` (started hidden by the launcher) reads the limit from the M30 over Tailscale every 3 s and suspends/resumes llama-server; it keeps the last value in `D:\LLM\limit.txt` when the M30 can't be reached. (UniSense-1 Code, removed 2026-12-30, also needed `CUDA_LAUNCH_BLOCKING=1` (~1% slower): it runs wholly on the GPU, which otherwise works through its queue while paused, so prompt reading is hardly limited). UniSense-1 does without (it would cost up to ~10%). Phone: `MiniPower.Throttle` with SIGSTOP/SIGCONT.
- The GET needs no login (the PC's script has no session); changing it is admin-only.

## Switching the PC's models on and off (added 2026-12-22)
- US-1 Code was removed on 2026-12-30 (owner's choice): over a night of tests US-1 was better at git, Python, C# and Unity. PC, VS Code and this switch use US-1 only.
- Settings → "UniSense-1 (on your PC)": a switch for US-1. `internal/localai/pcpower.go`; kept in memory only.
- The phone can't reach into the PC, so `D:\LLM\Helper.bat` on the PC (started by hand with the desktop icon "M30 model helper", on only while its window is open, never at startup: the owner's choice; `Switch-Model.ps1` runs only for the switching itself) polls `/api/localai/pc/poll` every 5 s over Tailscale: it reports what runs and gets the last switch flipped (dropped after a minute, so a PC waking later starts nothing). It runs the same two .bat files, or stops llama-server and its launcher window. Security: the worst a message can do is start or stop these models. Each is signed (HMAC-SHA256, key in `data/us1/pc-helper.key` and `D:\LLM\helper.key`), must match an exact format, and is refused when older than 5 minutes or not newer than the last one obeyed; the .bat never puts received text on a command line. Its window and `D:\LLM\helper.log` list every message received, and whether it was obeyed or refused and why. A new key: delete the server's file, restart the app, copy it to the PC again over adb. A model started by hand is shown and left alone.

## Compile & submit, AI token counter (added 2026-12-17)
- Career code questions: "Compile & submit" checks first. C#: `server/cscheck` (Roslyn) compiles the answer as a script and as a file, ignores names the snippet only assumes (unknown types, `_db`, errors inside calls on them), ~1-4 s on the phone. It is embedded in the binary (`internal/career/cscheck`, built by deploy.sh and the GitHub build) and runs on the .NET 10 runtime in the chroot (`/usr/local/dotnet`, from `setup-debian.sh`). JS/TS: the editor's parser in the browser (syntax only). SQL: not checked. Errors show with line numbers and a "Submit anyway".
- Settings → "AI tokens used today": every Claude CLI call per exact model, UniSense-1 (direct calls and Home AI chats, from llama-server's timings) and US-1 Mini, plus the job hunter's own `usage.json` as one row. Kept 90 days in `/srv/m30/usage.json` (`internal/usage`).

## Run C# from the app (added 2026-12-17, step 1 of "write .NET projects on the phone")
- Career C# questions have **Run**: the same Roslyn tool (`cscheck run`) compiles the code as a script and runs it, output under the editor (a last bare expression's value is printed, exceptions show only the user's lines). Nothing is submitted. ~7 s on the phone (most of it .NET and Roslyn starting). `POST /api/career/runcode` (admin).
- **Sandbox** (`internal/career/sandbox_linux.go`): user `coderun` (uid 2950, Android's OEM range, created by `m30-start`), its own process group (killed at the time limit, 20 s for the program), prlimit (128 processes, 50 MB files, 256 open files, CPU seconds), 384 MB GC heap, a fresh home in /tmp removed afterwards, no environment from the server. The kernel's `ANDROID_PARANOID_NETWORK` denies it all sockets (internet and localhost) because it's in no Android network group. `m30-start` makes `/srv` and `/run/tailscale` root-only so it can't read data, keys or the Tailscale socket. The tool is unpacked to `/var/lib/m30cloud` (`M30_TOOLS_DIR`): readable, not writable, by it. Checked on the phone: all of the above blocked, endless loop killed, no leftovers.
- **Next (asked for):** a Code page with real projects: the .NET SDK in the chroot (~1 GB), several files, NuGet, `dotnet build/run`, in the same sandbox. NuGet restore needs the network, so restore will run as root (or a separate user with network) and only the build/run in the sandbox.

## Code page: .NET projects on the phone (added 2026-12-17)
- Nav → Code (admin). Projects from `dotnet new` console / classlib / xunit; a file list, the editor (Ctrl+S saves, Ctrl+Enter saves and runs), Build / Run / Test, a box for what `Console.ReadLine` reads, output under it. Code: `server/internal/code`, `web/src/pages/Code.tsx`.
- Sources: `/srv/m30/code/<project>` (root-only). Each build copies them to `/var/lib/m30cloud/projects/<project>` (owned by `coderun`; bin/obj kept, so a rebuild takes ~3 s), so a program that deletes or rewrites files in its folder never touches the sources. NuGet cache: `/var/lib/m30cloud/nuget`.
- Everything runs in the same sandbox as Career's Run (`internal/sandbox`: one run at a time, 5 min per step, 1 GB GC heap per .NET process, oom_score_adj 1000 so the kernel kills it before the server or Android). `dotnet restore` is the only step that gets the network (Android's inet group 3003), and only when a project file changed; build/run/test never do.
- The .NET 10 SDK is in the chroot (`/usr/local/dotnet`, 10.0.405, 657 MB). Timed on the phone: new ~10 s, restore with a package ~13 s, build ~10 s, rebuild ~3 s, run ~4 s; memory available never went under 3.1 GB.
- Editor (2026-12-18): VS Code look (explorer tree, tabs, Dark+ colours, status bar; on a phone the explorer is a drawer and a bar of code keys sits above the output). Folders: new, rename/move, delete; bin/obj/.vs/.git/node_modules are never listed or writable. Solutions with several projects: Build/Test use the top-level .sln/.slnx (else the only .csproj), Run uses the only runnable project, and when there is more than one the title bar has a startup-project picker (kept per browser).
- The owner's projects from the PC's `D:\Work\.Net` (not Unity) were copied to the phone on 2026-12-18, names with spaces turned into _. Some appsettings.json there hold database passwords: they live only in the phone's root-only /srv, never in this repo.
- Python projects (2026-12-18): template "Python app" (main.py, test_main.py, requirements.txt). A project is Python when it has .py files and no .csproj/.sln. Run starts main.py (else app.py, __main__.py, or the only top-level non-test file; the picker next to Run chooses another), with the Input tab as stdin; Test runs `python -m unittest discover -v` (pytest instead when requirements.txt installs it); Build compiles every file and reports `file(line,col): error: ...`. Code: `server/internal/code/python.go`.
- Python packages: when requirements.txt names any, the first run after it changes makes `.venv` in the build folder (`python3 -m venv --clear`) and `pip install -r` there, the only step with network, like NuGet restore; a hash file in .venv remembers what was installed. Pip cache: `/var/lib/m30cloud/pip`. Needs `python3-venv` in the chroot (installed by hand over adb on 2026-12-18; now in setup-debian.sh). Debian's Python is 3.11; packages that need a C compiler won't build.
- Web APIs (2026-12-18): templates "ASP.NET Core Web API" (`dotnet new webapi`, with its `<Name>.http`) and "Python web API (FastAPI)" (main.py, api.http, tests through TestClient). Start (server icon) builds, then keeps the app running (one at a time, stopped after an hour, on delete, or when the server restarts): .NET through `dotnet run --no-build`, so launchSettings.json's port matches the .http file; Python runs the entry file. Its output is under App. Opening a .http file shows its requests above the editor; pressing one sends it (`POST /api/code/{name}/send`) and the answer shows under Response. Variables `@x = ...`/`{{x}}` work, `{{$guid}}`-style ones don't.
- How the app is reached: `sandbox.Start` runs it in a new network namespace (made on a locked thread, which then dies) that holds only its own loopback, brought up over netlink (Android's SELinux refuses the SIOCSIFFLAGS ioctl). So it may have the inet group and listen on any port, yet can reach neither the internet nor the phone's own services, and two apps never clash on ports. The server sends requests from a thread moved into that namespace with setns; only localhost URLs are accepted. Cleanup after a run kills the sandbox user's processes in the server's own network only (before: `pkill -u`), so a running app survives other runs; Stop kills those in the app's namespace; the server's start kills all of them. Code: `internal/sandbox/app.go`, `sandbox_linux.go`, `internal/code/app.go`.
- Agents (2026-12-18): the robot icon opens a panel where a model works on the project on its own, like VS Code's agent mode: tools list/read/write/edit/delete/move files, build, test, run (with stdin), start_app, app_log, stop_app, send_request. Each tool calls the page's own routes (`s.self`, a second mux with the same handlers), so it has exactly the page's checks and sandbox. One agent at a time on the phone; follow-ups continue the conversation; another model starts a new one. Open files without unsaved edits reload as it changes them. Code: `server/internal/code/agent.go`.
- Models: **Claude Opus/Sonnet/Haiku** only (the owner's choice, 2026-12-18), through the Claude Code CLI (token from the job hunter's .env, as Stocks), run with `--tools ""` (none of its own tools) and our tools over MCP: `POST /api/code-mcp/{token}` (JSON-RPC over HTTP; the random per-run token is the access; Tailscale hands tailnet traffic to localhost, so the loopback check alone proves nothing); follow-ups use `--resume`.
- Local models are written but not offered: `agentLoop` drives a llama-server through OpenAI tool calling (tested against a fake server), dropping old tool outputs to fit the context. To offer US-1 / US-1 Code / Mini, add `code.Model` entries in main.go. Mini's real run was stopped as too slow; US-1 Code would also need the PC's `Start-US1Code.ps1` to listen beyond 127.0.0.1 and a firewall rule for port 8082.
- Checked on the phone 2026-12-18: Claude Haiku added a function and its test and ran the tests (12 s, ~13K tokens).
- Not done: Git. Ask if wanted.

## Python course (added 2026-12-18)
- Nav → Python (admin). A w3schools-style course for a C# developer moving into FDE work (the FDE plan: Python refresh, LLM tooling, integrations): sidebar of topics with done / in-progress / new dots, a short lesson per topic with "Try it Yourself" (runs in the sandbox), a 5-6 question quiz at the end (pass = 80%), and a dashboard with topics done, accuracy, streak, today's goal, per-track progress and seven knowledge scores (each = share of the last 20 answers in that area that were right).
- Content is Markdown in `server/internal/pycoach/content/<track>-NN-<slug>.md`, embedded in the binary: front matter (`id`, `track`, `title`, `area`, `minutes`), the lesson, then `## Quiz` with `### mcq | output | code` questions (`- [x]` marks the right choice, `= ` lines are the expected output, a `python test` fence holds hidden tests and a `python model` fence the model answer, `>` lines are the explanation). ```` ```python ```` examples are runnable; ```` ```python norun ```` is display only; an ```` ```output ```` fence right after shows as that example's result. **To add a topic, add a file**; no code change.
- `go test ./internal/pycoach` runs every lesson example (and compares shown output), every "what does this print" question, every model answer against its tests (and an empty answer must fail them). Run it with `M30_PYTHON=/usr/bin/python3.11` to check against the phone's Python (Debian's 3.11): content must work on 3.11, so no 3.12+ syntax in runnable code (mention it in prose, ```` ```python norun ````).
- Code answers are marked by running them plus the hidden tests in the same sandbox as Career's Run (`sandbox.Python()`, python3 `-I`, 15 s). "Check & submit" compiles first (syntax and scope errors with line numbers, nothing is run) and offers "Submit anyway". Only the standard library exists in the sandbox, so pydantic/httpx/FastAPI lessons are display-only code and their quizzes are mcq/output.
- State: `/srv/m30/pycoach/state.json` (per-question latest answer, a capped event log for scores and the streak). A finished topic stays done when its quiz is retried. API under `/api/python` (`internal/pycoach/pycoach.go`, `run.go`), page `web/src/pages/Python.tsx`.
- 45 topics in four tracks, all written: **Python core** (15), **Python for real work** (10), **Services and data** (10: HTTP, retries and idempotency, pydantic, FastAPI, webhooks, auth/OAuth/JWT, pagination and rate limits, SQL joins/upserts/ORMs, data wrangling and pandas, config and Docker) and **LLM engineering** (10: first call, prompting, structured output, tool calling loop, rate limits and retries, tokens and cost, streaming, RAG, evals, guardrails). The LLM lessons run offline against fake model functions shaped like the real API; real SDK calls are display-only.

## Access control, guests, resume (added 2026-12-09, deployed, survived a reboot)

- **Grants:** SQLite `grants(user_id, path, write)` over the **movie library** (Drive/Photos stay per-user homes). Admin sees everything; **every non-admin user now needs a grant to see any movie** (existing non-admin accounts lose movie access until the admin ticks folders: Settings → Family accounts → folder icon). Ticking a folder grants everything below it; "can delete / add subtitles" = write.
- **Same check on all four paths** (`internal/access`): web API (list, poster, link, delete, subtitles, progress), `/stream` and `/v` links (checked at play time, so revoking a grant or deleting the user kills links already handed out), **WebDAV** `/dav/movies/` (new, read-only, granted folders only) and **FTP** (each user's root shows only their folders; parents of a granted folder are visible but filtered).
- **Links:** `/stream/<uid>.<expiry>.<hmac>/...` signed per user and file, valid 7 days (`media.LinkTTL`). Short `/v/<8 chars>` links are random codes in a `links` table (user, movie, expiry), made by `POST /api/movies/link` when "Copy VLC link" is clicked. The old unsigned-per-file tokens and deterministic short codes are **gone**, so old copied links stop working.
- **Guest role:** `users.guest`. Read-only, no Drive/Photos/torrents/system info/WebDAV home (`auth.NoGuest`), only `/dav/movies/` plus the movies granted. Settings → "Create guest" (same name/password fields as Add account).
- **Resume:** `progress(user_id, path, pos, dur, updated)`. The web player saves about every 10 s and on pause/close, offers "Resume from hh:mm:ss", and the Movies page has a "Continue watching" row. Stream/short links estimate the position when the connection ends: `(Range start + bytes sent) / file size × ffprobe duration`. The web player's own stream URL has `?noresume=1` so the exact value is not overwritten. Under 10 s is ignored, past 95% is treated as finished and forgotten. FTP: none (VLC does it locally).
- **Known limits:** estimate is saved at connection close and includes VLC's read-ahead buffer; a grant on a single movie *file* does not cover its `.srt` in another folder (grant the folder); read-write only affects the web API (delete, add subtitles), FTP/WebDAV stay read-only.
- **Not done / needs the user:** throughput test (LAN vs Tailscale) and the FTP curl check from the PC, because the PC is not on the tailnet and the LAN firewall is closed by design. Odyssey is HEVC Main 10 4K at 6.5 Mbps: the lag is almost certainly the TV's decoder, not the network; try a 1080p copy.

## Job hunter (added 2026-12-09, separate repo `D:\Projects\m30\JobHunter`, deployed)

- Daemon `jobhunter` runs in the chroot next to m30cloud (started by `m30-start`), data in `/srv/jobhunter` (`/data/srv/jobhunter` on Android), output in Drive > Jobs. Node 18 + the Claude CLI (`npm i -g @anthropic-ai/claude-code`, 2.1.337) are installed in the chroot and run fine on kernel 4.4.
- **Waiting on the user:** `CLAUDE_CODE_OAUTH_TOKEN` (from `claude setup-token` on the PC) and the `MAIL_*` values in `/data/srv/jobhunter/.env`. Until the token exists the daemon does nothing and says so in Settings.
- Admin panel: Settings > Job hunter (frequency, match %, titles, locations, pause, Run now). The daemon re-reads `config.json` every 30 s. Code: `server/internal/jobhunter`.
- **Resumes and cover letters are made only on request (2026-12-15):** each match's window on the Job Hunter page has "Create resume" and "Create cover letter". A click (`POST /api/jobhunter/make`) drops `/srv/jobhunter/requests/<kind>-<hash>.json`; the daemon handles it on its next 30 s tick and deletes it. Older matches whose posting text was dropped get it again from the Himalayas API or the posting page.
- **Switching the resume (2027-01-01):** Job Hunter page → "Your resume" → Add a PDF. The page reads the PDF's text, the chosen AI (Claude or US-1) copies it into the daemon's `resume.json` format, `checkParsed` refuses words that aren't in the PDF and results with parts missing (one retry). Nothing changes until "Use this one". Saved in `/srv/jobhunter/resumes/`; `internal/jobhunter/resumes.go`. The daemon's own filters still look for .NET/React jobs only.
- Update it with `JobHunter/deploy.sh` (never overwrites the phone's resume/config/.env).

## Debloat (2026-12-09, reversible, survived a reboot)

- `deploy/phone/debloat.sh 1|2|undo` (run as root; push to `/data/local/tmp` and `su -c 'sh ...'`). It uses `pm disable-user`, nothing is uninstalled, and every package it disables is recorded in `/data/srv/debloat-disabled.txt`; `sh debloat.sh undo` re-enables exactly those.
- Stage 1 (85 apps): Facebook, Google consumer apps (YouTube, Gmail, Maps, Photos, Google app, Android Auto...), Samsung store/themes/pay/cloud/messaging/camera stickers/Device care etc. Stage 2 (6): Google Play services and the Play Store. 91 disabled in total.
- Left alone on purpose: SystemUI, launcher, Settings, telephony/IMS, Knox/KG/SDHMS, Magisk, WebView, installer, permission controller, Chrome.
- Measured: enabled packages 340 -> 250, about 500 MB more RAM free; Settings opens in about 340 ms before and after, so app launch was never the slow part. The servers, Wi-Fi and internet were checked after each stage and after a reboot.
- The load average of about 9 is not real load: it is kernel threads (cpufreq governor, mmc, TrustZone) that always sit in uninterruptible wait; the CPU is mostly idle.
- **LineageOS: not done and not recommended.** Flashing it erases `/data`, which holds the Debian chroot, the databases, movies and the Job Hunter; it would also mean a custom recovery, an unofficial build for this Exynos 7904 phone, and re-doing root (Magisk above v25.2 hangs this phone). That breaks the servers, which was the user's condition for not doing it.

## The TV (Vu, adb over USB, 2026-12-09)

| | |
|---|---|
| Model | Vu TV FFM (made by Hisense), MediaTek **m7632**, 4× Cortex-A55, 32-bit Android, 1.8 GB RAM |
| OS | **Android TV 11** (leanback), stock home = Google TV launcher `launcherx`. VLC 3.7.2, Projectivity 4.74 |
| Video decode | Hardware `OMX.MS.HEVC.Decoder` up to 4096×2176 @ 60 (measured 84 fps at 4K), plus AV1, VP9 and Dolby Vision/HDR10 decoders, so HEVC Main 10 4K is within its hardware |
| Wi-Fi | **2.4 GHz** (2427 MHz), RSSI −41, link 270 Mbps |

**Playback test over adb (2026-12-09, 18:32):** started the Odyssey short link in VLC with `am start ... --el position 600000` (10 min in), with TV Tailscale switched on through the app UI. VLC used the **hardware `OMX.MS.AVC.Decoder`** (so this Odyssey file is H.264, not the HEVC 4K one), VLC at about 17% CPU. SurfaceFlinger frame times over 47 s: **23.99 fps** (24p film), longest gap 74 ms, 6 gaps over 60 ms (one extra refresh, normal 24p-on-60 Hz cadence), no freezes. VLC's "picture too late" warnings appeared only in the first second after the seek. Verdict: **plays smoothly** from the M30 over Tailscale. Side note: `com.google.android.katniss:interactor` (Google Assistant) uses about 45% CPU all the time, and the Tailscale app about 24% while streaming.

**TV changes:** none lasting. Tried, all undone by the TV itself at the next boot:
- `cmd package set-home-activity com.spocky.projengmenu/.ui.home.MainActivity`: accepted, but Android still starts `launcherx` as home at boot.
- `pm disable-user --user 0` on `launcherx`, `setupwraith`, then also `com.hisense.tv.protector`: **this firmware re-enables every disabled package at boot**, so `disable-user` can't stick here.
- Disabling just the home activities: refused ("Shell cannot change component state").

**Decision (user):** keep as is. At power-on the stock launcher shows for about 2 s, then Projectivity's accessibility service takes over. The only method that does survive reboots on this TV is `pm uninstall --user 0` (the earlier debloat used it for 6 apps), which the user's rule forbids for system apps; undo would be `cmd package install-existing <pkg>`.

## Done ✅

- Rooted with Magisk 25.2; backups of every critical partition in `D:\Projects\m30\backup\m30backup\` (outside the repo, with `SHA256SUMS`; `BOOT.img` is the known-good rooted boot).
- Debian 12 chroot, key-only SSH on loopback, apt packages: `openssh-server libvips-tools ffmpeg tailscale`. Survives reboots (tested twice).
- Hardening: loopback binding, host firewall, sshd limits (3 tries, no password, no forwarding), phone joined to the tailnet.
- App features above, with Go tests for the new torrent and subtitle logic.
- Docker files removed from the repo. `deploy/deploy.sh` (build on PC, push over adb) tested end to end.
- Docs: `TODO-AT-HOME.md` (the user's checklist), `docs/COPY-FILES-WITH-FILEZILLA.md` (copy files over USB with SFTP).

## Next steps, in order

1. 👤 **At home:** connect the phone to the home Wi-Fi, then from the S24 (Tailscale **on**) open `http://<tailscale-ip>:8080`. This is the first real test of the tailnet path. If it fails, check `tailscaled.log` and the S24's status; the fallback is Cloudflare.
2. 👤 Tailscale admin console → `m30` → **Disable key expiry**.
3. 👤 Check the admin account on the server is the user's (it already existed at 14:04 on 2026-12-08; if the user did not create it, treat it as a security issue).
4. Test: Drive upload and download, Movies short link in VLC, a full reboot with no help.
5. ~~Expiring stream links~~ built, see "Access control" above.
6. Optional: on-demand audio conversion so MKV/AC3/DTS play in the browser; embedding subtitles into the video.
7. 👤 SD card (about 128 GB): move `/data/srv/m30` onto it and update the paths in `m30-boot.sh` and `m30-start`.
8. 👤 Keep an **off-PC copy of `EFS`, `CPEFS`, `m9kefs*`**. They hold the IMEI and modem calibration and cannot be recreated.
9. FTP passive mode over the tailnet: fixed. `m30-start` passes the Tailscale IP as `M30_FTP_PUBLIC_IP` (it was advertising `127.0.0.1`). VLC itself uses EPSV, so this was not the TV problem; its saved VLC login sends a wrong password (logged as "ftp: … login failed … password length N").
   - **Real cause found 2026-12-12:** VLC sends a stored/default password first (always 6 chars here, whatever the account) and the password typed in its dialog second, on the **same** connection. ftpserverlib hung up after the first failed PASS, so the typed password never arrived and VLC showed "unable to open the MRL". Fix: patched copy of ftpserverlib v0.34.0 in `server/third_party/ftpserverlib` (`replace` in go.mod) that stays connected after a wrong password; test in `internal/ftpd/ftpd_test.go`. Deployed and confirmed on the TV: movies list in VLC. A `tv` guest account exists with the three movie folders granted. Movies play fine through the website's HTTP "Copy VLC link" on the S24 and TV.
   - Login limiter: behind userspace Tailscale every device arrived as 127.0.0.1 and shared one counter. `auth.PeerKey` now asks tailscaled (LocalAPI `whois`) for the real device, so each tailnet device has its own 10-failures-per-15-min budget.
10. Possible later: a native photos app. The user's friend's iOS app talks only to Immich, so it needs either an Immich-compatible API subset in this server or a new provider in that app.

## Gotchas learned the hard way

**Server**
- **The DB has one connection (`SetMaxOpenConns(1)`).** Never hold a query open while waiting for a lock, and take locks before the DB. On 2026-12-12 `torrent.List` (DB, then lock) and `torrent.tick` (lock, then DB) deadlocked; pages still loaded but every login (web and FTP) hung. Fixed, with `internal/torrent/deadlock_test.go`.
- **Watchdog in `m30-start`:** `/healthz` now runs a DB query; after 3 failures in a row (~90 s) the app gets SIGQUIT (every goroutine's stack goes to `m30cloud.log`) and is restarted. tailscaled is restarted after 2 min of `tailscale status` failing. No daily phone reboot: a reboot is the riskiest thing this phone does, and the watchdog covers the failure that happened.

**Phone and Android**
- **Wi-Fi guard in `m30-boot.sh`:** on 2026-12-18 at 12:49 the quick-settings Wi-Fi tile switched Wi-Fi off (`setWifiEnabled(false) : com.android.systemui`) and the phone was offline for 2 h; the app itself was fine. The boot script now checks every minute and turns Wi-Fi back on (and airplane mode off), logging to `boot.log`. Tested: Wi-Fi off, back on within a minute.
- **Magisk v26+ (31.1 tested) hangs this phone at the Samsung logo** after its "additional setup" reboot. **Magisk v25.2 works. Never update Magisk**, don't install Magisk modules.
- The Magisk app can't patch a hand-made AP tar; give it a plain `boot.img`.
- **Samsung KG/VaultKeeper lock** can block Odin flashes ("Only official released binaries..."). It cleared after Wi-Fi + automatic date/time. **Avoid factory resets.** Root exists now, so write images with `dd`, not Odin.
- Odin keeps the last AP path; restart it between flashes and run it as admin. "Can't open the serial port" = a leftover Odin process. 👤 The user downloads Odin, never Claude.
- USB is flaky: use a rear motherboard port. New PC = adb unauthorized until the prompt is accepted on the unlocked phone.
- **Restore the rooted boot:** `dd if=/sdcard/BOOT.img of=/dev/block/platform/13500000.dwmmc0/by-name/BOOT` (from the backup). Or Odin with `magisk_out/magisk25_boot_AP.tar`. The downloaded stock firmware was deleted to save disk space; re-download with Bifrost (M305FDDU8CVK1, INS) if a full stock restore is ever needed.

**The chroot (all found while setting up on 2026-12-08)**
- Android leaks `TMPDIR=/data/local/tmp` into the chroot; dpkg post-install scripts then fail. Set `TMPDIR=/tmp`.
- apt's sandbox user has no network on Android (only group 3003 does). `APT::Sandbox::User "root"` fixes it.
- Android init leaves **umask 000**; sshd then refuses a world-writable `/run/sshd`. `m30-start` sets `umask 022`.
- The mount helper must test the *last* argument (the mount target), not `$2`.
- `pkill -f` matches its own shell and kills the command. Use `pkill -x name`.
- Replacing `m30cloud` while it runs fails with "Text file busy". Stop it first (`deploy.sh` does).
- Android's resolver isn't visible to glibc; `m30-boot.sh` writes `resolv.conf`.
- Userspace Tailscale: outbound connections *from the phone* don't use the tailnet; inbound to the app does.

**The PC (Windows)**
- In Git Bash, `MSYS_NO_PATHCONV=1` keeps `/data/...` paths intact for adb but also stops path translation for native tools. Convert paths with `cygpath -m` for `adb push` and `go build -o` (see `deploy.sh`).
- `cd /d` and binary `>` redirects only work in cmd. PowerShell redirects write UTF-16 and corrupt files.
- The Samsung opensource site: search the bare model code ("M20" finds the M205F). Not needed any more.
- Go was missing on this PC; installed with `winget install GoLang.Go`.

**Local test run of the app:**
```
M30_DATA=./data/srv M30_ADDR=127.0.0.1:8080 M30_FTP_ADDR=127.0.0.1:2121 M30_SYSFS=nonexistent ./m30cloud.exe
```
The test login is in `data/test-credentials.txt` (git-ignored, and it belongs to the local copy only).

## Files outside git

| Path | What | If lost |
|---|---|---|
| `D:\Projects\m30\backup\` | Partition backups, **irreplaceable** EFS | Can't be recreated. Keep copies |
| `D:\Projects\m30\magisk_out\magisk25_boot_AP.tar` | Working rooted boot for Odin | Re-patch the stock `boot.img` with the v25.2 app |
| `tools/` | `Magisk-v25.2.apk` (in use), `Magisk-v31.1.apk` (don't use) | github.com/topjohnwu/Magisk/releases/tag/v25.2 |
| `~/.ssh/id_ed25519_m30` | The only SSH key the phone accepts | Push a new public key to `/data/debian/root/.ssh/authorized_keys` over adb |

The repo is **public** on GitHub (`origin`: unixir/M30-Server). Never commit credentials, keys, tailnet IPs, or anything from `data/`. Earlier commits already contain the phone's serial number and partition layout.

**On this PC:** Go ✅, Node ✅, adb ✅, Samsung USB driver ✅, Odin ✅, Python ✅, Docker Desktop is installed but no longer needed.

### Python course offline (added 2026-12-19)
Meant for travelling with a poor connection. The topic payload carries the answers of mcq and output questions and every
model answer (never the hidden tests), so those are marked in the browser at once; code is marked instantly only when it
equals the model answer, otherwise the server runs the tests. An unmodified lesson example shows its saved result instead
of running. Answers made in the browser are queued in localStorage (`py.queue`, `web/src/lib/pyoffline.ts`) and sent in
order when the server can be reached; opened topics and the overview are cached (`py.topic.*`, `py.overview`) for the next
visit. What was typed in a question is kept (`py.draft.*`), also across "Retry the quiz".

### Improve every model, and Mini everywhere (added 2026-12-21)
- The Dashboard button is now **Improve my models**: it improves every model that is reachable right now, one after another (US-1 on the PC, then US-1 Mini on this phone). Each model has its own `guide[-mini].json`, `history[-mini].json` and work logs (`work-*-mini.json`); Claude's example tasks are shared. Mini is slow (~4 tok/s), so it runs 2 rounds on at most 3 tests with shorter prompts. The job hunter daemon's guide file is written only for US-1. Code: `localai/improve.go` (`model`, `runModel`).
- US-1 Mini (`us-1-mini`) can be picked in Stocks and Career next to US-1 (and in the chat page). They use `localai.Pick` / `Endpoint` (URL + the Mini key) and fall back to Haiku / Claude when it isn't running. **Job Hunter is not offered Mini**: its daemon is a separate binary that only knows `us-1`.

### Device prefs and finished-task banners (added 2026-12-21)
- Settings → Display: "Phone navigation bar at the top" (`web/src/lib/device.ts`, localStorage `m30.navTop`, per device, not the account).
- `GET /api/activity` (`internal/activity`) lists background tasks and whether each is running (stocks, career, job hunter via status.json, Improve, Code agents, torrents). Each service has a cheap `Busy()`; they are registered in main.go. `web/src/components/Notifier.tsx` polls it every 8 s, and when a task it saw running has stopped and you are not on its page, shows a phone-style banner that opens the page when tapped (10 s). To cover a new task: add a `Busy()` and one `act.Add(...)` line.

### UniSense-1 chat: answers are written on the M30, pages only watch (30 Dec 2026)
- **Server** (`localai/runs.go`, tests `runs_test.go`): `POST /api/localai/chats/{id}/run` takes a question (`msg`), `again` or `compact`, saves it and returns at once. A goroutine asks the model and retries: PC off or model loading = waits up to 24 h; answer broke off = 5 tries; stuck in a loop or only thinking = once more without thinking; too long = shortens the chat first. A repeated request with the same `key` is answered once. `<id>.run` next to the chat file lets it go on after a restart and holds the queued questions (`next`). `GET .../run` = event stream for watching (everything so far, then what is new, at least every 10 s), `DELETE .../run` = stop, with `?key=` = take a queued question back. While an answer is written, `PUT` of that chat gives 409.
- **Page** (`lib/chatrun.ts`, `pages/HomeAI.tsx`): questions wait in an outbox (localStorage) until the M30 confirms them; `watchRun` connects again after 25 s of silence, on wake-up and when online. Layout like the Claude app: slim header with memory ring and menu, folded rows per process, one live line, "Queue a message". `--up/--off/--down` on `<main>` let a page fill a phone's screen.
- **Web search and "% sure"** (`localai/web.go`, `web_test.go`; US-1 only, Mini is too slow): before answering, US-1 rates its own knowledge (JSON schema, no thinking). Below 50 % or for anything recent the M30 searches and puts up to 4 results into the question; after answering it rates the answer, and below 50 % without a search it searches and answers again (one search per answer). Tavily when a key is saved (Settings, `us1/web.key`, mode 600), otherwise Wikipedia. Only the search words are sent. The switch is in the page's menu (`homeai.web`, per browser). The percentage is the model's own estimate.
- **Think first** (chat menu, US-1 only, next question only; `think` in `localai/runs.go`): that one request sends `enable_thinking: true`, although the PC's launcher runs with `--reasoning off` (checked on the real server). Hard tasks: 2 of 4 that failed were solved, one ran out of room after 2 hours. An answer that is only thinking is asked again without it.
- A picture sent to a model without the vision add-on is refused at once with a clear message (it used to be retried for 5 minutes as if the model had a hiccup).
- Career: the choices of a multiple-choice question are shuffled when it is saved (`mix` in `career.go`), because US-1 puts the right one at B most of the time. Questions whose choices or explanation refer to an order ("all of the above", "option A") stay as written.
- Python page: "Explain" on every lesson example, in the editor and on answered code questions opens a new chat (`Explain` in `Python.tsx`: `post()` to the outbox, then `/ai` with `state.chat`).
- The "finished" banner comes from `/api/activity` (task `chat`). The relay for `POST .../v1/chat/completions` (with `alive.go`) is only left for tabs still open on the old page: remove both later.

## US-1 Mini: sampling, loop guard
The Mini looped in its reasoning. Requests to it now carry non-thinking sampling (temperature 0.7, top_p 0.8, top_k 20, presence/repeat penalties) and a short system prompt asking for direct, brief answers. The chat stops the stream when the last 8 lines are identical. These are per-request settings; if it still loops, add flags to `deploy/phone/m30-mini.sh` (needs `./deploy/deploy.sh` over USB).

## Switch the Claude token from Settings
Settings → "Claude Code token" (admins): paste the output of `claude setup-token`. `PUT /api/claude/token` rewrites the `CLAUDE_CODE_OAUTH_TOKEN=` line in the job hunter's `.env` (mode 600, other lines kept); `GET` returns only whether it is set and its last 4 characters. Stocks, Career, Code and Improve read the file on every call, so it applies at once. Code: `stocks/token.go`.

## US-1 Mini switches itself off when idle
`MiniPower.autoOff` (in `localai/mini.go`, run by `Watch` every 30 s): every N minutes (Settings → US-1 Mini, default 60, 0 = never; stored in `mini.idle` in the models folder) it checks whether anything used the model since the last check. "Used" is read from the process, so it covers every caller: the llama-server's CPU time grew by more than 3 s, or `/slots` says a request is being answered right now. If not, it does what the switch does (`Set(false)`: flag removed, launcher paused, model stopped, memory freed). Switching on, or changing the interval, starts a fresh interval. Test `TestMiniAutoOff`. This is all in `m30cloud`, so it self-updates (no USB deploy).

## Low-battery alarm (needs `./deploy/deploy.sh` over USB)
`deploy/phone/m30-battery.sh` (Android side, started by `m30-boot.sh`): below 20 % and not Charging/Full it beeps every 10 s (`tinyplay` with `low-battery.wav` if the ROM has it, else a notification sound, plus a short vibration); stops once charging. `touch /data/srv/battery.alarm.off` mutes it. Untested on the M30: which of the two sound paths works depends on the ROM. (2026-12-29: this ROM has no `tinyplay`, so it is the notification path.)

**Why it matters:** on 2026-12-27 13:58 the phone shut itself down with an empty battery and stayed off for 2 days (`/data/log/power_off_reset_reason.txt`: `reason : no power`; `getprop sys.boot.reason`: `shutdown,no_power`). The alarm had been pushed to master but not deployed over USB. Changes to `deploy/phone/*` do nothing until `deploy.sh` runs.

## UniSense-1 page on phones (portrait + landscape)
Cause of "doesn't fit": the chat grid's single column grew to its widest content (long code line), so the page became wider than the screen and Chrome zoomed it out (tiny text, backdrop cut off). Now `minmax(0,1fr)` + `min-w-0` + wrapping; on phones the chat is Claude-app style (no card, 16 px text, pill composer, rounded bubbles). Short landscape screens (`orientation:landscape` and height ≤ 500 px) hide the page subtitle and size the chat to the screen so the composer stays visible.

## UniSense-1: lost answers after leaving the page, Mini prompts
- **Lost answer (reproduced, fixed):** when the page re-opened during a running reply, its "save what changed" effect ran in the same render, found no chat yet and *cleared* the dirty mark; the 30 s sync then swapped the streaming chat for the server copy (question only), and the finished reply overwrote the saved chat with that. Now: sync never replaces the chat of a running reply, the save effect skips while a reply runs and never drops an id it can't find, and `send()` always saves the finished reply from its own copy.
- **Mini:** it reads prompts at ~12 tokens/s and llama-server can't cancel a prompt it is reading (mini.log showed a cancelled 1,900-token prompt still holding the slot for 2 min, so retries queued behind it). The Mini is now sent only the newest ~1,200 tokens of the chat (the page keeps the whole chat) and never compacts.
- The 16 px phone text is gone: sizes follow Settings → Display again.

## Improve sessions (times and minutes)
Home → UniSense-1 card: next to "Improve my models", **Times** (1-50) and **For (min)** (0 = no limit). `POST /api/localai/improve {times, minutes}` goes round the reachable models up to *times* times and starts no new run after *minutes* (a run in progress is never cut short); **Stop** (`DELETE /api/localai/improve`) does the same on demand. The card shows "Run 2 of 5 · no new run after 14:35". Later rounds re-check which models are up. Each run costs ~50-150K Claude tokens per model, so keep Times small. Test `TestImproveSession`.

- **Home AI, "network error" in the middle of an answer (30 Dec 2026):** a quiet stream (model paused by the heat guard, busy, or reading) was dropped after about a minute. `localai/alive.go` now sends a comment line every 15 s to pages that ask for `text/event-stream`; a late error goes into the stream.
