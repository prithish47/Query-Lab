# Investigate PostgreSQL connection pressure

A slow request can wait before PostgreSQL receives any SQL. This experiment separates client-side checkout time from service time after checkout. Compare a one-connection Go pool with two or four connections on the same PostgreSQL server.

## Run

Open **Pools**, start with eight clients and a 30 ms hold, then repeat with two and four connections. Compare checkout p95, service p95 and completed operations per second. Export the full report or replay it from browser History. In a shell with QUERYLAB_DSN set for a dedicated lab instance, use:

```sh
go run . pool --workers 8 --pool-size 4 --work-ms 30 > pool.local.json
go run . pool --replay pool.local.json
```

The CLI creates fresh trials from the exported settings. Run it on an idle instance, outside other QueryLab requests. HTTP runs share the same admission slot as the index and transaction investigations.

## Benchmark protocol

- Four or eight client goroutines issue four operations each, serially within each client. They launch from a shared barrier. This is a finite closed-loop batch. Slow requests reduce the offered rate, and there is no external arrival queue.
- Each variant uses a separately prewarmed pgxpool. Every physical connection executes the workload's statement before measurement. The whole experiment holds at most five pooled connections. Three paired rounds alternate the execution order as AB, BA, AB. With an odd round count A still starts first more often.
- An operation checks out a connection, executes a read-only statement with a fixed aggregate and a synthetic server-side sleep, and returns the lease. The server must return 500500 on every operation. QueryLab withholds the report after errors or incomplete work.
- Checkout includes Go scheduling and the acquisition call. Service includes the client round trip, SQL execution and release as measured at the application boundary. The harness records monotonic durations. See each trial's raw samples in the export.
- Throughput is the median of three completed-batch rates. Percentiles use nearest rank over the samples for each variant, with 48 or 96 observations per variant. Reported p95 describes this sample. The controlled hold is a minimum and OS timer resolution can add delay. [PostgreSQL sleep](https://www.postgresql.org/docs/current/functions-datetime.html#FUNCTIONS-DATETIME-DELAY)

## Interpret the results

Hold time represents occupied server connections. It deliberately limits service speed while using little CPU. More connections can overlap the hold and reduce checkout delay. A production workload may instead saturate CPU, disks or locks as concurrency rises. Use your own representative load, a stable offered arrival rate and server monitoring to choose a production pool size.

Compare the results with the Transaction lab. An outstanding UPDATE there waits **inside PostgreSQL** on a row lock. In the Pool lab a request can wait **in Go** before PostgreSQL sees it. The two measurements need separate instrumentation and different remedies.

Read [the Go code](../pool.go), [pgxpool’s API](https://pkg.go.dev/github.com/jackc/pgx/v5/pgxpool) and [pgbench’s scheduled load semantics](https://www.postgresql.org/docs/current/pgbench.html) to distinguish this controlled experiment from sustained production load generation.

## Recorded evidence

These measurements use local PostgreSQL 16.2, eight clients and a 30 ms hold. Throughput is operations per second. Checkout and service are p95 in milliseconds. The last row replays the exported four-connection settings. [Raw reports](pool-evidence.json)

| Candidate connections | Baseline → candidate throughput | Checkout p95 | Service p95 |
| --- | --- | --- | --- |
| 2 | 30.27 → 60.32 | 245.57 → 112.45 | 44.33 → 34.72 |
| 4 | 30.32 → 120.35 | 234.31 → 34.50 | 34.67 → 34.66 |
| 4, replay | 29.12 → 121.86 | 252.77 → 34.34 | 45.75 → 34.32 |

The largest shift was in lease acquisition. Service varied between runs, even in the single-connection control. Timing variation includes scheduling and transport effects. Each variant completed 96 checked operations in every comparison.
