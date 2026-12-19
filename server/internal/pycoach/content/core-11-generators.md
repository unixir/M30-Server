---
id: generators
track: core
title: Iterators and generators
area: idioms
minutes: 7
---
Anything you can use in a `for` loop is an **iterable**; it hands out an **iterator** that produces items one by one and then stops. Lists, strings, dicts, files and `range` are all iterables.

```python
it = iter([10, 20])
print(next(it), next(it), next(it, "done"))  # next(it, default) returns the default instead of raising at the end
```
```output
10 20 done
```

`next()` fetches the next item; at the end it raises `StopIteration` (the `for` loop catches it for you). The second argument is a default instead of an exception.

## Generators

A function with `yield` returns a **generator**: it runs until a `yield`, hands out the value, and *pauses there* until the next item is asked for. It is `IEnumerable` with `yield return`, minus the boilerplate.

```python
def countdown(n):
    print("start")
    while n > 0:
        yield n  # yield hands out a value and pauses here until the next next()
        n -= 1
    print("liftoff")

gen = countdown(3)  # nothing runs yet: calling a generator function only creates it
print("created")
print(next(gen))
print(list(gen))  # list() drains the rest
```
```output
created
start
3
liftoff
[2, 1]
```

Nothing ran when `countdown(3)` was called; the body only runs as items are pulled. That laziness is the point: you can process a 10 GB file or an infinite sequence in constant memory.

```python
def read_lines(lines):
    for line in lines:
        yield line.strip()  # yield makes this function a generator (lazy, like C# yield return)

def non_empty(lines):
    for line in lines:
        if line:
            yield line

pipeline = non_empty(read_lines(["  a ", "", " b"]))
print(list(pipeline))
print(sum(x * x for x in range(4)))  # generator expression: x*x computed on demand
```
```output
['a', 'b']
14
```

Generators chain into **pipelines**, each stage pulling from the previous one. A generator is single-use: after it is exhausted it yields nothing, and `list(gen)` a second time is `[]`.

## yield from and your own iterators

```python
def flatten(nested):
    for item in nested:
        if isinstance(item, list):
            yield from flatten(item)    # delegate to another generator
        else:
            yield item

class Evens:
    def __init__(self, limit):
        self.limit = limit
    def __iter__(self):                 # a class becomes iterable with __iter__
        yield from range(0, self.limit, 2)

print(list(flatten([1, [2, [3, 4]], 5])), list(Evens(7)))
```
```output
[1, 2, 3, 4, 5] [0, 2, 4, 6]
```

## Quiz

### mcq
What does calling a function that contains `yield` do?
- [ ] runs the whole body and returns a list
- [x] returns a generator without running the body yet
- [ ] runs until the first `yield` and returns that value
- [ ] raises `StopIteration`
> The body runs lazily as `next()` pulls values.

### mcq
What do you get from `list(g)` the second time, if `g` is a generator already consumed?
- [ ] the same items again
- [ ] an error
- [x] an empty list
- [ ] only the last item
> A generator can be iterated once. Make a new one (or a list) to go again.

### mcq
Why prefer a generator over a list for a huge file?
- [ ] it is always faster
- [x] it produces items on demand, so memory stays flat
- [ ] it sorts the data
- [ ] it can be indexed
> Lazy evaluation processes one item at a time.

### output
What does this print?
```python
def gen():
    yield 1
    yield 2
    return "x"

g = gen()
print(next(g), next(g), list(g))
```
= 1 2 []
> After two yields the generator is exhausted, so `list(g)` is empty. The return value only travels inside `StopIteration`.

### output
What does this print?
```python
def evens():
    n = 0
    while True:
        yield n
        n += 2

from itertools import islice
print(list(islice(evens(), 4)))
```
= [0, 2, 4, 6]
> An infinite generator is fine as long as you only take part of it.

### code
Write a generator `chunks(items, size)` that yields consecutive lists of at most `size` items. `list(chunks([1,2,3,4,5], 2))` is `[[1, 2], [3, 4], [5]]`.
```python test
assert list(chunks([1, 2, 3, 4, 5], 2)) == [[1, 2], [3, 4], [5]]
assert list(chunks([], 3)) == []
assert list(chunks("abcd", 4)) == [["a", "b", "c", "d"]]
import types
assert isinstance(chunks([1], 1), types.GeneratorType)
```
```python model
def chunks(items, size):
    items = list(items)
    for i in range(0, len(items), size):
        yield items[i:i + size]
```
> Batching is how you send 10,000 rows to an API or database in groups of 100. The `range` step does the arithmetic.
