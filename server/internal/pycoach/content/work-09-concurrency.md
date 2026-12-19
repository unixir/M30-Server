---
id: concurrency
track: work
title: Threads, processes and the GIL
area: concurrency
minutes: 8
---
The reference interpreter (CPython) has a **Global Interpreter Lock**: only one thread executes Python bytecode at a time. That decides which tool to use.

| Work | Example | Use |
|---|---|---|
| Waiting on I/O | HTTP calls, database, files | threads, or `asyncio` |
| CPU-heavy Python | parsing, number crunching | `multiprocessing` / `ProcessPoolExecutor` |
| Heavy work in C/Rust libraries | numpy, pandas, many parsers | often already releases the GIL |

(Free-threaded builds exist from Python 3.13 as an experiment; plan for the GIL.)

## Threads for I/O

```python
from concurrent.futures import ThreadPoolExecutor
import time

def fetch(n):
    time.sleep(0.05)            # stands in for a network call
    return n * n

start = time.perf_counter()
with ThreadPoolExecutor(max_workers=10) as pool:  # a pool of 10 threads
    results = list(pool.map(fetch, range(10)))  # map runs fetch on every item, results in order
print(results, time.perf_counter() - start < 0.4)
```
```output
[0, 1, 4, 9, 16, 25, 36, 49, 64, 81] True
```

`pool.map` returns results in input order. Ten 50 ms waits finish in roughly 50 ms together instead of 500 ms. `pool.submit(fn, arg)` returns a `Future` (`.result()` waits, re-raising any exception from the worker); `as_completed(futures)` yields them as they finish.

## Sharing data between threads

Threads share memory, so unsynchronised updates can race. Use a `Lock`, or better, pass work through a `queue.Queue` and avoid sharing.

```python
import threading

total = 0
lock = threading.Lock()  # only one thread can hold the lock at a time

def add(n):
    global total  # global: assign to the module-level total
    for _ in range(1000):  # _ is a loop variable we don't use
        with lock:  # with lock: acquires and releases, like lock (...) in C#
            total += 1

threads = [threading.Thread(target=add, args=(i,)) for i in range(4)]  # args=(i,) is a one-item tuple (the comma matters)
for t in threads: t.start()  # start() begins running the thread
for t in threads: t.join()  # join() waits for it to finish
print(total)
```
```output
4000
```

`total += 1` is read, add, write: three steps that threads can interleave. The lock makes it atomic. Mark long-lived background threads `daemon=True` so they don't block exit.

## Processes for CPU work

```python norun
from concurrent.futures import ProcessPoolExecutor

def crunch(n):
    return sum(i * i for i in range(n))

if __name__ == "__main__":                 # required: child processes re-import this file
    with ProcessPoolExecutor() as pool:
        print(list(pool.map(crunch, [10**6] * 4)))  # 10**6 is 10 to the power 6; [x] * 4 is a list of four x
```

Each process has its own interpreter and memory, so arguments and results are **pickled** and sent across. That costs time: use processes when each task is big. Always guard the entry point with `if __name__ == "__main__":`.

> **C#:** threads are cheap there and truly parallel. In Python, reach for `asyncio` (next topic) for many concurrent I/O waits, threads for blocking libraries, processes for CPU work.

## Quiz

### mcq
Why won't threads speed up a pure-Python CPU loop?
- [ ] threads are disabled by default
- [x] the GIL allows only one thread to run bytecode at a time
- [ ] Python has one core
- [ ] threads can't share variables
> Use processes (or native libraries) for CPU-bound work.

### mcq
Which is the best fit for 200 slow HTTP calls with a blocking library?
- [ ] a `for` loop
- [x] `ThreadPoolExecutor`
- [ ] `ProcessPoolExecutor`
- [ ] a recursive function
> Threads overlap the waiting; the GIL is released during I/O.

### mcq
Why guard a multiprocessing script with `if __name__ == "__main__":`?
- [ ] it is style only
- [x] child processes import the file again, and without the guard they'd start more processes
- [ ] it makes the pool faster
- [ ] it disables the GIL
> Spawned workers re-import the main module.

### output
What does this print?
```python
from concurrent.futures import ThreadPoolExecutor
with ThreadPoolExecutor(3) as pool:
    print(list(pool.map(lambda x: x + 1, [3, 1, 2])))
```
= [4, 2, 3]
> `map` keeps the input order whichever worker finishes first.

### output
What does this print?
```python
from concurrent.futures import ThreadPoolExecutor
def boom():
    raise ValueError("bad")
with ThreadPoolExecutor(1) as pool:
    f = pool.submit(boom)
    try:
        f.result()
    except ValueError as e:
        print("caught", e)
```
= caught bad
> Exceptions in a worker travel with the future and are raised again at `.result()`.

### code
Write `fetch_all(fn, items, workers=4)` that calls `fn(item)` for every item using a thread pool and returns the results in the same order as `items`.
```python test
import time, threading
seen = set()
def slow(x):
    seen.add(threading.current_thread().name)
    time.sleep(0.05)
    return x * 2
t0 = time.perf_counter()
assert fetch_all(slow, [1, 2, 3, 4, 5, 6, 7, 8], workers=8) == [2, 4, 6, 8, 10, 12, 14, 16]
assert time.perf_counter() - t0 < 0.3
assert fetch_all(slow, []) == []
assert len(seen) > 1
```
```python model
from concurrent.futures import ThreadPoolExecutor

def fetch_all(fn, items, workers=4):
    with ThreadPoolExecutor(max_workers=workers) as pool:
        return list(pool.map(fn, items))
```
> The `with` block waits for all the work to finish, and `list(...)` forces the lazy `map` while the pool is still open.
