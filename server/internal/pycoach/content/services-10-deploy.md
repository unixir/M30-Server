---
id: deploy
track: services
title: Config, Docker and deployment
area: tooling
minutes: 7
---
A service is deployed many times into different places, so everything that differs between them (URLs, secrets, ports, feature flags) comes from the **environment**, never from the code. Load it once at startup, typed and validated, and fail fast when something is missing.

## Settings from the environment

```python
import os
from dataclasses import dataclass

@dataclass(frozen=True)
class Settings:
    database_url: str
    port: int = 8000
    debug: bool = False
    allowed_hosts: tuple[str, ...] = ("localhost",)  # tuple[str, ...] = a tuple of any length

def load_settings(env=os.environ):  # env=os.environ: a default argument, replaced in tests
    missing = [k for k in ("DATABASE_URL",) if not env.get(k)]  # list comprehension: which required names are unset
    if missing:
        raise RuntimeError(f"missing settings: {', '.join(missing)}")
    return Settings(
        database_url=env["DATABASE_URL"],
        port=int(env.get("PORT", 8000)),
        debug=env.get("DEBUG", "").lower() in ("1", "true", "yes"),  # x in (...) is true for any of these values
        allowed_hosts=tuple(h.strip() for h in env.get("ALLOWED_HOSTS", "localhost").split(",")),  # tuple(generator): trim each name
    )

print(load_settings({"DATABASE_URL": "postgresql://db/app", "PORT": "9000", "DEBUG": "true", "ALLOWED_HOSTS": "a.io, b.io"}))
try:
    load_settings({})
except RuntimeError as e:
    print(e)
```
```output
Settings(database_url='postgresql://db/app', port=9000, debug=True, allowed_hosts=('a.io', 'b.io'))
missing settings: DATABASE_URL
```

Environment values are always **strings**: convert them, and remember that `bool("false")` is `True`. With pydantic, `pydantic-settings` does all of this from a model (`class Settings(BaseSettings): database_url: str; port: int = 8000`) and reads a `.env` file in development. Keep `.env` out of git.

## A Dockerfile for a Python service

```dockerfile
FROM python:3.12-slim
WORKDIR /app
COPY --from=ghcr.io/astral-sh/uv:latest /uv /usr/local/bin/uv
COPY pyproject.toml uv.lock ./
RUN uv sync --frozen --no-dev              # dependencies first: this layer stays cached
COPY . .
USER nobody
EXPOSE 8000
CMD [".venv/bin/uvicorn", "app.main:app", "--host", "0.0.0.0", "--port", "8000"]
```

- Copy the dependency files and install **before** copying the source: changing code then doesn't reinstall every package.
- A `.dockerignore` keeps `.venv/`, `.git/` and `.env` out of the image.
- Use a slim base image, run as a non-root user, and pass configuration with `-e` or the platform's settings, secrets through its secret store.
- One process per container. Scale by running more containers; for CPU-bound work, `uvicorn --workers 4` or gunicorn with uvicorn workers.

## Running it well

- **Health checks**: `/healthz` (the process is up) and `/readyz` (it can reach its database) let the platform restart or hold back traffic.
- **Logs go to stdout**, one line per event, ideally JSON with a request id, so the platform can collect and search them.
- **Graceful shutdown**: on SIGTERM, stop accepting requests and finish the ones in flight (uvicorn does this).
- **Migrations** run as a separate step before the new version takes traffic, not inside every container at startup.
- **CI**: on every push, run `ruff`, the type checker and `pytest`, then build and push the image; deploy by tag.

## Quiz

### mcq
Why copy `pyproject.toml` and the lock file and install dependencies before `COPY . .`?
- [ ] Docker requires that order
- [x] the dependency layer stays cached, so code changes don't reinstall everything
- [ ] it makes the image smaller
- [ ] it hides the source code
> Each instruction is a cached layer; anything after a changed layer is rebuilt.

### mcq
Where do production secrets such as the database password belong?
- [ ] in `settings.py`
- [ ] baked into the Docker image
- [x] in the environment, injected from the platform's secret store
- [ ] in a committed `.env` file
> Code and images get shared and copied; secrets must not travel with them.

### mcq
What does `os.environ.get("PORT")` return when PORT is set to 8080?
- [ ] the int `8080`
- [x] the string `"8080"`
- [ ] `None`
- [ ] a `Port` object
> Environment variables are always strings; convert them.

### output
What does this print?
```python
env = {"DEBUG": "false", "WORKERS": "4"}
print(bool(env["DEBUG"]), int(env.get("WORKERS", 1)) * 2, env.get("PORT", "8000"))
```
= True 8 8000
> Any non-empty string is truthy, even `"false"`: parse booleans explicitly.

### code
Write `parse_bool(value)` for environment flags: return `True` for `1`, `true`, `yes`, `on`; `False` for `0`, `false`, `no`, `off`, the empty string and `None`. Ignore case and surrounding spaces. Raise `ValueError` for anything else.
```python test
for v in ["1", "true", "TRUE", " yes ", "On"]:
    assert parse_bool(v) is True, v
for v in ["0", "false", "No", "off", "", None, "  "]:
    assert parse_bool(v) is False, v
for v in ["maybe", "2", "truthy"]:
    try:
        parse_bool(v)
    except ValueError:
        pass
    else:
        raise AssertionError(v)
```
```python model
def parse_bool(value):
    v = (value or "").strip().lower()
    if v in ("1", "true", "yes", "on"):
        return True
    if v in ("0", "false", "no", "off", ""):
        return False
    raise ValueError(f"not a boolean: {value!r}")
```
> Rejecting unknown values catches typos like `DEBUG=ture` at startup instead of silently turning a flag off.
