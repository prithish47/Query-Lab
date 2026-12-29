"""Sequential sensitivity study. Writes full JSON reports as JSON Lines."""
import argparse
import json
from statistics import median
import sys

import engine


def study(rows, scenario):
    for skew in (10, 50, 90):
        for strategy in ("tenant", "compound", "covering"):
            reports = []
            for seed in (42, 123, 987):
                config = dict(rows=rows, scenario=scenario, strategy=strategy, seed=seed, skew=skew)
                report = engine.run(config)
                print(json.dumps(report), flush=True)
                reports.append(report)
            speeds = [report["speedup"] for report in reports]
            writes = [r["candidate"]["write_ms"] / r["baseline"]["write_ms"] for r in reports]
            space = [r["candidate"]["bytes"] - r["baseline"]["bytes"] for r in reports]
            print(f"| {skew}% | {strategy} | {min(speeds):.2f}–{max(speeds):.2f} "
                  f"| {median(writes):.2f} | {median(space) // 1024} |", file=sys.stderr)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--rows", type=int, choices=(10000, 50000, 200000), default=50000)
    parser.add_argument("--scenario", choices=engine.QUERIES, default="feed")
    args = parser.parse_args()
    study(args.rows, args.scenario)
