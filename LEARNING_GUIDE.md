# Learning database performance engineering with QueryLab

Your first investigation is a decision. A merchant wants the 50 most recent orders faster. Which secondary index would you ship, and how much slower can inserts become before you change your mind?

Before running anything, write down your prediction, the evidence that would change it and one measurement the lab cannot provide. Keep those notes. At the end, explain the decision using a query plan, matched results, raw durations and a cost calculation.

## 1. Follow one request

Start the server as described in the README. Open the browser’s Network panel, run the experiment and inspect the request and response. Alternatively, send this PowerShell request to the local server.

```powershell
$settings = @{
    scenario = 'feed'
    rows = 50000
    seed = 42
    skew = 50
    strategy = 'compound'
}
$report = Invoke-RestMethod -Uri 'http://127.0.0.1:8000/api/run' -Method Post -ContentType 'application/json' -Body ($settings | ConvertTo-Json)
$report.sql
$report.ddl
$report.baseline.plan
$report.candidate.plan
$report.candidate.reads_ms
```

Read [app.py](app.py) from the bottom up. Waitress listens for HTTP, parses it and invokes the Bottle application through WSGI, a Python interface between servers and web applications. Bottle chooses a handler by HTTP method and path. The run uses POST because it consumes a finite compute budget. A page refresh or link preview should not submit work.

Trace `benchmark()` with a pencil. It checks the media type and size, decodes JSON, validates the settings and tries to acquire a lock. Only the holder can inspect the rolling start history and run the engine. The returned Python dictionary becomes JSON. The `finally` block releases the lock even if execution fails.

**Try a failure.** Change `rows` to the string `"50000"` and repeat the request. Predict the HTTP status first. Then inspect `validate()` in [engine.py](engine.py). Why check exact types? Python treats `True == 1` as true. Without the type check, a Boolean seed could pass membership in an integer range. Unknown keys also fail, so adding a `sql` field cannot introduce a new workload.

## 2. Read the table before reading the plan

A row represents one order. A column names a property shared across rows. A primary key uniquely identifies a row. In this SQLite schema, `id INTEGER PRIMARY KEY` aliases the table’s rowid. The baseline already has an ordered structure keyed by this integer. The question is what an **additional** structure buys for other access patterns.

```sql
SELECT id, created, cents, customer
FROM orders
WHERE tenant = ?
ORDER BY created DESC, id DESC
LIMIT 50;
```

The bound parameter is tenant 1. The predicate chooses eligible rows, the ordering ranks them, the limit selects the first 50 and the projection determines the fields returned. SQL describes the answer. SQLite chooses how to compute it.

Imagine orders 11, 12 and 13 share a creation time. With two slots left, descending id selects 13 then 12. With no tie-breaker, several answers could satisfy the same query. A plan change could then change the output even if both implementations obeyed SQL. Look for timestamp ties in `generate()`. The jitter also means that simply taking the largest ids would answer a different question.

**Exercise.** Hand-sort six rows with two tenants, a late arrival and a tie. Take the first two eligible rows. Swap the filter and limit in your manual procedure. Find a case where the result changes. Explain why an early stop is safe only when the execution path respects the requested order and filters.

## 3. Predict the physical work

Think of a B-tree as a sorted structure stored in pages. Internal pages route searches. Leaf pages hold entries. Narrow keys fit more entries per page, so a wider key may require more pages. A secondary index lets SQLite locate matching entries and then look up the corresponding table rows. A covering index contains all values needed by this particular query, allowing SQLite to skip those table lookups.

In `index_sql()`, a fixed mapping turns a strategy into reviewed column names. `?` binds data values, while the column names and sort directions must be chosen when SQL is constructed. Never concatenate caller-controlled identifiers here.

| Feed strategy | Reason to try it | Evidence to check |
| --- | --- | --- |
| Baseline | A sequential scan can be cheap when almost every row qualifies. | Look for a scan and temporary ordering work. |
| Tenant | Seek to the matching tenant. | Check whether SQLite still needs to rank many rows. |
| Compound | Equal tenant keys are adjacent, ordered by descending creation time and id. | Look for the sort disappearing and work falling as the query stops early. |
| Covering | Add cents and customer to answer the query directly from the index. | Look for covering access, then check incremental size and write costs. |

