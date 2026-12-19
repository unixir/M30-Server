---
id: jsoncsv
track: work
title: JSON, CSV and messy data
area: data
minutes: 8
---
Integration work is mostly turning someone else's messy export into clean records. `json` and `csv` are in the standard library.

```python
import json

raw = '{"id": 7, "tags": ["a", "b"], "meta": {"active": true, "score": null}}'
doc = json.loads(raw)                    # str -> Python objects
print(doc["meta"]["active"], doc["meta"]["score"], type(doc["tags"]))
print(json.dumps(doc, sort_keys=True))  # dumps: Python object -> JSON string
```
```output
True None <class 'list'>
{"id": 7, "meta": {"active": true, "score": null}, "tags": ["a", "b"]}
```

JSON maps to `dict`, `list`, `str`, `int`/`float`, `bool` and `None`. `loads`/`dumps` work on strings, `load`/`dump` on file objects. Dates and `Decimal` aren't JSON types: convert them yourself (`default=str`, or pydantic later).

## CSV

```python
import csv, io

text = "name,age,city\nAnn,31,Mumbai\nBo,,Pune\n  Cy ,x,\n"
rows = list(csv.DictReader(io.StringIO(text)))  # DictReader: each row is a dict keyed by the header
print(rows[1])

clean = []
for r in rows:
    name = r["name"].strip()
    if not name:
        continue
    try:
        age = int(r["age"])
    except ValueError:
        age = None
    clean.append({"name": name, "age": age, "city": r["city"] or None})  # x or None: an empty string becomes None
print(clean)

out = io.StringIO()
w = csv.DictWriter(out, fieldnames=["name", "age"], extrasaction="ignore")
w.writeheader()
w.writerows(clean)  # writerows writes many rows at once
print(out.getvalue().splitlines())
```
```output
{'name': 'Bo', 'age': '', 'city': 'Pune'}
[{'name': 'Ann', 'age': 31, 'city': 'Mumbai'}, {'name': 'Bo', 'age': None, 'city': 'Pune'}, {'name': 'Cy', 'age': None, 'city': None}]
['name,age', 'Ann,31', 'Bo,', 'Cy,']
```

- `csv.DictReader` gives each row as a dict keyed by the header. Everything is a **string**: convert and validate yourself.
- Open real files with `open(path, newline="", encoding="utf-8")` for the `csv` module.
- Use the module, never `line.split(",")`: quoted fields can contain commas and newlines.
- Real exports have BOMs (`encoding="utf-8-sig"`), odd delimiters (`delimiter=";"`), blank rows and inconsistent types. Normalise at the edge, once, into clean dicts or dataclasses, and let the rest of the code trust them.

## Defensive access

```python
payload = {"user": {"profile": None}, "items": []}
name = (payload.get("user") or {}).get("profile") or {}  # (x or {}) guards against None before .get
print(name.get("email", "n/a"), payload.get("items", [None])[:1])  # get() with a default; [:1] is safe on an empty list
```
```output
n/a []
```

Chain `.get(...)` with `or {}` for optional nesting. For anything bigger, validate with pydantic instead of hand-writing checks.

## Quiz

### mcq
Why not parse CSV with `line.split(",")`?
- [ ] it's slower
- [x] quoted fields can contain commas and newlines
- [ ] `split` doesn't exist for strings
- [ ] CSV uses semicolons
> The csv module handles quoting rules for you.

### mcq
What type is `row["age"]` from `csv.DictReader` for the cell `31`?
- [ ] `int`
- [x] `str`
- [ ] `float`
- [ ] it depends on the column
> CSV has no types. You convert explicitly and decide what bad values mean.

### mcq
`json.loads('{"a": null}')` gives:
- [ ] `{"a": "null"}`
- [ ] an error
- [x] `{'a': None}`
- [ ] `{}`
> JSON `null` becomes `None`, `true`/`false` become `True`/`False`.

### output
What does this print?
```python
import json
print(json.dumps({"b": 1, "a": [1, None, True]}, sort_keys=True))
```
= {"a": [1, null, true], "b": 1}
> `dumps` writes JSON text: `None` to `null`, `True` to `true`, keys sorted here.

### output
What does this print?
```python
import csv, io
r = csv.reader(io.StringIO('a,"b,c",d\n'))
print(next(r))
```
= ['a', 'b,c', 'd']
> The quoted field keeps its comma.

### code
Write `load_users(csv_text)` that parses CSV text with columns `name,age`, skips rows with an empty name, converts `age` to `int` (use `None` if it isn't a number) and returns a list of dicts.
```python test
t = "name,age\nAnn,31\n,5\nBo,x\n"
assert load_users(t) == [{"name": "Ann", "age": 31}, {"name": "Bo", "age": None}]
assert load_users("name,age\n") == []
```
```python model
import csv
import io

def load_users(csv_text):
    users = []
    for row in csv.DictReader(io.StringIO(csv_text)):
        name = row["name"].strip()
        if not name:
            continue
        try:
            age = int(row["age"])
        except ValueError:
            age = None
        users.append({"name": name, "age": age})
    return users
```
> This is the pattern for every messy import: strip, skip, convert, default.
