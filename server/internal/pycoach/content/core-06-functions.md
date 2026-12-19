---
id: functions
track: core
title: Functions and arguments
area: language
minutes: 8
---
Functions are objects: you can pass them, store them and return them. `def` defines one; there is no overloading, one name is one function.

```python
def greet(name, greeting="Hello", *, shout=False):  # after the bare *, shout can only be passed by name
    text = f"{greeting}, {name}"
    return text.upper() if shout else text  # ternary: x if cond else y

print(greet("Ann"), greet("Bo", "Hi"), greet("Cy", shout=True))
```
```output
Hello, Ann Hi, Bo HELLO, CY
```

Arguments can be passed by position or by name. A bare `*` makes everything after it **keyword-only**, which is how you design APIs that read well at the call site (`shout=True`, not a mystery `True`).

## *args and **kwargs

```python
def log(level, *parts, **fields):  # *parts collects extra positional args (a tuple), **fields extra named args (a dict)
    print(level, parts, fields)

log("INFO", "started", "ok", user="ann", retries=3)
nums = [1, 2, 3]
opts = {"sep": "-"}
print(*nums, **opts)  # * spreads a list into arguments, ** spreads a dict into named arguments
```
```output
INFO ('started', 'ok') {'user': 'ann', 'retries': 3}
1-2-3
```

`*args` collects extra positional arguments into a tuple, `**kwargs` extra keyword arguments into a dict. At the call site `*` and `**` do the opposite: spread a sequence or a dict into arguments. Wrapper functions use `(*args, **kwargs)` to forward everything.

## The mutable default trap

Default values are evaluated **once**, when `def` runs, not per call.

```python
def add_bad(x, items=[]):  # the default list is created once and shared by every call!
    items.append(x)
    return items

def add_good(x, items=None):
    items = [] if items is None else items  # None as a sentinel, then make a fresh list
    items.append(x)
    return items

print(add_bad(1), add_bad(2))
print(add_good(1), add_good(2))
```
```output
[1, 2] [1, 2]
[1] [2]
```

(The first line shows the same list twice: both calls returned the one shared default.) Never use `[]`, `{}` or `set()` as a default. Use `None` and create the object inside.

## Everything is passed by object reference

A function gets a reference to the same object. Mutating it changes the caller's object; rebinding the parameter name does not.

```python
def change(items, count):
    items.append("x")   # mutates the caller's list
    count += 1          # rebinds a local name
    return count

things, n = [], 0
change(things, n)
print(things, n)
```
```output
['x'] 0
```

## Lambdas and first-class functions

```python
people = [("Ann", 31), ("Bo", 25), ("Cy", 40)]
print(sorted(people, key=lambda p: p[1])[0], max(people, key=lambda p: p[1]))  # key= says what to sort or compare by; lambda p: p[1] is a tiny inline function
apply = lambda f, x: f(x)  # lambda args: expression
print(apply(str.upper, "abc"))  # str.upper is the method used as a plain function
```
```output
('Bo', 25) ('Cy', 40)
ABC
```

`lambda` is a single expression; for anything longer write a `def`. Functions without a `return` give `None`. A docstring (a string right under `def`) documents the function and shows up in `help()`.

## Quiz

### mcq
What is wrong with `def add(x, items=[]):`?
- [ ] nothing, it's the standard style
- [ ] lists can't be defaults
- [x] the default list is created once and shared by every call
- [ ] it won't run without a type hint
> Defaults are evaluated at definition time. Use `items=None` and create the list inside.

### mcq
In `def f(a, *, b):`, how must `b` be passed?
- [ ] positionally only
- [x] by keyword only, like `f(1, b=2)`
- [ ] either way
- [ ] it can't be passed
> The bare `*` ends the positional parameters. Everything after it is keyword-only.

### output
What does this print?
```python
def f(*args, **kwargs):
    return len(args), sorted(kwargs)

print(f(1, 2, a=3, b=4))
```
= (2, ['a', 'b'])
> Positional extras land in a tuple, keyword extras in a dict. `sorted` of a dict gives its sorted keys.

### output
What does this print?
```python
def bump(xs, n):
    xs.append(n)
    n += 10
    return n

data = [1]
x = 5
bump(data, x)
print(data, x)
```
= [1, 5] 5
> The list is shared, so the append shows. `n += 10` rebinds the local name only, and the int was never changed.

### output
What does this print?
```python
def counter(start=[0]):
    start[0] += 1
    return start[0]

print(counter(), counter(), counter())
```
= 1 2 3
> The shared default list remembers state between calls. That's the trap, used on purpose (don't do this in real code).

### code
Write `join_fields(*parts, sep=",")` that returns the non-empty parts (skip `""` and `None`) joined with `sep`. It must accept any number of parts and `sep` only by keyword.
```python test
assert join_fields("a", "", "b", None, "c") == "a,b,c"
assert join_fields("x", "y", sep="-") == "x-y"
assert join_fields() == ""
try:
    join_fields("x", "y", "-")
except Exception:
    raise AssertionError("a third positional argument is a part, not sep")
assert join_fields("x", "y", "-") == "x,y,-"
```
```python model
def join_fields(*parts, sep=","):
    return sep.join(p for p in parts if p)
```
> A parameter after `*parts` is automatically keyword-only. `if p` drops both `""` and `None`.
