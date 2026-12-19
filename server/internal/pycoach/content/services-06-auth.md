---
id: auth
track: services
title: API keys, OAuth and JWTs
area: apis
minutes: 8
---
Every API wants to know who is calling. The common schemes, from simplest:

- **API key**: a secret string in a header (`X-API-Key: ...` or `Authorization: Bearer ...`).
- **Basic auth**: `Authorization: Basic base64(user:password)`. Base64 is an encoding, not encryption: only use it over HTTPS.
- **OAuth 2.0**: you get a short-lived **access token** from an authorization server and send it as `Authorization: Bearer <token>`.
- The token is often a **JWT**: three base64url parts, `header.payload.signature`.

## Base64 and JWT structure

```python
import base64, json

def b64url(data: bytes) -> str:
    return base64.urlsafe_b64encode(data).rstrip(b"=").decode()  # urlsafe uses - and _; rstrip drops the = padding

def b64url_decode(s: str) -> bytes:
    return base64.urlsafe_b64decode(s + "=" * (-len(s) % 4))     # put the padding back

print("Basic " + base64.b64encode(b"ann:s3cret").decode())  # Basic auth is only base64 of user:password, not encryption

header = b64url(json.dumps({"alg": "HS256", "typ": "JWT"}).encode())
payload = b64url(json.dumps({"sub": "user_42", "scope": "orders:read", "exp": 1767225600}).encode())
token = f"{header}.{payload}.signature-goes-here"

h, p, _ = token.split(".")  # three parts; _ means "ignored"
print(json.loads(b64url_decode(h)))
print(json.loads(b64url_decode(p))["scope"])
```
```output
Basic YW5uOnMzY3JldA==
{'alg': 'HS256', 'typ': 'JWT'}
orders:read
```

Anyone can read a JWT's payload. The **signature** only proves it wasn't changed and was issued by someone holding the key. Never put secrets in it.

## Signing and verifying (HS256)

```python
import base64, hashlib, hmac, json

def b64url(b):
    return base64.urlsafe_b64encode(b).rstrip(b"=").decode()

def sign_jwt(claims, key):
    head = b64url(json.dumps({"alg": "HS256", "typ": "JWT"}, separators=(",", ":")).encode())  # separators=(",", ":") = compact JSON, no spaces
    body = b64url(json.dumps(claims, separators=(",", ":")).encode())
    sig = hmac.new(key, f"{head}.{body}".encode(), hashlib.sha256).digest()  # .digest() = raw bytes
    return f"{head}.{body}.{b64url(sig)}"

def verify_jwt(token, key, now):
    head, body, sig = token.split(".")
    expected = b64url(hmac.new(key, f"{head}.{body}".encode(), hashlib.sha256).digest())
    if not hmac.compare_digest(expected, sig):  # compare_digest: constant-time comparison
        raise ValueError("bad signature")
    claims = json.loads(base64.urlsafe_b64decode(body + "=" * (-len(body) % 4)))
    if claims["exp"] <= now:
        raise ValueError("expired")
    return claims

t = sign_jwt({"sub": "u1", "exp": 2000}, b"k")
print(verify_jwt(t, b"k", now=1000))
for key, now in [(b"wrong", 1000), (b"k", 3000)]:
    try:
        verify_jwt(t, key, now)
    except ValueError as e:
        print(e)
```
```output
{'sub': 'u1', 'exp': 2000}
bad signature
expired
```

This is for understanding only. In real code use **PyJWT**: `jwt.decode(token, key, algorithms=["HS256"], audience="my-api")`. Always pin the algorithms you accept (never trust the token's own `alg`), and check `exp` and `aud`. Third-party tokens are usually RS256: verified with the issuer's public keys from its JWKS URL.

## OAuth 2.0 client credentials

For server-to-server calls (a job calling an API as itself) you exchange a client id and secret for a token:

```python norun
import os
import httpx

r = httpx.post("https://auth.example.com/oauth/token", timeout=10, data={
    "grant_type": "client_credentials",
    "client_id": os.environ["CLIENT_ID"],
    "client_secret": os.environ["CLIENT_SECRET"],
    "scope": "orders:read",
})
r.raise_for_status()
tok = r.json()           # {"access_token": "...", "token_type": "Bearer", "expires_in": 3600}
headers = {"Authorization": f"Bearer {tok['access_token']}"}
```

- **Cache the token** until shortly before `expires_in` runs out; fetching one per request is slow and can get you rate limited.
- When a user signs in and your app acts for them, the flow is **authorization code with PKCE**, plus a **refresh token** to get new access tokens.
- Secrets live in environment variables or a secret manager: never in the code, the repo or the logs.

## Quiz

### mcq
Is the payload of a JWT secret?
- [ ] yes, it is encrypted with the key
- [x] no, it is only base64url-encoded; the signature proves integrity, not secrecy
- [ ] only the `sub` claim is encrypted
- [ ] yes, if it uses HS256
> Decode any JWT and you can read its claims.

### mcq
A nightly job must call a partner API as itself, with no user involved. Which OAuth flow fits?
- [ ] authorization code with PKCE
- [x] client credentials
- [ ] implicit
- [ ] device code
> Client credentials exchanges the app's own id and secret for a token.

### mcq
When verifying a JWT you should:
- [ ] accept whatever algorithm the token's header names
- [x] pin the accepted algorithms and check `exp` (and `aud`)
- [ ] only decode it; verification is the issuer's job
- [ ] check that it has three parts
> Trusting the header's `alg` enabled famous attacks like `alg: none`.

### output
What does this print?
```python
import base64
print(base64.b64decode("YW5uOnMzY3JldA==").decode().split(":"))
```
= ['ann', 's3cret']
> Basic auth is just `user:password` in base64.

### output
What does this print?
```python
for s in ["abc", "ab", "a"]:
    print(len(s), -len(s) % 4)
```
= 3 1
= 2 2
= 1 3
> base64url drops the `=` padding; `-len(s) % 4` is how many to add back before decoding.

### code
Write a class `TokenCache(fetch, clock, margin=60)`. `fetch()` returns `(token, ttl_seconds)` and `clock()` returns the current time in seconds. `get()` returns the cached token, calling `fetch` only the first time and whenever the token is within `margin` seconds of expiring (or past it).
```python test
now = [0]
calls = []
def fetch():
    calls.append(now[0])
    return f"tok{len(calls)}", 3600

c = TokenCache(fetch, clock=lambda: now[0], margin=60)
assert c.get() == "tok1"
now[0] = 3000
assert c.get() == "tok1"
now[0] = 3540
assert c.get() == "tok2"          # 60 s before expiry: refresh
assert len(calls) == 2, calls
now[0] = 3600
assert c.get() == "tok2"
assert len(calls) == 2, calls
```
```python model
class TokenCache:
    def __init__(self, fetch, clock, margin=60):
        self.fetch, self.clock, self.margin = fetch, clock, margin
        self.token, self.expires = None, 0

    def get(self):
        if self.token is None or self.clock() >= self.expires - self.margin:
            self.token, ttl = self.fetch()
            self.expires = self.clock() + ttl
        return self.token
```
> Refreshing a little early avoids sending a token that expires mid-request. Injecting the clock makes it testable.
