# Learning database performance engineering with QueryLab

Your first investigation is a decision. A merchant wants the 50 most recent orders faster. Which secondary index would you ship, and how much slower can inserts become before you change your mind?

Before running anything, write down your prediction, the evidence that would change it and one measurement the lab cannot provide. Keep those notes. At the end, explain the decision using a query plan, matched results, raw durations and a cost calculation.

## 1. Learn Go by tracing a real request

From the module root, run these commands in PowerShell. Stop the server with Ctrl+C when you finish the browser exercises. Run the larger studies sequentially so they do not compete for CPU.

```powershell
go test ./...
go run . bench --scenario feed --rows 10000 --strategy compound
go run . serve
```

Go builds files in `package main` into an executable. The dot selects the package in your current directory. Passing just one file would omit functions defined by its neighbors. `go test` adds files ending in `_test.go` and runs functions named Test… with a testing handle. For fresh execution, add `-count=1`. A skipped database test leaves that integration unverified.

Start at [config.go](config.go). A struct groups fields of known types. Capitalized fields are exported so the JSON library can access them. A tag such as `json:"hold_ms,omitempty"` chooses the external name and skips a zero value during encoding. Go initializes missing integer fields to zero. To distinguish omitted keys from malformed requests, `readConfig` counts keys, decodes into pointers and removes each key after seeing it. Try tracing a duplicate seed. Then find the business rules in `validate`. The response uses `Report`, a map from strings to values of potentially different types. This accommodates two engines, but a typo in a map key can survive compilation. The regression reader uses typed structs for fields it depends on.

**Follow the wire.** Open the browser Network panel and inspect POST `/api/run`. Alternatively, send this request to the local server.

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

Change `rows` to the string `"50000"`, then try an extra `sql` field. Predict the responses. Why must the server enforce limits even if the form only offers valid choices? Trace the status and response body back to the HTTP handler. Explain why an allowed experiment still costs resources. Locate admission control and cancellation. Outline a test that blocks one request with a channel while another asks to run. Use a timeout so a failing test cannot hang. Discuss what happens to a process-local quota when two replicas serve traffic.

**Go reading drill.** In [engine.go](engine.go), highlight every `if err != nil` in `sqliteRun`. Go functions can return both data and an error. A short declaration with `:=` introduces variables in the current scope. A nested declaration can shadow an outer name. Mark which resources have been acquired before each error. `defer` schedules cleanup in reverse order at function return, including early returns. Explain why statements should close before their connections. A context carries a deadline or cancellation signal. Code must respond to it. Find both `ctx.Err()` and `SetInterrupt(ctx)` and describe the work each can interrupt.

### Follow the service boundary

In [main.go](main.go), `routes` accepts a function value. The server passes the real executor. A test can inject a function that fails or waits. The embedded assets travel in the same executable as the HTTP server. Rebuild after editing the frontend.

1. Trace `lab.run` from media type through the 4,096-byte limit and JSON parser. Map 415, 413 and 400 to these checks. Missing PostgreSQL configuration produces 503 for inventory. A configured DSN in `/health` indicates configuration only. Prove connectivity with a live test.
2. `admit` holds a mutex while checking and changing shared state. The active flag gives an immediate 409 to competing experiments. A rolling minute permits 30 starts before 429. Failed admitted work still consumed budget. In a unit test, pass a chosen timestamp into `admit` exactly one minute after the oldest start. Why is a simulated clock preferable to sleeping?
3. The executor gets a 25-second request context. HTTP SQLite experiments run in a child process with a small environment. `GOMAXPROCS=1` limits parallel Go execution. `GOMEMLIMIT` guides garbage collection and cannot enforce an operating-system memory ceiling. PostgreSQL runs in-process to unwind transactions and reclaim tables on cancellation. Explain why one isolation strategy cannot satisfy every failure mode.
4. Compare HTTP `elapsed_ms` with the read samples. Process startup, generation, index construction, diagnostics and write trials contribute to the former. The CLI calls the engine directly. Decide which measurement matters to a user waiting for a report and which matters to a developer choosing an index.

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

In `sqliteRun`, a fixed mapping turns a strategy into reviewed column names. `?` binds data values, while the column names and sort directions must be chosen when SQL is constructed. Never concatenate caller-controlled identifiers here.

