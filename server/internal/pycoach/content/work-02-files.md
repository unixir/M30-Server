---
id: files
track: work
title: Files and pathlib
area: data
minutes: 6
---
Use `pathlib.Path` for paths and `with open(...)` for files. Paths are objects, joined with `/`, not strings glued with separators.

```python
from pathlib import Path
import tempfile

with tempfile.TemporaryDirectory() as tmp:
    root = Path(tmp)
    report = root / "reports" / "jan.txt"  # / joins path parts
    report.parent.mkdir(parents=True, exist_ok=True)  # like mkdir -p
    report.write_text("alpha\nbeta\n", encoding="utf-8")  # writes the whole file at once
    print(report.name, report.stem, report.suffix, report.exists())
    print(report.read_text(encoding="utf-8").splitlines())
    for p in sorted(root.rglob("*.txt")):  # rglob = recursive glob
        print(p.relative_to(root), p.stat().st_size)  # the path below root
```
```output
jan.txt jan .txt True
['alpha', 'beta']
reports/jan.txt 11
```

`read_text`/`write_text` cover small files. `rglob("*.txt")` walks a tree, `iterdir()` lists a folder, `unlink()` deletes, `rename()` moves, `Path.home()` and `Path.cwd()` are the usual starting points. `os.path` still works but pathlib is clearer.

## open() and encodings

```python
import tempfile, os

path = os.path.join(tempfile.mkdtemp(), "data.txt")
with open(path, "w", encoding="utf-8") as f:  # with closes the file at the end, like using
    f.write("café\n")
    f.write("naïve\n")

with open(path, encoding="utf-8") as f:       # iterating yields lines, lazily
    for n, line in enumerate(f, start=1):
        print(n, line.rstrip("\n"))

with open(path, "rb") as f:                   # binary: bytes
    print(f.read(5))  # read(5) = the first 5 bytes
```
```output
1 café
2 naïve
b'caf\xc3\xa9'
```

- **Always pass `encoding="utf-8"`** for text. The default depends on the operating system (and was cp1252 on Windows), which is how files turn into garbage.
- Modes: `r` read (default), `w` truncate and write, `a` append, `x` create only, add `b` for bytes.
- Iterate the file object instead of `readlines()` for big files; it reads one line at a time.
- `with` closes the file even if an error happens.

## Moving and copying

`shutil.copy2`, `shutil.move` and `shutil.rmtree` handle files and trees; `tempfile` gives you safe temporary files and folders; write to a temp name and `Path.replace()` it into place to make a write atomic.

## Quiz

### mcq
Why pass `encoding="utf-8"` to `open()` for text files?
- [ ] it makes reading faster
- [x] the default encoding depends on the system, which causes mojibake across machines
- [ ] it is required for binary files
- [ ] Python refuses to read without it
> Be explicit so the file reads the same everywhere.

### mcq
What is the difference between `"w"` and `"a"`?
- [ ] none
- [x] `"w"` empties the file first, `"a"` adds to the end
- [ ] `"a"` is for binary files
- [ ] `"w"` appends
> Opening an existing file with `"w"` truncates it immediately.

### output
What does this print?
```python
from pathlib import PurePosixPath
p = PurePosixPath("/data/reports/2026/jan.csv")
print(p.name, p.suffix, p.parent.name, p.with_suffix(".json").name)
```
= jan.csv .csv 2026 jan.json
> Path objects expose the parts directly; no string slicing needed.

### output
What does this print?
```python
from pathlib import PurePosixPath
print(PurePosixPath("/a") / "b" / "c.txt", PurePosixPath("a/b/c.txt").parts)
```
= /a/b/c.txt ('a', 'b', 'c.txt')
> `/` joins path parts.

### code
Write `count_lines(path)` returning the number of non-blank lines in the UTF-8 text file at `path` (a `str` or `Path`), reading it line by line.
```python test
import tempfile, os
d = tempfile.mkdtemp()
p = os.path.join(d, "a.txt")
with open(p, "w", encoding="utf-8") as f:
    f.write("one\n\n  \ntwo\nthree")
assert count_lines(p) == 3
from pathlib import Path
assert count_lines(Path(p)) == 3
open(p, "w").close()
assert count_lines(p) == 0
```
```python model
def count_lines(path):
    with open(path, encoding="utf-8") as f:
        return sum(1 for line in f if line.strip())
```
> `open` accepts `str` and `Path` alike. A generator expression inside `sum` counts without building a list.
