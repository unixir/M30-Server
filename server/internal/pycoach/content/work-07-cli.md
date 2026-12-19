---
id: cli
track: work
title: Scripts, arguments, environment and subprocess
area: tooling
minutes: 7
---
Glue scripts are where Python earns its keep in integration work: read arguments and environment variables, call something, write a result.

```python
import argparse

def build_parser():
    p = argparse.ArgumentParser(description="Import customers")
    p.add_argument("path", help="CSV file to import")
    p.add_argument("--limit", type=int, default=100)  # type=int converts the text
    p.add_argument("--dry-run", action="store_true")  # store_true: a flag, False unless given
    p.add_argument("-v", "--verbose", action="count", default=0)  # count: -v, -vv, -vvv give 1, 2, 3
    return p

args = build_parser().parse_args(["data.csv", "--limit", "5", "--dry-run", "-vv"])  # parse_args(list) is handy in tests; with no argument it reads the real command line
print(args.path, args.limit, args.dry_run, args.verbose)
```
```output
data.csv 5 True 2
```

`argparse` gives you `--help`, type conversion and error messages for free. In a real script call `parse_args()` with no argument (it reads `sys.argv`). `typer` and `click` are friendlier alternatives built on type hints.

## Environment variables and secrets

```python
import os

os.environ["APP_MODE"] = "test"              # normally set by the shell or platform
mode = os.environ.get("APP_MODE", "dev")  # get() with a default if unset
port = int(os.getenv("PORT", "8000"))  # the value is always a string, so convert it
print(mode, port)

try:
    os.environ["API_KEY_NOT_SET"]  # [] on a missing key raises KeyError
except KeyError as e:
    print("missing", e)
```
```output
test 8000
missing 'API_KEY_NOT_SET'
```

Configuration comes from the environment (12-factor style): `os.environ["KEY"]` for required values so a missing one fails fast, `os.getenv("KEY", default)` for optional ones. Never put keys in source files or logs. Locally a `.env` file plus `python-dotenv` (or pydantic-settings) loads them; keep `.env` in `.gitignore`.

## Running other programs

```python
import subprocess, sys

result = subprocess.run(  # runs a child process, like Process.Start
    [sys.executable, "-c", "print('hello from a child')"],
    capture_output=True, text=True, timeout=10, check=False,
)
print(result.returncode, result.stdout.strip(), repr(result.stderr))  # returncode 0 = success
```
```output
0 hello from a child ''
```

- Pass the command as a **list**, not a string, and leave `shell=False`: no shell means no injection through user input.
- `capture_output=True, text=True` gives you strings; `check=True` raises `CalledProcessError` on a non-zero exit; `timeout` stops a hung child.
- Exit with `sys.exit(1)` on failure so shells and CI see it; a `main()` that returns an exit code is the tidy pattern: `raise SystemExit(main())`.
- `sys.stdin`, `sys.stdout` and `sys.stderr` are ordinary file objects: write errors to `stderr` (`print(..., file=sys.stderr)`) so output can be piped.

## Quiz

### mcq
Why pass a list to `subprocess.run` instead of a command string with `shell=True`?
- [ ] it's faster
- [x] no shell means user input can't inject extra commands
- [ ] strings aren't allowed
- [ ] lists run in parallel
> `shell=True` with interpolated input is a classic command-injection hole.

### mcq
Which is the better way to read a required setting such as an API key?
- [ ] `os.getenv("API_KEY", "")`
- [x] `os.environ["API_KEY"]`, so a missing value fails immediately
- [ ] hard-code it in the script
- [ ] ask with `input()` every time
> A clear `KeyError` at startup beats a confusing 401 later.

### mcq
What does `argparse` give you without extra work?
- [ ] only the arguments as strings
- [x] `--help`, type conversion and usage errors
- [ ] colourised output
- [ ] config file parsing
> Declare the arguments and it handles the rest.

### output
What does this print?
```python
import argparse
p = argparse.ArgumentParser()
p.add_argument("--n", type=int, default=3)
p.add_argument("names", nargs="*")
a = p.parse_args(["x", "y", "--n", "7"])
print(a.n, a.names)
```
= 7 ['x', 'y']
> `nargs="*"` collects the positional values into a list.

### output
What does this print?
```python
import subprocess, sys
r = subprocess.run([sys.executable, "-c", "import sys; sys.exit(3)"])
print(r.returncode)
```
= 3
> A non-zero exit doesn't raise unless you pass `check=True`.

### code
Write `get_config(env)` that takes a dict (like `os.environ`) and returns `{"port": int, "debug": bool, "name": str}`. `PORT` defaults to `8000`, `DEBUG` is true only for `"1"`, `"true"` or `"yes"` (any case, default false), and `APP_NAME` is required: raise `KeyError` if it's missing.
```python test
c = get_config({"APP_NAME": "x"})
assert c == {"port": 8000, "debug": False, "name": "x"}
c = get_config({"APP_NAME": "y", "PORT": "9000", "DEBUG": "Yes"})
assert c == {"port": 9000, "debug": True, "name": "y"}
assert get_config({"APP_NAME": "z", "DEBUG": "0"})["debug"] is False
try:
    get_config({})
    raise AssertionError("APP_NAME is required")
except KeyError:
    pass
```
```python model
def get_config(env):
    return {
        "port": int(env.get("PORT", "8000")),
        "debug": env.get("DEBUG", "").lower() in {"1", "true", "yes"},
        "name": env["APP_NAME"],
    }
```
> Accepting a dict instead of reading `os.environ` inside makes the function trivial to test.
