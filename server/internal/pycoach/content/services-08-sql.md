---
id: sqlservices
track: services
title: SQL for services: joins, upserts, ORMs
area: data
minutes: 9
---
The previous track covered connecting, parameters and transactions. Services also need the SQL that does real work: joins, aggregates, upserts and window functions, then a driver or ORM for PostgreSQL.

## Joins and aggregates

```python
import sqlite3

db = sqlite3.connect(":memory:")
db.executescript("""
CREATE TABLE customers (id INTEGER PRIMARY KEY, name TEXT NOT NULL);
CREATE TABLE orders (id INTEGER PRIMARY KEY, customer_id INTEGER REFERENCES customers(id), total REAL);
INSERT INTO customers VALUES (1, 'Ann'), (2, 'Bo'), (3, 'Cy');
INSERT INTO orders (customer_id, total) VALUES (1, 30), (1, 20), (2, 15);
""")

q = """
SELECT c.name, COUNT(o.id) AS n, COALESCE(SUM(o.total), 0) AS spent
FROM customers c LEFT JOIN orders o ON o.customer_id = c.id
GROUP BY c.id
ORDER BY spent DESC
"""
for row in db.execute(q):
    print(row)

running = """
SELECT customer_id, total, SUM(total) OVER (PARTITION BY customer_id ORDER BY id) AS running
FROM orders ORDER BY id
"""
print(db.execute(running).fetchall())
```
```output
('Ann', 2, 50.0)
('Bo', 1, 15.0)
('Cy', 0, 0)
[(1, 30.0, 30.0), (1, 20.0, 50.0), (2, 15.0, 15.0)]
```

- `LEFT JOIN` keeps customers with no orders (Cy); an inner `JOIN` would drop them. `COUNT(o.id)` counts only matched rows.
- `GROUP BY` collapses rows; `HAVING` filters the groups (`WHERE` filters rows before grouping).
- **Window functions** (`SUM(...) OVER (...)`, `ROW_NUMBER()`, `RANK()`, `LAG()`) compute across related rows without collapsing them: running totals, "latest per customer", rankings.

## Upserts

Insert or update in one atomic statement, which is what you want for syncing data and for idempotent handlers:

```python
import sqlite3

db = sqlite3.connect(":memory:")
db.execute("CREATE TABLE stock (sku TEXT PRIMARY KEY, qty INTEGER NOT NULL)")
upsert = """
INSERT INTO stock (sku, qty) VALUES (?, ?)
ON CONFLICT (sku) DO UPDATE SET qty = stock.qty + excluded.qty
"""
with db:  # with db: one transaction, committed at the end
    db.executemany(upsert, [("A1", 5), ("B2", 1), ("A1", 3)])  # executemany runs the statement once per tuple
print(db.execute("SELECT * FROM stock ORDER BY sku").fetchall())
```
```output
[('A1', 8), ('B2', 1)]
```

`excluded` is the row you tried to insert. `ON CONFLICT DO NOTHING` is the "process once" pattern from the webhooks topic. PostgreSQL has the same syntax, plus `RETURNING id` to get values back.

## PostgreSQL from Python

```python norun
import os
import psycopg
from psycopg.rows import dict_row

with psycopg.connect(os.environ["DATABASE_URL"], row_factory=dict_row) as conn:   # commit or rollback, then close
    rows = conn.execute("SELECT id, email FROM users WHERE created_at > %s", (since,)).fetchall()
    new_id = conn.execute(
        "INSERT INTO events (ext_id, kind) VALUES (%s, %s) ON CONFLICT (ext_id) DO NOTHING RETURNING id",
        (event_id, kind),
    ).fetchone()
```

Placeholders are `%s` (or `%(name)s`) in psycopg, `?` in sqlite3. Either way the values travel separately: never format them into the SQL yourself. Services use a pool (`psycopg_pool.ConnectionPool`) rather than a connection per request.

## SQLAlchemy 2.0 (the EF Core of Python)

