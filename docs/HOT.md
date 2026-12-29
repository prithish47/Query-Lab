# When a covering index makes updates more expensive

A PostgreSQL heap-only tuple (HOT) update can avoid adding new index entries when the update changes no index-referenced columns and the replacement row version fits on the same heap page. An INCLUDE column participates in that decision even when it serves only as read payload. [PostgreSQL HOT updates](https://www.postgresql.org/docs/current/storage-hot.html)

Run the investigation on a dedicated PostgreSQL test database with QUERYLAB_DSN and temporary-table permission.

```sh
go run . hot --rows 10000 > hot.local.json
```

Both variants load the same temporary fixture at fillfactor 70. One index stores tenant only, and the other includes the mutable payload. VACUUM ANALYZE before each read gives the planner visibility information needed for an index-only scan. Each run changes one in five rows. Transaction-local statistics count the actual changed and HOT rows while the experiment's transaction is still open. The code checks every updated row against the fixture oracle. [Index-only scans and visibility](https://www.postgresql.org/docs/current/indexes-index-only-scans.html) · [PostgreSQL statistics](https://www.postgresql.org/docs/current/monitoring-stats.html)

On local PostgreSQL 16.2, the narrow index occupied 88 KiB and permitted HOT for all 2,000 updates. The covering index occupied 240 KiB and permitted zero HOT updates. On the verified 100-row read, PostgreSQL selected a bitmap heap scan with the narrow index and an index-only scan with zero heap fetches with the covering one. Both plans also sorted the output. [Raw execution plans and counters](hot-evidence.json)

The read was measured after vacuum and before the updates. A write-heavy production table can have fewer all-visible pages. Fillfactor, tuple width and index implementation affect the measured tradeoff. Temporary relations isolate cleanup and use local buffers, so the WAL figures cannot estimate durable writes. Compare work and plan shape. Elapsed figures are one instrumented execution per side. [EXPLAIN options and overhead](https://www.postgresql.org/docs/current/sql-explain.html)
