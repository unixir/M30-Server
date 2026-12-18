---
id: environments
track: work
title: Environments, pip and uv
area: tooling
minutes: 7
---
Every project gets its own **virtual environment**: a folder holding a private copy of the interpreter's packages, so projects don't fight over versions. It replaces NuGet's per-project `obj/` restore plus the .NET SDK selection.

```bash
python3 -m venv .venv            # create it, once per project
source .venv/bin/activate        # Windows: .venv\Scripts\activate
python -m pip install httpx pytest
python -m pip freeze > requirements.txt
python -m pip install -r requirements.txt
```

Always call `python -m pip` so the package goes to the interpreter you are actually using. Commit `requirements.txt` or a lock file, never `.venv/` itself.

## uv: the fast modern tool

`uv` (from Astral) replaces `pip`, `venv`, `pip-tools` and a Python version manager in one binary, and is 10 to 100 times faster. Most new projects use it.

```bash
uv init myapp && cd myapp          # pyproject.toml + a starter file
uv add httpx pydantic              # adds to pyproject.toml, creates .venv and uv.lock
uv add --dev pytest ruff
uv run python main.py              # runs inside the project's environment
uv run pytest
uv python install 3.13             # downloads an interpreter
```

## pyproject.toml

One file describes the project: its name, Python version, dependencies and tool settings. It is the `.csproj` of Python.

```toml
[project]
name = "myapp"
version = "0.1.0"
requires-python = ">=3.11"
dependencies = ["httpx>=0.27", "pydantic>=2"]

[dependency-groups]
dev = ["pytest", "ruff"]

[tool.ruff]
line-length = 100
```

- Version specifiers: `==1.2.3` exact, `>=1.2,<2` range, `~=1.2` compatible release.
- A **lock file** (`uv.lock`, `poetry.lock`) pins exact versions of everything, including transitive dependencies, for repeatable installs.
- `ruff` lints and formats (replacing flake8, black, isort); `mypy` or `pyright` check types.
- Never `sudo pip install` into the system Python; on Debian it is "externally managed" for exactly that reason.

## Quiz

### mcq
Why create a virtual environment per project?
- [ ] it makes Python faster
- [x] each project gets its own package versions, so projects don't conflict
- [ ] it is required to run any script
- [ ] it compiles the code
> Isolation is the whole point. A global install shares one version of each package with every project.

### mcq
Why write `python -m pip install x` instead of `pip install x`?
- [ ] it's faster
- [x] it guarantees the package goes to the same interpreter that `python` runs
- [ ] `pip` does not exist
- [ ] it skips the cache
> A stray `pip` on the PATH can belong to a different Python.

### mcq
What is a lock file for?
- [ ] preventing edits to `pyproject.toml`
- [ ] encrypting dependencies
- [x] pinning the exact versions of every dependency for repeatable installs
- [ ] disabling updates forever
> `pyproject.toml` says what you accept; the lock file records what was actually resolved.

### mcq
Which tool both manages Python versions and installs packages, and is much faster than pip?
- [ ] `pipx`
- [x] `uv`
- [ ] `setuptools`
- [ ] `conda-lite`
> `uv` combines venv, pip and a version manager.

### mcq
What goes into version control?
- [ ] `.venv/` and `pyproject.toml`
- [x] `pyproject.toml` and the lock file or `requirements.txt`, but not `.venv/`
- [ ] only `.venv/`
- [ ] nothing but the source files
> The environment is rebuilt from the dependency files; it's large and machine-specific.
