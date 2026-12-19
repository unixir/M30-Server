---
id: modules
track: core
title: Modules, packages and imports
area: tooling
minutes: 6
---
Every `.py` file is a **module**; a folder of modules is a **package**. `import` runs a module once, caches it in `sys.modules`, and gives you its namespace.

```python
import math
from collections import Counter
from os import path as p  # "as" renames on import, like a using alias
import json as j

print(math.sqrt(16), Counter("aab")["a"], p.basename("/a/b.txt"), j.dumps({"a": 1}))
```
```output
4.0 2 b.txt {"a": 1}
```

Prefer `import x` or `from x import name`. Avoid `from x import *`: it pollutes the namespace and hides where names come from.

## Layout of a small project

```text
myapp/
  pyproject.toml
  src/myapp/
    __init__.py        # makes it a package; may be empty
    config.py
    services/
      __init__.py
      billing.py
  tests/
    test_billing.py
```

Inside the package use absolute imports (`from myapp.services.billing import charge`) or explicit relative ones (`from .billing import charge`). Python finds modules on `sys.path`: the script's folder first, then the installed packages. A file named after a standard module (`json.py`, `random.py`) shadows it, a classic confusing failure.

## The `__main__` guard

Code at the top of a module runs on import. To make a file both importable and runnable, guard the entry point:

```python
def main():
    print("running as a script")

if __name__ == "__main__":  # true only when run directly, not when imported
    main()
```
```output
running as a script
```

When you run `python app.py`, `__name__` is `"__main__"`; when another file imports it, `__name__` is the module's name and `main()` does not run. Run a package's entry point with `python -m myapp`.

## Circular imports and where to import

Two modules that import each other at the top level fail with `ImportError` or half-loaded names. Fix by moving shared code into a third module, importing inside the function that needs it, or passing the dependency in. Import at the top of the file by default; import locally only to break a cycle or to delay a heavy library (like pandas) until it's needed.

> **C#:** a namespace is declared; here the file system *is* the namespace. There is no `internal` or `public`, only the `_name` convention and `__all__` for what `import *` exposes.

## Quiz

### mcq
What does `if __name__ == "__main__":` do?
- [ ] declares the entry point for the interpreter
- [x] runs the block only when the file is executed directly, not when imported
- [ ] marks the module as private
- [ ] imports the main module
> Importing the module sets `__name__` to its module name, so the block is skipped.

### mcq
You created `json.py` next to your script and `import json` now misbehaves. Why?
- [ ] json is deprecated
- [x] your file shadows the standard-library module because the script's folder is searched first
- [ ] you need `from json import *`
- [ ] the file needs an `__init__.py`
> Never name a file after a standard or installed module.

### mcq
How do you avoid a circular import between `a.py` and `b.py`?
- [ ] import inside `try/except`
- [ ] use `from x import *`
- [x] move the shared code to a third module, or import inside the function that needs it
- [ ] add `__init__.py`
> Cycles are a structure problem; the cure is to untangle the dependency.

### output
What does this print?
```python
import sys
import math
import math as m
print(m is math, "math" in sys.modules)
```
= True True
> Modules are cached: every import of `math` returns the same module object.

### output
What does this print?
```python
from os.path import splitext
print(splitext("report.final.csv"))
```
= ('report.final', '.csv')
> `splitext` splits only the last extension.

### mcq
Which import style is best for a name you'll use in many places?
- [ ] `from module import *`
- [x] `from module import name`, or `import module` and `module.name`
- [ ] `__import__("module")`
- [ ] `exec(open("module.py").read())`
> Explicit imports keep it clear where every name comes from.
