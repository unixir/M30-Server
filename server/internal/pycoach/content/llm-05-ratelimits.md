---
id: ratelimits
track: llm
title: Rate limits, retries and timeouts
area: llm
minutes: 7
---
LLM APIs fail in predictable ways: **429** when you exceed your requests or tokens per minute, **529/503** when the provider is overloaded, **5xx** blips, and timeouts on long generations. A production integration retries those with backoff, honours `retry-after`, and never retries a request that is simply wrong.

## Retrying the right errors

```python
import random

class APIError(Exception):
    def __init__(self, status, retry_after=None):
        super().__init__(f"HTTP {status}")
        self.status, self.retry_after = status, retry_after

RETRYABLE = {408, 429, 500, 502, 503, 504, 529}

def with_retries(call, max_attempts=5, base=1.0, cap=30.0, sleep=None, rng=random.random):  # sleep and rng are passed in so tests are deterministic
    for attempt in range(max_attempts):
        try:
            return call()
        except APIError as e:
            if e.status not in RETRYABLE or attempt == max_attempts - 1:
                raise
            if e.retry_after is not None:
                delay = e.retry_after                              # the server knows best
            else:
                delay = rng() * min(cap, base * 2 ** attempt)      # exponential backoff, full jitter
            sleep(delay)

script = iter([APIError(529), APIError(429, retry_after=7), "the answer"])  # iter([...]) hands out one item per next()
def call():
    x = next(script)
    if isinstance(x, Exception):  # isinstance checks the type
        raise x  # raise x re-raises the stored exception
    return x

waits = []
print(with_retries(call, sleep=waits.append, rng=lambda: 0.5), waits)  # lambda: 0.5 pins the "random" number

def bad_request():
    raise APIError(400)

try:
    with_retries(bad_request, sleep=waits.append)
except APIError as e:
    print("gave up:", e, waits)
```
```output
the answer [0.5, 7]
gave up: HTTP 400 [0.5, 7]
```

- **Retry**: 408, 429, 5xx and 529 (overloaded). **Don't retry**: 400 (bad request), 401/403 (key or permission), 404, 413 (too large). Fix those instead.
- The official SDKs already retry these with backoff (Anthropic's: `max_retries`, default 2). Configure them rather than wrapping another loop around them, or the attempts multiply.
- Set a **timeout** that suits the work. A long answer can take minutes; stream it (later topic) rather than waiting on one huge response.

## Staying inside your limits

Limits are usually per minute, on **requests** and on **input/output tokens**, and responses carry headers saying what's left (Anthropic: `anthropic-ratelimit-requests-remaining`, `anthropic-ratelimit-tokens-reset` and friends). To avoid hitting them at all:

- Cap concurrency: `asyncio.Semaphore(8)` around the call when processing a backlog.
- Smooth the rate with a client-side limiter (a token bucket or sliding window, like the code question below).
- Send less: trim history, cache repeated prompt prefixes, use a smaller model for easy steps.
- For thousands of requests that can wait, use the provider's **batch API**: results within hours, at about half the price, and a separate limit.

```python norun
import anthropic

client = anthropic.Anthropic(max_retries=5, timeout=120.0)
try:
    msg = client.messages.create(model="claude-opus-5-5", max_tokens=1024, messages=messages)
except anthropic.RateLimitError as e:          # still 429 after the SDK's own retries
    queue_for_later(messages)
except anthropic.APIStatusError as e:
    log.error("API error %s: %s", e.status_code, e.message)
```

## Quiz

### mcq
A 429 response carries `retry-after: 20`. What should the client do?
- [ ] retry immediately
- [x] wait at least 20 seconds before retrying
- [ ] give up for the day
- [ ] retry with a different API key
> The server is telling you exactly when capacity frees up.

### mcq
Which error should **not** be retried?
- [ ] 529 overloaded
- [ ] 503 service unavailable
- [x] 400 invalid request
- [ ] a read timeout
> A malformed request fails the same way every time.

### mcq
The SDK already retries twice. You wrap each call in your own 5-attempt retry loop. What's the risk?
- [ ] none
- [x] up to 15 attempts per call, multiplying load and delay during an outage
- [ ] the SDK disables its retries
- [ ] the API rejects wrapped calls
> Configure one layer of retries, not two.

### mcq
You must classify 50,000 old tickets by next week. Best approach?
- [ ] a loop of single requests as fast as possible
- [x] the batch API: asynchronous, cheaper, separate limits
- [ ] one request with all 50,000 tickets
- [ ] the largest model with streaming
> Batches suit large, non-urgent jobs.

### output
What does this print?
```python
RETRYABLE = {408, 429, 500, 502, 503, 504, 529}
codes = [200, 400, 429, 401, 529, 503]
print([c for c in codes if c in RETRYABLE], [c for c in codes if 400 <= c < 500 and c not in RETRYABLE])
```
= [429, 529, 503] [400, 401]
> 429 is the 4xx you retry; 400 and 401 need a fix, not another try.

### code
Write a class `RequestLimiter(max_requests, window, clock)` with a method `allow()` that returns `True` (and records the request) if fewer than `max_requests` were allowed in the last `window` seconds, else `False`. A request made at time `s` stops counting once `clock() - s >= window`. Denied requests don't count.
```python test
t = [0]
lim = RequestLimiter(3, 60, lambda: t[0])
assert [lim.allow() for _ in range(4)] == [True, True, True, False]
t[0] = 59
assert lim.allow() is False
t[0] = 60
assert lim.allow() is True
assert lim.allow() is True and lim.allow() is True
assert lim.allow() is False
```
```python model
from collections import deque

class RequestLimiter:
    def __init__(self, max_requests, window, clock):
        self.max, self.window, self.clock = max_requests, window, clock
        self.times = deque()

    def allow(self):
        now = self.clock()
        while self.times and now - self.times[0] >= self.window:
            self.times.popleft()
        if len(self.times) < self.max:
            self.times.append(now)
            return True
        return False
```
> A sliding window keeps exact counts; a deque makes dropping old entries cheap.
