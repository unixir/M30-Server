---
id: basics
track: core
title: Syntax and types
area: language
minutes: 6
---
Python has no braces, semicolons or declarations. **Indentation is the syntax** (4 spaces), and a variable exists the moment you assign it.

```python
count = 3          # int: unbounded, no overflow
price = 9.99       # float: a 64-bit double
name = "Piyush"    # str: immutable Unicode
ok = True          # bool: True / False are capitalised
nothing = None     # the null
print(type(count), type(price), type(name), type(ok), type(nothing))
```
```output
<class 'int'> <class 'float'> <class 'str'> <class 'bool'> <class 'NoneType'>
```

> **C#:** there is no `var` and no declared type. Types belong to *values*, not variables: the language is dynamic but strongly typed, so `"5" + 5` raises `TypeError` instead of converting.

## Numbers

`/` always gives a float. `//` floors (towards minus infinity, not zero). `**` is power.

```python
print(7 / 2, 7 // 2, -7 // 2, 7 % 3, 2 ** 100)  # / true division, // floor division, % remainder, ** power
```
```output
3.5 3 -4 1 1267650600228229401496703205376
```

## Equality, identity and truthiness

`==` compares values, `is` compares object identity. Use `is None` for null checks. Empty things and zero are falsy; everything else is truthy.

```python
a = [1, 2]
b = [1, 2]
print(a == b, a is b, a is None)  # == compares values, is compares identity (same object)
print(bool(0), bool(""), bool([]), bool(None), bool("0"))  # only the non-empty string "0" is truthy
```
```output
True False False
False False False False True
```

## Names and style

- `snake_case` for variables and functions, `PascalCase` for classes, `UPPER_CASE` for constants. There is no `private` keyword: a leading underscore (`_x`) means "internal, please don't".
- A variable is a *name bound to an object*. `b = a` copies the reference, never the object.
- `print()` writes to stdout and `input()` reads a line. Comments start with `#`.

```python
a = [1, 2]
b = a  # b is the same list, not a copy
b.append(3)
print(a)
```
```output
[1, 2, 3]
```

## Quiz

### mcq
What does `-7 // 2` evaluate to?
- [ ] -3
- [x] -4
- [ ] -3.5
- [ ] 3
> `//` floors towards minus infinity, so -3.5 becomes -4. C# integer division truncates towards zero and would give -3.

### mcq
What happens when you run `"5" + 5`?
- [ ] It gives `"55"`
- [ ] It gives `10`
- [x] `TypeError`
- [ ] It gives `"5"` and a warning
> Python never converts implicitly between str and int. You write `int("5") + 5` or `"5" + str(5)`.

### mcq
Which of these values is falsy?
- [ ] `"0"`
- [ ] `[0]`
- [x] `0.0`
- [ ] `" "`
> Zero of any numeric type, empty containers and `None` are falsy. A non-empty string is truthy, even `"0"`.

### output
What does this print?
```python
a = [1, 2]
b = a
b.append(3)
print(a, a is b)
```
= [1, 2, 3] True
> `b = a` binds a second name to the same list, so the append is visible through both names.

### output
What does this print?
```python
print(10 / 4, 10 // 4, 10 % 4, 2 ** 10)
```
= 2.5 2 2 1024
> `/` is true division, `//` floor division, `%` the remainder, `**` power.

### code
Write `clamp(x, lo, hi)` that returns `lo` if `x` is below `lo`, `hi` if `x` is above `hi`, otherwise `x`.
```python test
assert clamp(5, 0, 3) == 3
assert clamp(-1, 0, 3) == 0
assert clamp(2, 0, 3) == 2
assert clamp(2.5, 0, 3) == 2.5
```
```python model
def clamp(x, lo, hi):
    return max(lo, min(x, hi))
```
> `max`/`min` do it in one line. `if x < lo: return lo` and so on is just as good.
