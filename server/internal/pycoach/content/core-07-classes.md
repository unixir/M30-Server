---
id: classes
track: core
title: Classes and the data model
area: language
minutes: 8
---
A class is a namespace plus a constructor. There are no interfaces to declare, no access modifiers, and no `new`.

```python
class Account:
    bank = "M30 Bank"                     # class attribute, shared

    def __init__(self, owner, balance=0):  # the constructor
        self.owner = owner                  # instance attributes: created by assignment
        self._balance = balance             # leading _ = "internal"

    def deposit(self, amount):
        if amount <= 0:
            raise ValueError("amount must be positive")
        self._balance += amount
        return self

    @property  # turns the method below into a read-only field
    def balance(self):                      # read like a field
        return self._balance

    def __repr__(self):
        return f"Account({self.owner!r}, {self._balance})"

acc = Account("Ann").deposit(50).deposit(25)  # deposit returns self, so calls can be chained
print(acc, acc.balance, Account.bank)
```
```output
Account('Ann', 75) 75 M30 Bank
```

- `self` is explicit: the first parameter of every method, passed automatically on `acc.deposit(5)`.
- `@property` is a getter that looks like a field. Don't write `get_x()`/`set_x()` pairs: start with a plain attribute and switch to a property later without breaking callers.
- `@classmethod` gets the class (`cls`), `@staticmethod` gets nothing. Both are alternatives to constructors and namespaced helpers.

## Dunder methods: the data model

Special methods named `__x__` make your objects work with Python's syntax.

```python
class Money:
    def __init__(self, cents):
        self.cents = cents
    def __add__(self, other):  # __add__ makes + work (operator overloading)
        return Money(self.cents + other.cents)
    def __eq__(self, other):  # __eq__ makes == work
        return isinstance(other, Money) and self.cents == other.cents
    def __lt__(self, other):  # __lt__ makes < work, so sorted() works
        return self.cents < other.cents
    def __repr__(self):  # __repr__ is the debug text, like ToString()
        return f"Money({self.cents})"
    def __len__(self):  # __len__ is what len() calls
        return self.cents
    def __bool__(self):  # __bool__ decides truthiness
        return self.cents != 0

print(Money(5) + Money(7), Money(5) == Money(5), sorted([Money(9), Money(2)]))
print(len(Money(3)), bool(Money(0)))
```
```output
Money(12) True [Money(2), Money(9)]
3 False
```

`__repr__` (for developers) and `__str__` (for display), `__eq__`/`__hash__`, `__lt__` (for sorting), `__len__`, `__iter__`, `__getitem__`, `__enter__`/`__exit__` and `__call__` are the ones you will meet.

## Inheritance and duck typing

```python
class Animal:
    def speak(self):
        raise NotImplementedError

class Dog(Animal):
    def speak(self):
        return "woof"

class Robot:                 # not an Animal at all
    def speak(self):
        return "beep"

for thing in [Dog(), Robot()]:  # no shared base class needed: anything with speak() works (duck typing)
    print(thing.speak())
print(isinstance(Dog(), Animal), isinstance(Robot(), Animal))
```
```output
woof
beep
True False
```

Python uses **duck typing**: if it has `speak()`, it works. Declare the shared shape with a `typing.Protocol` when you want a checker to verify it (type hints topic), and use inheritance for shared code, not to satisfy a compiler.

> **C#:** no `virtual`/`override` keywords (every method is overridable), no `abstract` unless you use `abc`, multiple inheritance is allowed, and `__init__` isn't a constructor that allocates, it only initialises an already-created object.

## Quiz

### mcq
What is `self` in a method?
- [ ] a keyword that's always available, like `this`
- [x] the first parameter, which Python passes automatically as the instance
- [ ] the class itself
- [ ] a global variable
> `self` is just a conventional parameter name. `acc.deposit(5)` becomes `Account.deposit(acc, 5)`.

### mcq
You want `obj.total` to look like a field but run code. Use:
- [ ] `get_total()` and `set_total()`
- [ ] `@staticmethod`
- [x] `@property`
- [ ] `__total__`
> A property keeps the attribute syntax while running a method, so you can add logic later without changing callers.

### mcq
Which method makes `sorted([Money(9), Money(2)])` work?
- [ ] `__sort__`
- [x] `__lt__`
- [ ] `__cmp__`
- [ ] `__order__`
> Sorting only needs `<`. `functools.total_ordering` can fill in the other comparisons.

### output
What does this print?
```python
class A:
    items = []
    def __init__(self):
        self.items.append(1)

A(); A()
print(A.items, len(A().items))
```
= [1, 1, 1] 3
> `items` is a class attribute: one list shared by every instance. Create per-instance state in `__init__` with `self.items = []`.

### output
What does this print?
```python
class P:
    def __init__(self, x):
        self.x = x
    def __repr__(self):
        return f"P({self.x})"

print([P(1), P(2)], str(P(3)))
```
= [P(1), P(2)] P(3)
> Lists show their items with `repr`. Without `__str__`, `str()` falls back to `__repr__`.

### code
Write a class `Stack` with `push(x)`, `pop()` (raises `IndexError` when empty), `__len__` and `peek()` that returns the top item without removing it.
```python test
s = Stack()
assert len(s) == 0
s.push(1); s.push(2)
assert len(s) == 2 and s.peek() == 2
assert s.pop() == 2 and s.pop() == 1
try:
    s.pop()
    raise AssertionError("pop on empty must raise IndexError")
except IndexError:
    pass
```
```python model
class Stack:
    def __init__(self):
        self._items = []

    def push(self, x):
        self._items.append(x)

    def pop(self):
        return self._items.pop()

    def peek(self):
        return self._items[-1]

    def __len__(self):
        return len(self._items)
```
> `list.pop()` already raises `IndexError` on an empty list, so there is nothing to add. Private state starts with an underscore.
