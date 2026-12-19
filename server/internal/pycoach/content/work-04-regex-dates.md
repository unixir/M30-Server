---
id: regexdates
track: work
title: Regular expressions and dates
area: data
minutes: 8
---
## re

Use raw strings (`r"..."`) so backslashes reach the regex engine.

```python
import re

text = "Order #1042 shipped 2026-01-15; order #77 pending 2026-02-03"
print(re.findall(r"#(\d+)", text))  # (\d+) is a capture group: only the digits come back
print(re.search(r"(\d{4})-(\d{2})-(\d{2})", text).groups())  # \d{4} = exactly 4 digits; groups() = all the captures
m = re.search(r"(?P<id>\d+) shipped", text)  # (?P<id>...) names a group
print(m["id"], m.start(), bool(re.fullmatch(r"\d+", "123")))  # m["id"] reads it; start() is its position
print(re.sub(r"\s+", " ", "a   b \n c"), re.split(r"[;,]\s*", "a; b,c"))  # \s+ = a run of whitespace
pat = re.compile(r"^[\w.+-]+@[\w-]+\.[\w.]+$")  # ^ and $ anchor the whole string; [\w.+-]+ = word characters, dot, plus or dash
print(bool(pat.match("ann@example.com")), bool(pat.match("nope@")))
```
```output
['1042', '77']
('2026', '01', '15')
1042 7 True
a b c ['a', 'b', 'c']
True False
```

- `search` finds the first match anywhere, `match` anchors at the start, `fullmatch` needs the whole string, `findall` returns all matches, `sub` replaces, `split` splits.
- Groups `(...)` capture (`.groups()`, `m[1]`); named groups `(?P<name>...)` read better. A match object is truthy, `None` is falsy: always check before using it.
- `re.compile` once for a pattern used in a loop. Quantifiers are greedy by default; add `?` (`.*?`) for the shortest match.
- A regex is the wrong tool for HTML or nested JSON; use a parser. It is fine for IDs, log lines and simple extraction.

## datetime

```python
from datetime import datetime, date, timedelta, timezone
from zoneinfo import ZoneInfo

d = datetime(2026, 1, 15, 9, 30, tzinfo=timezone.utc)
print(d.isoformat(), d.strftime("%d %b %Y"), d.weekday())  # weekday(): Monday is 0
print(d + timedelta(days=20, hours=3))  # timedelta is a duration
ist = d.astimezone(ZoneInfo("Asia/Kolkata"))  # converts the time zone, same instant
print(ist.isoformat(), ist.utcoffset())
print(datetime.fromisoformat("2026-03-01T10:00:00+00:00") - d)  # datetime - datetime = timedelta
print(datetime.strptime("03/02/2026", "%d/%m/%Y").date(), date(2026, 3, 1) > date(2026, 2, 28))  # strptime parses text using a format string
```
```output
2026-01-15T09:30:00+00:00 15 Jan 2026 3
2026-02-04 12:30:00+00:00
2026-01-15T15:00:00+05:30 5:30:00
45 days, 0:30:00
2026-02-03 True
```

- **Naive** datetimes have no timezone; **aware** ones do. Mixing them raises `TypeError`. In services keep everything aware and in UTC, convert to a local zone only for display.
- `datetime.now(timezone.utc)` is "now"; avoid `utcnow()` (deprecated, returns a naive value).
- `fromisoformat` and `isoformat` are the safe wire format for APIs; `strptime`/`strftime` handle other formats (`%Y %m %d %H %M %S %b`).
- Subtracting datetimes gives a `timedelta` (`.days`, `.total_seconds()`).
- `zoneinfo` is in the standard library (on Windows you may also need the `tzdata` package).

## Quiz

### mcq
What does `re.match(r"\d+", "abc123")` return?
- [ ] a match for `123`
- [x] `None`, because `match` only matches at the start of the string
- [ ] a list
- [ ] an error
> Use `re.search` to find a pattern anywhere.

### mcq
Why write regexes as `r"\d+"`?
- [ ] it makes them faster
- [x] raw strings keep backslashes literal, so the regex engine sees `\d`
- [ ] it is required syntax
- [ ] it enables Unicode
> Without `r`, sequences like `\b` or `\1` get interpreted by Python first.

### mcq
What goes wrong when you subtract a naive and an aware datetime?
- [ ] the result is in UTC
- [ ] the naive one is assumed to be local
- [x] `TypeError`
- [ ] the result is zero
> Choose a policy: aware UTC internally, convert at the edges.

### output
What does this print?
```python
import re
print(re.sub(r"(\w+)@(\w+)\.com", r"\2:\1", "ann@site.com bo@x.com"))
```
= site:ann x:bo
> Backreferences `\1` and `\2` reorder the captured groups.

### output
What does this print?
```python
from datetime import date, timedelta
d = date(2026, 1, 31)
print(d + timedelta(days=1), (date(2026, 3, 1) - d).days, d.strftime("%a %d"))
```
= 2026-02-01 29 Sat 31
> Date arithmetic crosses month ends for you. 31 January 2026 is a Saturday.

### code
Write `extract_ids(text)` returning the list of integers that follow a `#` in the text, in order: `"#5 and #12"` gives `[5, 12]`.
```python test
assert extract_ids("#5 and #12") == [5, 12]
assert extract_ids("no ids, price 5") == []
assert extract_ids("#007 #") == [7]
```
```python model
import re

def extract_ids(text):
    return [int(m) for m in re.findall(r"#(\d+)", text)]
```
> `findall` with one group returns just the group's text. `int("007")` is 7.
