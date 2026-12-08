# M30 server: to do when you get home

Tailscale address of the phone: `100.x.y.z` (see the Tailscale admin console; the same on any network, no router ports needed).

## At home
- [ ] Connect the phone to the home Wi-Fi.
- [ ] Optional: a static IP. Nothing depends on the LAN address. If you want one, make a DHCP reservation in the router for the phone's Wi-Fi MAC (Settings → About phone → Status) rather than setting it on the phone.
- [ ] Leave the phone plugged in with the screen off.
- [ ] Wait about 2 minutes after boot, then test from the S24: Tailscale app **on**, Chrome → `http://100.x.y.z:8080` (type `http://`, not `https://`).
  - It did not open before. The S24 was shown as offline in Tailscale at that point. If it still fails with the S24 connected, tell Claude. Next step is checking the phone's logs, and Cloudflare is the fallback.

## Tailscale admin console (https://login.tailscale.com/admin/machines)
- [ ] `m30` menu → **Disable key expiry** (otherwise it drops off the tailnet after 180 days).

## On the server
- [ ] Create the admin account on first visit, with a strong password.
- [ ] Test: upload and download a file in Drive.
- [ ] Test: Movies → "Copy VLC link" → VLC "Open network stream" on the S24, and check seeking.
- [ ] Reboot the phone, wait about 2 minutes, and check that the web page comes back by itself.

## Later
- [ ] SD card (about 128 GB): tell Claude when it's in. The data folder `/data/srv/m30` has to move onto it.
- [ ] Copy `backup/m30backup` (EFS, CPEFS, m9kefs*) somewhere off this PC. It holds the IMEI and modem calibration and can't be recreated.
- [ ] Check whether the phone's charge level can be capped. Running plugged in 24/7 can swell the battery over time (not checked yet).

## Open items for Claude
- Subtitles on the website, plus an optional subtitle link for VLC.
- Expiring stream links (signed with a time limit).
- Optional: on-demand audio conversion so MKV/AC3/DTS play in the browser.
- Replace `deploy/deploy.sh` and remove the unused Docker files from the repo.
- Update PROGRESS.md. It still describes the Docker and custom-kernel plan.
