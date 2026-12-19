---
id: http
track: services
title: HTTP from Python: urllib and httpx
area: apis
minutes: 8
---
Almost every integration is HTTP: a **method**, a **URL**, **headers** and maybe a **body** go out; a **status code**, headers and a body come back. The standard library covers the parts (`urllib.parse`, `urllib.request`, `http`); real services use **httpx** (or the older `requests`) to send them.

## Building URLs

```python
from urllib.parse import urlencode, urlsplit, parse_qs, urljoin, quote

base = "https://api.example.com/v1/"
url = urljoin(base, "orders") + "?" + urlencode({"status": "open", "q": "red & blue", "page": 2})  # urljoin handles the slashes; urlencode escapes spaces and &
print(url)
parts = urlsplit(url)  # urlsplit breaks a URL into parts
print(parts.netloc, parts.path)
print(parse_qs(parts.query))  # parse_qs: query string -> dict of lists
print(quote("a b/c"), quote("a b/c", safe=""))  # quote escapes; safe="" escapes "/" too
print(urljoin("https://api.example.com/v1", "orders"))    # no trailing slash: v1 is replaced
```
```output
https://api.example.com/v1/orders?status=open&q=red+%26+blue&page=2
api.example.com /v1/orders
{'status': ['open'], 'q': ['red & blue'], 'page': ['2']}
a%20b/c a%20b%2Fc
https://api.example.com/orders
```

Never glue query strings together by hand: `urlencode` escapes `&`, spaces and non-ASCII for you. The `urljoin` trailing-slash rule catches everyone once.

## Requests and status codes

```python
import json
from http import HTTPStatus
from urllib.request import Request

body = json.dumps({"sku": "A1", "qty": 2}).encode()  # .encode() turns str into bytes
req = Request("https://api.example.com/v1/orders", data=body, method="POST",  # Request only builds the request, nothing is sent
              headers={"Content-Type": "application/json", "Authorization": "Bearer TOKEN"})
print(req.get_method(), req.full_url)
print(req.get_header("Content-type"), len(req.data))  # header names are case-insensitive

for code in (200, 201, 204, 400, 401, 404, 409, 429, 500, 503):
    print(code, HTTPStatus(code).phrase)  # HTTPStatus(code).phrase = the standard name
```
```output
POST https://api.example.com/v1/orders
application/json 23
200 OK
201 Created
204 No Content
400 Bad Request
401 Unauthorized
404 Not Found
409 Conflict
429 Too Many Requests
500 Internal Server Error
503 Service Unavailable
```

- **2xx**: it worked. **4xx**: your request is wrong (don't retry, except 408 and 429). **5xx**: the server failed (retry carefully, see the next topic).
- The body is bytes; JSON APIs want `Content-Type: application/json` and a UTF-8 encoded body.
- `urllib.request.urlopen(req, timeout=10)` would send this. It works, but its error handling and API are clumsy, so nobody uses it for real services.

## httpx: what you'll actually use

```python norun
import httpx

with httpx.Client(base_url="https://api.example.com/v1", timeout=10.0,
                  headers={"Authorization": f"Bearer {token}"}) as client:
    r = client.get("/orders", params={"status": "open"})   # params are encoded for you
    r.raise_for_status()                                   # 4xx/5xx -> httpx.HTTPStatusError
    orders = r.json()

    r = client.post("/orders", json={"sku": "A1", "qty": 2})  # json= sets the body and the header
    print(r.status_code, r.headers["content-type"])
```

- Reuse **one `Client`** per service: it pools connections and holds the shared base URL, headers and timeout (like a long-lived `HttpClient` in .NET).
- **Always have a timeout.** httpx defaults to 5 seconds; `requests` has **none**, so a stuck server hangs your worker forever.
- `raise_for_status()` turns error statuses into exceptions; otherwise a 500 looks like a normal response.
- `httpx.AsyncClient` is the same API with `await`, for asyncio code and FastAPI handlers.

## Quiz

### mcq
Why create one `httpx.Client` and reuse it, instead of calling `httpx.get` for every request?
- [ ] `httpx.get` doesn't support headers
- [x] the client pools connections and holds shared settings like base URL, headers and timeout
- [ ] each `httpx.get` call starts a new thread
- [ ] it is required for JSON
> Reusing connections avoids a new TCP and TLS handshake per request, and keeps config in one place.

### mcq
Which responses are generally worth retrying?
- [ ] 400 and 404
- [ ] 401 and 403
- [x] 429 and 503
- [ ] 201 and 204
> 429 (rate limited) and 5xx like 503 are transient; 4xx errors mean the request itself must change.

### mcq
What happens with `requests.get(url)` (no `timeout=`) when the server accepts the connection but never answers?
- [ ] it gives up after 5 seconds
- [ ] it raises immediately
- [x] it can wait forever
- [ ] it retries three times
> `requests` has no default timeout. Always pass one.

### output
What does this print?
```python
from urllib.parse import urljoin
print(urljoin("https://x.io/api", "users"))
print(urljoin("https://x.io/api/", "users"))
```
= https://x.io/users
= https://x.io/api/users
> Without the trailing slash, `api` is treated as a file and replaced.

### output
What does this print?
```python
from urllib.parse import urlencode
print(urlencode({"q": "a b", "n": 1, "tag": "x&y"}))
```
= q=a+b&n=1&tag=x%26y
> Spaces become `+` and `&` is escaped so it can't split the query.

### code
Write `build_url(base, path, params)`: join `base` and `path` with exactly one `/` between them (either may or may not have a slash there), then add a query string from the `params` dict, skipping keys whose value is `None`. Leave off the `?` when there are no parameters.
```python test
assert build_url("https://a.io/v1", "/users", {"page": 2, "q": None}) == "https://a.io/v1/users?page=2"
assert build_url("https://a.io/v1/", "users", {}) == "https://a.io/v1/users"
assert build_url("https://a.io", "x", {"q": "a b"}) == "https://a.io/x?q=a+b"
assert build_url("https://a.io/", "/x", {"q": None}) == "https://a.io/x"
```
```python model
from urllib.parse import urlencode

def build_url(base, path, params):
    url = base.rstrip("/") + "/" + path.lstrip("/")
    query = urlencode({k: v for k, v in params.items() if v is not None})
    return url + "?" + query if query else url
```
> `rstrip`/`lstrip` make the slash rule explicit, and `urlencode` does all the escaping.
