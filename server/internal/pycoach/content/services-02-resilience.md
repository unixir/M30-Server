---
id: resilience
track: services
title: Timeouts, retries and idempotency
area: apis
minutes: 8
---
Networks fail in boring ways: a timeout, a dropped connection, a 503 during a deploy, a 429 because you were too fast. A robust client **retries the transient failures, with backoff, a limit, and only when retrying is safe**.

## Retry with exponential backoff

```python
import random
import time

class TransientError(Exception):
    pass

def retry(fn, attempts=4, base=0.5, cap=8.0, sleep=time.sleep, jitter=False):  # sleep is a parameter, so tests can fake it
    for attempt in range(1, attempts + 1):
        try:
            return fn()
        except TransientError as e:
            if attempt == attempts:
                raise                                   # out of attempts: let it fail
            delay = min(cap, base * 2 ** (attempt - 1))  # base * 2 ** n doubles each attempt, up to cap
            if jitter:
                delay = random.uniform(0, delay)        # "full jitter"
            print(f"attempt {attempt} failed ({e}); waiting {delay}s")
            sleep(delay)

calls = 0
def flaky():
    global calls
    calls += 1
    if calls < 3:
        raise TransientError("503")
    return "ok"

waits = []
print(retry(flaky, sleep=waits.append))   # record the waits instead of sleeping
print(waits)
```
```output
attempt 1 failed (503); waiting 0.5s
attempt 2 failed (503); waiting 1.0s
ok
[0.5, 1.0]
```

- **Retry only transient failures**: timeouts, connection errors, 408, 429, 500, 502, 503, 504. A 400 or 404 will fail the same way every time.
- **Exponential backoff** (0.5, 1, 2, 4 s ...) gives the server room to recover; a **cap** keeps waits sane; a **maximum number of attempts** (or a total deadline) keeps a request from running forever.
- **Jitter** randomises each wait, so a thousand clients that failed together don't all retry in the same millisecond (the "thundering herd").
- Libraries: `tenacity` (`@retry(stop=stop_after_attempt(4), wait=wait_random_exponential(max=8))`), and most API SDKs retry for you already. Don't stack your own loop on top of theirs: the attempts multiply.

## Honour Retry-After

A 429 or 503 often says how long to wait, either in seconds or as an HTTP date:

```python
from datetime import datetime, timezone
from email.utils import parsedate_to_datetime

def retry_after_seconds(value, now):
    if value is None:
        return None
    if value.isdigit():  # all digits = a number of seconds
        return int(value)
    return max(0, (parsedate_to_datetime(value) - now).total_seconds())  # otherwise it is an HTTP date

now = datetime(2026, 1, 5, 12, 0, 0, tzinfo=timezone.utc)
print(retry_after_seconds("30", now))
print(retry_after_seconds("Mon, 05 Jan 2026 12:01:30 GMT", now))
print(retry_after_seconds(None, now))
```
```output
30
90.0
None
```

## Idempotency: making retries safe

A timeout doesn't tell you whether the server did the work. Retrying a `GET` is harmless; retrying "charge the card" may charge twice. The fix is an **idempotency key**: the client generates one id per logical operation and sends it on every attempt (usually an `Idempotency-Key` header); the server remembers the result for that key.

```python
import uuid

processed = {}

def create_payment(amount, idempotency_key):          # the server side
    if idempotency_key in processed:
        return processed[idempotency_key]
    result = {"id": f"pay_{len(processed) + 1}", "amount": amount}
    processed[idempotency_key] = result
    return result

key = str(uuid.uuid4())             # one key per logical operation, reused on every retry
print(create_payment(500, key))
print(create_payment(500, key))     # the retry after a timeout: same result, no double charge
print(create_payment(500, str(uuid.uuid4())))
```
```output
{'id': 'pay_1', 'amount': 500}
{'id': 'pay_1', 'amount': 500}
{'id': 'pay_2', 'amount': 500}
```

`GET`, `PUT` and `DELETE` are idempotent by definition; `POST` and `PATCH` are not unless the API supports keys. When a dependency keeps failing, a **circuit breaker** stops calling it for a while and fails fast instead of piling up waiting requests.

## Quiz

### mcq
Why add random jitter to the backoff delay?
- [ ] to make the delays shorter on average
- [x] so many clients that failed at the same moment don't retry in lockstep
- [ ] because servers reject identical delays
- [ ] to hide the client's IP address
> Synchronised retries can knock a recovering server straight back over.

### mcq
Which request is safe to retry blindly after a timeout?
- [x] a `GET` that reads an order
- [ ] a `POST` that charges a card
- [ ] a `POST` that sends an email
- [ ] a `PATCH` that adds 1 to a counter
> Reads don't change anything. The others need an idempotency key to be retried safely.

### mcq
Which failure should **not** be retried?
- [ ] a connection timeout
- [ ] 503 Service Unavailable
- [ ] 429 Too Many Requests
- [x] 400 Bad Request
> The request itself is wrong; sending it again gives the same 400.

### output
What does this print?
```python
print([min(10, 0.5 * 2 ** i) for i in range(6)])
```
= [0.5, 1.0, 2.0, 4.0, 8.0, 10]
> The cap kicks in at the sixth attempt (16 > 10). `min` returns its first argument, the int `10`, when that is smaller.

### output
What does this print?
```python
seen = {}
def handle(key, amount):
    return seen.setdefault(key, f"charged {amount}")
print(handle("k1", 5), handle("k1", 7), handle("k2", 7))
```
= charged 5 charged 5 charged 7
> The second call with `k1` returns the stored result; the new amount is ignored.

### code
Write `call_with_retry(fn, attempts, is_retryable)`: call `fn()` and return its result. If it raises and `is_retryable(exc)` is true, try again, up to `attempts` calls in total. Re-raise the exception when it isn't retryable or the attempts are used up. (No sleeping needed.)
```python test
def make(fails, exc):
    state = {"n": 0}
    def fn():
        state["n"] += 1
        if state["n"] <= fails:
            raise exc
        return state["n"]
    return fn, state

fn, st = make(2, TimeoutError())
assert call_with_retry(fn, 3, lambda e: isinstance(e, TimeoutError)) == 3

fn, st = make(5, TimeoutError())
try:
    call_with_retry(fn, 3, lambda e: True)
    raise AssertionError("should have raised")
except TimeoutError:
    assert st["n"] == 3, st

fn, st = make(1, ValueError("bad"))
try:
    call_with_retry(fn, 3, lambda e: isinstance(e, TimeoutError))
    raise AssertionError("should have raised")
except ValueError:
    assert st["n"] == 1, st
```
```python model
def call_with_retry(fn, attempts, is_retryable):
    for i in range(attempts):
        try:
            return fn()
        except Exception as e:
            if i == attempts - 1 or not is_retryable(e):
                raise
```
> A bare `raise` re-raises the current exception with its original traceback.
