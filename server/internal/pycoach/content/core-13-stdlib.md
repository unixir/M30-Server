---
id: stdlib
track: core
title: collections, itertools and functools
area: idioms
minutes: 7
---
"Batteries included": a handful of standard-library helpers replace most hand-written loops. Learn these before reaching for a package.

## collections

```python
from collections import Counter, defaultdict, deque, namedtuple

words = "the cat and the hat and the bat".split()
print(Counter(words).most_common(2))  # Counter counts items; most_common(2) = top two

groups = defaultdict(list)  # defaultdict(list): a missing key starts as an empty list
for w in words:
    groups[len(w)].append(w)
print(dict(groups))

q = deque([1, 2, 3], maxlen=3)  # deque: fast at both ends; maxlen drops the oldest when full
q.append(4); q.appendleft(0)
print(q)

Point = namedtuple("Point", "x y")  # namedtuple: a tuple with named fields
print(Point(1, 2), Point(1, 2).x)
```
```output
[('the', 3), ('and', 2)]
{3: ['the', 'cat', 'and', 'the', 'hat', 'and', 'the', 'bat']}
deque([0, 2, 3], maxlen=3)
Point(x=1, y=2) 1
```

- `Counter` counts; `.most_common(n)` ranks.
- `defaultdict(list)` creates the missing value on first access: grouping without `if key not in d`.
- `deque` is a queue with O(1) appends and pops at both ends (`list.pop(0)` is O(n)).
- `namedtuple` (or `typing.NamedTuple`) is a lightweight immutable record.

## itertools

```python
from itertools import chain, groupby, islice, product, accumulate, pairwise

print(list(chain([1, 2], (3,), "ab")))  # chain: several iterables as one
print(list(product("ab", [1, 2])))  # product: every combination, like nested loops
print(list(accumulate([1, 2, 3, 4])), list(pairwise([1, 4, 9])))  # accumulate = running totals; pairwise = (a, b) neighbours
print(list(islice(range(100), 2, 8, 2)))  # islice(start, stop, step) slices any iterable
data = sorted(["apple", "avocado", "banana", "blueberry", "cherry"])
for letter, items in groupby(data, key=lambda s: s[0]):  # groupby needs the data sorted by the key first
    print(letter, list(items))
```
```output
[1, 2, 3, 'a', 'b']
[('a', 1), ('a', 2), ('b', 1), ('b', 2)]
[1, 3, 6, 10] [(1, 4), (4, 9)]
[2, 4, 6]
a ['apple', 'avocado']
b ['banana', 'blueberry']
c ['cherry']
```

`groupby` only groups **consecutive** items, so sort by the same key first. `itertools` functions are lazy: they return iterators, so wrap them in `list()` to see the values. (`itertools.batched` arrives in 3.12; until then write the `chunks` generator from the generators topic.)

## functools

```python
from functools import partial, reduce, lru_cache, total_ordering

pow2 = partial(pow, 2)  # partial fixes the first argument: pow2(10) = pow(2, 10)
print(pow2(10), reduce(lambda a, b: a * b, [1, 2, 3, 4]))  # reduce folds a list into one value

@lru_cache(maxsize=128)  # caches results per argument
def slow_square(n):
    return n * n

slow_square(4); slow_square(4)
print(slow_square.cache_info().hits)

@total_ordering  # total_ordering fills in <=, >, >= from __eq__ and __lt__
class Ver:
    def __init__(self, n): self.n = n
    def __eq__(self, o): return self.n == o.n
    def __lt__(self, o): return self.n < o.n

print(Ver(1) <= Ver(2), Ver(3) > Ver(2))
```
```output
1024 24
1
True True
```

`partial` pre-fills arguments, `lru_cache`/`cache` memoise pure functions, `total_ordering` derives all comparisons from `__eq__` and `__lt__`, and `reduce` folds a sequence (usually a loop or `sum`/`max` reads better).

> **C#:** `Counter` ~ `GroupBy(...).Count()`, `defaultdict` ~ `ToLookup`, `itertools.chain` ~ `Concat`, `product` ~ nested `SelectMany`, `partial` ~ a closure that fixes arguments.

## Quiz

### mcq
Which structure groups items into lists by key without checking whether the key exists?
- [ ] `Counter`
- [x] `defaultdict(list)`
- [ ] `deque`
- [ ] `namedtuple`
> `defaultdict(list)` builds the missing list on first access.

### mcq
Why sort before `itertools.groupby`?
- [ ] it makes it faster
- [x] it only groups consecutive items with equal keys
- [ ] it needs a list, not an iterator
- [ ] sorting is optional
> Unsorted input produces several separate groups for the same key.

### mcq
What is the right structure for a queue with fast pops from the left?
- [ ] `list` with `pop(0)`
- [ ] `set`
- [x] `collections.deque`
- [ ] `tuple`
> `deque.popleft()` is O(1). `list.pop(0)` shifts every element.

### output
What does this print?
```python
from collections import Counter
c = Counter("mississippi")
print(c.most_common(2), c["z"])
```
= [('i', 4), ('s', 4)] 0
> Ties keep first-seen order (`i` appears before `s`). A missing key counts as 0 and doesn't raise.

### output
What does this print?
```python
from itertools import accumulate, chain
print(list(accumulate([3, 1, 2])), list(chain("ab", [1])))
```
= [3, 4, 6] ['a', 'b', 1]
> `accumulate` is a running total; `chain` glues iterables end to end.

### code
Write `group_by_first(words)` returning a dict from first letter to the list of words with that letter, keeping input order inside each list. Use `defaultdict` or `setdefault`.
```python test
assert group_by_first(["apple", "bob", "avocado"]) == {"a": ["apple", "avocado"], "b": ["bob"]}
assert group_by_first([]) == {}
r = group_by_first(["x"])
assert type(r) in (dict,) or dict(r) == {"x": ["x"]}
assert dict(r) == {"x": ["x"]}
```
```python model
from collections import defaultdict

def group_by_first(words):
    groups = defaultdict(list)
    for w in words:
        groups[w[0]].append(w)
    return dict(groups)
```
> Converting back with `dict()` avoids leaking the "creates keys on read" behaviour of `defaultdict` to callers.
