# What distinguishes QueryLab

QueryLab turns database tuning into a repeatable hypothesis test. Choose an intervention, hold the scenario constant, verify the outcomes, inspect engine evidence and export enough detail for someone else to repeat the investigation.

| Investigation | Intervention | Verified condition | Mechanism |
| --- | --- | --- | --- |
| SQLite indexes | Change index layout | Same fixture and ordered result hashes | Statement counters, query plan and read/write/storage tradeoffs |
| PostgreSQL transactions | Change the update strategy | Reconcile committed reservations with available stock | Confirm a blocker from PostgreSQL and inspect measured event order |
| PostgreSQL pools | Change allowed leases | Same completed work and checked aggregate | Separate checkout from database service for each request |

The project's contribution is the combination of those methods in one bounded tool accessible from a browser and a Go codebase. The components are established techniques. The benchmark evidence supports claims about these tested conditions. It cannot establish global originality, production speedups, or sustained throughput.

[pgbench](https://www.postgresql.org/docs/current/pgbench.html) and [BenchBase](https://github.com/cmu-db/benchbase) offer broader workload generation. [PgBouncer](https://www.pgbouncer.org/usage.html) and [pgxpool](https://pkg.go.dev/github.com/jackc/pgx/v5/pgxpool) expose waiting and pool statistics. [pganalyze](https://pganalyze.com/docs/connections) helps investigate blocking in existing databases. QueryLab provides small, reproducible counterfactuals that make these mechanisms visible without connecting to a production database.

A practical evaluation is to give a developer two slow request traces, one with application checkout delay and one with a PostgreSQL blocker. Ask them to reproduce each mechanism, name the evidence that distinguishes them and explain a limitation of their conclusion. Compare time and accuracy with a script-only workflow. User testing remains open.
