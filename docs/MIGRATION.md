# From stopwatch to reproducible investigation

## Engineering record · 29 December 2026

The first release at v1.0.0 contains the runnable Python implementation, original tests and 27 reports. The current executable uses Go for HTTP, command-line work, generation, timing and database orchestration. Git history is the frozen reference. The original [study](RESULTS.md) describes that release.

### Why these two experiments belong together

An optimization has a correctness precondition. The index lab rejects divergent ordered results before reporting speedup. The transaction lab deliberately violates an inventory invariant and displays the violation. A faster incorrect write should lose the investigation. In each case the workflow holds inputs constant, changes one decision, inspects engine evidence and preserves the configuration for replay.

A pgbench script can drive far more sessions, and EXPLAIN tools can visualize larger plans. The differentiator here is a reproducible conflict with a verified blocker and an independent ledger. The measured plan comes from a separate rolled-back UPDATE. Read [the experiment protocol](CONCURRENCY.md) before interpreting timings. Developer demand still needs the study proposed in [research](RESEARCH.md).

### Review findings and decisions

- A new pseudorandom generator would have changed the data behind old seeds. The Go fixture reproduces CPython integer seeding and rejection sampling for the supported range. Golden tests compare real Python result fingerprints across nine cases. A saved 50K report also replays.
- The previous progress handler sampled every 100 instructions. The Go SQLite binding exposes exact statement counters. Read times include fetching all rows. Each side now warms its INSERT independently and checks batch size before rollback. A Windows run initially produced zero medians and an infinite ratio. QueryPerformanceCounter resolved the sub-millisecond intervals. See [the clock implementation](../clock_windows.go).
- Go net/http serves embedded assets and a strict JSON vocabulary. One slot protects measurement quality and rejects overlap immediately. SQLite runs in a child with its own heap, a context deadline and no database DSN. PostgreSQL runs in the server so cancellation can unwind transactions. One goroutine owns the blocked UPDATE. Its caller joins it before touching the same connection again.
- A third observer in the PostgreSQL integration test cancels during a confirmed block. The test compares schema contents before and after cancellation. A host crash can still strand tables. Separate database credentials and maintenance checks remain necessary.
- A single in-memory quota is easy to operate on one small instance but offers no visitor fairness. Scaling horizontally requires shared admission or a separate bounded worker pool. The current health endpoint reports configuration and counters, not database reachability.

### Resource measurements

[Raw Windows samples](go-capacity.json) cover three sequential HTTP requests per case with the Go application and its local PostgreSQL 16.2 test cluster running. A separate observer polled resident working sets roughly every 50 ms, filtering executables to the test directory and summing the server and child processes by executable. Elapsed times come from the API. Samples can miss spikes and shared pages may be counted multiple times. These are observed maxima, not container budgets.

| Case | Duration ms | Peak Go MiB | Peak PostgreSQL MiB |
| --- | ---: | ---: | ---: |
| One unit, 500 ms hold per strategy | 1126–1150 | 17.04 | 72.01 |
| 200K feed, 90% share, covering | 1341–1514 | 78.70 | 47.55 |
| 200K revenue, 90% share, covering | 2255–2298 | 79.56 | 47.56 |

The Linux Arm64 executable cross-compiled with CGO disabled. The local Linux Docker daemon was unavailable. Container and OCI validation, a long-running memory study, shared-host contention and externally reachable rate controls remain release gates. The portable PostgreSQL binary is a local test fixture only. Use a maintained, patched release for staging.
