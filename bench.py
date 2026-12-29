"""Replay an exported report and optionally check an engine work budget."""
import argparse
import json
import sys
from pathlib import Path

import engine


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--replay", type=Path, help="QueryLab JSON report")
    parser.add_argument("--strategy", choices=["tenant", "compound", "covering"])
    parser.add_argument("--max-steps", type=int, help="Approximate candidate VM instruction budget")
    args = parser.parse_args()
    prior = json.loads(args.replay.read_text(encoding="utf-8-sig")) if args.replay else None
    config = prior["config"].copy() if prior is not None else engine.DEFAULT.copy()
    if args.strategy:
        config["strategy"] = args.strategy
    report = engine.run(config)
    if prior is not None and prior["digest"] != report["digest"]:
        sys.exit("Result fingerprint changed")
    print(json.dumps(report, indent=2))
    if args.max_steps is not None and report["candidate"]["vm_steps"] > args.max_steps:
        sys.exit("Candidate exceeded the VM instruction budget")


if __name__ == "__main__":
    main()