```python norun
from sqlalchemy import ForeignKey, create_engine, func, select
from sqlalchemy.orm import DeclarativeBase, Mapped, Session, mapped_column, relationship

class Base(DeclarativeBase):
    pass

class Customer(Base):
    __tablename__ = "customers"
    id: Mapped[int] = mapped_column(primary_key=True)  # Mapped[int]: the column's Python type
    name: Mapped[str]
    orders: Mapped[list["Order"]] = relationship(back_populates="customer")  # a one-to-many collection

class Order(Base):
    __tablename__ = "orders"
    id: Mapped[int] = mapped_column(primary_key=True)
    customer_id: Mapped[int] = mapped_column(ForeignKey("customers.id"))
    total: Mapped[float]
    customer: Mapped[Customer] = relationship(back_populates="orders")

engine = create_engine("postgresql+psycopg://app@db/shop")
with Session(engine) as s:
    stmt = (select(Customer.name, func.sum(Order.total))  # select(...) only builds the query, nothing runs yet
            .join(Order).group_by(Customer.id).order_by(func.sum(Order.total).desc()))
    for name, spent in s.execute(stmt):  # execute() returns rows you can unpack
        print(name, spent)
```

- The **N+1 problem**: loading 100 customers, then touching `c.orders` in a loop, runs 101 queries. Load what you need up front (`selectinload(Customer.orders)`) or write the join.
- Index the columns you filter and join on; check slow queries with `EXPLAIN ANALYZE`.
- Schema changes go through **Alembic** migrations, like EF migrations.

## Quiz

### mcq
How does `LEFT JOIN` differ from an inner `JOIN`?
- [ ] it is faster
- [x] it keeps every row from the left table, with NULLs where nothing matched
- [ ] it only returns rows that match on both sides
- [ ] it sorts by the left table
> Customers without orders survive a LEFT JOIN.

### mcq
Which placeholder does psycopg use?
- [ ] `?`
- [x] `%s`
- [ ] `$1` written by hand into an f-string
- [ ] `{}`
> psycopg uses `%s` or `%(name)s`, and still sends values separately from the SQL.

### mcq
What is the N+1 query problem?
- [ ] a query that returns one row too many
- [x] running one query for a list, then another query per row in a loop
- [ ] an off-by-one error in LIMIT
- [ ] a missing primary key
> Fix it with a join or eager loading.

### output
What does this print?
```python
import sqlite3
db = sqlite3.connect(":memory:")
db.execute("CREATE TABLE t (k TEXT, v INTEGER)")
db.executemany("INSERT INTO t VALUES (?, ?)", [("a", 1), ("b", 5), ("a", 4), ("c", 2)])
print(db.execute("SELECT k, SUM(v) FROM t GROUP BY k HAVING SUM(v) > 2 ORDER BY k").fetchall())
```
= [('a', 5), ('b', 5)]
> `HAVING` drops the group `c`, whose sum is 2.

### output
What does this print?
```python
import sqlite3
db = sqlite3.connect(":memory:")
db.execute("CREATE TABLE seen (id TEXT PRIMARY KEY)")
for eid in ["e1", "e2", "e1"]:
    cur = db.execute("INSERT INTO seen VALUES (?) ON CONFLICT DO NOTHING", (eid,))
    print(eid, cur.rowcount)
```
= e1 1
= e2 1
= e1 0
> The duplicate is silently skipped; `rowcount` tells you whether this call was the first.

### code
Write `top_customers(db, n)` for a sqlite3 connection with tables `customers(id, name)` and `orders(customer_id, total)`. Return a list of `(name, total_spent)` tuples for the `n` biggest spenders, highest first, ties broken by name. Customers with no orders are left out.
```python test
import sqlite3
db = sqlite3.connect(":memory:")
db.executescript("""CREATE TABLE customers (id INTEGER PRIMARY KEY, name TEXT);
CREATE TABLE orders (customer_id INTEGER, total INTEGER);
INSERT INTO customers VALUES (1, 'Ann'), (2, 'Bo'), (3, 'Cy'), (4, 'Di');
INSERT INTO orders VALUES (1, 10), (2, 30), (1, 20), (3, 30), (2, 5);""")
assert top_customers(db, 2) == [("Bo", 35), ("Ann", 30)], top_customers(db, 2)
assert top_customers(db, 10) == [("Bo", 35), ("Ann", 30), ("Cy", 30)], top_customers(db, 10)
```
```python model
def top_customers(db, n):
    return db.execute(
        """SELECT c.name, SUM(o.total) AS spent
           FROM customers c JOIN orders o ON o.customer_id = c.id
           GROUP BY c.id
           ORDER BY spent DESC, c.name
           LIMIT ?""",
        (n,),
    ).fetchall()
```
> Let the database join, sum, sort and limit: one query instead of a Python loop. `LIMIT` takes a parameter like any value.
