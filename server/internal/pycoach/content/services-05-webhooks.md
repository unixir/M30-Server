---
id: webhooks
track: services
title: Webhooks: signatures and idempotency
area: apis
minutes: 7
---
A webhook is the other direction: a provider (Stripe, GitHub, a CRM) sends **your** endpoint an HTTP POST when something happens. Three rules make a receiver safe: **verify the signature**, **reject old timestamps**, and **process each event once**.

## Verify the signature

The provider signs the raw body with a secret you share. HMAC-SHA256 over `"<timestamp>.<body>"` is the common scheme:

```python
import hashlib, hmac, json

SECRET = b"whsec_test_123"          # in real code: from the environment

def sign(body: bytes, ts: int) -> str:
    return hmac.new(SECRET, f"{ts}.".encode() + body, hashlib.sha256).hexdigest()  # HMAC-SHA256 of "timestamp.body" with the shared secret

def verify(body: bytes, ts: int, signature: str, now: int, tolerance=300) -> bool:
    if abs(now - ts) > tolerance:
        return False                                    # too old: probably a replay
    return hmac.compare_digest(sign(body, ts), signature)  # compare_digest compares in constant time (no timing leak)

body = json.dumps({"id": "evt_1", "type": "order.paid"}).encode()
ts = 1_700_000_000
sig = sign(body, ts)
print(len(sig), verify(body, ts, sig, now=ts + 10))
print(verify(body.replace(b"paid", b"refunded"), ts, sig, now=ts + 10))  # body changed, so the signature no longer matches
print(verify(body, ts, sig, now=ts + 3600))
```
```output
64 True
False
False
```

- Verify the **raw request bytes**, before parsing. Parsing and re-serialising JSON can change spacing or key order, and the signature no longer matches.
- Compare with `hmac.compare_digest`, which takes the same time whether the first or the last character differs. `==` stops early, and that timing can leak the signature.
- The timestamp is inside the signed text, so an attacker can't replay an old request with a fresh timestamp.

## Process each event once

Providers deliver **at least once**: on a timeout or a non-2xx answer they retry, sometimes hours later, and events can arrive out of order. Deduplicate by event id:

```python
seen = set()  # a set: fast "seen before?" lookup

def handle(event):
    if event["id"] in seen:
        return "duplicate, ignored"
    seen.add(event["id"])
    return f"processed {event['type']}"

for e in [{"id": "evt_1", "type": "order.paid"},
          {"id": "evt_1", "type": "order.paid"},
          {"id": "evt_2", "type": "order.shipped"}]:
    print(handle(e))
```
```output
processed order.paid
duplicate, ignored
processed order.shipped
```

In production the "seen" set is a database table with the event id as primary key (`INSERT ... ON CONFLICT DO NOTHING`), written in the same transaction as the work.

## A receiver in FastAPI

```python norun
@app.post("/webhooks/payments")
async def payments(request: Request, background: BackgroundTasks):
    raw = await request.body()                                  # the raw bytes, not request.json()
    if not verify_header(raw, request.headers.get("Signature", "")):
        raise HTTPException(status_code=400, detail="bad signature")
    event = json.loads(raw)
    background.add_task(process_event, event)                   # or put it on a queue
    return {"ok": True}                                         # answer 2xx within a few seconds
```

- **Answer fast, work later**: providers time out after a few seconds and retry, which multiplies duplicates. Queue the work.
- Out-of-order events: compare the object's `updated` timestamp with what you stored, or fetch the current object from the API instead of trusting the event payload.
- Sending webhooks yourself: sign them the same way, retry with backoff, and include an event id.

## Quiz

### mcq
Why compare signatures with `hmac.compare_digest` instead of `==`?
- [ ] `==` doesn't work on strings
- [x] it takes constant time, so response timing doesn't reveal how much of the signature matched
- [ ] it is faster
- [ ] it also checks the timestamp
> Timing attacks can recover a secret one character at a time from an early-exit comparison.

### mcq
Why compute the signature over the raw body bytes?
- [ ] JSON can't be hashed
- [x] parsing and re-serialising can change the bytes, so the signature would no longer match
- [ ] raw bytes are faster to parse
- [ ] the provider requires it for logging
> The signature covers exact bytes. Read them before anything touches the body.

### mcq
A provider says it delivers webhooks "at least once". What must your handler do?
- [ ] nothing special
- [x] deduplicate by event id, because the same event can arrive more than once
- [ ] return 500 for duplicates
- [ ] process events strictly in the order received
> Duplicates are normal; make processing idempotent.

### mcq
Your handler needs 40 seconds of work per event. What should it do?
- [ ] do the work, then return 200
- [x] verify, store or queue the event, return 2xx right away, and do the work in the background
- [ ] return 202 and drop the event
- [ ] ask the provider to raise its timeout
> Slow answers cause timeouts, and timeouts cause retries.

### output
What does this print?
```python
events = [("e1", 3), ("e2", 1), ("e1", 3), ("e3", 2)]
seen, total = set(), 0
for eid, amount in events:
    if eid in seen:
        continue
    seen.add(eid)
    total += amount
print(total, len(seen))
```
= 6 3
> The repeated `e1` is skipped.

### code
Write `verify_signature(secret, body, header)`. `header` looks like `t=1700000000,v1=<hex>`, where the hex is HMAC-SHA256 with `secret` over `f"{t}.".encode() + body`. Return `True` only for a valid signature; return `False` (never raise) for a wrong signature or a malformed header.
```python test
import hashlib, hmac

def mk(secret, body, t):
    return f"t={t},v1=" + hmac.new(secret, f"{t}.".encode() + body, hashlib.sha256).hexdigest()

s, b = b"sek", b'{"id":1}'
h = mk(s, b, 100)
assert verify_signature(s, b, h) is True
assert verify_signature(s, b + b" ", h) is False
assert verify_signature(b"other", b, h) is False
assert verify_signature(s, b, h.replace("t=100", "t=101")) is False
assert verify_signature(s, b, "garbage") is False
assert verify_signature(s, b, "t=100") is False
```
```python model
import hashlib
import hmac

def verify_signature(secret, body, header):
    parts = dict(p.split("=", 1) for p in header.split(",") if "=" in p)
    t, sig = parts.get("t"), parts.get("v1")
    if not t or not sig:
        return False
    expected = hmac.new(secret, f"{t}.".encode() + body, hashlib.sha256).hexdigest()
    return hmac.compare_digest(expected, sig)
```
> Parse defensively: headers come from the internet too.
