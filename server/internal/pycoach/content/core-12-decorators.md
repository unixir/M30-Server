---
id: decorators
track: core
title: Closures and decorators
area: idioms
minutes: 7
---
A **closure** is a function that remembers variables from the scope where it was defined.

```python
def make_counter():  # a closure: step() remembers count
    count = 0
    def step():
        nonlocal count      # assign to the enclosing variable
        count += 1
        return count
    return step

c = make_counter()
print(c(), c(), make_counter()())
```
```output
1 2 1
```

`nonlocal` is needed only to *assign*; reading an outer variable works without it.

## Decorators

A decorator is a function that takes a function and returns a replacement. `@name` above a `def` is just `f = name(f)`. It's how Python does what C# does with attributes and middleware: logging, caching, retries, auth, route registration.

```python
import functools, time

def timed(fn):
    @functools.wraps(fn)                # keep the original name and docstring
    def wrapper(*args, **kwargs):  # *args, **kwargs = accept and pass on any arguments
        start = time.perf_counter()
        try:
            return fn(*args, **kwargs)
        finally:
            print(f"{fn.__name__} took {time.perf_counter() - start < 1}")
    return wrapper

@timed  # @timed is shorthand for add = timed(add)
def add(a, b):
    """Add two numbers."""
    return a + b

print(add(2, 3), add.__name__, add.__doc__)
```
```output
add took True
5 add Add two numbers.
```

The `(*args, **kwargs)` pair forwards whatever arguments the caller gave. Forget `functools.wraps` and every decorated function becomes `wrapper`, which breaks debugging and tools that read names (FastAPI route names, pytest).

## Decorators with arguments

One more layer: a function that takes the arguments and returns the real decorator.

```python
import functools

def retry(times):  # a decorator with arguments is a function returning a decorator
    def decorator(fn):
        @functools.wraps(fn)
        def wrapper(*args, **kwargs):
            for attempt in range(1, times + 1):
                try:
                    return fn(*args, **kwargs)
                except ValueError:
                    if attempt == times:
                        raise
        return wrapper
    return decorator

calls = []

@retry(3)  # @retry(3) means flaky = retry(3)(flaky)
def flaky():
    calls.append(1)
    if len(calls) < 3:
        raise ValueError("not yet")
    return "ok"

print(flaky(), len(calls))
```
```output
ok 3
```

Built-in and standard-library decorators you will use: `@property`, `@staticmethod`, `@classmethod`, `@functools.cache` / `lru_cache` (memoise), `@dataclass`, `@contextmanager`, `@functools.wraps`. Frameworks use them for registration: `@app.get("/items")` in FastAPI, `@pytest.fixture` in pytest.

## Quiz

### mcq
`@deco` placed above `def f():` is equivalent to:
- [ ] `deco(f())`
- [x] `f = deco(f)`
- [ ] `deco = f`
- [ ] `f.deco()`
> The decorator receives the function object and whatever it returns takes the name `f`.

### mcq
Why use `functools.wraps` inside a decorator?
- [ ] it makes the wrapper faster
- [ ] it catches exceptions
- [x] it copies the original function's name and docstring onto the wrapper
- [ ] it is required for the code to run
> Without it, the decorated function reports itself as `wrapper`.

### mcq
When is `nonlocal` required?
- [ ] to read an outer variable
- [x] to assign to a variable of the enclosing function
- [ ] to call an outer function
- [ ] never
> Without it, an assignment makes a new local variable.

### output
What does this print?
```python
def shout(fn):
    def wrapper(*a, **k):
        return fn(*a, **k).upper()
    return wrapper

@shout
def hi(name):
    return f"hi {name}"

print(hi("ann"), hi.__name__)
```
= HI ANN wrapper
> The decorator works, and the missing `functools.wraps` shows in the name.

### output
What does this print?
```python
import functools

@functools.cache
def fib(n):
    return n if n < 2 else fib(n - 1) + fib(n - 2)

print(fib(50), fib.cache_info().misses)
```
= 12586269025 51
> The cache stores every result, so the exponential recursion collapses to 51 distinct calls (n = 0 to 50).

### code
Write a decorator `count_calls` that counts how many times the function was called and exposes it as `fn.calls` on the wrapped function. It must pass arguments through and return the function's result.
```python test
@count_calls
def add(a, b=0):
    return a + b

assert add.calls == 0
assert add(1, b=2) == 3
add(5)
assert add.calls == 2
assert add.__name__ == "add"
```
```python model
import functools

def count_calls(fn):
    @functools.wraps(fn)
    def wrapper(*args, **kwargs):
        wrapper.calls += 1
        return fn(*args, **kwargs)
    wrapper.calls = 0
    return wrapper
```
> Functions are objects, so they can carry attributes. That's a quick way to keep state without a class.
