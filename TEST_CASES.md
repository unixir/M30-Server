# M30 Cloud: test cases

How to run: **A** = automated (`go test ./...` in `server/`, `go test` in the job hunter repo), **API** = curl against a running server, **UI** = in a browser, **Dev** = on a real device (phone, TV, VLC). The local test server runs on the PC with a throwaway data folder (see "Local test server" at the end); never test destructive cases against the phone's real data.

Status column: filled in by the last run (see "Last run" at the end).

## 1. Accounts and sign-in

| ID | Case | Steps | Expected |
|---|---|---|---|
| AUTH-01 | First-run setup | Fresh data folder, open `/` | Setup screen (create admin). `GET /api/auth/state` → `setupNeeded: true` |
| AUTH-02 | Setup only once | After setup, `POST /api/auth/setup` again | Refused (4xx), no second admin |
| AUTH-03 | Setup password rules | Setup with mismatched confirm / too-short password | Form error, nothing created |
| AUTH-04 | Login OK | Correct user + password | Lands on Home, session cookie is HttpOnly |
| AUTH-05 | Login wrong password | Wrong password | "wrong username or password"-style error, no cookie |
| AUTH-06 | Login rate limit | 10+ wrong logins from one device | Further attempts refused for a while; a different device is not blocked (per-device via Tailscale whois) |
| AUTH-07 | Logout | Sign out | Cookie cleared, `/api/*` returns 401, UI back to login |
| AUTH-08 | API without session | `GET /api/files` with no cookie | 401 |
| AUTH-09 | Change password | Settings → Security, correct current + matching new | "Password changed"; old password stops working |
| AUTH-10 | Change password, wrong current / mismatch | Wrong current, or new ≠ confirm | Error toast, password unchanged |
| AUTH-11 | Create user (admin) | Settings → Family accounts → Add account | User listed, home folders created (`drive/`, `photos/`) |
| AUTH-12 | Create guest | Create guest | Guest listed as read-only |
| AUTH-13 | Non-admin can't manage users | As normal user `GET/POST /api/users` | 403 |
| AUTH-14 | Delete user | Admin deletes a user | User gone, can't log in |
| AUTH-15 | Duplicate username | Create a user that exists | Error, no duplicate |

## 2. Navigation and layout

| ID | Case | Steps | Expected |
|---|---|---|---|
| NAV-01 | Desktop sidebar | Width ≥ 768 px | Sidebar with all pages; Job Hunter only for admins |
| NAV-02 | Phone tab bar | Width 375 px, admin | 4 tabs + **More**; More lists Torrents, Job Hunter, Settings |
| NAV-03 | More closes on navigation | Open More, tap a page | Page opens, menu closes; More is highlighted while on one of its pages |
| NAV-04 | Guest navigation | Log in as guest | Only Movies and Settings, no More button; other URLs redirect to Movies |
| NAV-05 | Command palette | Ctrl+K, type "Drive", Enter | Goes to Drive; search text offers "Search files" |
| NAV-06 | Deep link refresh | Reload on `/drive`, `/movies` | Same page (SPA fallback), not 404 |

## 3. Home (dashboard)

| ID | Case | Steps | Expected |
|---|---|---|---|
| HOME-01 | System tiles | Open Home | CPU, memory, battery, temperature, disk shown (or "unavailable" where the platform has no sysfs) without a crash |
| HOME-02 | `GET /api/system` | Call API | JSON with disk and memory; guest gets 403 |

## 4. Drive

| ID | Case | Steps | Expected |
|---|---|---|---|
| DRV-01 | List root | Open Drive | Folders/files of `drive/`, empty state when empty |
| DRV-02 | New folder | Folder → name | Folder appears |
| DRV-03 | Upload small file | Upload a text file | Appears with size; upload tray shows finished |
| DRV-04 | Upload large file (chunked) | Upload > chunk size | Completes, byte size identical |
| DRV-05 | Download | Download icon | File downloads with the right name and bytes |
| DRV-06 | Preview | Click image/PDF/text/video | Inline preview of the right kind |
| DRV-07 | Rename | Rename a file | New name listed, old gone |
| DRV-08 | Delete to trash | Delete | "Moved to trash"; file in trash |
| DRV-09 | Empty trash | Empty trash, confirm | Trash empty, files gone for good |
| DRV-10 | Search | Type part of a filename | Matching files from any folder |
| DRV-11 | Path traversal | `GET /api/files?path=../../` and `download?path=../m30cloud.db` | Clamped to the user home (never lists or serves anything outside it) |
| DRV-12 | Users are isolated | User B lists `drive` | Sees only own files; can't download A's by path |
| DRV-13 | Guest blocked | Guest calls `/api/files` | 403 |
| DRV-14 | Missing folder | `?path=drive/nope` | 404 "folder not found", UI shows a friendly message |

## 5. Photos