| Feed strategy | Reason to try it | Evidence to check |
| --- | --- | --- |
| Baseline | A sequential scan can be cheap when almost every row qualifies. | Look for a scan and temporary ordering work. |
| Tenant | Seek to the matching tenant. | Check whether SQLite still needs to rank many rows. |
| Compound | Equal tenant keys are adjacent, ordered by descending creation time and id. | Look for the sort disappearing and work falling as the query stops early. |
| Covering | Add cents and customer to answer the query directly from the index. | Look for covering access, then check incremental size and write costs. |

Read `profileSQLite` alongside the plan. `SCAN` can walk a table or an index. `SEARCH` indicates a constrained lookup. `USE TEMP B-TREE` reveals extra work for operations such as ordering or grouping. Plan text describes a chosen approach. It provides no elapsed time, and its exact wording can change across SQLite releases. [SQLite query planning](https://www.sqlite.org/queryplanner.html) · [EXPLAIN QUERY PLAN](https://www.sqlite.org/eqp.html)

**Exercise.** Repeat the three candidate strategies with every other setting fixed. Draw the sorted index entries for five example orders. Underline the contiguous range for tenant 1. For each strategy, mark where you must visit the table to finish the query.

## 4. Change the workload, then revisit your explanation

**Queue.** Read `workloads["queue"]`. The oldest 50 pending orders must be returned first. A key beginning with tenant and status lets the engine narrow both equality predicates before walking creation times. If status came after created, pending rows would be interspersed with other statuses. The generator chooses pending about 12% of the time. At 10,000 rows and 10% tenant share, estimate 120 eligible rows on average. Count and expectation can differ.

**Revenue.** Read the aggregate carefully. It sums integer cents by status for all matching orders, including refunds as a separate group. It does not compute net revenue. An index ordered by tenant and status can deliver adjacent groups. Adding cents can save table visits. Every matching amount still contributes, even if the output has just three rows.

**Skew.** In this generator, skew is the probability in percent that an order belongs to tenant 1. Remaining orders are spread among 100 other tenants. Use `tenant_rows / config.rows` to find the observed share. High skew here means the filter eliminates fewer rows. This differs from a system where every customer is equally likely to be queried.

**Exercise.** Use the revenue query with tenant-only and covering strategies at 10% and 90% skew. Repeat sequentially at two row counts. Predict whether the number of matching rows or the number of output groups better explains work. Check the actual plan before crediting a particular index. `ANALYZE` gathers statistics, but the planner’s knowledge of a hot tenant can depend on the SQLite build. [SQLite ANALYZE](https://sqlite.org/lang_analyze.html)

## 5. Audit the measurement protocol

Draw two columns for baseline and candidate. Trace `sqliteRun` and identify exactly where their states first differ.

1. [fixture.go](fixture.go) reproduces the earlier Python generator for integer seeds. The generator's pointer receiver lets each call advance the same state. `below` rejects values outside the desired range. Try mapping three random bits to five outcomes by taking a remainder and count how often each result occurs. Then discard 5, 6 and 7. Explain why the second method is uniform and why changing a draw can alter later records.
2. `setupPair` inserts the generated rows in a transaction, commits and copies the database through a temporary in-process virtual filesystem. Both measured connections use private in-memory SQLite databases. Automatic indexes are disabled, and temporary work uses memory. The candidate receives one additional index. Its build time covers the DDL. Both sides run ANALYZE. This isolates the index choice under a specific configuration.
3. A prepared statement compiles SQL for reuse. `fetchRows` steps through the results, converts each row to Go values and resets the statement. A warm execution supplies the ordered reference. Each measured read is compared after the timer stops. `reflect.DeepEqual` checks actual values including order and duplicates. The fixture digest summarizes all starting rows. The result digest summarizes only the selected rows. Neither can tell you whether both sides share a wrong query. Create a tiny fixture with a known answer and a tie at the limit.
4. `profileSQLite` reads the statement counters after the initial execution. VM steps count SQLite bytecode operations. Full-scan steps track scan advances. The sort counter counts operations, so one sort can still involve thousands of rows. None measures CPU cycles. Inspect these beside the plan. Older reports estimated instructions by counting periodic callbacks. Mixing old and new counts could create a false regression. [SQLite statement counters](https://www.sqlite.org/c3ref/c_stmtstatus_counter.html)
5. Eight rounds alternate execution order using `(round + offset) % 2`. Time includes stepping, fetching, Go conversion and reset. It excludes setup, statement preparation, result comparison and HTTP. A warm in-memory read says little about disk misses. Alternation helps with ordering effects but cannot remove CPU frequency changes, garbage collection or competing processes.
6. `rolledBackInsert` times 200 inserts between BEGIN and ROLLBACK. The change count checks that the batch completed. A separate warmup precedes eight timed batches per side. Rollback restores logical contents. Cache state may persist. Durable commit, disk sync and competing writers remain separate questions.
7. `page_count × page_size` measures allocated logical database bytes including metadata and statistics. The difference approximates the index's space cost. Process memory also includes Go objects, temporary sorting and the snapshot used during setup.

**Slice exercise.** A slice describes part of a backing array. `batch := orders[first:first+insertCount]` shares memory with `orders`. Draw which IDs are adjusted for each round. Why does this leave the starting fixture intact? Now inspect `trialMedian`. Removing `slices.Clone` before sorting would silently destroy chronological sample order. Write a test that verifies the input still has its original order.

Recompute the read result independently.

```powershell
$r = go run . bench --rows 10000 | ConvertFrom-Json
$a = $r.baseline.reads_ms | Sort-Object
$b = $r.candidate.reads_ms | Sort-Object
($a[3] + $a[4]) / ($b[3] + $b[4])
$r.speedup
$r.candidate.bytes - $r.baseline.bytes
```

The median of eight sorted durations averages the fourth and fifth. The factors of two cancel in the ratio. A result below one means the candidate took longer. Compare the ratio of medians with the median of eight **paired** ratios using the original arrays. Why might they differ? Eight samples cannot establish a reliable p99. Record the host, build, settings and source revision before repeating.

## 6. Decide whether to keep an index

Use durations in milliseconds. Let **R** be baseline median read time minus candidate median read time, **W** be candidate median batch time minus baseline median batch time, and **B** be candidate index build time. For **N** reads and **M** insert batches, an approximate saving is

```text
N × R − M × W − B
```

For positive R, the read count needed to recover build and write costs is approximately `(B + M × W) / R`. Check the sign before dividing. A small negative W may be noise. If R is zero, extra reads cannot recover a positive cost. This model assumes serial work and stable per-operation costs. It omits durable writes, growth, storage budgets and service-level latency requirements.

**Decision exercise.** Use your measured times for 1,000 reads and 20,000 inserted orders. Convert orders to batches first. Compare compound and covering strategies, then reduce the read count by a factor of ten. Explain which strategy you favor under each workload. State the maximum extra bytes you would accept. If the difference is smaller than the variation across runs, report the decision as uncertain.

## 7. Turn a surprising result into a regression test

Read [bench.go](bench.go) alongside [bench_test.go](bench_test.go). Run the following from PowerShell with fresh filenames. Check `$LASTEXITCODE` immediately after each command. The zero budget and last comparison deliberately exercise failure paths.

```powershell
go run . bench --rows 10000 | Set-Content -Encoding utf8 feed.json
go run . bench --replay feed.json --strategy covering
go run . bench --replay feed.json --max-steps 0
go run . bench --record feed-reference.json --rows 10000 --strategy compound
go run . bench --compare feed-reference.json
go run . bench --compare feed-reference.json --strategy tenant
```

Replay checks the result and, when present, fixture fingerprint. A legacy protocol 1 export can lack a fixture digest. Record creates a new reference at seeds 42, 123 and 987 and refuses to overwrite an existing file. Compare requires compatible SQLite source and compile options, protocol, schema, fixture, output, warmups and ordered seeds. The candidate may spend up to `old + max(200, old / 10)` VM steps per seed using integer division. All three must pass. Calculate the limits for 300 and 50,000 steps. Explain why a small reference gets proportionally more slack and why three deterministic seeds do not establish a statistical confidence interval.

Find `Steps *int` in `measuredPath`. A nil pointer distinguishes missing evidence from a supplied numeric value. `json.RawMessage` retains the original JSON for later inspection. Functions accept an `io.Writer`, an interface implemented by files and memory buffers. Follow `TestBenchmarkReferenceControls` to see how a test captures output without spawning another executable. Explain why the duplicate seed fails.

**Study.** Run `go run . study --scenario revenue --rows 10000 > revenue.jsonl`. Standard output carries one JSON report per line. The summary goes to standard error. Count the 27 combinations from three skews, three strategies and three seeds. Compare the speedup range, median write ratio and extra space. Pick one case where the cheapest read has an unattractive write cost. Calibrate a separate wall-time gate with repeated unchanged builds on comparable hardware before using timings to block releases.

## 8. Diagnose a real concurrency bug

Read [the two-buyer schedule](docs/CONCURRENCY.md) and [pg_lab.go](pg_lab.go). Use a dedicated lab database configured through `QUERYLAB_DSN` as described in the project setup. Run `go test -count=1 -v -run Inventory .`. Check which tests actually ran. The cancellation test needs a third connection for observation.

A transaction groups changes into a unit that commits or rolls back. PostgreSQL's multiversion concurrency control lets readers observe committed row versions while another transaction works. Under READ COMMITTED, a plain SELECT sees a statement snapshot. It does not reserve inventory. Both buyers can read 5 and decide to take 3. A writes 2. B waits for A to commit, then writes the same precomputed 2. The stock check passes even though six units were promised. The invariant is **remaining stock plus committed quantities equals initial stock**, with nonnegative remaining stock.

The candidate computes the subtraction in the UPDATE and includes a sufficient-stock predicate. After waiting, PostgreSQL rechecks that predicate against the new row version. An empty RETURNING result becomes `pgx.ErrNoRows`. B can commit without inserting a reservation. Try 20 units and two buyers taking 4 each. Explain how the stale strategy can still fail without overselling.

**Trace the Go coordination.**

- Each pgx connection owns one transaction. A goroutine runs B's write while A checks actual backend blocking. A sleep alone would give weak evidence. Find where the requested hold begins and what the reported wait includes.
- A mutex protects timestamp capture and append to the shared event slice. Closing the done channel signals completion. A receive observing closure makes the worker's earlier writes visible. Explain why reading its error before synchronization could race.
- Canceling the context asks B to stop. Deferred cleanup joins B before rolling back its transaction. Dropping the tables uses a separate bounded context because the original may already be canceled. Trace the test in [pg_lab_test.go](pg_lab_test.go) that cancels during a confirmed block and compares table names before and after.
- The plan comes from a separate rollback transaction. EXPLAIN ANALYZE executes the update. Locate actual rows and buffer hits in the JSON. Explain why this plan cannot measure time spent blocked in the two-buyer schedule.

**Advanced exercise.** Sketch SELECT FOR UPDATE as an alternative. Which read blocks? Redesign the schedule so the observer can still make progress. Then design retries for a serialization failure. Include a unique business request identifier to prevent double reservation if an acknowledgement is lost. Explain why a network timeout after commit differs from an explicit rollback.

## 9. Interview rehearsal

Close the editor. Answer each question aloud, then locate the exact evidence in the code.

1. **Why can a selective index lose?** Discuss table lookups, ordering, observed selectivity and the chosen plan. Explain why a low output count alone is weak evidence.
2. **Which columns make the feed index covering?** Reconstruct the SELECT list and explain why the explicit descending id also matters for ties.
3. **What does equal output prove?** Distinguish equivalence for one dataset from correctness for every legal input. Propose a fixture with a tie exactly at the limit.
4. **Why could fewer VM instructions take longer?** Discuss instruction costs, cache locality, timer noise and Go row conversion. Identify a measurement that could discriminate between two explanations.
5. **How would you build a CI regression gate?** Pin engine and generator versions, compare the same seeds and host class, reject changed results first, calibrate noise with repeated unchanged runs and require a meaningful absolute and relative regression across repetitions.
6. **What changes for PostgreSQL?** Identify server communication, planner statistics, MVCC visibility, buffer management, write-ahead logging and concurrent sessions as new variables. Design a fresh experiment before transferring any timing claim.
7. **What breaks when adding a second replica?** Explain the duplicated quota and benchmark slot. Sketch a bounded queue with admission control, job deadlines, crash recovery and isolated workers. Explain when the overhead becomes worthwhile.

Finish with a one-page engineering memo. Include the decision, workload mix, query and index, result equality evidence, raw samples, one plan observation, incremental bytes, estimated break-even and the strongest remaining objection. A reviewer should be able to rerun your settings and understand why different timings could still support the same decision.

## Connection pools and bounded concurrency

Read [pool.go](pool.go) and [the experiment protocol](docs/POOL.md). A client goroutine owns four sample slots. A start channel releases the clients together after each goroutine reaches the barrier. Explain why concurrent writes to separate slice elements are safe here, and why reading those elements before the wait group joins would race. Follow context cancellation from a failed query to clients waiting for a lease. Identify where the lease returns and why the pool closes after the clients exit.

1. Run eight clients with a 30 ms hold and two connections. Estimate the minimum completion time for 32 operations from the connection-seconds they need. Test again with four connections and explain how scheduler and network overhead affect the result.
2. Export both reports. Find the slowest checkout, then compare that operation's service time with the other samples. Recompute nearest-rank p95 at the sample count in the report. Explain why checkout p95 plus service p95 can differ from total p95.
3. Run the inventory transaction lab. Compare the blocked UPDATE with a pool checkout. Sketch how tracing or a database activity view would distinguish the two in your own service.
4. For interview practice, explain why a connection pool needs a maximum, how cancellation avoids leaking leases, why an arrival-rate benchmark can expose overload missed by a closed-loop test, and what metrics would justify changing your production pool size.

## Scheduled demand and deadline accounting

Start with [pool_paced.go](pool_paced.go) and [the paced protocol](docs/PACED.md). The scheduler alone writes schedule offsets, then hands each accepted sample to a single goroutine. The collector reads samples after those goroutines exit. Explain how the bounded channel limits admission and how a default select case changes the behaviour when every slot is occupied. Trace the absolute deadline from scheduled time to a checkout context with the remaining budget.

1. Draw 100 ms of arrivals at 200/s with one connection and a 30 ms service hold. Mark what blocks, expires and drops with four versus eight in-flight slots.
2. Compare on-time fraction and completed p95 in two exports. Explain how discarding slow requests can improve reported latency as fewer people receive a successful response.
3. Import a teammate's JSON and share a settings URL. Explain the distinction between replayable inputs, locally verified outputs and a reproducible wall-clock measurement.

## Covering indexes and PostgreSQL row versions

Trace [hot.go](hot.go) from the Go context to pgx session ownership, then inspect where the transaction reads volatile statistics and checks the fixture. Explain why pooling statements across different sessions would break this experiment. Compare the nested SELECT plans and explain why a covering index still might need heap visits. Predict how fillfactor 100 would change the HOT count in the narrow-index control, then test that prediction locally in a scratch checkout. [Experiment and evidence](docs/HOT.md)

## Go walkthrough: comparing two PostgreSQL queries

Start at investigateCLI in investigate.go. The flag parser opens a bounded, versioned manifest, while an environment variable supplies the database connection. Follow the signal-aware context through pgx.Connect, BeginTx, Query and QueryRow. The same deadline reaches each database call. Rollback and connection close use bounded cleanup independently of cancellation. One connection is deliberate because both variants need the same database snapshot, and concurrent execution would introduce contention into the comparison.

In measureQuery, RawValues belong to the current row. The code hashes them before advancing the cursor. Length prefixes keep values unambiguous, a special prefix distinguishes NULL, and column type IDs separate otherwise identical text from different types. The default folds row digests in observed order. An explicit unordered manifest sorts the digests before folding and retains duplicates. The columns are fingerprinted by label and PostgreSQL type OID. The stopwatch ends before sorting, and the separate EXPLAIN run measures plan work without contributing a client timing sample.

Exercise: reproduce the tenant-skew case, then change the candidate to count one extra row. Find where the runner withholds the report. Reverse result order and compare the default with explicit unordered mode. Explain why using unordered mode for a ranked page hides a bug. Compare rare and dominant tenant plans using their root shared buffers and scan nodes. Write down how you would preserve ordered API semantics in an extended manifest.

Interview practice: What does repeatable read hold constant, and what can still change between trials? When can pgx expose a server error only after rows are consumed or closed? Why does a read-only transaction fail as a public SQL sandbox? Which stage would you change to collect safe, longer concurrent workloads without claiming this paired design measures saturation?

Repeat the fingerprint exercise after changing the manifest from LF to CRLF, then after changing a SQL string or swapping two cases. Identify which edits change the canonical manifest identity. Read the [evaluation protocol](docs/EVALUATION.md) and score the two inbox cases before looking at the pilot results.
