---
id: strings
track: core
title: Strings and f-strings
area: language
minutes: 6
---
Strings are immutable sequences of Unicode characters. Single and double quotes are the same; triple quotes span lines.

```python
name = "Piyush"
n = 3
print(f"{name} has {n} items, total {n * 9.5:.2f}")  # f-string: {expr} is inserted, :.2f means 2 decimals
print(f"{name!r:>12}|{n:03d}|{1234567:,}")  # !r shows quotes, :>12 right-aligns, :03d zero-pads, :, adds thousands separators
```
```output
Piyush has 3 items, total 28.50
    'Piyush'|003|1,234,567
```

**f-strings** replace `string.Format`/`$""`: any expression goes inside `{}`, and after the colon comes a format spec (`.2f`, `>12`, `03d`, `,`). `!r` uses `repr()`, which is what you want in logs and debugging. `f"{x=}"` prints `x=...`, handy for quick debugging.

## Methods you will use constantly

```python
s = "  Hello, World  "
print(s.strip().lower().split(", "))  # chained calls: trim, lowercase, split on ", "
print("-".join(["a", "b", "c"]), "abc".upper(), "a,b".replace(",", ";"))  # sep.join(list) glues items together (the reverse of split)
print("hello".startswith("he"), "ell" in "hello", "hello".find("l"), "hello".count("l"))
print(s.strip()[:5], s.strip()[-5:], "hello"[::-1])  # [:5] first 5, [-5:] last 5, [::-1] reversed
```
```output
['hello', 'world']
a-b-c ABC a;b
True True 2 2
Hello World olleh
```

- Slicing is `s[start:stop:step]`, stop exclusive, negative indexes count from the end. It works on every sequence.
- Strings never change: every method returns a new string. Build big strings with `"".join(parts)`, not `+=` in a loop (the `StringBuilder` habit).
- `str` is text, `bytes` is raw data: `"é".encode("utf-8")` and `b"\xc3\xa9".decode("utf-8")`. Files and HTTP bodies are bytes until you decode them.

## Raw strings and multi-line text

```python
import re
path = r"C:\temp\new"          # raw: backslashes stay
text = """line one
line two"""
print(path, len(text.splitlines()))
print(re.findall(r"\d+", "a1 b22 c333"))  # r"\d+" is a raw string, so the regex gets \d intact
```
```output
C:\temp\new 2
['1', '22', '333']
```

> **C#:** `r"..."` is like `@"..."`, and triple quotes are like `"""` raw literals. `==` compares string *values*, so there is no `Equals` vs `==` trap.

## Quiz

### mcq
Which line prints `x=5`?
- [ ] `print(f"{x}")`
- [x] `print(f"{x=}")`
- [ ] `print("x=" % x)`
- [ ] `print(f"x={}")`
> `{x=}` in an f-string prints the expression text, an equals sign and the value. It is the quickest debug print.

### mcq
What is the best way to build one string from 100,000 pieces?
- [ ] `s += piece` in a loop
- [x] `"".join(pieces)`
- [ ] `s = s + piece + ""`
- [ ] `str(pieces)`
> Strings are immutable, so `+=` copies every time. `join` builds the result once.

### output
What does this print?
```python
s = "python"
print(s[1:4], s[-2:], s[::2])
```
= yth on pto
> `s[1:4]` is characters 1 to 3, `s[-2:]` the last two, `s[::2]` every second character.

### output
What does this print?
```python
price = 3.14159
print(f"{price:.2f}|{42:>5}|{7:03d}")
```
= 3.14|   42|007
> `.2f` rounds to two decimals, `>5` right-aligns in 5 characters and `03d` zero-pads to three digits.

### mcq
`"abc"[0] = "x"` raises an error because...
- [ ] indexes start at 1
- [ ] the string is too short
- [x] strings are immutable
- [ ] you must call `.replace` first
> Strings can't be changed in place. Use `"x" + s[1:]` or `s.replace("a", "x", 1)`.

### code
Write `slug(title)` that lowercases the title, strips spaces at both ends and joins the words with `-`. `slug("  Hello Big   World ")` is `"hello-big-world"`.
```python test
assert slug("  Hello Big   World ") == "hello-big-world"
assert slug("Python") == "python"
assert slug("a  b") == "a-b"
```
```python model
def slug(title):
    return "-".join(title.lower().split())
```
> `split()` with no argument splits on any run of whitespace and ignores the ends, so it handles the extra spaces for free.