| ID | Case | Steps | Expected |
|---|---|---|---|
| PHO-01 | Index | Put a JPEG in `photos/`, Rescan | Shows in the grid within about a minute |
| PHO-02 | Thumbnail + viewer | Click a photo | Viewer opens; next/previous; Esc closes |
| PHO-03 | Download original | Viewer → download | Original bytes |
| PHO-04 | Upload | Upload from Photos page | Lands in `photos/`, indexed |
| PHO-05 | Other user's photo id | User B `GET /api/photos/{A's id}/view` | 404/403 |

## 6. Movies and streaming

| ID | Case | Steps | Expected |
|---|---|---|---|
| MOV-01 | List | Video files in movies folder | Listed with poster/title |
| MOV-02 | Play in browser | Play | Player opens, seek works (HTTP Range → 206) |
| MOV-03 | Resume | Watch, close, reopen | "Continue watching" with the position; "Start over" resets |
| MOV-04 | VLC link | Copy VLC link | Short link `/v/<code>` that redirects to a signed `/stream/...` URL and plays in VLC (Dev) |
| MOV-05 | Tampered stream token | Change one character of the token | 403 |
| MOV-06 | Expired token | Token with past expiry | 403 |
| MOV-07 | Unknown short link | `/v/doesnotexist` | 404 |
| MOV-08 | Subtitles | Upload .srt | Converted/served as WebVTT, selectable in the player |
| MOV-09 | Delete movie (admin) | Delete | Gone from list and disk; non-admin refused |
| MOV-10 | Guest access | Guest with granted folders | Sees only granted movies; stream of others refused |
| MOV-11 | Access grants | Settings → choose folders for a user | Saved ("Access saved"); user sees only those |
| MOV-12 | TV playback | Short link in VLC on the Vu TV (Dev) | Hardware decode, ~24 fps, no buffering (measured 2026-12-09) |

## 7. Torrents

| ID | Case | Steps | Expected |
|---|---|---|---|
| TOR-01 | Add magnet | Paste magnet | "Added to the queue"; listed as queued/downloading |
| TOR-02 | Bad magnet | Paste random text | Error, nothing added |
| TOR-03 | Pause / resume | Pause then resume | State changes |
| TOR-04 | Remove from list / remove + delete | Each option | Entry gone; files kept / deleted |
| TOR-05 | Live updates | Keep page open | Progress updates via `/api/torrents/events` |
| TOR-06 | Max active + free-space guard | More than `MAX_ACTIVE` queued, low disk | Extra ones wait; nothing starts below the free-space floor |
| TOR-07 | Finished → Movies | A finished download | Moved into Movies, appears on the Movies page |

## 8. Job Hunter (admin)

| ID | Case | Steps | Expected |
|---|---|---|---|
| JOB-01 | Admin only | Non-admin opens `/jobs` or `/api/jobhunter` | Redirect / 403 |
| JOB-02 | Settings load and save | Change frequency, match %, titles, locations; Save | "settings saved"; `config.json` updated, other keys kept |
| JOB-03 | Settings validation | Frequency 0 or 49, match 0, empty titles | 400 with the reason |
| JOB-04 | Run now | Run now | `run-now` file written; toast |
| JOB-05 | Jobs list | state.json with ready/match/low/rejected jobs | Only ready, match and low ≥ 50 %, ready first |
| JOB-06 | Job details | Tap a job | Window with company, location, match, reason, posting button |
| JOB-07 | Resume download | Ready job → tap the PDF | Downloads from `drive/Jobs/<folder>/` (no "folder not found") |
| JOB-08 | Create on request | Open a match → "Create resume" / "Create cover letter" | Button shows "Creating…", a `requests/<kind>-<hash>.json` appears; within ~2 min the PDF shows under Prepared files and the button reads "Recreate". A failure shows "Last attempt failed: …" |
| JOB-11 | Below match level | Open a "low" job | No create buttons, "Below your match level" text |
| JOB-09 | Posting link | Tap the open-link icon on a row | Opens the posting, does not open the details window |
| JOB-10 | Mail log | Expand mails | Last 30 days, newest first, links clickable |
| JOB-11 | Feature off | `M30_JOBHUNTER_DIR` unset | `/api/jobhunter` 404; page shows an error, no crash |
| JOB-12 | Location honesty (daemon, A) | Description ends with "Location: ... Office Hyderabad" | Scorer gets the end of the text (`TestBriefKeepsTheEnd`); job not tagged remote |

## 8b. Stocks (admin)

| ID | Case | Steps | Expected |
|---|---|---|---|
| STK-01 | Admin only | Non-admin or signed-out opens `/stocks` or `/api/stocks` | Redirect / 401 / 403 |
| STK-02 | Save holdings | Enter RELIANCE 20 @ 1250, TCS 10 @ 3600; Save | "Saved"; each row shows price, worth, gain %, weight % |
| STK-03 | Names and bad symbols | Save "Reliance Industries", "tata motors", "Larsen & Toubro"; then "NOTREAL123"; then RELIANCE twice | Names saved as RELIANCE, TMPV, LT; unknown name: 400 "not found on NSE or BSE"; twice: 400 "is in the list twice" |
| STK-03b | Edit goal on its tile | Tap the Monthly goal amount, type 7500, Enter | "Monthly goal saved"; tile and Settings show ₹7,500; Escape cancels |
| STK-04 | Bad quantity refused | Quantity 0 or negative | 400, nothing saved |
| STK-05 | Watchlist | Save INFY, SBIN | Chips show price and any signal; sell-type rules never fire on watchlist stocks |
| STK-06 | Settings validation | Run times `7:00`, model `gpt`, effort `turbo`, goal `abc` | 400 with a clear message for each; no effort sent saves "off" |
| STK-06b | Model and effort | Pick Sonnet + Medium; Save; reload | Both stay selected; the next brief uses them |
| STK-07 | Run now | Press Run now | Within about a minute: summary plus one verdict per signal, share counts, measured hit rate vs chance |
| STK-08 | No token | Run with no `CLAUDE_CODE_OAUTH_TOKEN` in the job hunter `.env` | Brief shows "no Claude token…" |
| STK-09 | Sell is capped | Claude asks to sell more shares than held | Quantity capped to the holding (unit test) |
| STK-10 | No new data, no call | Scheduled run with the same closes and holdings as the last brief | No new brief, no tokens used |
| STK-11 | Scorecard | 4 weeks after a buy/sell verdict | Live record under "How often each signal was right" counts it right or wrong |
| STK-12 | Phone layout | 375 px wide | Symbols like HDFCBANK fit; losses show as -₹… |

## 9. WebDAV and FTP

| ID | Case | Steps | Expected |
|---|---|---|---|
| DAV-01 | WebDAV list | `PROPFIND /dav/` with basic auth | 207 with the user's folders |
| DAV-02 | WebDAV no auth | Without credentials | 401 |
| DAV-03 | WebDAV upload/download | PUT then GET a file | Same bytes; shows in Drive |
| FTP-01 | FTP login + list | `curl ftp://user:pass@host:2121/` | Movie listing |
| FTP-02 | FTP wrong password | Wrong password | 530; logged with length only |
| FTP-03 | PASV address | Over Tailscale | PASV reply has the public IP, not 127.0.0.1 |
| FTP-04 | VLC browse (Dev) | Add server in VLC on TV/phone | Lists and plays movies |

