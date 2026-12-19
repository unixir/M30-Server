---
id: gotchas
track: core
title: Gotchas for C# developers
area: idioms
minutes: 7
---
Most Python surprises for a C# developer come from the same few ideas. Know them once and they stop hurting.

## 1. Names are references, so copies are shallow

```python
import copy
row = [1, [2, 3]]
shallow = row.copy()  # copies only the outer list
deep = copy.deepcopy(row)  # copies everything, nested too
row[1].append(4)
print(shallow, deep)
```
```output
[1, [2, 3, 4]] [1, [2, 3]]
```

`list.copy()`, `dict.copy()` and slices copy only the outer container. Inner objects are shared.

## 2. Closures capture variables, not values

```python
funcs = [lambda: i for i in range(3)]  # every lambda sees the same i, read when it is called
print([f() for f in funcs])
fixed = [lambda i=i: i for i in range(3)]  # i=i freezes the current value as a default argument
print([f() for f in fixed])
```
```output
[2, 2, 2]
[0, 1, 2]
```

Each lambda looks up `i` when it is *called*, after the loop finished. Bind it as a default argument (or use `functools.partial`). C#'s `foreach` creates a fresh variable per iteration; Python's loop does not.

## 3. `is` is identity, `==` is equality

Use `is` only for `None` (and `True`/`False` if you must). Small ints and short strings are sometimes cached, so `a is b` can be `True` by accident and `False` in the next run.

## 4. Mutating while iterating

```python
nums = [1, 2, 3, 4]
for n in nums[:]:           # iterate over a copy
    if n % 2 == 0:
        nums.remove(n)
print(nums, [n for n in [1, 2, 3, 4] if n % 2])  # round() rounds halves to the even number; 7 // -2 floors to -4
```
```output
[1, 3] [1, 3]
```

Removing items from a list you are looping over skips elements. Loop over a copy or build a new list with a comprehension.

## 5. Truthiness hides bugs

`if not value:` is also true for `0`, `""` and `[]`. When `0` is a valid value, write `if value is None:`.

## 6. Integer division, rounding and floats

```python
print(round(2.5), round(3.5), 0.1 + 0.2 == 0.3, 7 // -2)
from decimal import Decimal
print(Decimal("0.1") + Decimal("0.2"))  # Decimal gives exact decimal arithmetic
```
```output
2 4 False -4
0.3
```

`round` rounds half to even ("banker's rounding"). Floats are binary, like `double`: use `decimal.Decimal` (or integer cents) for money.

## 7. Other differences worth knowing

- **No overloading**: one function name, optional/keyword arguments instead.
- **Strings are not char arrays**: `"abc"[0]` is the string `"a"`.
- **Indentation errors** are real errors. Use 4 spaces; never mix tabs and spaces.
- **The GIL**: only one thread runs Python bytecode at a time, so threads don't speed up CPU work. I/O waits are fine. See the concurrency topics.
- **Import side effects**: importing a module runs its top-level code.
- **Exceptions are for flow too**: `StopIteration`, `KeyError` and `EAFP` are normal.

## Quiz

### output
What does this print?
```python
a = [[0] * 2] * 2
a[0][0] = 9
print(a)
```
= [[9, 0], [9, 0]]
> `[[0] * 2] * 2` repeats the *same* inner list twice. Build rows with `[[0] * 2 for _ in range(2)]`.

### output
What does this print?
```python
fs = [lambda x=i: x * 10 for i in range(3)]
print([f() for f in fs])
```
= [0, 10, 20]
> The default argument freezes each `i` at definition time.

### output
What does this print?
```python
print(round(0.5), round(1.5), round(2.5), 7 // -2)
```
= 0 2 2 -4
> Round-half-to-even for the first three, and `//` floors towards minus infinity.

### output
What does this print?
```python
d = {"a": 1, "b": 2}
d2 = d.copy()
d2["a"] = 99
nested = {"k": [1]}
n2 = nested.copy()
n2["k"].append(2)
print(d, nested)
```
= {'a': 1, 'b': 2} {'k': [1, 2]}
> The copy is independent for top-level values, but the inner list is shared.

### mcq
`if not count:` is the wrong check when...
- [ ] `count` is a string
- [x] `0` is a valid count and you only want to catch `None`
- [ ] `count` is a list
- [ ] you use Python 3
> `not 0` is `True`. Write `if count is None:` when zero is meaningful.

### mcq
Why don't threads speed up a CPU-heavy Python loop?
- [ ] threads don't exist in Python
- [x] the GIL lets only one thread execute Python bytecode at a time
- [ ] Python is single-core only
- [ ] threads are slower than processes at starting
> Use `multiprocessing` or native libraries for CPU-bound work, and threads or asyncio for waiting on I/O.
