---
id: control
track: core
title: Control flow and pattern matching
area: language
minutes: 6
---
`if`, `elif`, `else`, `while` and `for` work as you expect, minus braces and parentheses. The differences are in `for`, `else` clauses and `match`.

```python
for i in range(3):
    print(i, end=" ")  # end=" " stays on the same line
print()
for i, ch in enumerate("ab", start=1):  # enumerate gives (index, item)
    print(i, ch)
for a, b in zip([1, 2, 3], "xy"):  # zip pairs items up and stops at the shortest
    print(a, b)
```
```output
0 1 2 
1 a
2 b
1 x
2 y
```

`for` iterates over *anything iterable*; there is no index loop. Use `enumerate` when you need the index and `zip` to walk sequences in step (it stops at the shortest). `range(stop)` and `range(start, stop, step)` exclude the stop.

## break, continue and `else`

A loop's `else` runs when the loop was **not** ended by `break`. It is rare but exactly right for "search, and do something if not found".

```python
for n in [3, 5, 7]:
    if n % 2 == 0:
        print("found even", n)
        break
else:  # for-else: runs only if the loop never hit break
    print("no even number")
```
```output
no even number
```

## Chained comparisons and conditional expressions

```python
age = 25
print(18 <= age < 65, "adult" if age >= 18 else "minor")  # 18 <= age < 65 is a chained comparison; "x if c else y" is the ternary
name = None
print(name or "anonymous", name is None)  # "or" returns the first truthy value
```
```output
True adult
anonymous True
```

`and` / `or` return one of their operands (not a bool), which is why `value or default` works. `and`, `or`, `not` replace `&&`, `||`, `!`.

## match

Structural pattern matching (Python 3.10+) is a `switch` that also takes things apart:

```python
def describe(cmd):
    match cmd:  # match is like switch, but it can also take shapes apart
        case ["go", direction]:  # a two-item list starting with "go"; binds the second to direction
            return f"going {direction}"
        case ["quit"] | ["exit"]:  # | means either pattern
            return "bye"
        case {"type": "ping", "id": n}:  # a dict containing these keys; binds the id to n
            return f"ping {n}"
        case int(n) if n > 100:  # int(n) matches any int; "if" adds a condition
            return "big number"
        case _:  # _ matches anything (the default)
            return "unknown"

print(describe(["go", "north"]), describe(["exit"]), describe({"type": "ping", "id": 7}), describe(500), describe("?"))
```
```output
going north bye ping 7 big number unknown
```

Patterns match sequences, mappings, classes and literals; names bind values; `_` is the wildcard; `if` adds a guard. It shines on parsed JSON and message types.

## Quiz

### mcq
When does a `for ... else` block's `else` run?
- [ ] only when the loop body never ran
- [ ] when the loop raises
- [x] when the loop finished without hitting `break`
- [ ] always, after the loop
> It is a "no break happened" clause, useful for searches.

### mcq
What does `None or "x"` evaluate to?
- [ ] `True`
- [ ] `None`
- [x] `"x"`
- [ ] an error
> `or` returns the first truthy operand (or the last one). That's the idiom for defaults.

### output
What does this print?
```python
for i, c in enumerate("abc"):
    if c == "b":
        continue
    print(i, c)
```
= 0 a
= 2 c
> `continue` skips the rest of that pass.

### output
What does this print?
```python
print(list(zip([1, 2, 3], "ab")))
```
= [(1, 'a'), (2, 'b')]
> `zip` stops at the shortest input.

### output
What does this print?
```python
def f(x):
    match x:
        case [a, b]:
            return a + b
        case [a, *rest]:
            return len(rest)
        case _:
            return -1

print(f([1, 2]), f([1, 2, 3]), f(5))
```
= 3 2 -1
> The first case matches exactly two items. A longer list falls to the second, where `*rest` captures the remainder. A number matches neither.

### code
Write `first_negative(nums)` that returns the index of the first negative number, or `-1` if there is none.
```python test
assert first_negative([1, -2, 3]) == 1
assert first_negative([1, 2]) == -1
assert first_negative([]) == -1
assert first_negative([-1, -2]) == 0
```
```python model
def first_negative(nums):
    for i, n in enumerate(nums):
        if n < 0:
            return i
    return -1
```
> `enumerate` gives the index without manual counting. Returning inside the loop is fine in Python.
