# Investigation usability evaluation

## What this rehearsal tested

The support-inbox fixture models two application contracts with generated data. No real application queries, customer data, or human reviewers were used. Recruit real developers and use sanitized application cases in the next phase.

| Case | Correct diagnosis |
| --- | --- |
| Daily ticket count | Both statements return 167 and 84 on the tested dates. The half-open range pushes the time bounds into the composite index. It preserves the stated timestamp-without-time-zone day contract on these inputs. Verify timezone and boundary semantics before generalizing. |
| Ranked inbox page | Both statements select the same 12 IDs. The outer descending ID sort changes their sequence and drops the priority-first contract. Reject the rewrite. |

Use a disposable PostgreSQL database. Both arms receive the same fixture, visible SQL, parameters, and symptom. After loading [fixture.sql](../testdata/evaluation/fixture.sql) with psql, run the corresponding prepared script or manifest.

~~~sh
psql -X -v ON_ERROR_STOP=1 -d "$QUERYLAB_INVESTIGATION_DSN" -f testdata/evaluation/fixture.sql
psql -X -v ON_ERROR_STOP=1 -d "$QUERYLAB_INVESTIGATION_DSN" -f testdata/evaluation/day.psql
go run . investigate --manifest testdata/evaluation/day.json
psql -X -v ON_ERROR_STOP=1 -d "$QUERYLAB_INVESTIGATION_DSN" -f testdata/evaluation/page.psql
go run . investigate --manifest testdata/evaluation/page.json
~~~

The last invocation should exit nonzero with no JSON report. The psql scripts expose answer counts, ordered-page equality and execution plans. The runner checks each observed result automatically. Use the ordered-page requirement and SQL sort keys as the oracle, alongside psql's separate same-ID and same-sequence checks.

## Internal result on PostgreSQL 16.2

Two independent agent reviewers each received one unseen task and one prepared workflow. Both reached the correct diagnosis with zero rubric false conclusions. The psql daily-count reviewer reported 4.1 seconds to a written diagnosis. The QueryLab ranked-page reviewer reported roughly 11 seconds, including tool orchestration and a timestamp check. These self-timed agent exercises used different tasks and measured interpretation of prepared inputs. They provide no comparative human speed estimate.

The maintainer ran both cases with both tools on two independently loaded fixture schemas. Both methods reproduced the semantic verdicts; QueryLab also reproduced the manifest and answer digests. Local command-only wall times ranged from 44 to 56 ms for psql and from 37 to 151 ms for QueryLab. These are single invocations including startup, with different numbers of executions and no counterbalanced cache conditions.

Physical work varied across fixture states. Before vacuum the two dates showed 377 to 102 and 377 to 86 shared-buffer accesses with the range rewrite. With all-visible pages, both dates showed 4 to 3 via index-only scans. The original pilot fixture only ran ANALYZE, so visibility state varied between loads. The current fixture explicitly runs VACUUM (ANALYZE) to prepare a stable warm study. The post-vacuum run reproduced the counts and indexed bounds, with [raw QueryLab evidence](support-inbox-evidence.json). Neither reduction establishes a production latency improvement.

The psql reviewer could read plans immediately but had to pair multiple plans manually. The QueryLab reviewer had to inspect SQL after a generic fingerprint error. The CLI now identifies the case, side, comparison mode and counts. It keeps result rows out of errors.

## External protocol

1. Recruit at least four consenting PostgreSQL developers outside the project. Ask contributors for two or more de-identified query pairs and fixture recipes covering both a conditional speed improvement and a semantic regression. Generate the data deterministically and keep real row values, tenant names and secrets out of shared manifests and plans.
2. Before exposing the tasks, record the fixture and tool revision, PostgreSQL version/settings, warmup/visibility protocol, query contracts, and an oracle using an independent expected result and plan inspection. Include boundary values and one input where the optimization has little benefit.
3. Assign matched unseen tasks with tools and order counterbalanced. Provide identical SQL, fixtures and environment setup. In the primary arm reviewers author their commands or manifest after reveal. Include this preparation in task time. A separate ready-artifact arm measures handoff utility. Record setup separately and allow normal PostgreSQL documentation and tools in the psql arm.
4. Timestamp first written conclusions before revealing ground truth. Cap each task at ten minutes. Report timeouts and accuracy separately. Score the semantic verdict, the actual plan/work explanation, the conditional recommendation, and a later fresh-fixture replay by a different reviewer. A false conclusion includes approving an ordered-result regression, counting inclusive buffer totals twice, or claiming a general speedup from one instrumented run.
5. Prefer a reviewer who did not author the case to score redacted answers without seeing tool names when possible. Report raw per-task results, completion/failure denominators, reviewer familiarity and missing data. Compare paired results within reviewer, including whether any faster answer was wrong. Record which workflow reviewers would actually reuse and why. Treat a small sample as directional evidence.
