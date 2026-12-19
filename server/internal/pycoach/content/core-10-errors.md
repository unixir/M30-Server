---
id: errors
track: core
title: Exceptions and context managers
area: language
minutes: 7
---
Exceptions work like C#'s, with `try/except/else/finally` and `raise`. Python favours **EAFP**: try it and handle the failure, instead of checking first.

```python
def to_int(text):
    try:
        value = int(text)
    except ValueError as e:  # catch (ValueError e): "as e" names the exception
        print("bad number:", e)
        return None
    except (TypeError, OverflowError):  # a tuple catches several types
        return None
    else:  # else: runs only if the try raised nothing
        return value          # only when no exception happened
    finally:  # finally: always runs, like C#
        print("done", text)   # always

print(to_int("42"), to_int("x"))
```
```output
done 42
bad number: invalid literal for int() with base 10: 'x'
done x
42 None
```

- Catch **specific** exceptions. A bare `except:` also swallows `KeyboardInterrupt` and `SystemExit`; `except Exception:` is the widest sensible catch.
- `raise` alone inside `except` re-raises the current exception with its traceback. `raise NewError("...") from e` chains a cause.
- Exceptions derive from `BaseException`; you almost always derive your own from `Exception`.

```python
class PaymentError(Exception):
    def __init__(self, code, message):  # super().__init__ = base(message)
        super().__init__(message)
        self.code = code

try:
    try:
        {}["missing"]
    except KeyError as e:
        raise PaymentError(402, "card declined") from e  # "from e" chains the original as __cause__
except PaymentError as e:
    print(e.code, e, type(e.__cause__).__name__)
```
```output
402 card declined KeyError
```

## with: context managers

`with` guarantees cleanup, like `using` in C#. Files, locks, database connections and temporary state all use it.

```python
from contextlib import contextmanager

@contextmanager  # turns a generator into a with-block (setup, yield, cleanup)
def tag(name):
    print(f"<{name}>", end="")
    try:
        yield  # the with-body runs here
    finally:
        print(f"</{name}>", end="")

with tag("b"):
    print("bold", end="")
print()

class Timer:
    def __enter__(self):  # __enter__/__exit__ = IDisposable for with
        return self
    def __exit__(self, exc_type, exc, tb):
        print("exit", exc_type.__name__ if exc_type else None)
        return False          # don't swallow the exception

try:
    with Timer():
        raise RuntimeError("boom")
except RuntimeError:
    print("caught")
```
```output
<b>bold</b>
exit RuntimeError
caught
```

A context manager is any object with `__enter__` and `__exit__`; `@contextmanager` builds one from a generator, where the code before `yield` is the setup and the code after is the cleanup. `with open(path) as f:` closes the file even on an error.

## Quiz

### mcq
Which clause runs only when the `try` block raised nothing?
- [ ] `finally`
- [x] `else`
- [ ] `except`
- [ ] `then`
> `else` is for the success path; `finally` runs in every case.

### mcq
What is wrong with a bare `except:`?
- [ ] it's a syntax error
- [ ] it only catches the first exception
- [x] it also catches `KeyboardInterrupt` and `SystemExit`
- [ ] nothing, it is the usual style
> Catch the specific exception, or `except Exception:` at the widest.

### mcq
`raise ApiError("x") from e` does what?
- [ ] swallows `e`
- [x] raises `ApiError` and records `e` as its cause
- [ ] raises `e` with a new message
- [ ] re-raises both
> The traceback then shows "The above exception was the direct cause of the following exception".

### output
What does this print?
```python
def f():
    try:
        return "try"
    finally:
        print("cleanup")

print(f())
```
= cleanup
= try
> `finally` runs before the function actually returns, so "cleanup" is printed first.

### output
What does this print?
```python
try:
    int("12")
except ValueError:
    print("bad")
else:
    print("ok")
finally:
    print("end")
```
= ok
= end
> No exception, so `else` runs, then `finally`.

### code
Write `safe_div(a, b)` that returns `a / b`, or `None` if `b` is zero, using `try/except` (not an `if`). It must not hide other errors: `safe_div("a", 1)` still raises `TypeError`.
```python test
assert safe_div(6, 3) == 2
assert safe_div(1, 0) is None
try:
    safe_div("a", 1)
    raise AssertionError("TypeError must propagate")
except TypeError:
    pass
```
```python model
def safe_div(a, b):
    try:
        return a / b
    except ZeroDivisionError:
        return None
```
> Catch exactly the failure you expect. Anything else is a bug that should be loud.
