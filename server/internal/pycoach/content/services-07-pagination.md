---
id: pagination
track: services
title: Pagination and rate limits
area: apis
minutes: 7
---
APIs return big lists a page at a time, and they limit how fast you may call them. A generator hides the paging; a token bucket keeps you under the limit.

## Paging with a generator

```python
from itertools import islice

DATA = [{"id": i} for i in range(1, 8)]

def fake_api(cursor=None, limit=3):                  # stands in for GET /items?cursor=...
    start = int(cursor or 0)  # cursor or 0: None becomes 0
    nxt = start + limit
    return {"items": DATA[start:nxt], "next_cursor": str(nxt) if nxt < len(DATA) else None}

def all_items(fetch):
    cursor = None
    while True:
        page = fetch(cursor=cursor)
        yield from page["items"]  # yield from re-yields every item of the page
        cursor = page["next_cursor"]
        if cursor is None:
            return

print([x["id"] for x in all_items(fake_api)])

calls = []
def counted(cursor=None):
    calls.append(cursor)
    return fake_api(cursor)

print([x["id"] for x in islice(all_items(counted), 4)], calls)  # islice(gen, 4): only the first 4, so only the pages needed are fetched
```
```output
[1, 2, 3, 4, 5, 6, 7]
[1, 2, 3, 4] [None, '3']
```

The caller just loops over items; pages are fetched lazily, so taking the first 4 items made only two calls.

- **Offset/page** paging (`?page=3`, `?offset=200`) is simple but skips or repeats rows when data changes while you page.
- **Cursor** paging (`?cursor=abc`, an opaque token from the previous response) stays consistent and is fast on big tables. Prefer it when offered.
- Some APIs put the next page in a `Link` header; httpx parses it into `response.links["next"]["url"]`.

```python
import re

link = '<https://api.x.io/items?page=3>; rel="next", <https://api.x.io/items?page=9>; rel="last"'
links = {rel: url for url, rel in re.findall(r'<([^>]+)>;\s*rel="(\w+)"', link)}  # dict comprehension over (url, rel) regex matches
print(links["next"])
```
```output
https://api.x.io/items?page=3
```

## Staying under a rate limit

A **token bucket** allows bursts up to `capacity` and refills at `rate` tokens per second. Each call spends one token:

```python
class TokenBucket:
    def __init__(self, rate, capacity, clock):
        self.rate, self.capacity, self.clock = rate, capacity, clock
        self.tokens, self.last = capacity, clock()

    def try_acquire(self):
        now = self.clock()
        self.tokens = min(self.capacity, self.tokens + (now - self.last) * self.rate)
        self.last = now
        if self.tokens >= 1:
            self.tokens -= 1
            return True
        return False

t = [0.0]
bucket = TokenBucket(rate=2, capacity=3, clock=lambda: t[0])    # 2 per second, bursts of 3
print([bucket.try_acquire() for _ in range(5)])  # call it 5 times; _ is an unused loop variable
t[0] = 1.0
print([bucket.try_acquire() for _ in range(3)])
```
```output
[True, True, True, False, False]
[True, True, False]
```

When `try_acquire` says no, wait (`time.sleep(1 / rate)` or `await asyncio.sleep(...)`) and try again. The server will still send **429** sometimes (other clients share your quota): back off and honour `Retry-After`. Many APIs report what's left in headers such as `X-RateLimit-Remaining`. With asyncio, an `asyncio.Semaphore` caps how many requests run at once.

## Quiz

### mcq
What is the main advantage of cursor pagination over offset pagination?
- [ ] cursors are shorter to type
- [x] it stays consistent when rows are added or removed while you page
- [ ] it lets you jump to any page number
- [ ] it needs no server support
> An offset shifts when earlier rows change; a cursor points at a position in the data.

### mcq
Why write the pager as a generator?
- [ ] generators are faster than lists for everything
- [x] callers loop over items simply, and pages are only fetched as items are consumed
- [ ] the API requires it
- [ ] it retries automatically
> Laziness means stopping early costs no extra calls.

### mcq
In a token bucket, what does the capacity control?
- [ ] the long-term average rate
- [x] the largest burst allowed at once
- [ ] the request timeout
- [ ] how many retries are made
> The refill rate sets the average; capacity sets the burst.

### output
What does this print?
```python
def pages():
    for n in range(3):
        print("fetch", n)
        yield [n * 10, n * 10 + 1]

def items():
    for page in pages():
        yield from page

it = items()
print(next(it), next(it), next(it))
```
= fetch 0
= fetch 1
= 0 1 10
> The second page is fetched only when the third item is needed, and all three `next` calls run before `print` prints.

### code
Write a generator `paginate(fetch)` for a page-number API: `fetch(page)` returns a list of items, pages start at 1, and the first empty page means the end. Yield every item, fetching each page only when needed.
```python test
data = list(range(1, 8))
calls = []
def fetch(page):
    calls.append(page)
    return data[(page - 1) * 3: page * 3]

assert list(paginate(fetch)) == data
assert calls == [1, 2, 3, 4], calls
calls.clear()
g = paginate(fetch)
assert next(g) == 1 and calls == [1], calls
assert list(paginate(lambda p: [])) == []
```
```python model
def paginate(fetch):
    page = 1
    while True:
        items = fetch(page)
        if not items:
            return
        yield from items
        page += 1
```
> `yield from` hands out a page's items one by one; nothing runs until the caller asks.
