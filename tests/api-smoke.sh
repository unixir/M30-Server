#!/usr/bin/env bash
# API checks from TEST_CASES.md against a FRESH local server (it runs first-run setup and creates accounts).
# Usage: tests/api-smoke.sh [base-url]   (default http://localhost:8080). Never point it at the phone.
set -u
B=${1:-http://localhost:8080}
case "$B" in http://localhost*|http://127.0.0.1*) ;; *) echo "refusing: local servers only"; exit 2 ;; esac
W=$(mktemp -d); trap 'rm -rf "$W"' EXIT
pw() { head -c 18 /dev/urandom | base64 | tr -d '/+=' ; }
AP=$(pw); UP=$(pw); GP=$(pw)
pass=0; fail=0
ok()  { pass=$((pass+1)); echo "PASS $1"; }
bad() { fail=$((fail+1)); echo "FAIL $1: $2"; }
# code <cookiejar|-> <method> <path> [curl args...] -> prints HTTP status, body in $W/body
code() { local j=$1 m=$2 p=$3; shift 3; local c=(); [ "$j" != - ] && c=(-b "$W/$j" -c "$W/$j")
  curl -s -o "$W/body" -w '%{http_code}' "${c[@]}" -X "$m" "$B$p" "$@"; }
expect() { local id=$1 want=$2 got=$3; [ "$got" = "$want" ] && ok "$id" || bad "$id" "want $want got $got ($(head -c 120 "$W/body"))"; }
json() { code "$@" -H 'Content-Type: application/json'; }

# --- accounts
expect SEC-01 200 "$(code - GET /healthz)"
code - GET /api/auth/state >/dev/null; grep -q '"setupNeeded":true' "$W/body" && ok AUTH-01 || bad AUTH-01 "$(cat "$W/body")"
expect AUTH-03 400 "$(json - POST /api/auth/setup -d '{"name":"tester","password":"short"}')"
expect AUTH-01b 200 "$(json a POST /api/auth/setup -d "{\"name\":\"tester\",\"password\":\"$AP\"}")"
expect AUTH-02 409 "$(json - POST /api/auth/setup -d "{\"name\":\"evil\",\"password\":\"$AP\"}")"
expect AUTH-08 401 "$(code - GET /api/files)"
expect AUTH-04 200 "$(json a POST /api/auth/login -d "{\"name\":\"tester\",\"password\":\"$AP\"}")"
grep -i 'set-cookie' <(curl -s -D - -o /dev/null -H 'Content-Type: application/json' -X POST "$B/api/auth/login" -d "{\"name\":\"tester\",\"password\":\"$AP\"}") | grep -qi httponly && ok AUTH-04b || bad AUTH-04b "cookie not HttpOnly"
expect AUTH-05 401 "$(json - POST /api/auth/login -d '{"name":"tester","password":"wrong-password-x"}')"
expect AUTH-11 201 "$(json a POST /api/users -d "{\"name\":\"bob\",\"password\":\"$UP\"}")"
code a GET /api/users >/dev/null; BOB=$(grep -o '"id":[0-9]*,"name":"bob"' "$W/body" | grep -o '[0-9]*' | head -1)
grep -qiE 'hash|"password"' "$W/body" && bad SEC-04 "user list leaks password data" || ok SEC-04
expect AUTH-12 201 "$(json a POST /api/users -d "{\"name\":\"guesty\",\"password\":\"$GP\",\"guest\":true}")"
expect AUTH-15 400 "$(json a POST /api/users -d "{\"name\":\"bob\",\"password\":\"$UP\"}")"
json b POST /api/auth/login -d "{\"name\":\"bob\",\"password\":\"$UP\"}" >/dev/null
json g POST /api/auth/login -d "{\"name\":\"guesty\",\"password\":\"$GP\"}" >/dev/null
expect AUTH-13 403 "$(code b GET /api/users)"
expect AUTH-10 403 "$(json b POST /api/auth/password -d '{"Old":"nope-nope-nope","New":"0123456789abc"}')"
NP=$(pw); expect AUTH-09 204 "$(json b POST /api/auth/password -d "{\"Old\":\"$UP\",\"New\":\"$NP\"}")"
expect AUTH-09b 401 "$(json - POST /api/auth/login -d "{\"name\":\"bob\",\"password\":\"$UP\"}")"
json b POST /api/auth/login -d "{\"name\":\"bob\",\"password\":\"$NP\"}" >/dev/null

# --- home
expect HOME-02 200 "$(code a GET /api/system)"
expect SEC-03a 403 "$(code g GET /api/system)"

# --- drive
expect DRV-01 200 "$(code a GET '/api/files?path=drive')"
expect DRV-02 204 "$(json a POST /api/files/mkdir -d '{"path":"drive/Docs"}')"
printf 'hello m30' > "$W/a.txt"
expect DRV-03 204 "$(code a PUT '/api/files/upload?path=drive/Docs/a.txt&offset=0&final=1' --data-binary @"$W/a.txt")"
head -c 3000000 /dev/urandom > "$W/big.bin"; head -c 2000000 "$W/big.bin" > "$W/p1"; tail -c 1000000 "$W/big.bin" > "$W/p2"
code a PUT '/api/files/upload?path=drive/big.bin&offset=0' --data-binary @"$W/p1" >/dev/null
code a PUT '/api/files/upload?path=drive/big.bin&offset=2000000&final=1' --data-binary @"$W/p2" >/dev/null
code a GET '/api/files/download?path=drive/big.bin' >/dev/null; cmp -s "$W/body" "$W/big.bin" && ok DRV-04 || bad DRV-04 "chunked upload bytes differ"
code a GET '/api/files/download?path=drive/Docs/a.txt' >/dev/null; [ "$(cat "$W/body")" = "hello m30" ] && ok DRV-05 || bad DRV-05 "download content"
expect DRV-07 204 "$(json a POST /api/files/move -d '{"from":"drive/Docs/a.txt","to":"drive/Docs/b.txt"}')"
code a GET '/api/files/search?q=b.tx' >/dev/null; grep -q 'b.txt' "$W/body" && ok DRV-10 || bad DRV-10 "$(cat "$W/body")"
expect DRV-08 204 "$(json a POST /api/files/delete -d '{"paths":["drive/Docs/b.txt"]}')"
expect DRV-09 204 "$(code a POST /api/files/trash/empty)"
code a GET '/api/files?path=../../' >/dev/null; grep -q 'm30cloud.db' "$W/body" && bad DRV-11a "escaped the home folder" || ok DRV-11a  # clamped to the user home by SafeJoin
s=$(code a GET '/api/files/download?path=../m30cloud.db'); [ "$s" = 400 ] || [ "$s" = 404 ] && ok DRV-11b || bad DRV-11b "got $s"
code b GET '/api/files?path=drive' >/dev/null; grep -q 'big.bin' "$W/body" && bad DRV-12 "bob sees tester's files" || ok DRV-12
expect DRV-13 403 "$(code g GET '/api/files?path=drive')"
expect DRV-14 404 "$(code a GET '/api/files?path=drive/nope')"

# --- photos
expect PHO-00 200 "$(code a GET /api/photos)"
expect PHO-05 403 "$(code g GET /api/photos)"

# --- movies
code a GET /api/movies >/dev/null; grep -q 'Big Buck Bunny' "$W/body" && ok MOV-01 || bad MOV-01 "$(head -c 200 "$W/body")"
MP=$(grep -o '"path":"[^"]*Big Buck Bunny.mp4"' "$W/body" | head -1 | cut -d'"' -f4)
expect MOV-03 204 "$(json a POST /api/movies/progress -d "{\"Path\":\"$MP\",\"Pos\":120,\"Dur\":600}")"
json a POST /api/movies/link -d "{\"Path\":\"$MP\"}" >/dev/null; cp "$W/body" "$W/link"
SHORT=$(grep -oE '/v/[a-z0-9]+' "$W/link" | head -1); STREAM=$(grep -oE '/stream/[^"]+' "$W/link" | head -1)
[ -n "$SHORT" ] && ok MOV-04a || bad MOV-04a "no short link: $(cat "$W/link")"
s=$(curl -s -o /dev/null -w '%{http_code}' "$B$SHORT"); [ "$s" = 302 ] || [ "$s" = 307 ] || [ "$s" = 200 ] && ok MOV-04b || bad MOV-04b "short link got $s"
U=$(curl -s -o /dev/null -w '%{redirect_url}' "$B$SHORT"); [ -z "$STREAM" ] && STREAM=${U#$B}
s=$(curl -s -o /dev/null -w '%{http_code}' -r 0-1023 "$B$STREAM"); expect MOV-02 206 "$s"
T2=$(echo "$STREAM" | sed -E 's#(/stream/[^/]*)(.)/#\1x/#'); s=$(curl -s -o /dev/null -w '%{http_code}' -r 0-10 "$B$T2"); [ "$s" = 403 ] || [ "$s" = 404 ] && ok MOV-05 || bad MOV-05 "tampered token got $s"
expect MOV-07 404 "$(code - GET /v/doesnotexist)"
expect MOV-09a 403 "$(json b POST /api/movies/delete -d '{"Path":"Delete.Me.2008/bbb.mp4"}')"
expect MOV-09 204 "$(json a POST /api/movies/delete -d '{"Path":"Delete.Me.2008/bbb.mp4"}')"
code g GET /api/movies >/dev/null; grep -q 'Big Buck Bunny' "$W/body" && bad MOV-10 "guest sees ungranted movie" || ok MOV-10
expect MOV-11 204 "$(json a PUT "/api/users/$BOB/grants" -d '{"Grants":[{"path":"Big Buck Bunny","write":false}]}')"
code b GET /api/movies >/dev/null; grep -q 'Big Buck Bunny' "$W/body" && ok MOV-11b || bad MOV-11b "granted movie missing"
printf '1\n00:00:01,000 --> 00:00:02,000\nHi\n' > "$W/s.srt"
s=$(code a PUT "/api/movies/subtitle?path=$(printf %s "$MP" | sed 's/ /%20/g')&name=test.srt" --data-binary @"$W/s.srt"); [ "${s:0:1}" = 2 ] && ok MOV-08 || bad MOV-08 "got $s $(cat "$W/body")"

# --- torrents
expect TOR-02 400 "$(code a POST /api/torrents --data-binary 'not a magnet')"
s=$(code a POST /api/torrents --data-binary 'magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567&dn=m30-test'); [ "${s:0:1}" = 2 ] && ok TOR-01 || bad TOR-01 "got $s $(cat "$W/body")"
code a GET /api/torrents >/dev/null; TID=$(grep -o '"id":[0-9]*' "$W/body" | head -1 | grep -o '[0-9]*')
[ -n "$TID" ] && { s=$(code a POST "/api/torrents/$TID/pause"); [ "${s:0:1}" = 2 ] && ok TOR-03 || bad TOR-03 "got $s"; s=$(code a POST "/api/torrents/$TID/remove"); [ "${s:0:1}" = 2 ] && ok TOR-04 || bad TOR-04 "got $s $(cat "$W/body")"; } || bad TOR-03 "no torrent listed"
expect SEC-03b 403 "$(code g GET /api/torrents)"

# --- job hunter
expect JOB-01 403 "$(code b GET /api/jobhunter)"
code a GET /api/jobhunter/jobs >/dev/null; n=$(grep -o '"ID"' "$W/body" | wc -l); first=$(grep -o '"Status":"[a-z]*"' "$W/body" | head -1)
[ "$n" = 3 ] && [ "$first" = '"Status":"ready"' ] && ok JOB-05 || bad JOB-05 "count $n first $first"
expect JOB-03 400 "$(json a PUT /api/jobhunter/config -d '{"intervalHours":0,"minMatch":70,"titles":["x"],"locations":["y"]}')"
expect JOB-02 204 "$(json a PUT /api/jobhunter/config -d '{"intervalHours":4,"minMatch":75,"titles":["Senior .NET Developer"],"locations":["Pune"]}')"
expect JOB-04 202 "$(code a POST /api/jobhunter/run)"
code a GET /api/jobhunter/mails >/dev/null; grep -q 'new match' "$W/body" && ok JOB-10 || bad JOB-10 "$(cat "$W/body")"

# --- webdav, ftp, spa
expect DAV-02 401 "$(curl -s -o /dev/null -w '%{http_code}' -X PROPFIND "$B/dav/")"
expect DAV-01 207 "$(curl -s -o /dev/null -w '%{http_code}' -u "tester:$AP" -X PROPFIND -H 'Depth: 1' "$B/dav/")"
expect DAV-03 201 "$(curl -s -o /dev/null -w '%{http_code}' -u "tester:$AP" -T "$W/a.txt" "$B/dav/drive/dav.txt")"
curl -s --max-time 10 "ftp://127.0.0.1:2121/" -u "tester:$AP" | grep -q 'Big Buck Bunny' && ok FTP-01 || bad FTP-01 "no listing"
curl -s --max-time 10 "ftp://127.0.0.1:2121/" -u "tester:wrong-password-x" >/dev/null; [ $? -eq 67 ] && ok FTP-02 || bad FTP-02 "wrong password not refused with 530"
expect NAV-06 200 "$(code - GET /drive)"
expect SEC-05 400 "$(json a POST /api/files/mkdir -d '{not json')"
expect AUTH-14 204 "$(code a DELETE "/api/users/$BOB")"
expect AUTH-07 204 "$(code b POST /api/auth/logout)"
expect AUTH-07b 401 "$(code b GET /api/files?path=drive)"

# --- rate limit last: it blocks this IP for 15 minutes
for i in $(seq 1 12); do s=$(json - POST /api/auth/login -d '{"name":"tester","password":"wrong-password-x"}'); done
expect AUTH-06 429 "$s"

echo "== $pass passed, $fail failed"
[ "$fail" = 0 ]
