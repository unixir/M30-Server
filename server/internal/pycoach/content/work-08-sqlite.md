---
id: sqlite
track: work
title: Databases from Python
area: data
minutes: 8
---
Python talks to every database through the same shape (DB-API): connect, get a cursor, execute SQL with **parameters**, fetch rows, commit. `sqlite3` ships with Python and is perfect for learning and for small tools; PostgreSQL drivers (`psycopg`) work the same way.

```python
import sqlite3

conn = sqlite3.connect(":memory:")
conn.row_factory = sqlite3.Row                 # rows act like dicts
conn.execute("create table orders (id integer primary key, customer text, total real)")
conn.executemany("insert into orders (customer, total) values (?, ?)",  # ? placeholders: values travel separately, never pasted into the SQL
                 [("ann", 20.5), ("bo", 5.0), ("ann", 9.5)])
conn.commit()  # commit() saves the transaction

for row in conn.execute("select customer, sum(total) as spent from orders group by customer order by spent desc"):
    print(row["customer"], row["spent"])
print(conn.execute("select count(*) from orders where customer = ?", ("ann",)).fetchone()[0])  # [0] = first column of the first row
```
```output
ann 30.0
bo 5.0
2
```

## Always use parameters

```python
import sqlite3

conn = sqlite3.connect(":memory:")
conn.execute("create table users (name text)")
evil = "x'); drop table users; --"
conn.execute("insert into users values (?)", (evil,))     # stored as plain text
print(conn.execute("select name from users").fetchall())
```
```output
[("x'); drop table users; --",)]
```

Placeholders (`?` in sqlite, `%s` or `%(name)s` in psycopg) send values separately from the SQL text. **Never build SQL with f-strings or `+`**: that is SQL injection. The same rule as `SqlParameter` and Dapper's anonymous objects. Table and column names can't be parameters; validate them against an allow-list.

## Transactions and context managers

```python
import sqlite3

conn = sqlite3.connect(":memory:")
conn.execute("create table t (v integer unique)")
try:
    with conn:                                  # commits on success, rolls back on error
        conn.execute("insert into t values (1)")
        conn.execute("insert into t values (1)")   # violates unique
except sqlite3.IntegrityError as e:
    print("rolled back:", e)
print(conn.execute("select count(*) from t").fetchone())
```
```output
rolled back: UNIQUE constraint failed: t.v
(0,)
```

`with conn:` wraps a transaction (it does not close the connection). With `psycopg`: `with psycopg.connect(url) as conn:` commits or rolls back and closes, `conn.execute(sql, params)` returns a cursor, and `row_factory=dict_row` gives dict rows.

## Beyond raw SQL

- **SQLAlchemy** is the standard ORM and query builder (think EF Core), with the Core layer as a lighter option; **SQLModel** blends it with pydantic.
- For ETL and reports, `pandas.read_sql` loads a query straight into a DataFrame.
- Keep connections short-lived or pooled (`psycopg_pool`); one connection is not safe to share across threads in many drivers.
- Migrations: **Alembic** (SQLAlchemy) tracks schema changes like EF migrations.

## Quiz

### mcq
Why use `execute("... where id = ?", (x,))` instead of an f-string?
- [ ] it's shorter
- [x] values are sent separately from the SQL, so input can't change the query
- [ ] f-strings can't hold numbers
- [ ] it enables caching
> This is the single most important database rule.

### mcq
What does `with conn:` do in `sqlite3`?
- [ ] closes the connection
- [x] commits on success and rolls back on an exception
- [ ] opens a new connection
- [ ] locks the database
> It manages the transaction, not the connection's lifetime.

### mcq
Which can NOT be passed as a query parameter?
- [ ] a string
- [ ] an integer
- [x] a table name
- [ ] `None` (SQL NULL)
> Identifiers must be built into the SQL text, so check them against a fixed list.

### output
What does this print?
```python
import sqlite3
c = sqlite3.connect(":memory:")
c.execute("create table t (a int, b text)")
c.executemany("insert into t values (?, ?)", [(1, "x"), (2, "y"), (3, "z")])
print(c.execute("select a, b from t where a > ? order by a desc", (1,)).fetchall())
```
= [(3, 'z'), (2, 'y')]
> `fetchall()` returns a list of tuples.

### output
What does this print?
```python
import sqlite3
c = sqlite3.connect(":memory:")
c.row_factory = sqlite3.Row
c.execute("create table t (name text, qty int)")
c.execute("insert into t values ('pen', 4)")
r = c.execute("select * from t").fetchone()
print(r["name"], r["qty"], r.keys())
```
= pen 4 ['name', 'qty']
> `sqlite3.Row` allows access by column name.

### code
Write `top_customers(conn, n)` for a connection with a table `orders(customer text, total real)`. Return a list of `(customer, total_spent)` tuples for the `n` customers with the highest total, highest first.
```python test
import sqlite3
c = sqlite3.connect(":memory:")
c.execute("create table orders (customer text, total real)")
c.executemany("insert into orders values (?, ?)", [("a", 5), ("b", 20), ("a", 30), ("c", 1)])
assert top_customers(c, 2) == [("a", 35.0), ("b", 20.0)]
assert top_customers(c, 10)[-1] == ("c", 1.0)
assert top_customers(c, 0) == []
```
```python model
def top_customers(conn, n):
    cur = conn.execute(
        "select customer, sum(total) as spent from orders "
        "group by customer order by spent desc limit ?",
        (n,),
    )
    return cur.fetchall()
```
> Even `LIMIT` takes a parameter. The aggregation happens in SQL, which is far cheaper than looping in Python.
