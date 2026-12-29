# Diagnose overload with scheduled arrivals

Closed-loop experiments answer how quickly a fixed population completes work. When service slows, those clients send fewer requests. The paced workload answers how many requests meet a deadline when demand follows the same external schedule.

Run the Pools lab with **Paced**, eight slots, 30 ms delay, 100 arrivals/s and a 100 ms deadline. Compare one connection with four connections. Repeat at 200 arrivals/s. The larger pool can overlap the delay, but finite service capacity and bounded in-flight work still matter.

```sh
go run . pool --workers 8 --pool-size 4 --work-ms 30 --rate 100 --deadline-ms 100 > paced.local.json
go run . pool --replay paced.local.json
```

Each of three paired trials offers 32 equally spaced arrivals to each side. The scheduler uses absolute offsets and records dispatch lag. An arrival drops if no client slot is free. If its deadline elapses before service starts, it expires. The pool wait uses the time remaining in the original budget. Once a query enters service, it completes and checks its result. Late completion stays visible without introducing cancellation and connection churn into the measured SQL.

The sum of on-time, late, expired and dropped arrivals must equal the offered count. Completed-request p95 conditions on surviving the queue. Use on-time completions divided by offered arrivals as the primary outcome, and keep completed throughput and goodput separate. Use raw dispatch lag to detect client-side scheduling noise. Each rate denominator includes at least the scheduled interval and extends through the final drain. No inference about long-running stability follows from 32 arrivals. [pgbench scheduled load](https://www.postgresql.org/docs/current/pgbench.html) · [Open and closed workload models](https://grafana.com/docs/k6/latest/using-k6/scenarios/concepts/open-vs-closed/)

## Local PostgreSQL 16.2 evidence

Configuration held fixed at eight slots, four candidate connections, 30 ms synthetic service hold and a 100 ms deadline. Each pair offered 96 arrivals. The numbers show on-time completions. At 200 arrivals/s the four-connection pool dropped 26 arrivals even as all 70 completed requests met their deadline.

| Offered per second | One connection | Four connections |
| --- | ---: | ---: |
| 40 | 28 / 96 | 96 / 96 |
| 100 | 10 / 96 | 96 / 96 |
| 200 | 13 / 96 | 70 / 96 |

The single-connection result is non-monotonic across these finite batches. Treat individual counts as observations, repeat runs to check variability and inspect the rejected-arrival categories before interpreting the tail. [Raw reports](paced-evidence.json)

## Review and priorities

- A backend developer needs a reproducible connection budget and deadline investigation. Report who waited, who never started and who finished too late.
- A database engineer needs engine evidence with careful scope. Sleep-driven load isolates connection occupancy. It leaves CPU, disk and lock saturation for production-like workloads. The dedicated HOT investigation demonstrates an engine-level optimization tradeoff with real query plans and counters.
- A returning user needs to share their starting point and compare it locally. Share settings links for configuration alone and JSON for historical evidence. Imported findings have user-supplied provenance. Replay creates new evidence and SQLite compares result and fixture fingerprints when available.
- An interviewer should be able to falsify each claim. Raw arrivals, deadlines, outcomes and the code make the accounting testable. A benchmark with real application data or a longer soak still belongs on a dedicated test server. QueryLab currently accepts bounded, parameterized scenarios.
