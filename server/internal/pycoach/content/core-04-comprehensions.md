---
id: comprehensions
track: core
title: Comprehensions
area: idioms
minutes: 5
---
A comprehension builds a list, dict or set from another iterable in one expression. It replaces most `Select`/`Where` LINQ chains and most "make an empty list, loop, append" code.

```python
nums = [1, 2, 3, 4, 5, 6]
squares = [n * n for n in nums]  # [expr for item in items] builds a new list
evens = [n for n in nums if n % 2 == 0]  # the trailing if filters
labels = ["even" if n % 2 == 0 else "odd" for n in nums]  # "a if cond else b" is the ternary operator
print(squares, evens, labels[:2])
```
```output
[1, 4, 9, 16, 25, 36] [2, 4, 6] ['odd', 'even']
```

Read it as: the expression, then `for`, then an optional `if`. The `if` after the loop filters; an `if/else` in front of the loop chooses a value.

```python
words = ["apple", "bob", "cat"]
lengths = {w: len(w) for w in words}  # {key: value for ...} builds a dict
initials = {w[0] for w in words}  # {expr for ...} builds a set
pairs = [(x, y) for x in range(3) for y in range(x)]  # two for clauses = nested loops
print(lengths, sorted(initials), pairs)
```
```output
{'apple': 5, 'bob': 3, 'cat': 3} ['a', 'b', 'c'] [(1, 0), (2, 0), (2, 1)]
```

Square brackets build a list, braces with `key: value` a dict, braces with a single value a set. With **round brackets** you get a *generator expression*: lazy, no list in memory. Pass it straight to a function that consumes it:

```python
total = sum(n * n for n in range(1_000_000))  # no brackets = lazy generator, nothing is stored; 1_000_000 is just a readable number
has_big = any(n > 999_990 for n in range(1_000_000))  # any() stops at the first True
print(total, has_big)
```
```output
333332833333500000 True
```

> **C#:** `[x*x for x in xs if x > 0]` is `xs.Where(x => x > 0).Select(x => x * x).ToList()`. LINQ is lazy; a list comprehension is eager. The generator expression is the lazy one.

Keep them short. Two nested loops are the limit; past that, write a normal loop.

## Quiz

### mcq
What is `[n for n in range(10) if n % 3 == 0]`?
- [ ] `[3, 6, 9]`
- [x] `[0, 3, 6, 9]`
- [ ] `[0, 3, 6]`
- [ ] `[1, 4, 7]`
> `range(10)` is 0 to 9 and 0 is divisible by 3.

### mcq
Which gives a lazy sequence that does not build a list in memory?
- [ ] `[n for n in data]`
- [ ] `{n for n in data}`
- [x] `(n for n in data)`
- [ ] `list(n for n in data)`
> Round brackets make a generator expression. The last one consumes it into a list.

### output
What does this print?
```python
print([x * 2 for x in range(5) if x != 2])
```
= [0, 2, 6, 8]
> The filter removes 2 before it is doubled.

### output
What does this print?
```python
words = ["aa", "b", "cc", "d"]
print({w: len(w) for w in words if len(w) > 1})
```
= {'aa': 2, 'cc': 2}
> A dict comprehension with a filter. `b` and `d` are dropped.

### output
What does this print?
```python
print(["big" if n > 2 else "small" for n in [1, 3]])
```
= ['small', 'big']
> An `if/else` *before* the `for` picks a value for every item.

### code
Write `normalize(rows)`: `rows` is a list of dicts like `{"name": " Ann ", "age": "31"}`. Return a list of dicts with `name` stripped and `age` as an `int`, skipping rows where `name` is empty after stripping.
```python test
rows = [{"name": " Ann ", "age": "31"}, {"name": "  ", "age": "5"}, {"name": "Bo", "age": "7"}]
assert normalize(rows) == [{"name": "Ann", "age": 31}, {"name": "Bo", "age": 7}]
assert normalize([]) == []
```
```python model
def normalize(rows):
    return [
        {"name": r["name"].strip(), "age": int(r["age"])}
        for r in rows
        if r["name"].strip()
    ]
```
> A messy-data staple. One comprehension does the filter and the reshape. Splitting it over lines keeps it readable.
