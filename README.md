# QueryLab · Index lab

Which index would you keep if one tenant grew from 10% to 90% of your orders?

QueryLab runs the same query against two private SQLite databases cloned from one seeded dataset. It checks ordered results before reporting a speedup. Inspect the plans, see every trial, then change the read/write mix to estimate when the index pays for itself.

![Measured SQLite comparison in QueryLab](docs/lab.png)

## Run locally

Use Python 3.13 or newer with SQLite. From the checkout in PowerShell run

```powershell
python -m venv .venv
.\.venv\Scripts\python -m pip install -r requirements.txt
.\.venv\Scripts\python app.py
```

Open [localhost](http://127.0.0.1:8000). The page runs a 50,000-row comparison on load. Results stay in the current browser's history for up to 20 runs. Export a report to keep it longer. On this Windows installation, [Start QueryLab.cmd](Start%20QueryLab.cmd) also supports the locally installed dependencies.

## Five-minute investigation

1. Choose **Recent orders**, **Tenant only**, 10% share, seed 42. Inspect the candidate plan. Does it still sort?
2. Rerun at 90%. Compare median reads, insert cost and VM steps. Restore the first result from History.
3. Try Compound and Covering at the same share. Set reads per 200 inserts to zero, then ten. Explain the change in projected payoff.
4. Switch to Pending queue or Revenue by status. Predict which columns the query needs before inspecting its DDL.

The [27-run study](docs/RESULTS.md) includes a case where the index hurts reads. See the [learning guide](LEARNING_GUIDE.md) for exercises and code walkthroughs.

## Replay and test

Use the virtual environment's Python for tests. The benchmark CLI uses only the standard library.

```powershell
.\.venv\Scripts\python -m unittest -v
python bench.py --max-steps 2000
python bench.py --replay querylab-feed-42.json --strategy covering
python study.py --scenario feed > feed.local.json
```

The replay command expects an exported report in the current directory. It checks the result fingerprint and optionally enforces a VM work budget. The standalone CLI defaults to 50% share to stress a less selective query. The study writes one JSON object per line and a Markdown table to stderr. Run it separately from interactive benchmarks.

## How it works

- [Browser](static/app.js) sends five settings as JSON to POST /api/run. [Bottle and Waitress](app.py) validate the request, admit one experiment at a time and limit starts to 30 per rolling minute globally. GET /health reports slot occupancy.
- [Engine](engine.py) generates 10K, 50K or 200K orders. One tenant gets 10%, 50% or 90% probability. The other 100 split the balance. The generator includes timestamp ties, arrival jitter and uneven status frequency. These are synthetic assumptions.
- Both databases run ANALYZE. Only the candidate gets a secondary index. Each side performs a correctness read and a separate instrumented read. Eight alternating pairs time execution through full fetch. Eight further pairs time identical 200-row batches inside transactions, excluding begin and rollback. Both connections close after each experiment.
- Allocated pages include metadata. VM estimates use 100-instruction intervals. The payoff calculation subtracts the extra batch cost from the read savings and divides build time by a positive net saving. The model assumes linear costs and a fixed data distribution.

## Scope and release status

The local lab supports reviewed statements and bounded choices. SQLite in memory omits durable writes, network costs and multi-session contention. A process-wide lock reduces interference and intentionally limits throughput. Checkpoints enforce a cooperative 15-second deadline. A hard kill boundary, larger workloads, arbitrary SQL, PostgreSQL and production trace capture require separate engineering.

[Competitive research and acceptance criteria](docs/RESEARCH.md) · [Evidence and remaining work](docs/RESULTS.md) · [OCI staging and recovery](docs/OPERATIONS.md) · [CI checks](.github/workflows/check.yml)

The container and public deployment still require staging validation. No third-party API keys are needed.
