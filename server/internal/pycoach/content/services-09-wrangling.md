---
id: wrangling
track: services
title: Data wrangling and pandas
area: data
minutes: 8
---
Reports, reconciliations and exports all come down to grouping, aggregating, sorting and joining records. For a few thousand rows the standard library is enough; for real tables, **pandas** (or the newer, faster **polars**) does it in one line each.

## With the standard library

```python
from collections import defaultdict
from statistics import mean, median

sales = [
    {"region": "west", "rep": "Ann", "amount": 120},
    {"region": "east", "rep": "Bo", "amount": 80},
    {"region": "west", "rep": "Cy", "amount": 60},
    {"region": "east", "rep": "Bo", "amount": 100},
    {"region": "west", "rep": "Ann", "amount": 30},
]

by_region = defaultdict(list)                       # group
for s in sales:
    by_region[s["region"]].append(s["amount"])
for region, amounts in sorted(by_region.items()):   # aggregate
    print(region, sum(amounts), mean(amounts), median(amounts))

top = sorted(sales, key=lambda s: (-s["amount"], s["rep"]))[:2]     # sort on two keys
print([(s["rep"], s["amount"]) for s in top])

pivot = defaultdict(lambda: defaultdict(int))       # rep x region totals
for s in sales:
    pivot[s["rep"]][s["region"]] += s["amount"]
print({rep: dict(r) for rep, r in sorted(pivot.items())})  # dict comprehension, sorted by rep

teams = {"Ann": "A", "Bo": "B"}                     # a left join through a dict lookup
print([(s["rep"], teams.get(s["rep"], "?")) for s in sales[:3]])  # sales[:3] = the first three
```
```output
east 180 90 90.0
west 210 70 60
[('Ann', 120), ('Bo', 100)]
{'Ann': {'west': 150}, 'Bo': {'east': 180}, 'Cy': {'west': 60}}
[('Ann', 'A'), ('Bo', 'B'), ('Cy', '?')]
```

## The same in pandas

A **DataFrame** is a table with named, typed columns; operations work on whole columns at once (in C), not row by row in Python.

```python norun
import pandas as pd

df = pd.DataFrame(sales)        # or pd.read_csv("sales.csv"), pd.read_sql(query, conn), pd.read_json(...)

df.groupby("region")["amount"].agg(["sum", "mean", "median"])  # groupby + agg is SQL's GROUP BY
df.sort_values(["amount", "rep"], ascending=[False, True]).head(2)  # ascending=[False, True] per column; head(2) = first two rows
df.pivot_table(index="rep", columns="region", values="amount", aggfunc="sum", fill_value=0)  # pivot_table: one value per (row, column)
df.merge(teams_df, on="rep", how="left")              # SQL-style join

df["big"] = df["amount"] >= 100                       # a new column, vectorised
df[df["region"] == "west"]                            # filter rows with a boolean mask
df["amount"].describe()                               # count, mean, std, min, quartiles, max
df.to_csv("out.csv", index=False)
```

- **Vectorise**: `df["amount"] * 1.18` rather than `for _, row in df.iterrows()`, which is a hundred times slower.
- Missing values are `NaN` (or `pd.NA`); `df.isna()`, `fillna`, `dropna`. Check `df.dtypes` after loading: a column with one bad value can come in as `object` (strings).
- `pd.to_datetime`, `.dt.month`, `resample("W")` handle dates and time series.
- **DuckDB** runs SQL directly on CSV, Parquet and DataFrames, and is often the fastest way to answer one question about a big file.
- On the phone's sandbox only the standard library exists, so this lesson's pandas code is for reading, not running.

## Quiz

### mcq
Why avoid looping over a DataFrame with `iterrows()`?
- [ ] it skips the first row
- [x] it runs Python per row, far slower than vectorised column operations
- [ ] it changes the data
- [ ] it only works on numbers
> Column operations run in compiled code over the whole array.

### mcq
What is the pandas equivalent of SQL `GROUP BY region` with `SUM(amount)`?
- [ ] `df.sum("region")`
- [x] `df.groupby("region")["amount"].sum()`
- [ ] `df.pivot("amount")`
- [ ] `df.sort_values("region").sum()`
> `groupby` then an aggregate, just like SQL.

### mcq
What does `df.merge(other, on="rep", how="left")` keep?
- [ ] only rows found in both
- [x] every row of `df`, with `other`'s columns where a match exists
- [ ] every row of `other`
- [ ] only unmatched rows
> It is a SQL LEFT JOIN.

### output
What does this print?
```python
from statistics import mean, median
print(mean([1, 2, 3, 4]), median([1, 2, 3, 4]), median([3, 1, 2]))
```
= 2.5 2.5 2
> With an even count the median averages the middle two; with an odd count it is the middle value itself.

### output
What does this print?
```python
rows = [("bo", 3), ("ann", 3), ("cy", 5)]
print(sorted(rows, key=lambda r: (-r[1], r[0])))
```
= [('cy', 5), ('ann', 3), ('bo', 3)]
> Negating the number sorts it descending while the name still sorts ascending.

### code
Write `summarize(rows, key, value)`: group the dicts in `rows` by `row[key]` and return a dict mapping each group to `{"count": n, "total": sum, "avg": average rounded to 2 places}` of `row[value]`.
```python test
rows = [{"r": "a", "v": 1}, {"r": "b", "v": 4}, {"r": "a", "v": 2}, {"r": "a", "v": 2}]
assert summarize(rows, "r", "v") == {"a": {"count": 3, "total": 5, "avg": 1.67}, "b": {"count": 1, "total": 4, "avg": 4.0}}, summarize(rows, "r", "v")
assert summarize([], "r", "v") == {}
```
```python model
from collections import defaultdict

def summarize(rows, key, value):
    groups = defaultdict(list)
    for row in rows:
        groups[row[key]].append(row[value])
    return {k: {"count": len(v), "total": sum(v), "avg": round(sum(v) / len(v), 2)} for k, v in groups.items()}
```
> Group first, then aggregate each group: `defaultdict(list)` is the stdlib `groupby`.