## 10. Security and robustness

| ID | Case | Steps | Expected |
|---|---|---|---|
| SEC-01 | Health check | `GET /healthz` | `ok` without login |
| SEC-02 | Admin-only routes | Normal user: users, grants, movie delete, job hunter | 403 |
| SEC-03 | Guest-only movies | Guest: files, photos, torrents, system | 403 |
| SEC-04 | No secrets in responses | `/api/users` | No password hashes |
| SEC-05 | Large/invalid JSON | Garbage body to POST endpoints | 400, server stays up |
| SEC-06 | Boot survival (Dev) | Reboot the phone | m30cloud, FTP, jobhunter and tailscaled back within a minute |

## Local test server

```
cd server && go build -o ../data/m30cloud-test.exe ./cmd/m30cloud
M30_DATA=<empty scratch folder> M30_FTP_ADDR=127.0.0.1:2121 M30_JOBHUNTER_DIR=<scratch>/jh ./data/m30cloud-test.exe
```
Then open http://localhost:8080 and create a throwaway admin on the setup screen.

## Last run: 2026-12-10 (local test server on the PC, Chrome-based browser pane)

- **Automated:** `go test ./...` in `server/` all pass; job hunter repo tests pass (incl. `TestBriefKeepsTheEnd`); web `tsc` clean.
- **API (`tests/api-smoke.sh`): 70/70 pass.** Covers AUTH-01..15, HOME-02, DRV-01..14, MOV-01..11, TOR-01..04, JOB-01..05/10, DAV-01..03, FTP-01..02, SEC-01..05, NAV-06.
- **UI, phone size (375 px) and desktop:** pass for AUTH-01/03 (setup form, mismatch message), HOME-01, NAV-01..05, DRV-01/02/06, MOV-02/03 (1080p plays, seek to 5:00, Continue watching), MOV-10/11 (guest sees only the granted movie, no delete button, `/drive` redirects to Movies), JOB-06/07/08, Settings guest creation and folder grants.
- **Bugs found and fixed in this run:**
  - Job details showed "Folder not found": it asked for `Jobs/<folder>` instead of `drive/Jobs/<folder>`.
  - Phone: movie titles were cut to about 3 letters by the two icons; icons now sit under the title.
  - Phone: the "Watch on your TV with VLC" card squeezed its text into a narrow column; the button now wraps below.
- **Notes, not bugs:** DRV-11 `../../` is clamped to the user home (safe). Movies without a poster log a 404 for the poster (placeholder shows). Photo thumbnails (PHO-02) need `vipsthumbnail`, present on the phone, not on the PC, so they were not checked locally.
- **Stocks (added the same day):** STK-01..08 and 12 pass locally, including a real Claude brief (about 2.8K tokens); STK-09 by unit test. STK-10 needs two scheduled runs and STK-11 needs 4 weeks.
- **Not run (need real devices or long runs):** TOR-05..07 (real downloads), PHO-04 (upload from the page), FTP-03/04, MOV-04 in VLC, MOV-12, SEC-06, JOB-09/11. MOV-12 was measured on the TV on 2026-12-09.
