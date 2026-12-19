---
id: typehints
track: core
title: Type hints
area: idioms
minutes: 7
---
Type hints are **annotations for tools and readers; Python ignores them at runtime.** A checker (`mypy`, `pyright`) or your editor reads them. Modern codebases, FastAPI and pydantic all rely on them.

```python
def total(prices: list[float], tax: float = 0.0) -> float:  # hints after ":" and "->" are not enforced at runtime
    return sum(prices) * (1 + tax)

def find(users: dict[str, int], name: str) -> int | None:  # int | None is a nullable int, like int?
    return users.get(name)

print(total([10.0, 5.0], 0.1), find({"ann": 3}, "bo"))
print(total.__annotations__["tax"], total([1.0]))  # the hints are just stored
```
```output
16.5 None
<class 'float'> 1.0
```

- Built-in generics: `list[int]`, `dict[str, float]`, `tuple[int, str]`, `set[str]` (Python 3.9+). Unions are written `int | None` (3.10+); the old spelling is `Optional[int]` and `Union[int, str]`.
- `Any` turns checking off, `object` is the real base type, `Callable[[int], str]` types a function, `Iterable[T]` accepts any iterable.
- A variable can be annotated too: `count: int = 0`.

> **C#:** `int | None` is `int?`. There is no compile step, so a wrong type is only found by running the checker, or when the code crashes.

## Generics and protocols

```python
from typing import Protocol, TypeVar, Callable

T = TypeVar("T")  # T is a generic type parameter, like <T>

def first(items: list[T], default: T) -> T:
    return items[0] if items else default

class Greeter(Protocol):  # Protocol = an interface matched by shape, no inheritance needed
    def greet(self) -> str: ...  # ... is a placeholder body

class English:
    def greet(self) -> str:
        return "hello"

def welcome(g: Greeter) -> str:       # any object with greet() qualifies
    return g.greet().title()

print(first([], "none"), first([3, 4], 0), welcome(English()))
```
```output
none 3 Hello
```

`TypeVar` lets a function say "the result has the same type as the input" (Python 3.12 adds the shorter `def first[T](...)`). A `Protocol` is a structural interface: the class doesn't inherit from it, it just has the right methods. That's duck typing with a safety net.

Other useful names: `Literal["a", "b"]`, `TypedDict` (typed dict shapes, JSON), `Final`, `Self` (3.11+), `typing.cast`.

## Do the hints cost anything?

They are stored in `__annotations__` and ignored. Libraries *use* them: dataclasses read the fields, FastAPI reads parameter types to validate requests, pydantic validates data against them. In your own code add them to function signatures first (they pay off most there) and run `mypy` or `pyright` in CI.

## Quiz

### mcq
What happens at runtime when you pass a `str` to a function annotated `x: int`?
- [ ] `TypeError` at the call
- [ ] the string is converted to int
- [x] nothing special: annotations are not enforced
- [ ] a warning is printed
> Only a type checker (or a library such as pydantic) enforces them.

### mcq
How do you write "a string or None" in modern Python?
- [ ] `str?`
- [ ] `Nullable[str]`
- [x] `str | None`
- [ ] `maybe(str)`
> `Optional[str]` means the same thing. `str | None` needs Python 3.10+.

### mcq
What is a `Protocol` for?
- [ ] declaring a network protocol
- [ ] a base class you must inherit from
- [x] describing the methods an object needs, without inheritance
- [ ] runtime validation
> It's structural typing: any class with matching methods satisfies it.

### output
What does this print?
```python
def f(x: int) -> str:
    return x * 2

print(f(4), f("ab"), f.__annotations__)
```
= 8 abab {'x': <class 'int'>, 'return': <class 'str'>}
> The function ran with an `int` and a `str` despite the hints, and even returned an int where `str` was promised.

### output
What does this print?
```python
from typing import Optional

def head(xs: list[int]) -> Optional[int]:
    return xs[0] if xs else None

print(head([]), head([7]))
```
= None 7
> `Optional[int]` documents that `None` is possible, so callers know to check.

### code
Write `parse_pair(text: str) -> tuple[str, int] | None` for text like `"age=31"`: return `("age", 31)`, or `None` if there is no `=` or the right side isn't an integer.
```python test
assert parse_pair("age=31") == ("age", 31)
assert parse_pair("age") is None
assert parse_pair("age=x") is None
assert parse_pair("a=b=2") is None
assert parse_pair("n=-4") == ("n", -4)
```
```python model
def parse_pair(text: str) -> tuple[str, int] | None:
    key, sep, value = text.partition("=")
    if not sep:
        return None
    try:
        return key, int(value)
    except ValueError:
        return None
```
> `partition` returns `(before, separator, after)`; the separator is empty when there is no `=`. `"b=2"` fails `int()`, which covers the third case.
