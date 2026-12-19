---
id: logging
track: work
title: Logging
area: tooling
minutes: 5
---
`print` is for scripts; services use the `logging` module so output has levels, timestamps and destinations you can change without editing code. It is the equivalent of `ILogger`.

```python
import logging
import sys

logging.basicConfig(
    stream=sys.stdout,
    level=logging.INFO,
    format="%(levelname)s %(name)s: %(message)s",  # layout of each log line
)
log = logging.getLogger("billing")       # one logger per module: getLogger(__name__)

log.debug("hidden: below INFO")
log.info("charging %s for %d cents", "ann", 1250)  # %s and %d are filled in lazily, no f-string needed
log.warning("retrying")
```
```output
INFO billing: charging ann for 1250 cents
WARNING billing: retrying
```

Inside an `except` block, `log.exception` records the message and the full traceback:

```python norun
try:
    charge(order)
except PaymentError:
    log.exception("charge failed")       # ERROR line, then the traceback
```

- Levels in order: `DEBUG`, `INFO`, `WARNING`, `ERROR`, `CRITICAL`. A logger drops anything below its level.
- Pass values as arguments (`log.info("x %s", x)`), not an f-string, so the formatting is skipped when the level is off. (In practice f-strings are common and fine for low-volume code.)
- Inside `except`, `log.exception(...)` records the traceback; so does `log.error(..., exc_info=True)`.
- Libraries create loggers but **never configure them**; the application calls `basicConfig` (or a dict config) once at startup.
- Loggers form a hierarchy by dotted name (`app.billing` inherits from `app`), which lets you turn one noisy library to `WARNING`.
- For production, send logs as JSON to stdout and let the platform collect them; add request or customer IDs through `extra=` or a `LoggerAdapter` so one customer's problem can be traced.

## Quiz

### mcq
Which call records the traceback of the exception being handled?
- [ ] `log.info(e)`
- [x] `log.exception("msg")` inside the `except` block
- [ ] `log.critical()` anywhere
- [ ] `print(e)`
> `exception()` logs at ERROR level with the stack trace attached.

### mcq
A logger set to `WARNING` receives `log.info("x")`. What happens?
- [ ] it prints
- [x] it is dropped
- [ ] it raises
- [ ] it is promoted to WARNING
> Levels filter: only messages at or above the threshold are emitted.

### mcq
Who should call `logging.basicConfig`?
- [ ] every library on import
- [x] the application, once, at startup
- [ ] every module
- [ ] nobody; it is automatic
> Libraries only create loggers so the application controls the output.

### output
What does this print?
```python
import logging, sys
logging.basicConfig(stream=sys.stdout, level=logging.WARNING, format="%(levelname)s:%(message)s", force=True)
log = logging.getLogger("x")
log.info("a")
log.warning("b %d", 5)
log.error("c")
```
= WARNING:b 5
= ERROR:c
> The INFO line is below the threshold.

### mcq
What is the benefit of `log.info("user %s", uid)` over an f-string?
- [ ] it is shorter
- [x] the message is only formatted if the level is enabled
- [ ] it escapes special characters
- [ ] it works without `basicConfig`
> Small, but it avoids wasted work in hot paths.
