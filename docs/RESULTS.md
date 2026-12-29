# Index sensitivity study · 29 December 2026

Local Windows run, Python 3.15.2, SQLite 3.53.4, protocol 1. [Full JSON Lines reports](feed.jsonl) include plans, inputs, result digests, software versions and raw samples. Reproduce with `python study.py`. Run order is fixed across configurations. Timing drift and other programs can affect results.

50,000 orders, newest 50 for tenant 1, seeds 42 / 123 / 987. Read ratios are baseline median divided by candidate median, shown as the range across seeds. Write ratios are candidate divided by baseline for 200 inserts, summarized by the median across seeds. Extra KiB use the median allocation difference.

| Share | Index | Read speedup × | Write cost × | Extra KiB |
|---|---|---:|---:|---:|
| 10% | tenant | 1.26–1.27 | 3.33 | 456 |
| 10% | compound | 50.25–61.36 | 5.29 | 872 |
| 10% | covering | 65.18–78.81 | 5.21 | 1180 |
| 50% | tenant | 0.83–0.87 | 2.34 | 436 |
| 50% | compound | 74.93–156.91 | 2.92 | 852 |
| 50% | covering | 141.54–176.18 | 3.27 | 1160 |
| 90% | tenant | 0.74–0.90 | 1.69 | 420 |
| 90% | compound | 139.76–206.56 | 2.08 | 832 |
| 90% | covering | 215.34–239.75 | 2.19 | 1140 |

At 90% share the tenant index retains the temporary sort and visits most rows through the index. In this sample it loses on both reads and inserts. The compound key already supplies the requested order, enabling an early stop. Its estimated VM work was 500 across all nine runs. Covering stores more payload and saves table visits. The marginal time saved per read can be tiny even when the ratio looks impressive. Compare absolute milliseconds before spending extra storage.

## Engineering log

- Chose a fixed input vocabulary and private database pairs to keep execution affordable and reproducible. [Research](RESEARCH.md) records alternatives and a proposed user study.
- Verified the workload matrix at two skew extremes, a deliberately mismatched result, rollback, invalid input, quota expiry, saturation and timeout recovery. Tests use actual SQLite and synthetic WSGI requests.
- Repeated the 200K revenue covering configuration at 90% share and seed 42 three times sequentially. Local engine runs took 2.00, 1.87 and 1.82 seconds with identical output fingerprints. This measures elapsed time only. Check peak container memory on Arm before releasing.
- Edge exercised the initial run, pending queue with covering index, history replay and JSON export. The export replayed via CLI. At 375 CSS pixels the page width matched the viewport.
- Two overlapping 200K HTTP requests returned 200 and 409 while the health endpoint reported busy. The 2,000-step CLI gate accepted the exported compound feed run and rejected a tenant-only run with exit code 1.
- Docker Desktop's Linux engine was unavailable locally. OCI capacity, container resource ceilings, proxy behavior and public load remain open. CI is configured and awaits a hosted run. The guided workflow still needs the developer study described in the research notes.
