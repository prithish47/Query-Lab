# Two buyers, one inventory row

The inventory lab tests a correctness property under a forced schedule. Two buyers read the same starting stock and request equal quantities. Each successful reservation must reduce available stock exactly once. The experiment counts committed reservation records independently of the stock value.

## Before running

Use a dedicated disposable PostgreSQL database. Configure the server environment variable `QUERYLAB_DSN` for a role with CONNECT and USAGE/CREATE on its own private schema. Make that schema the first entry in the role's search path. Use a direct connection or session pooling. The experiment needs two distinct, stable PostgreSQL backend sessions. Keep credentials outside the repository. The report includes the schema name and PostgreSQL version.

The Go implementation uses pgx v5. Each run uses two regular tables named `ql_stock_<random hex>` and `ql_reservations_<random hex>`. PostgreSQL temporary tables are private to one session. The worker quotes identifiers, binds values and drops its own pair using a deferred cleanup with an independent deadline. A hard process kill, a database restart or a lost connection can bypass cleanup. Inspect the dedicated schema after abnormal exits and reclaim orphaned tables during maintenance with the lab idle. Repeated DDL also creates catalog maintenance work. This setup targets occasional experiments.

## Predict the outcome

Use the following request with the local run endpoint. Each buyer requests three units.

```json
{"scenario":"inventory","stock":5,"quantity":3,"hold_ms":200}
```

The table shows expected outcomes derived from the schedule. Compare these predictions with the actual report.

| Starting stock | Per buyer | Stale assignment, reservations / final stock | Conditional decrement, reservations / final stock |
| ---: | ---: | ---: | ---: |
| 1 | 1 | 2 / 0 | 1 / 0 |
| 5 | 3 | 2 / 2 | 1 / 2 |
| 20 | 4 | 2 / 16 | 2 / 12 |

The first two examples end with equal stock across strategies. A check constraint preventing negative stock accepts all six outcomes. The ledger exposes the error. In the last example there is enough stock, yet the first strategy still loses a decrement. Verify both conditions after each pair of commits.

```text
final stock = initial stock − sum(committed reservation quantities)
final stock ≥ 0
```

## Walk the schedule in pg_lab.go

1. `inventory` opens two direct connections. Each holds a separate READ COMMITTED transaction. A single connection would put both buyers inside the same database session.
2. `trial` resets both tables. A and B independently select stock before either buyer writes. A updates the row and writes its reservation inside an open transaction.
3. A goroutine issues B's update. A polls `pg_blocking_pids` for B's backend PID and verifies A appears in the result. Only then does the requested hold interval begin. The trial fails if the block cannot be confirmed within two seconds. Frequent polling has overhead, so this is a narrow diagnostic window. [PostgreSQL system information functions](https://www.postgresql.org/docs/current/functions-info.html)
4. A commits. PostgreSQL rechecks B's predicate against the latest committed row. In the baseline, the predicate only checks the product identifier. Both clients computed the same absolute replacement value before waiting. In the candidate, PostgreSQL evaluates `stock >= quantity` and computes the decrement on the current row. When insufficient units remain, UPDATE RETURNING yields no row, so the application skips the ledger insert. [Transaction isolation](https://www.postgresql.org/docs/current/transaction-iso.html)
5. B commits its transaction even if the reservation was rejected. After both commits the worker reads stock and aggregates the ledger. A transaction commit and a successful purchase are different events.

## Evidence and limits

- `events[].ms` uses a monotonic client clock relative to the start of each trial. B's `wait_ms` covers the UPDATE round trip, including scheduling, network and execution. The separate blocking observation establishes a real wait. A's commit acknowledgement can arrive after B sees its update return.
- `plan` comes from a separate, uncontended `EXPLAIN (ANALYZE, BUFFERS, FORMAT JSON)` of the same statement in a transaction forced to roll back. ANALYZE executes the write. Rollback restores logical data but cache state and physical work can persist. Buffer hits count accesses to resident blocks. The plan does not measure the contested execution. [PostgreSQL EXPLAIN](https://www.postgresql.org/docs/current/sql-explain.html)
- Session limits cover lock waits (4 s), statements (5 s) and idle transactions (8 s). Connections have a three-second setup deadline. A canceled experiment waits for B's goroutine to exit before rolling back either transaction. [PostgreSQL client settings](https://www.postgresql.org/docs/current/runtime-config-client.html)
- This schedule explains one row under READ COMMITTED. Multi-row constraints, deadlock handling, retry idempotency and stronger isolation need their own experiments. For sustained load, [pgbench](https://www.postgresql.org/docs/current/pgbench.html) provides concurrent clients, custom scripts and transaction statistics. A single forced encounter cannot establish production throughput.

## Exercises

1. Run the last row of the table with hold intervals of 50 ms and 500 ms. Identify which observations depend on the scheduler and which should be invariant.
2. Find the smallest integer quantity at stock 5 that forces rejection. Explain why the stale strategy still fails the invariant at quantity 1.
3. Sketch an alternative using SELECT FOR UPDATE before the application calculates the replacement. Mark the new blocking point. Explain why the current schedule would time out waiting for the second read and how to redesign the observer.
