---
id: webapps
track: services
title: Web APIs with FastAPI
area: apis
minutes: 9
---
**FastAPI** is the usual choice for new Python APIs: you write plain functions with type hints, and it routes requests, validates input with pydantic, serialises output and writes OpenAPI docs. It is close to ASP.NET Core minimal APIs.

```python norun
from fastapi import Depends, FastAPI, HTTPException, status
from pydantic import BaseModel

app = FastAPI()

class OrderIn(BaseModel):
    sku: str
    qty: int = 1

class Order(OrderIn):
    id: int

DB: dict[int, Order] = {}  # a type hint on a variable: dict from int to Order

def get_db():                                   # a dependency; could open and close a session
    return DB

@app.get("/orders/{order_id}")  # registers this function for GET /orders/{order_id}
def get_order(order_id: int, db=Depends(get_db)) -> Order:        # path parameter, converted to int
    if order_id not in db:
        raise HTTPException(status_code=404, detail="no such order")
    return db[order_id]

@app.get("/orders")
def list_orders(limit: int = 10, db=Depends(get_db)) -> list[Order]:  # ?limit=5 from the query string
    return list(db.values())[:limit]

@app.post("/orders", status_code=status.HTTP_201_CREATED)  # registers POST, answering 201 Created
async def create_order(body: OrderIn, db=Depends(get_db)) -> Order:   # body parsed and validated from JSON
    order = Order(id=len(db) + 1, **body.model_dump())  # **body.model_dump() spreads the fields as named arguments
    db[order.id] = order
    return order
```

```bash
uv add fastapi uvicorn
uv run uvicorn main:app --reload       # http://127.0.0.1:8000/docs has interactive docs
```

- Where a parameter comes from is decided by its type: names in the path are **path** params, simple types are **query** params, pydantic models are the JSON **body**.
- Invalid input gets an automatic **422** with every validation error; the return type annotation filters and validates the response.
- `Depends(...)` is dependency injection: database sessions, the current user, settings. Tests can swap them with `app.dependency_overrides`.
- `async def` handlers run on the event loop (await async libraries only); plain `def` handlers run in a thread pool, so blocking code is fine there.
- FastAPI is **ASGI** (async, websockets, run by uvicorn). Flask and classic Django are **WSGI**: one request per worker thread.

## What a framework does underneath

A WSGI app is just a function: it gets the request as a dict, calls `start_response` with the status and headers, and returns the body. You can call it directly, which is how test clients work:

```python
import json
from wsgiref.util import setup_testing_defaults

ORDERS = {1: {"id": 1, "sku": "A1"}}

def app(environ, start_response):  # a WSGI app: any function taking (environ, start_response) and returning body chunks
    method, path = environ["REQUEST_METHOD"], environ["PATH_INFO"]
    if method == "GET" and path.startswith("/orders/"):
        oid = path.rsplit("/", 1)[1]
        order = ORDERS.get(int(oid)) if oid.isdigit() else None  # inline if: int(...) only when it is all digits
        status, body = ("200 OK", order) if order else ("404 Not Found", {"detail": "no such order"})
    else:
        status, body = "405 Method Not Allowed", {"detail": "nope"}
    data = json.dumps(body).encode()
    start_response(status, [("Content-Type", "application/json"), ("Content-Length", str(len(data)))])
    return [data]

def call(method, path):
    env = {"REQUEST_METHOD": method, "PATH_INFO": path}
    setup_testing_defaults(env)
    seen = {}
    body = b"".join(app(env, lambda status, headers: seen.update(status=status)))  # the lambda stands in for start_response
    return seen["status"], json.loads(body)

print(call("GET", "/orders/1"))
print(call("GET", "/orders/9"))
print(call("DELETE", "/orders/1"))
```
```output
('200 OK', {'id': 1, 'sku': 'A1'})
('404 Not Found', {'detail': 'no such order'})
('405 Method Not Allowed', {'detail': 'nope'})
```

FastAPI's test client does the same over ASGI, with no server running:

```python norun
from fastapi.testclient import TestClient

client = TestClient(app)

def test_create_then_get():
    r = client.post("/orders", json={"sku": "A1", "qty": 2})
    assert r.status_code == 201
    assert client.get(f"/orders/{r.json()['id']}").json()["qty"] == 2
    assert client.post("/orders", json={"qty": "lots"}).status_code == 422
```

## Quiz

### mcq
What status does FastAPI return when a JSON body fails pydantic validation?
- [ ] 400
- [ ] 500
- [x] 422
- [ ] 404
> 422 Unprocessable Content, with the list of errors in the body.

### mcq
In `@app.get("/orders")` with `def list_orders(limit: int = 10)`, where does `limit` come from?
- [ ] the path
- [x] the query string, e.g. `/orders?limit=5`
- [ ] the JSON body
- [ ] a header
> Simple types not named in the path are query parameters.

### mcq
What is `Depends(get_db)` for?
- [ ] it marks the route as deprecated
- [x] dependency injection: FastAPI calls `get_db` and passes the result in
- [ ] it makes the handler async
- [ ] it caches the response
> Tests can replace dependencies with `app.dependency_overrides`.

### mcq
A handler must call a blocking library (no async version). How should it be declared?
- [ ] `async def`, calling the library directly
- [x] plain `def`, so FastAPI runs it in a thread pool
- [ ] it can't be used with FastAPI
- [ ] `async def` with `time.sleep` around the call
> Blocking inside `async def` freezes the event loop for every request.

### output
What does this print?
```python
def app(environ, start_response):
    start_response("201 Created", [("Content-Type", "text/plain")])
    return [b"hello ", environ["PATH_INFO"].encode()]

got = {}
body = b"".join(app({"PATH_INFO": "/x"}, lambda s, h: got.setdefault("s", s)))
print(got["s"], body.decode())
```
= 201 Created hello /x
> A WSGI app returns an iterable of byte strings; the server joins and sends them.

### code
Write a WSGI app `app(environ, start_response)`: `GET /ping` answers `200 OK` with the body `pong`; anything else answers `404 Not Found` with the body `not found`. Both use a `Content-Type` header starting with `text/plain`.
```python test
def call(method, path):
    seen = {}
    def sr(status, headers):
        seen["status"], seen["headers"] = status, dict(headers)
    body = b"".join(app({"REQUEST_METHOD": method, "PATH_INFO": path}, sr))
    return seen["status"], body.decode(), seen["headers"]

s, b, h = call("GET", "/ping")
assert s.startswith("200") and b == "pong", (s, b)
assert h.get("Content-Type", "").startswith("text/plain"), h
s, b, h = call("GET", "/nope")
assert s.startswith("404") and b == "not found", (s, b)
assert h.get("Content-Type", "").startswith("text/plain"), h
s, b, _ = call("POST", "/ping")
assert s.startswith("404"), s
```
```python model
def app(environ, start_response):
    if environ["REQUEST_METHOD"] == "GET" and environ["PATH_INFO"] == "/ping":
        status, body = "200 OK", b"pong"
    else:
        status, body = "404 Not Found", b"not found"
    start_response(status, [("Content-Type", "text/plain; charset=utf-8")])
    return [body]
```
> Every Python web framework, FastAPI included, is a nicer layer over a function like this.
