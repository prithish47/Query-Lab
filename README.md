# QueryLab

A Go database performance testing platform for investigating SQLite query plans, PostgreSQL row locks and connection-pool queueing. Change one decision, inspect what the engine actually did, and replay the evidence.

![QueryLab recorded connection pressure experiment](docs/home.png)

At the entry page, switch between one and four connections and change the arrival rate. Each strand represents one arrival from a [recorded PostgreSQL run](docs/PACED.md). The curves illustrate outcome groups. Use **Compare pools** to load both variants in the lab and run them on your machine. Open `/lab` directly for the workspace.

The screenshots below show fresh SQLite and PostgreSQL runs captured from the local workbench.

## Can two buyers reserve the last unit?

Both buyers read stock 1. The first buyer writes and holds a row lock. The second buyer tries to write while the first transaction is open. QueryLab checks the blocker inside PostgreSQL, records both timelines and reconciles committed reservations with the stock balance. Compare stale application arithmetic with an atomic, conditional UPDATE under Read Committed.

![Transaction workbench with measured reservation outcomes and session timelines](docs/transactions.png)

## Which index earns its keep?

Compare three index strategies across recent orders, pending work and revenue aggregation. Change tenant share from 10% to 90%. Predict whether a tenant-only index can still pay for itself. Inspect eight alternating pairs, native SQLite VM work, sort and full-scan counters, build cost and insert overhead. Adjust the read/write mix to estimate payback.

![Index workbench with paired SQLite read trials and write and storage costs](docs/lab.png)

## Where is the request waiting?

The Pools lab holds the database operation and client count fixed while changing how many connections Go can lease. Compare checkout, service and total latency, then replay the report with the CLI. Use the Transaction lab to contrast that with a wait inside PostgreSQL. [Protocol and commands](docs/POOL.md)

![Paced PostgreSQL pool investigation with exact deadline and drop outcomes](docs/pools.png)

## Repeat an investigation

Share a settings link to let someone reproduce the configuration without starting work on page load. Share an exported JSON report to let them inspect historical evidence in History, then replay it locally. Imported reports carry a provenance label.

- [Scheduled overload](docs/PACED.md) shows why completed-request latency can hide rejected demand.
- [PostgreSQL HOT](docs/HOT.md) compares a covering index's read plan against its update and storage costs.

## Run

Use the Go version in [go.mod](go.mod). The executable embeds its browser assets and SQLite. The index lab works offline after the build.

```sh
go build -o querylab .
./querylab serve
```

Open [port 8000](http://127.0.0.1:8000). For the PostgreSQL labs use a PostgreSQL installation with initdb and pg_ctl available to an unprivileged local account. Supply its binary directory to start a fresh disposable cluster and [open port 8010](http://127.0.0.1:8010).

```sh
./querylab local --bin /usr/lib/postgresql/17/bin
```

Windows example in PowerShell

```powershell
go build -o querylab.exe .
.\querylab.exe local --bin 'C:\Program Files\PostgreSQL\17\bin'
```

Stop with Ctrl+C. The local launcher provisions a restricted role and loopback-only database. The disposable cluster is removed on clean shutdown. For an existing **dedicated experimental database**, configure QUERYLAB_DSN as described in [the transaction guide](docs/CONCURRENCY.md) and use serve. The lab creates and drops tables. Browser history retains the last 20 runs locally. Export JSON to preserve a report.

## Reproduce and challenge the evidence

```sh
go test -count=1 ./...
go vet ./...
go run . bench --compare docs/feed-reference.json
go run . bench --compare docs/feed-reference.json --strategy tenant
go run . study --scenario feed > study.jsonl
```

The fourth command intentionally fails the VM work budget. Live transaction tests require QUERYLAB_DSN. CI includes PostgreSQL and the Go race detector. Rebuild the executable after editing embedded assets.

| Investigation | What to inspect |
| --- | --- |
| [What distinguishes QueryLab](docs/NOVELTY.md) | Reproducible comparisons, verified outcomes and engine evidence |
| [Go learning guide](LEARNING_GUIDE.md) | Code walkthroughs, exercises and interview questions |
| [Regression checks](docs/REGRESSION.md) | Three-seed controls and replay across releases |
| [Transaction internals](docs/CONCURRENCY.md) | Lock evidence, plans and consistency |
| [Engineering record](docs/MIGRATION.md) | Architecture, benchmark corrections and resource measurements |
| [Deployment](docs/OPERATIONS.md) | Isolation, OCI staging and failure recovery |
| [Research](docs/RESEARCH.md) | Competitors, product rationale and acceptance criteria |
| [First release study](docs/RESULTS.md) | Original Python evidence, preserved at tag v1.0.0 |

The web API accepts a fixed experiment vocabulary. Measurements cover synthetic data, warm SQLite reads and a controlled two-session PostgreSQL schedule. Production load, arbitrary SQL, multi-row anomalies and public capacity require separate validation.

## Investigate your own PostgreSQL query

Run a local, correctness-checked comparison of two SQL statements on a disposable database. Use parameter cases to test when a rewrite helps and see the raw timings and actual execution plans. Start with the [tenant-skew investigation](docs/INVESTIGATE.md).

See [DESIGN.md](DESIGN.md) for the workbench layout, visualization conventions and accessibility guidance.
