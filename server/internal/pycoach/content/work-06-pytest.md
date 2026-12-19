---
id: pytest
track: work
title: Testing with pytest
area: tooling
minutes: 8
---
`pytest` finds files named `test_*.py`, runs functions named `test_*` and uses the plain `assert` statement. No class, attribute or assertion API needed (compare xUnit's `Assert.Equal`).

```python norun
# tests/test_pricing.py
import pytest
from myapp.pricing import total, parse_price

def test_total_with_tax():
    assert total([10, 5], tax=0.1) == pytest.approx(16.5)  # approx compares floats with a tolerance

def test_parse_price_rejects_text():
    with pytest.raises(ValueError, match="not a price"):  # expects this exception, message matched by regex
        parse_price("free")
```

Run with `pytest -q` (or `uv run pytest`). A failing `assert` prints both sides, with a diff for lists and dicts. Use `pytest.approx` for floats and `pytest.raises` for expected exceptions.

## Parametrize

One test, many cases: it replaces `[Theory]` / `[InlineData]`.

```python norun
@pytest.mark.parametrize("text, expected", [  # runs the test once per row
    ("12.50", 1250),
    (" 3 ", 300),
    ("0", 0),
])
def test_parse_price(text, expected):
    assert parse_price(text) == expected
```

## Fixtures

A **fixture** is a function that provides setup (and teardown after `yield`) to any test that names it as a parameter. They replace `[SetUp]`, constructors and test-class fixtures.

```python norun
@pytest.fixture  # a fixture is shared setup, passed in by parameter name
def db(tmp_path):                       # tmp_path is built in: a fresh temp folder
    conn = sqlite3.connect(tmp_path / "t.db")
    conn.execute("create table users (name text)")
    yield conn                          # the test runs here
    conn.close()

def test_insert(db):  # db arrives because the parameter is named like the fixture
    db.execute("insert into users values ('ann')")
    assert db.execute("select count(*) from users").fetchone() == (1,)  # (1,) is a one-item tuple
```

Other built-in fixtures: `monkeypatch` (replace environment variables, attributes or functions for one test), `capsys` (capture printed output), `tmp_path`. Put shared fixtures in `conftest.py` and pytest finds them automatically.

## Mocking and what to test

- `monkeypatch.setattr(module, "send_email", fake)` or `unittest.mock.patch` replace a dependency at the seam. Prefer **passing the dependency in** (a function parameter) so no patching is needed.
- For HTTP use a fake transport (`httpx.MockTransport`) or a library like `respx`/`responses`, not the real network.
- Integration-style tests that exercise the real database (SQLite or a container) catch what mocks can't.
- Name tests after the behaviour (`test_refund_after_cancel_is_rejected`) and keep one reason to fail per test.
- Run with `-x` (stop at first failure), `-k name` (select by name), `--lf` (rerun last failures), `-s` (show prints).

## Quiz

### mcq
How do you write an assertion in pytest?
- [ ] `self.assertEqual(a, b)`
- [x] a plain `assert a == b`
- [ ] `Assert.Equal(a, b)`
- [ ] `expect(a).toBe(b)`
> pytest rewrites asserts to show detailed failure output.

### mcq
What is a fixture?
- [ ] a test that always passes
- [x] a function that provides setup/teardown to tests that name it as a parameter
- [ ] a mocked database
- [ ] a decorator for classes
> Code after `yield` in a fixture is the teardown.

### mcq
How do you test several inputs with one test function?
- [ ] a `for` loop inside the test
- [x] `@pytest.mark.parametrize`
- [ ] copy the test
- [ ] `@pytest.fixture`
> Parametrized cases are reported individually.

### mcq
Which is better design for testability?
- [ ] a function that calls `requests.get` directly
- [x] a function that receives the HTTP client (or a fetch function) as an argument
- [ ] a global client created at import time
- [ ] a function that reads the URL from a file
> Passing dependencies in makes faking them trivial.

### mcq
How do you check that code raises `ValueError`?
- [ ] `try/except` and `assert True`
- [x] `with pytest.raises(ValueError):`
- [ ] `assert raises(ValueError)`
- [ ] `@pytest.error`
> It fails the test if the exception is *not* raised.

### output
What does this print?
```python
import math
print(0.1 + 0.2 == 0.3, math.isclose(0.1 + 0.2, 0.3))
```
= False True
> `pytest.approx` does for tests what `math.isclose` does in code: compare floats with a tolerance.
