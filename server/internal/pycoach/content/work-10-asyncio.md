---
id: asyncio
track: work
title: async and await with asyncio
area: concurrency
minutes: 8
---
`asyncio` runs many tasks on **one thread**: each task runs until it hits an `await` (a wait on I/O), and the event loop switches to another. It is the same idea as C#'s `async`/`await`, with one big difference: **nothing starts running until something drives the loop**.

```python
import asyncio

async def fetch(name, delay):  # async def: a coroutine, like an async Task method
    await asyncio.sleep(delay)          # a non-blocking wait
    return f"{name} done"

async def main():
    print(await fetch("a", 0.01))       # one at a time
    results = await asyncio.gather(fetch("b", 0.05), fetch("c", 0.05), fetch("d", 0.05))  # gather runs them at the same time, like Task.WhenAll
    print(results)

asyncio.run(main())                      # starts the loop; call once, at the top
```
```output
a done
['b done', 'c done', 'd done']
```

- `async def` defines a **coroutine function**. Calling it returns a coroutine object that does nothing until awaited or scheduled. Forgetting `await` is the classic bug (Python warns "coroutine ... was never awaited").
- `await x` waits for `x` without blocking the thread.
- `asyncio.gather(...)` runs several awaitables concurrently and returns the results in order. The three 50 ms waits take about 50 ms, not 150.

## Tasks, timeouts, cancellation

```python
import asyncio

async def worker(n):
    await asyncio.sleep(n)
    return n

async def main():
    task = asyncio.create_task(worker(0.01))      # starts running in the background now
    print("scheduled")
    print(await task)  # await task waits for its result

    try:
        await asyncio.wait_for(worker(1), timeout=0.05)  # wait_for gives up after the timeout
    except asyncio.TimeoutError:
        print("timed out")

    async with asyncio.TaskGroup() as tg:          # structured concurrency (3.11+)
        t1 = tg.create_task(worker(0.01))  # the group waits for all its tasks when the block ends
        t2 = tg.create_task(worker(0.02))
    print(t1.result() + t2.result())

asyncio.run(main())
```
```output
scheduled
0.01
timed out
0.03
```

A `TaskGroup` waits for all its tasks and cancels the others if one fails; it replaces hand-rolled `gather` plus cleanup. Use a `Semaphore` to limit how many run at once (an API's rate limit).

## The one rule: never block the loop

A normal blocking call (`time.sleep`, `requests.get`, a slow CPU loop) inside a coroutine freezes **every** task. Use async libraries (`httpx.AsyncClient`, `asyncpg`, `aiofiles`), or push blocking work to a thread:

```python
import asyncio, time

def blocking():
    time.sleep(0.05)
    return "from a thread"

async def main():
    print(await asyncio.to_thread(blocking))  # to_thread runs blocking code off the event loop

asyncio.run(main())
```
```output
from a thread
```

Frameworks such as FastAPI run `async def` handlers on the loop and plain `def` handlers in a thread pool, so mixing them is safe when you pick correctly. In a Jupyter notebook or any already running loop, `asyncio.run` fails; there you just `await` at the top level.

## Quiz

### mcq
What does calling an `async def` function without `await` do?
- [ ] runs it synchronously
- [x] creates a coroutine object that hasn't run yet
- [ ] raises immediately
- [ ] starts a thread
> You must `await` it, schedule it with `create_task`, or hand it to `asyncio.run`.

### mcq
Why is `time.sleep(5)` inside a coroutine harmful?
- [ ] it raises `TypeError`
- [x] it blocks the whole event loop, so no other task can run
- [ ] it is only slow
- [ ] it's fine
> Use `await asyncio.sleep(5)`, or `asyncio.to_thread` for unavoidable blocking calls.

### mcq
Which runs three coroutines concurrently and collects their results in order?
- [ ] `for c in cs: await c`
- [x] `await asyncio.gather(*cs)`
- [ ] `asyncio.run(cs)`
- [ ] `await cs`
> Awaiting in a loop runs them one after another.

### output
What does this print?
```python
import asyncio

async def f(x):
    await asyncio.sleep(0.01)
    return x * 2

async def main():
    print(await asyncio.gather(f(1), f(2), f(3)))

asyncio.run(main())
```
= [2, 4, 6]
> `gather` preserves the order of its arguments.

### output
What does this print?
```python
import asyncio

async def main():
    order = []
    async def job(name, delay):
        await asyncio.sleep(delay)
        order.append(name)
    await asyncio.gather(job("slow", 0.05), job("fast", 0.01))
    print(order)

asyncio.run(main())
```
= ['fast', 'slow']
> Results are ordered by argument, but the jobs finish by their delay.

### code
Write `async def fetch_all(fn, items, limit=3)`: `fn` is an async function taking one item. Run it for all items concurrently, but never more than `limit` at the same time, and return the results in input order.
```python test
import asyncio

async def check():
    running = peak = 0
    async def fn(x):
        nonlocal running, peak
        running += 1
        peak = max(peak, running)
        await asyncio.sleep(0.02)
        running -= 1
        return x + 1
    out = await fetch_all(fn, list(range(9)), limit=3)
    assert out == [1, 2, 3, 4, 5, 6, 7, 8, 9], out
    assert peak == 3, peak
    assert await fetch_all(fn, []) == []

asyncio.run(check())
```
```python model
import asyncio

async def fetch_all(fn, items, limit=3):
    sem = asyncio.Semaphore(limit)

    async def one(item):
        async with sem:
            return await fn(item)

    return await asyncio.gather(*(one(i) for i in items))
```
> A semaphore is the standard way to respect an API's concurrency limit. `gather` still returns the results in order.
