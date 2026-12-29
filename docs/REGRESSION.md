# A repeatable SQLite regression check

Use an approved revision to create the reference and keep it unchanged while testing a proposed change.

```sh
go run . bench --record candidate.local.json
go run . bench --compare candidate.local.json
go run . bench --compare candidate.local.json --strategy tenant
```

The last command deliberately removes the order key. On the committed [reference](feed-reference.json), the compound feed query used 460 VM steps at all three seeds. The tenant strategy consumed 306,969, 306,431 and 305,788. The unchanged strategy passes, and the tenant strategy exceeds the 660-step limit three times.

The CLI returns nonzero for invalid evidence, execution errors and budget failures. A valid comparison document contains per-seed reports. Treat a missing document as an inconclusive failure. A new SQLite build needs a reviewed reference. Re-recording from the candidate during every CI run would hide regressions.

The checks cover source ID, compilation options, protocol, warm-up settings, schema, configuration, fixture and ordered result hashes. The VM budget permits 10% extra instructions or 200 extra steps, whichever is greater. This chosen tolerance can miss smaller changes. Exact counters cover one separate execution. An expensive opcode can affect runtime without increasing work counts. Review latency, storage and writes separately.

Use `go run . bench --replay report.json` for exported SQLite runs. Legacy protocol 1 reports have ordered result fingerprints. New reports also hash the full fixture in chunks of 5,000 rows. Both write paths now receive a rolled-back warm-up. Historical timings and sampled VM counts stay attached to the original report. Transaction experiments replay through browser History.
