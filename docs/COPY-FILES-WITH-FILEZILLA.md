# Copy files to and from the M30 server with FileZilla (over USB)

Use this to put movies, subtitles or other files on the phone server from the PC, and to get them back.
It goes through the USB cable (adb) and SFTP, so nothing is exposed on the network.

## One-time setup
1. Install **FileZilla Client** (free): https://filezilla-project.org
2. Keep USB debugging on for the phone, and the phone unlocked the first time you plug it in.
3. The SSH key for the server is on this PC at `C:\Users\<you>\.ssh\id_ed25519_m30`.
   It is the only key the phone accepts. Keep it private and back it up.

## Every time you connect
1. Plug the phone into the PC.
2. Open a terminal and run:
   ```
   adb forward tcp:2222 tcp:22
   ```
   This tunnel lasts until you unplug the phone or restart adb. Run it again after replugging.
3. In FileZilla open **File → Site Manager → New site** and fill in:

   | Field | Value |
   |---|---|
   | Protocol | SFTP - SSH File Transfer Protocol |
   | Host | `127.0.0.1` |
   | Port | `2222` |
   | Logon Type | Key file |
   | User | `root` |
   | Key file | `C:\Users\<you>\.ssh\id_ed25519_m30` |

4. Click **Connect**. If FileZilla offers to convert the key to its own format, say yes and save the
   converted file somewhere private. Accept the host key the first time.

## Where things are on the server
| What | Folder |
|---|---|
| Movies (also Drive → drive → Movies on the web page) | `/srv/m30/users/unixir/drive/Movies/` |
| All Drive files | `/srv/m30/users/unixir/drive/` |
| Photos | `/srv/m30/users/unixir/photos/` |
| Server data | `/srv/m30/` |

## Copying
- **To the server:** drag files from the left (PC) pane to the right (server) pane.
- **From the server:** drag the other way.
- Files you copy in are owned by root, which is what the server runs as, so it can read them.

## Subtitles
Put the `.srt` (or `.vtt`) file in the same folder as the movie. The web player finds it by itself:
- If the movie is alone in its folder (the usual torrent layout), every subtitle file in that folder
  and its `Subs/` folder is used.
- If several movies share a folder, name the subtitle after the movie, for example
  `My Movie.mkv` and `My Movie.en.srt`.

Reload the Movies page afterwards. VLC does not pick subtitles up from a stream link, so for VLC
copy the `.srt` to the TV or add it from VLC's Subtitle menu.

## Do not touch
- `/srv/m30/m30cloud.db` (and the `-wal` / `-shm` files next to it): the server's database.
- `/srv/m30/users/unixir/drive/Movies/incoming/` while a download is running.
- Moving or renaming a movie changes its VLC link, because links are based on the path.

## If it does not connect
- `Connection refused`: the tunnel is not running. Run `adb forward tcp:2222 tcp:22` again.
- `adb devices` shows nothing or `unauthorized`: unlock the phone and accept the USB debugging prompt.
- `Permission denied (publickey)`: FileZilla is using the wrong key file.
- Still stuck: `adb shell su -c "netstat -tlnp | grep :22"` should show sshd on `127.0.0.1:22`.
