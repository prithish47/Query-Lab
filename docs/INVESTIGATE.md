# Investigate a PostgreSQL query rewrite

QueryLab is most useful where developers already have a plausible explanation for a regression and need a repeatable way to test it. PostgreSQL's pg_stat_statements helps find expensive queries. pgbench runs custom transaction workloads with realistic load schedules. pganalyze Workbooks compare execution plans and parameter variants. HypoPG screens hypothetical indexes through planner estimates. QueryLab's contribution here is a small, versionable experiment that runs both rewrites against one snapshot, checks their answers and emits execution evidence in one command.

- [pg_stat_statements](https://www.postgresql.org/docs/current/pgstatstatements.html)
- [pgbench](https://www.postgresql.org/docs/current/pgbench.html)
- [pganalyze Workbooks](https://pganalyze.com/docs/workbooks)
- [HypoPG hypothetical indexes](https://hypopg.readthedocs.io/en/rel1_stable/hypothetical_indexes.html)

## Reproduce the tenant-skew case

Create a dedicated disposable database with a restricted login and an owned schema. Set QUERYLAB_INVESTIGATION_DSN in your local environment to that database. The fixture script creates a table and an index and should be run once on a fresh database.

~~~sh
psql -d "$QUERYLAB_INVESTIGATION_DSN" -v ON_ERROR_STOP=1 -f testdata/tenant-skew.sql
go run . investigate --manifest testdata/tenant-skew.json > tenant-skew.local.json
~~~

The hypothesis is that removing arithmetic from the indexed tenant predicate unlocks an index path for a rare value. Both statements aggregate the same rows and use the same index, fixture and parameter values. The dominant tenant offers a control: can the rewrite help when it needs almost every row?

To investigate your own case, copy the manifest and replace the two statements, the hypothesis and case labels. Supply parameters as text or JSON null and use explicit PostgreSQL casts. Keep the fixture or sanitized setup instructions beside the manifest so a reviewer can recreate the database. The command accepts one trusted row-returning statement per variant. The public HTTP API retains its fixed experiment catalogue.

## Read the evidence

- A repeatable-read, read-only transaction pins one snapshot. Measured executions must yield the same named, typed rows within each case. The default comparison preserves row sequence. Use deterministic ORDER BY with a unique tie-break for ordered contracts. Set result_order to unordered only when row sequence is irrelevant. Both modes retain duplicates and distinguish null from empty text. These checks cover only observed executions and supplied parameters. EXPLAIN executes separately.
- One warmup per side is followed by four paired rounds in AB, BA, AB, BA order. Raw client times include receiving and hashing rows and exclude digest sorting. The monotonic timer uses QueryPerformanceCounter on Windows. A below-resolution interval is represented by null. Keep timing claims scoped to these warm repeated runs. A volatile query can fail equality even when the statements appear identical.
- The command then collects actual JSON plans separately with node timing off. Use root hit plus read blocks for total shared buffer accesses. Summing descendants double-counts work. Hit blocks are buffer accesses and read blocks can come from the OS cache. Use child scan nodes to explain where the work occurred. [PostgreSQL EXPLAIN](https://www.postgresql.org/docs/current/using-explain.html)
- Evidence includes a digest of the validated manifest serialized as compact Go JSON in schema field order, with ordered as the default and empty argument lists normalized to null, selected PostgreSQL settings, result fingerprints, paired samples and plans. Manifest identity ignores JSON presentation changes such as indentation, CRLF, key order and a UTF-8 BOM. SQL strings, labels and case/argument sequence retain their original values. New reports use querylab-investigation-v2. The historical v1 tenant-skew report used a byte-level hash, unordered rows and a timer that recorded two zero samples. Its plans and counters remain historical evidence. Exclude those zeros from timing claims. Fixture state, full server configuration, origin and author are separate claims. Explain plans may contain interpolated values and private identifiers. Review them before sharing.

In the recorded local run, the rare case switched from a sequential scan to an index scan and went from 863 to 3 root shared buffer accesses. The dominant case kept its sequential scan and stayed at 863. Both variants returned equivalent results for each case. The result supports the hypothesis for this skew and fixture. It does not predict performance when the selectivity, table width, storage or planner configuration changes. [Raw evidence](tenant-skew-evidence.json)

## Trust boundary and limits

Use this command with trusted SQL and a disposable database. Read-only transactions are a guard against accidental writes to ordinary tables. Functions, extensions and resource consumption make them unsuitable as a tenant sandbox. The CLI uses a separate explicit DSN, one connection, a 45-second overall deadline, a 2.5-second statement timeout, a 500 ms lock timeout, up to six cases, and limits on retained result rows and processed value bytes. PostgreSQL and its driver can allocate memory before the result checks see a row. Apply operating-system or container limits to the disposable database. Keep the DSN out of the manifest and reports.

## Product acceptance

The automated case checks that the rewrite changes rare-tenant buffer work materially while it preserves the result. It rejects a changed result, changed duplicate count, write, timeout, oversized row set and multiple statements. This validates the diagnostic mechanism on a reproducible fixture.

Repeat use still needs validation with real developer workloads. The next evaluation is a blind handoff on sanitized application queries. Give reviewers the same symptom and fixture and alternate which tool they start with across cases. Compare time to a correct explanation and independent reproduction against their normal psql workflow. Count false conclusions as failures. Expand workload execution only if that comparison shows a recurring problem the controlled A/B workflow helps solve.

See the [evaluation protocol and internal support-inbox rehearsal](EVALUATION.md) for the comparison against psql.
