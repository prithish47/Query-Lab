"""Matched, warm-cache SQLite index experiments."""
import hashlib
import json
import platform
import random
import sqlite3
from contextlib import closing
from datetime import datetime, timezone
from statistics import median
from time import monotonic, perf_counter_ns

SCHEMA = """CREATE TABLE orders (
    id INTEGER PRIMARY KEY, tenant INTEGER NOT NULL, status TEXT NOT NULL,
    created INTEGER NOT NULL, cents INTEGER NOT NULL, customer INTEGER NOT NULL
)"""
INSERT = "INSERT INTO orders VALUES (?, ?, ?, ?, ?, ?)"
QUERIES = {
    "feed": """SELECT id, created, cents, customer FROM orders
WHERE tenant = ? ORDER BY created DESC, id DESC LIMIT 50""",
    "queue": """SELECT id, created, customer FROM orders
WHERE tenant = ? AND status = 'pending'
ORDER BY created, id LIMIT 50""",
    "revenue": """SELECT status, sum(cents) FROM orders
WHERE tenant = ? GROUP BY status ORDER BY status""",
}
KEYS = {
    "feed": ("tenant, created DESC, id DESC", "cents, customer"),
    "queue": ("tenant, status, created, id", "customer"),
    "revenue": ("tenant, status", "cents"),
}
PARAMS = (1,)
ROUNDS = 8
BATCH = 200
DEFAULT = dict(scenario="feed", rows=50000, seed=42, skew=50, strategy="compound")


def validate(config):
    choices = dict(scenario=QUERIES, strategy=("tenant", "compound", "covering"),
                   rows=(10000, 50000, 200000), skew=(10, 50, 90), seed=range(1, 1000000))
    if type(config) is not dict or config.keys() != choices.keys():
        raise ValueError("Provide scenario, strategy, rows, skew and seed.")
    for key, options in choices.items():
        value = config[key]
        if type(value) is not type(DEFAULT[key]) or value not in options:
            raise ValueError(f"Invalid {key}.")


def generate(rng, first, size, skew):
    for i in range(first, first + size):
        tenant = 1 if rng.randrange(100) < skew else rng.randrange(2, 102)
        state = rng.randrange(100)
        status = "pending" if state < 12 else "paid" if state < 95 else "refunded"
        # Out-of-order arrival and timestamp ties exercise the id tie-break.
        yield (i, tenant, status, 1700000000 + i // 4 - rng.randrange(120),
               rng.randrange(100, 50000), rng.randrange(1, 5001))


def index_sql(scenario, strategy):
    key, payload = KEYS[scenario]
    columns = {"tenant": "tenant", "compound": key, "covering": f"{key}, {payload}"}
    return f"CREATE INDEX idx_orders ON orders ({columns[strategy]})"


def measure(operation):
    start = perf_counter_ns()
    result = operation()
    return result, (perf_counter_ns() - start) / 1e6


def compare(actual, expected):
    if actual != expected:
        raise RuntimeError("Ordered results diverged")


def diagnostics(db, sql, build):
    plan = db.execute("EXPLAIN QUERY PLAN " + sql, PARAMS).fetchall()
    pages = db.execute("PRAGMA page_count").fetchone()[0]
    page_size = db.execute("PRAGMA page_size").fetchone()[0]
    calls = 0

    def tick():
        nonlocal calls
        calls += 1
        return 0

    db.set_progress_handler(tick, 100)
    try:
        db.execute(sql, PARAMS).fetchall()
    finally:
        db.set_progress_handler(None, 0)
    return dict(plan=[row[3] for row in plan], bytes=pages * page_size,
                vm_steps=calls * 100, build_ms=build, reads_ms=[], writes_ms=[])


def write_batch(db, batch):
    db.execute("BEGIN")
    try:
        _, elapsed = measure(lambda: db.executemany(INSERT, batch))
        return elapsed
    finally:
        db.rollback()


def run(config, timeout=15):
    validate(config)
    deadline = monotonic() + timeout

    def check():
        if monotonic() >= deadline:
            raise TimeoutError

    sql = QUERIES[config["scenario"]]
    ddl = index_sql(config["scenario"], config["strategy"])
    rng = random.Random(config["seed"])
    size = config["rows"]
    with closing(sqlite3.connect(":memory:")) as left, closing(sqlite3.connect(":memory:")) as right:
        pair = (left, right)
        for db in pair:
            db.execute("PRAGMA temp_store=MEMORY")
            db.execute("PRAGMA automatic_index=OFF")
        left.execute(SCHEMA)
        for start in range(1, size + 1, 5000):
            check()
            left.executemany(INSERT, generate(rng, start, 5000, config["skew"]))
        left.commit()
        left.backup(right)
        _, build = measure(lambda: right.execute(ddl))
        for db in pair:
            db.execute("ANALYZE")
        tenant_rows = left.execute("SELECT count(*) FROM orders WHERE tenant=1").fetchone()[0]
        expected = left.execute(sql, PARAMS).fetchall()
        compare(right.execute(sql, PARAMS).fetchall(), expected)
        reports = [diagnostics(left, sql, 0), diagnostics(right, sql, build)]
        for phase in ("reads_ms", "writes_ms"):
            for i in range(ROUNDS):
                check()
                if phase == "writes_ms":
                    batch = list(generate(rng, size + 1, BATCH, config["skew"]))
                for side in ((0, 1) if i % 2 == 0 else (1, 0)):
                    db = pair[side]
                    if phase == "reads_ms":
                        actual, elapsed = measure(lambda: db.execute(sql, PARAMS).fetchall())
                        compare(actual, expected)
                    else:
                        elapsed = write_batch(db, batch)
                    reports[side][phase].append(elapsed)
        check()
        for report in reports:
            report["median_ms"] = median(report["reads_ms"])
            report["write_ms"] = median(report["writes_ms"])
        return dict(config=config, sqlite=sqlite3.sqlite_version, python=platform.python_version(),
                    schema=SCHEMA, protocol=1, sql=sql, params=PARAMS, ddl=ddl,
                    baseline=reports[0], candidate=reports[1], tenant_rows=tenant_rows,
                    digest=hashlib.sha256(json.dumps(expected).encode()).hexdigest(),
                    count=len(expected), speedup=reports[0]["median_ms"] / reports[1]["median_ms"],
                    created_at=datetime.now(timezone.utc).isoformat())
