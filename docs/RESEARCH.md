# QueryLab product research and evaluation design

## The decision a user needs to make

“Should I pay for this index?” depends on which values people query, how often records change and how much space the deployment can spare. A plan can explain a change in access path. A stopwatch can tell us how fast one execution went. Neither observation alone answers the question. QueryLab should make it easy to vary one assumption and see whether the original decision still holds.

Example investigation for a developer reviewing an index proposal

1. Run a selective lookup. Predict whether the candidate will still need a sort.
2. Inspect the plan, execution work and distribution of elapsed times. Check that both strategies produce the same answer.
3. Repeat at a larger scale or with a different distribution. Compare index space and insert expense. Identify a workload for which the candidate would be a poor investment.

The repeat-use hypothesis is that a developer will return when the workload assumptions change. Test it with five developers. Give each a read-heavy and a write-heavy scenario. Aim for four to explain a decision for both scenarios within ten minutes, citing at least two measurements and one limit of the experiment. This is a proposed study. User demand remains unverified.

## Competitive evidence

These observations come from public product documentation. Each comparison covers the documented workflow. No head-to-head performance tests were conducted.

| Existing tool | What it already does well | Implication for QueryLab |
| --- | --- | --- |
| [db<>fiddle](https://dbfiddle.uk/) | Share small executable SQL examples across many engines and versions. | Engine count is a weak reason to switch. Make the repeated comparison as easy as running one example. |
| [pgMustard](https://www.pgmustard.com/getting-a-query-plan) | Helps users interpret a PostgreSQL execution plan collected from their database. | Start before a user has a database. Generate the data and run both alternatives with the same inputs. |
| [PostgresAI DBLab](https://postgres.ai/products/how-it-works) | Creates writable, copy-on-write clones using an existing PostgreSQL dataset and storage infrastructure. | Clones have much better production fidelity when available. A self-contained synthetic lab removes the need to obtain customer records or provision that infrastructure. |
| [BenchBase](https://github.com/cmu-db/benchbase) | Runs multi-engine JDBC workloads with configurable transaction mixes, arrival rates and latency logging. | Use this category for serious contention studies. For an individual index decision, expose the exact query, plan and cost of maintaining the index together. |
| [pgbench](https://www.postgresql.org/docs/current/pgbench.htm) | Supports custom scripts, random seeds, concurrent clients and detailed metrics. Its manual warns that repeating the same inputs can hide variability. | Reuse a seed within a pair for fairness. Vary seeds across independent runs to challenge the finding. |

The differentiation to test is a guided, inspectable experiment that reconciles correctness, elapsed time, engine work and maintenance cost in one report. Each component has precedent. The product earns its place if users can challenge a conclusion without writing a benchmark harness.

## Feasibility and scope

SQLite gives each experiment a real optimizer, B-trees and a virtual machine without provisioning a database service per visitor. A compound index can satisfy a filter and deliver rows in order. A covering index can remove table lookups at the expense of storing extra values. These are testable hypotheses, and the cost-based planner may choose another path. [SQLite query planner](https://www.sqlite.org/queryplanner.html)

Choose bounded scenarios with predefined statements for public access. Let people select meaningful variables such as scale or selectivity. Server-side validation, admission control and execution limits are essential because even a legitimate experiment costs CPU and memory. An arbitrary SQL endpoint would require a separate isolation design. A million-row option must earn its place through peak-memory and runtime measurements on the intended host.

Transfer the experimental method to other engines. Re-measure any proposed production change with that engine, its statistics, data distribution, concurrency and storage. A warmed embedded database cannot predict a remote service's network, lock waits or durable commit latency.

## Acceptance criteria for the first release

Treat these as verification targets. A passing result requires a corresponding test or recorded experiment.

| Property | Check |
| --- | --- |
| Controlled comparison | Hold the dataset, bound parameters and requested results constant. Use a baseline without the candidate index. Keep setup and diagnostic work outside timed reads. |
| Correctness | Compare complete results, including duplicates and deterministic tie ordering for limited queries. A deliberately mismatched result must prevent a speedup claim. |
| Repeatability | Two runs with the same seed, scale and software should reproduce the result fingerprint. Preserve the inputs and SQLite version. Wall-clock times can differ. |
| Timing | Warm both paths, alternate which runs first, retain at least five measured samples per path and recompute both medians from the raw samples. Time through fetching the last row. |
| Mechanism | Expose both plans and an independent estimate of VM work. For a selective indexed case, demonstrate less work than the baseline. Allow the candidate to lose elsewhere. |
| Cost | Record allocated database size and time an equal write batch on both paths. Explain transaction boundaries and whether data reaches durable storage. |
| Isolation | Reject inputs beyond configured bounds before generation. Saturate the worker limit, verify bounded admission and confirm a subsequent valid run succeeds after an error. |

## Interpretation traps

- A plan detail such as a temporary B-tree can explain sorting. Plan text varies across SQLite releases. Preserve the raw details and treat annotations as hints. [EXPLAIN QUERY PLAN](https://sqlite.org/eqp.html)
- A progress callback fires at approximate instruction intervals and may include preparation. Count callbacks in a separate diagnostic execution. Zero callbacks at a coarse interval give no evidence that the query did zero work. [SQLite progress handler](https://sqlite.org/c3ref/progress_handler.html)
- Database page count times page size measures logical allocated bytes. Free pages, metadata and rounding can affect the delta. Do not label it exact index payload or process memory. [SQLite pragmas](https://sqlite.org/pragma.html#pragma_page_count)
- Estimate the workload break-even point only when reads improve and writes get slower. If a batch of 100 inserts costs 2 ms extra and each read saves 0.1 ms, 20 reads per 100 inserts offset that expense. These numbers illustrate arithmetic only. Build time, storage, mixed-load effects and measurement noise can change the decision.
- A small warm sample supports exploration. Before using CI to block a merge, collect repeated unchanged runs on a stable runner, estimate the false-alarm rate, then introduce a known regression and measure detection. A hosted demo's elapsed times are poor universal thresholds.
