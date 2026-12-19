---
id: pydantic
track: services
title: Validating data with pydantic
area: apis
minutes: 8
---
Data from outside (a request body, a webhook, a CSV, a model's JSON) is untrusted until it has been checked. Validate it **once, at the edge**, into a typed object, and let the rest of the code trust it. **pydantic** is the standard tool for this, and what FastAPI uses for bodies.

## By hand first

To see what pydantic saves you, here is validation with a dataclass and plain code:

```python
from dataclasses import dataclass
from datetime import date

@dataclass(frozen=True)
class Order:
    id: int
    email: str
    placed: date
    qty: int = 1

def parse_order(d):
    errors, out = {}, {}
    try:
        out["id"] = int(d["id"])
    except (KeyError, TypeError, ValueError):
        errors["id"] = "an integer is required"
    email = str(d.get("email", "")).strip().lower()  # normalise: trim and lowercase
    if "@" in email:
        out["email"] = email
    else:
        errors["email"] = "not an email address"
    try:
        out["placed"] = date.fromisoformat(d.get("placed", ""))  # fromisoformat parses YYYY-MM-DD
    except (TypeError, ValueError):
        errors["placed"] = "expected YYYY-MM-DD"
    if errors:
        raise ValueError(errors)
    return Order(**out, qty=int(d.get("qty", 1)))  # **out unpacks the dict into named arguments

print(parse_order({"id": "7", "email": " Ann@X.io ", "placed": "2026-03-01"}))
try:
    parse_order({"id": "x", "email": "nope", "placed": "2026-03-01"})
except ValueError as e:
    print(e)
```
```output
Order(id=7, email='ann@x.io', placed=datetime.date(2026, 3, 1), qty=1)
{'id': 'an integer is required', 'email': 'not an email address'}
```

It works, and it is the pattern to use when you can't add a dependency, but every field costs several lines and the rules are spread around.

## The same with pydantic

```python norun
from datetime import date
from typing import Literal
from pydantic import BaseModel, ConfigDict, EmailStr, Field, ValidationError, field_validator

class Order(BaseModel):
    model_config = ConfigDict(extra="forbid")      # unknown keys are an error
    id: int
    email: EmailStr                                # needs the email-validator extra
    placed: date
    qty: int = Field(default=1, ge=1, le=100)  # ge / le = greater / less than or equal
    channel: Literal["web", "app"] = "web"  # Literal: only these exact values
    tags: list[str] = []

    @field_validator("tags")  # runs after the type conversion
    @classmethod  # first argument is the class, not an instance
    def lower(cls, v):
        return [t.lower() for t in v]

o = Order.model_validate({"id": "7", "email": "ann@x.io", "placed": "2026-03-01", "tags": ["VIP"]})
print(o.id, o.placed, o.tags)          # 7 2026-03-01 ['vip']   ("7" was coerced to 7)
print(o.model_dump())                  # back to a dict
print(o.model_dump_json())             # straight to JSON; the date becomes "2026-03-01"

try:
    Order.model_validate({"id": "x", "email": "nope", "placed": "soon", "qty": 0})
except ValidationError as e:
    print(e.error_count())             # 4: every problem at once, each with its field path
```

- The type hints **are** the schema. pydantic converts compatible input (`"7"` to `7`, `"2026-03-01"` to a `date`) in its default "lax" mode; `ConfigDict(strict=True)` turns that off.
- **v2 names**: `model_validate`, `model_validate_json`, `model_dump`, `model_dump_json`, `model_json_schema`. Old v1 code says `parse_obj`, `.dict()` and `.json()`.
- `Field(...)` adds constraints (`ge`, `le`, `min_length`, `pattern`) and defaults; `@field_validator` and `@model_validator` hold custom rules.
- `TypeAdapter(list[Order]).validate_python(rows)` validates things that aren't a model, like a list.
- `pydantic-settings` reads configuration from environment variables into a model the same way.
- In .NET terms it is DataAnnotations, a model binder and System.Text.Json in one.

## Quiz

### mcq
In pydantic v2, which method builds a model from a dict and validates it?
- [ ] `Order.parse_obj(d)`
- [ ] `Order.from_dict(d)`
- [x] `Order.model_validate(d)`
- [ ] `Order.load(d)`
> `parse_obj` is the v1 name. v2 methods start with `model_`.

### mcq
With a field `id: int` in default (lax) mode, what does `Order.model_validate({"id": "7", ...}).id` hold?
- [ ] the string `"7"`
- [x] the integer `7`
- [ ] it raises a ValidationError
- [ ] `None`
> Lax mode converts compatible values. `"seven"` would fail.

### mcq
Where should incoming data be validated?
- [ ] in every function that uses it
- [x] once, where it enters the system, turning it into a typed object
- [ ] only in the database
- [ ] nowhere; Python is dynamic
> Validating at the edge lets the rest of the code trust its inputs.

### mcq
What does a pydantic `ValidationError` give you?
- [ ] only the first problem it found
- [x] every problem found, each with the field's location and a message
- [ ] a stack trace and nothing else
- [ ] the corrected data
> `e.errors()` lists them all, which maps naturally to a 422 response.

### output
What does this print?
```python
from dataclasses import dataclass, FrozenInstanceError

@dataclass(frozen=True)
class P:
    x: int

p = P(1)
try:
    p.x = 2
except FrozenInstanceError:
    print("frozen", p)
```
= frozen P(x=1)
> A frozen dataclass can't be changed after creation, which suits validated data.

### code
Write `validate_user(d)` without any library: `name` must be a non-empty string after stripping, `age` must convert to an int from 0 to 150. Return `{"name": ..., "age": ...}` with the cleaned values, or raise `ValueError` whose message names **every** invalid field (and only those).
```python test
assert validate_user({"name": " Ann ", "age": "31"}) == {"name": "Ann", "age": 31}
for bad, fields in [({"name": "", "age": "x"}, {"name", "age"}), ({"name": "Bo", "age": 200}, {"age"}), ({}, {"name", "age"}), ({"name": "  ", "age": 3}, {"name"})]:
    try:
        validate_user(bad)
    except ValueError as e:
        msg = str(e)
        for f in ("name", "age"):
            assert (f in msg) == (f in fields), (bad, msg)
    else:
        raise AssertionError(f"accepted {bad}")
```
```python model
def validate_user(d):
    bad = []
    name = str(d.get("name") or "").strip()
    if not name:
        bad.append("name")
    try:
        age = int(d.get("age"))
        if not 0 <= age <= 150:
            raise ValueError
    except (TypeError, ValueError):
        bad.append("age")
    if bad:
        raise ValueError("invalid fields: " + ", ".join(bad))
    return {"name": name, "age": age}
```
> Collect all errors before raising, so the caller can fix everything in one go: the same thing pydantic does.