Read `diagnostics()` alongside the plan. `SCAN` can walk a table or an index. `SEARCH` indicates a constrained lookup. `USE TEMP B-TREE` reveals extra work for operations such as ordering or grouping. Plan text describes a chosen approach. It provides no elapsed time, and its exact wording can change across SQLite releases. [SQLite query planning](https://www.sqlite.org/queryplanner.html) · [EXPLAIN QUERY PLAN](https://www.sqlite.org/eqp.html)

**Exercise.** Repeat the three candidate strategies with every other setting fixed. Draw the sorted index entries for five example orders. Underline the contiguous range for tenant 1. For each strategy, mark where you must visit the table to finish the query.

## 4. Change the workload, then revisit your explanation

**Queue.** Read `QUERIES["queue"]`. The oldest 50 pending orders must be returned first. A key beginning with tenant and status lets the engine narrow both equality predicates before walking creation times. If status came after created, pending rows would be interspersed with other statuses. The generator chooses pending about 12% of the time. At 10,000 rows and 10% tenant share, estimate 120 eligible rows on average. Count and expectation can differ.

**Revenue.** Read the aggregate carefully. It sums integer cents by status for all matching orders, including refunds as a separate group. It does not compute net revenue. An index ordered by tenant and status can deliver adjacent groups. Adding cents can save table visits. Every matching amount still contributes, even if the output has just three rows.

**Skew.** In this generator, skew is the probability in percent that an order belongs to tenant 1. Remaining orders are spread among 100 other tenants. Use `tenant_rows / config.rows` to find the observed share. High skew here means the filter eliminates fewer rows. This differs from a system where every customer is equally likely to be queried.

**Exercise.** Use the revenue query with tenant-only and covering strategies at 10% and 90% skew. Repeat sequentially at two row counts. Predict whether the number of matching rows or the number of output groups better explains work. Check the actual plan before crediting a particular index. `ANALYZE` gathers statistics, but the planner’s knowledge of a hot tenant can depend on the SQLite build. [SQLite ANALYZE](https://sqlite.org/lang_analyze.html)

## 5. Audit the experiment itself

Walk through `run()` in [engine.py](engine.py) and draw two columns, baseline and candidate. Mark when the databases are identical and when they first differ.

1. A local random generator seeded from the configuration produces rows in chunks. The first database commits, then `backup()` clones it. Both sides see the same data. A seed alone would give weaker assurance if each side used different generator logic.
2. The candidate builds its index. The build timer covers the DDL. Both sides run `ANALYZE`. Automatic query-time indexes are disabled to control the comparison, which can differ from default SQLite behavior.
3. The baseline supplies an ordered reference result. The candidate must match. A digest lets you compare outputs across runs. Direct equality protects the comparison, while a digest only summarizes the selected result. A matching digest says nothing about unselected rows. Both sides could also share an incorrect SQL definition. Test business semantics separately with a tiny fixture whose answer you know.
4. Diagnostic executions warm the databases. The progress handler counts callbacks approximately every 100 SQLite virtual machine instructions. Multiplying by 100 gives a coarse work estimate. A very short query can register zero. An instruction can perform varying amounts of work. The callback runs outside the timed samples.
5. Eight rounds alternate which side runs first. `measure()` uses a high-resolution clock and divides nanoseconds by one million. Read timings include execution, fetching and Python row conversion. They exclude HTTP, data generation and the equality assertion. Alternation balances some ordering effects. It cannot control CPU frequency, background processes or noisy neighbors.
6. For each write round both sides get the same 200 new rows. `write_batch()` starts a transaction, times insertion and rolls it back so later rounds start from the same logical data. The transaction groups changes that can be committed together or undone together. This measures index maintenance during inserts. A durable commit, disk sync, lock contention and recovery remain separate questions.
7. `page_count × page_size` estimates logical database bytes after setup, including metadata and statistics. The difference approximates extra database footprint. It excludes the Python heap, transient sort allocations and other process memory. Context managers close both connections even when a comparison fails.

**Practice without the web layer.** From the project root, run this in the Python interpreter. Recalculate the reported ratio, then inspect the distribution of paired differences.

```python
from statistics import median
import engine

report = engine.run(dict(engine.DEFAULT))
left = report["baseline"]["reads_ms"]
right = report["candidate"]["reads_ms"]
print(median(left) / median(right), report["speedup"])
print([round(a - b, 5) for a, b in zip(left, right)])
print(report["candidate"]["bytes"] - report["baseline"]["bytes"])
```

The median of eight sorted durations averages the fourth and fifth. The ratio of medians can differ from the median of paired ratios. A ratio below one indicates a slower candidate. Eight warm samples cannot establish a reliable p99 or guarantee a production improvement. Repeat across seeds and independent runs, keep all observations and record the machine, software versions, protocol and source revision.

## 6. Decide whether to keep an index

Use durations in milliseconds. Let **R** be baseline median read time minus candidate median read time, **W** be candidate median batch time minus baseline median batch time, and **B** be candidate index build time. For **N** reads and **M** insert batches, an approximate saving is

```text
N × R − M × W − B
```

For positive R, the read count needed to recover build and write costs is approximately `(B + M × W) / R`. Check the sign before dividing. A small negative W may be noise. If R is zero, extra reads cannot recover a positive cost. This model assumes serial work and stable per-operation costs. It omits durable writes, growth, storage budgets and service-level latency requirements.

**Decision exercise.** Use your measured times for 1,000 reads and 20,000 inserted orders. Convert orders to batches first. Compare compound and covering strategies, then reduce the read count by a factor of ten. Explain which strategy you favor under each workload. State the maximum extra bytes you would accept. If the difference is smaller than the variation across runs, report the decision as uncertain.

## 7. Defend the public service

Four HTTP threads can share a process. A nonblocking lock admits one experiment, leaving capacity for lightweight requests. The rolling deque evicts starts at least 60 seconds old and admits up to 30 starts in that window. A failed admitted run still consumed resources. A single user can exhaust this shared budget. Multiple processes would each have independent locks and histories.

| HTTP status | What to find in the code |
| --- | --- |
| 400, 413, 415 | Invalid settings, body size or media type |
| 409 | Another experiment holds the lock |
| 429 | Global window full, with a Retry-After response header |
| 503 | The cooperative time budget expired |
| 500 | Unexpected failure, with details kept in server logs |

The deadline uses a monotonic clock so adjusting the system date cannot extend the run. Locate each call to `check()`. A long SQLite operation can run past the deadline until the next check. The diagnostic progress callback counts work and returns zero to continue. A stronger hard deadline would require an independently supervised worker that can be stopped and reaped. Review [operations](docs/OPERATIONS.md) for host boundaries.

**Failure exercises.** Run `engine.run(dict(engine.DEFAULT), timeout=0)` locally and locate the first failing check. In a test, stub the engine to raise an exception, send a valid request, restore the stub and prove that the next request can acquire the slot. For contention, block a stub with a threading event and issue a second request. Use a bounded wait and release the event in cleanup. This tests coordination without saturating your CPU.

## 8. Build a regression check

Export a feed report to `feed.json` and open [bench.py](bench.py). The command reads the configuration, applies an optional strategy change, reruns the experiment locally and compares the output fingerprint. A nonzero exit tells automation to stop. In PowerShell, inspect `$LASTEXITCODE` after each command.

```powershell
python bench.py --replay feed.json --strategy covering
python bench.py --replay feed.json --strategy tenant --max-steps 0
```

The first command should preserve results. The second deliberately sets a near-impossible budget for the tenant-only strategy. Inspect the printed candidate VM work and error to distinguish a cost regression from an output change. Choose a real threshold only after establishing an expected range on a fixed engine version. The replay uses the current source and SQLite library, so compare protocol, SQL and versions yourself before attributing differences.

In [test_lab.py](test_lab.py), follow `test_matrix` as it groups fingerprints across strategies. Then read `test_mismatch`. Querying schema metadata deliberately exposes the extra index and exercises the rejection path. The endpoint tests call Bottle through a synthetic WSGI environment. They can verify the application’s responses without a socket, leaving proxy limits, TLS and network concurrency for integration checks.

**Exercise.** Draft a test that exercises the rolling window boundary by patching the clock in `app`. Seed 30 entries, check rejection just before expiry and admission exactly at expiry. Stub the benchmark to return a small dictionary. Explain why sleeping for 60 seconds makes the test slower and less predictable.

## 9. Interview rehearsal

Close the editor. Answer each question aloud, then locate the exact evidence in the code.

1. **Why can a selective index lose?** Discuss table lookups, ordering, observed selectivity and the chosen plan. Explain why a low output count alone is weak evidence.
2. **Which columns make the feed index covering?** Reconstruct the SELECT list and explain why the explicit descending id also matters for ties.
3. **What does equal output prove?** Distinguish equivalence for one dataset from correctness for every legal input. Propose a fixture with a tie exactly at the limit.
4. **Why could fewer VM instructions take longer?** Discuss instruction costs, cache locality, timer noise and Python conversion. Identify a measurement that could discriminate between two explanations.
5. **How would you build a CI regression gate?** Pin engine and generator versions, compare the same seeds and host class, reject changed results first, calibrate noise with repeated unchanged runs and require a meaningful absolute and relative regression across repetitions.
6. **What changes for PostgreSQL?** Identify server communication, planner statistics, MVCC visibility, buffer management, write-ahead logging and concurrent sessions as new variables. Design a fresh experiment before transferring any timing claim.
7. **What breaks when adding a second replica?** Explain the duplicated quota and benchmark slot. Sketch a bounded queue with admission control, job deadlines, crash recovery and isolated workers. Explain when the overhead becomes worthwhile.

Finish with a one-page engineering memo. Include the decision, workload mix, query and index, result equality evidence, raw samples, one plan observation, incremental bytes, estimated break-even and the strongest remaining objection. A reviewer should be able to rerun your settings and understand why different timings could still support the same decision.
