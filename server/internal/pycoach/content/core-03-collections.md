---
id: collections
track: core
title: Lists, tuples, dicts and sets
area: language
minutes: 8
---
Four built-in containers cover almost everything. Know which to reach for.

| Python | Looks like | Ordered | Mutable | C# cousin |
|---|---|---|---|---|
| `list` | `[1, 2]` | yes | yes | `List<object>` |
| `tuple` | `(1, 2)` | yes | no | `ValueTuple` |
| `dict` | `{"a": 1}` | yes (insertion) | yes | `Dictionary<,>` |
| `set` | `{1, 2}` | no | yes | `HashSet<>` |

```python
nums = [3, 1, 2]
nums.append(4); nums.extend([5, 6]); nums.insert(0, 0)  # ";" lets several statements share a line
print(nums, len(nums))
print(nums.pop(), nums.index(2))  # pop() removes and returns the last item
print(sorted(nums, reverse=True), nums)  # sorted() returns a new list, nums is untouched
point = (3, 4)
x, y = point  # unpacking: x = 3, y = 4
print(x + y, point[0])
```
```output
[0, 3, 1, 2, 4, 5, 6] 7
6 3
[5, 4, 3, 2, 1, 0] [0, 3, 1, 2, 4, 5]
7 3
```

`sorted()` returns a new list; `list.sort()` sorts in place and returns `None`, a classic bug when you write `x = x.sort()`.

## Dicts

```python
user = {"name": "Piyush", "role": "dev"}
user["city"] = "Mumbai"
print(user.get("age"), user.get("age", 0), "name" in user)  # get() gives None (or the default) instead of raising KeyError
for key, value in user.items():  # .items() yields (key, value) pairs
    print(key, "=", value)
counts = {}
for ch in "banana":
    counts[ch] = counts.get(ch, 0) + 1  # get(ch, 0) = the count so far, or 0
print(counts)
merged = {**user, "role": "lead"} | {"x": 1}  # {**d} spreads a dict, | merges two (right side wins)
print(merged)
```
```output
None 0 True
name = Piyush
role = dev
city = Mumbai
{'b': 1, 'a': 3, 'n': 2}
{'name': 'Piyush', 'role': 'lead', 'city': 'Mumbai', 'x': 1}
```

`d[key]` raises `KeyError` when missing; `d.get(key, default)` does not (like `TryGetValue`). Dicts keep insertion order. `collections.Counter` and `defaultdict` replace the counting loop (later topic).

## Sets

```python
a, b = {1, 2, 3}, {3, 4}
print(a | b, a & b, a - b, a ^ b, 2 in a)  # | union, & intersection, - difference, ^ in one but not both
print(list(set([3, 1, 3, 2, 1])))  # a set drops duplicates
```
```output
{1, 2, 3, 4} {3} {1, 2} {1, 2, 4} True
[1, 2, 3]
```

Keys of a dict and members of a set must be *hashable*, meaning immutable: strings, numbers and tuples yes, lists no. Membership tests on a set or dict are O(1); on a list they are O(n).

## Copies

`b = a` shares the list. `a.copy()` or `a[:]` makes a shallow copy (inner lists are still shared). `copy.deepcopy` copies everything.

## Quiz

### mcq
What does `nums = nums.sort()` leave in `nums`?
- [ ] the sorted list
- [x] `None`
- [ ] a copy of the original
- [ ] it raises an error
> `list.sort()` sorts in place and returns `None`. Use `nums.sort()` alone, or `nums = sorted(nums)`.

### mcq
Which of these can NOT be a dict key?
- [ ] `(1, 2)`
- [ ] `"name"`
- [x] `[1, 2]`
- [ ] `3.5`
> Keys must be hashable, which in practice means immutable. A list can change, so it isn't hashable. A tuple of numbers is.

### output
What does this print?
```python
d = {"a": 1}
print(d.get("b"), d.get("b", 5), len(d))
d["b"] = 2
print(sorted(d))
```
= None 5 1
= ['a', 'b']
> `get` never raises and never inserts. Only the assignment adds a key.

### output
What does this print?
```python
a = [1, 2, 3]
b = a[:]
b.append(4)
c = a
c.append(5)
print(a, b)
```
= [1, 2, 3, 5] [1, 2, 3, 4]
> `a[:]` is a copy, so `b` is separate. `c = a` is the same list under another name.

### output
What does this print?
```python
print(sorted({3, 1, 2} & {2, 3, 9}))
```
= [2, 3]
> `&` is set intersection. `sorted` turns the result into a list so the order is predictable.

### code
Write `count_words(text)` that returns a dict mapping each lower-cased word to how many times it appears. Words are separated by whitespace.
```python test
assert count_words("a b a") == {"a": 2, "b": 1}
assert count_words("Go go GO") == {"go": 3}
assert count_words("") == {}
```
```python model
def count_words(text):
    counts = {}
    for word in text.lower().split():
        counts[word] = counts.get(word, 0) + 1
    return counts
```
> The `get(key, 0) + 1` pattern is the standard counter. `collections.Counter(text.lower().split())` does the same in one line.
