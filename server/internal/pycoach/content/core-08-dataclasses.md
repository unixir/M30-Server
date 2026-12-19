---
id: dataclasses
track: core
title: Dataclasses
area: idioms
minutes: 5
---
`@dataclass` writes `__init__`, `__repr__` and `__eq__` for you from the annotated fields. It is the everyday replacement for a C# `record` or a DTO class.

```python
from dataclasses import dataclass, field, replace

@dataclass  # generates __init__, __repr__ and __eq__ for you
class Order:
    id: int
    customer: str
    items: list[str] = field(default_factory=list)  # a fresh list per object (never write = [])
    paid: bool = False

o = Order(1, "Ann")
o.items.append("book")
print(o)
print(o == Order(1, "Ann", ["book"]), replace(o, paid=True).paid)  # replace() makes a modified copy
```
```output
Order(id=1, customer='Ann', items=['book'], paid=False)
True True
```

- Fields with defaults must come after fields without.
- A mutable default needs `field(default_factory=list)`. The decorator refuses a bare `[]` for you, which is the mutable-default trap made loud.
- The annotations are **not enforced**: `Order("x", 5)` runs fine. Validation is what pydantic adds (services track).

## Frozen, ordered, slots

```python
from dataclasses import dataclass, asdict

@dataclass(frozen=True, order=True)  # frozen = immutable, order = generates < > <= >=
class Version:
    major: int
    minor: int = 0

    def bump(self):
        return Version(self.major, self.minor + 1)

v = Version(1, 2)
print(v < Version(1, 3), v.bump(), asdict(v), hash(v) == hash(Version(1, 2)))  # asdict() turns it into a dict; equal frozen objects hash equal
try:
    v.major = 9  # assigning to a frozen field raises
except Exception as e:
    print(type(e).__name__)
```
```output
True Version(major=1, minor=3) {'major': 1, 'minor': 2} True
FrozenInstanceError
```

`frozen=True` makes instances immutable and hashable (usable as dict keys), `order=True` adds comparisons in field order, `slots=True` (3.10+) saves memory. `__post_init__` runs after the generated `__init__` for validation or derived fields. For plain records that are just tuples with names, `typing.NamedTuple` is the lighter option.

## Quiz

### mcq
Why does `items: list = []` in a dataclass raise an error?
- [ ] lists aren't allowed in dataclasses
- [x] a mutable default would be shared by every instance
- [ ] annotations need `Optional`
- [ ] you must write `__init__` yourself
> Use `field(default_factory=list)` so each instance gets its own list.

### mcq
What does `@dataclass(frozen=True)` give you?
- [ ] faster attribute access
- [x] immutable, hashable instances
- [ ] runtime type checking
- [ ] automatic JSON output
> Assignment raises `FrozenInstanceError`, and instances can be dict keys or set members. Types are still not checked.

### output
What does this print?
```python
from dataclasses import dataclass

@dataclass
class P:
    x: int
    y: int = 0

print(P(1), P(1, 2) == P(1, 2), P("a"))
```
= P(x=1, y=0) True P(x='a', y=0)
> Equality compares fields. Nothing stops a string going into an `int` field.

### output
What does this print?
```python
from dataclasses import dataclass, field

@dataclass
class Bag:
    items: list = field(default_factory=list)

a, b = Bag(), Bag()
a.items.append(1)
print(a.items, b.items)
```
= [1] []
> Each instance got its own list from the factory.

### code
Write a frozen dataclass `Point` with `x` and `y` (floats, default 0.0) and a method `dist(other)` returning the Euclidean distance to another point.
```python test
p, q = Point(0, 0), Point(3, 4)
assert p.dist(q) == 5.0
assert Point() == Point(0.0, 0.0)
try:
    p.x = 1
    raise AssertionError("should be frozen")
except AttributeError:
    pass
assert len({Point(1, 1), Point(1, 1)}) == 1
```
```python model
from dataclasses import dataclass
from math import hypot

@dataclass(frozen=True)
class Point:
    x: float = 0.0
    y: float = 0.0

    def dist(self, other):
        return hypot(self.x - other.x, self.y - other.y)
```
> `FrozenInstanceError` is a subclass of `AttributeError`. `math.hypot` computes the distance directly.
