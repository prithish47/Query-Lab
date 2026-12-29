package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"time"
)

// v1 work references used sampled counts. Comparing them with exact statement
// counters would change the measuring instrument halfway through a test.
const workFormat = "querylab-work-v2"

var studySeeds = [...]int{42, 123, 987}

type workReference struct {
	Format  string            `json:"format"`
	Reports []json.RawMessage `json:"reports"`
}

type measuredPath struct {
	Steps   *int    `json:"vm_steps"`
	WriteMS float64 `json:"write_ms"`
	Bytes   int     `json:"bytes"`
}

// Decode only fields needed for verification; retain the original evidence for
// publication, including plans and raw samples.
type evidence struct {
	Config   Config `json:"config"`
	Protocol int    `json:"protocol"`
	Digest   string `json:"digest"`
	Fixture  string `json:"fixture_digest"`
	Count    int    `json:"count"`
	Schema   string `json:"schema"`
	Warmups  int    `json:"write_warmups"`
	Runtime  struct {
		Source  string   `json:"source"`
		Options []string `json:"options"`
	} `json:"runtime"`
	Speedup   float64      `json:"speedup"`
	Baseline  measuredPath `json:"baseline"`
	Candidate measuredPath `json:"candidate"`
}

func trialReport(cfg Config) (json.RawMessage, evidence, error) {
	var result evidence
	if err := validate(cfg); err != nil {
		return nil, result, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	report, err := sqliteRun(ctx, cfg)
	if err != nil {
		return nil, result, err
	}
	data, err := json.Marshal(report)
	if err != nil {
		return nil, result, err
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return nil, result, err
	}
	if result.Candidate.Steps == nil || *result.Candidate.Steps <= 0 || result.Digest == "" {
		return nil, result, errors.New("missing candidate work or result fingerprint")
	}
	return data, result, nil
}

func readEvidence(path string, dest any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf}), dest)
}

func recordWork(cfg Config, path string) error {
	ref := workReference{Format: workFormat}
	for _, seed := range studySeeds {
		cfg.Seed = seed
		report, _, err := trialReport(cfg)
		if err != nil {
			return err
		}
		ref.Reports = append(ref.Reports, report)
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	writeErr := json.NewEncoder(file).Encode(ref)
	closeErr := file.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		return errors.Join(err, os.Remove(path))
	}
	return nil
}

func verifyReference(old, next evidence) error {
	if old.Runtime.Source == "" || len(old.Runtime.Options) == 0 ||
		old.Runtime.Source != next.Runtime.Source || !slices.Equal(old.Runtime.Options, next.Runtime.Options) {
		return errors.New("SQLite build changed")
	}
	if old.Digest != next.Digest || old.Count != next.Count {
		return errors.New("result fingerprint or row count changed")
	}
	if old.Fixture == "" || old.Fixture != next.Fixture || old.Schema != next.Schema ||
		old.Protocol != next.Protocol || old.Warmups != next.Warmups {
		return errors.New("fixture, schema or protocol changed")
	}
	if old.Candidate.Steps == nil || *old.Candidate.Steps <= 0 || *old.Candidate.Steps > 1_000_000_000 {
		return errors.New("invalid reference VM work")
	}
	return nil
}

func compareWork(ref workReference, strategy string, out io.Writer) error {
	if ref.Format != workFormat || len(ref.Reports) != len(studySeeds) {
		return errors.New("expected a querylab-work-v2 reference with three seeds")
	}
	var settings Config
	passed := true
	var comparisons []Report
	for i, raw := range ref.Reports {
		var prior evidence
		if err := json.Unmarshal(raw, &prior); err != nil {
			return err
		}
		if i == 0 {
			settings = prior.Config
		}
		settings.Seed = studySeeds[i]
		if prior.Config != settings {
			return errors.New("inconsistent configuration or seed order")
		}
		cfg := settings
		if strategy != "" {
			cfg.Strategy = strategy
		}
		report, next, err := trialReport(cfg)
		if err != nil {
			return err
		}
		if err := verifyReference(prior, next); err != nil {
			return fmt.Errorf("seed %d: %w", cfg.Seed, err)
		}
		old, steps := *prior.Candidate.Steps, *next.Candidate.Steps
		limit := old + max(200, old/10)
		passed = passed && steps <= limit
		comparisons = append(comparisons, Report{"seed": cfg.Seed, "prior_steps": old,
			"steps": steps, "limit": limit, "passed": steps <= limit, "report": report})
	}
	if err := json.NewEncoder(out).Encode(Report{"passed": passed, "comparisons": comparisons}); err != nil {
		return err
	}
	if !passed {
		return errors.New("regression in candidate VM work")
	}
	return nil
}

func sensitivityStudy(cfg Config, out, summary io.Writer) error {
	enc := json.NewEncoder(out)
	for _, skew := range []int{10, 50, 90} {
		cfg.Skew = skew
		for _, strategy := range []string{"tenant", "compound", "covering"} {
			cfg.Strategy = strategy
			var reads, writes []float64
			var space []int
			for _, seed := range studySeeds {
				cfg.Seed = seed
				raw, r, err := trialReport(cfg)
				if err != nil {
					return err
				}
				if r.Baseline.WriteMS <= 0 {
					return errors.New("invalid write duration")
				}
				if err := enc.Encode(raw); err != nil {
					return err
				}
				reads = append(reads, r.Speedup)
				writes = append(writes, r.Candidate.WriteMS/r.Baseline.WriteMS)
				space = append(space, r.Candidate.Bytes-r.Baseline.Bytes)
			}
			slices.Sort(writes)
			slices.Sort(space)
			if _, err := fmt.Fprintf(summary, "| %d%% | %s | %.2f–%.2f | %.2f | %d |\n",
				skew, strategy, slices.Min(reads), slices.Max(reads), writes[len(writes)/2], space[len(space)/2]/1024); err != nil {
				return err
			}
		}
	}
	return nil
}

func benchmarkCLI(args []string) error {
	return runBenchmark(args, os.Stdout, os.Stderr)
}

func runBenchmark(args []string, out, summary io.Writer) error {
	if len(args) == 0 || (args[0] != "bench" && args[0] != "study") {
		return errors.New("expected bench or study")
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	flags.SetOutput(summary)
	scenario := flags.String("scenario", "", "feed, queue or revenue")
	rows := flags.Int("rows", 50000, "10000, 50000 or 200000 orders")
	var replay, compare, record, strategy string
	var budget int
	if args[0] == "bench" {
		flags.StringVar(&replay, "replay", "", "rerun one exported SQLite report")
		flags.StringVar(&compare, "compare", "", "compare VM work with a saved reference")
		flags.StringVar(&record, "record", "", "save a new three-seed reference")
		flags.StringVar(&strategy, "strategy", "", "tenant, compound or covering")
		flags.IntVar(&budget, "max-steps", -1, "maximum candidate VM steps for one run")
	}
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected argument %q", flags.Arg(0))
	}
	cfg := Config{Scenario: "feed", Strategy: "compound", Seed: 42, Rows: *rows, Skew: 50}
	if *scenario != "" {
		cfg.Scenario = *scenario
	}
	if strategy != "" {
		cfg.Strategy = strategy
	}
	if args[0] == "study" {
		return sensitivityStudy(cfg, out, summary)
	}
	if (replay != "" && (record != "" || compare != "")) || (record != "" && compare != "") {
		return errors.New("choose one of --record, --compare or --replay")
	}
	visited := map[string]bool{}
	flags.Visit(func(f *flag.Flag) { visited[f.Name] = true })
	if (compare != "" || replay != "") && (visited["scenario"] || visited["rows"]) {
		return errors.New("input file determines scenario and rows")
	}
	if visited["max-steps"] && (record != "" || compare != "" || budget < 0) {
		return errors.New("--max-steps requires one run and a nonnegative integer")
	}
	if record != "" {
		return recordWork(cfg, record)
	}
	if compare != "" {
		var ref workReference
		if err := readEvidence(compare, &ref); err != nil {
			return err
		}
		return compareWork(ref, strategy, out)
	}
	var prior evidence
	if replay != "" {
		if err := readEvidence(replay, &prior); err != nil {
			return err
		}
		if prior.Protocol != 1 || prior.Config.Scenario == "inventory" {
			return errors.New("expected protocol 1 SQLite report")
		}
		cfg = prior.Config
		if strategy != "" {
			cfg.Strategy = strategy
		}
	}
	report, next, err := trialReport(cfg)
	if err != nil {
		return err
	}
	if replay != "" && (prior.Digest != next.Digest || (prior.Fixture != "" && prior.Fixture != next.Fixture)) {
		return errors.New("result or fixture fingerprint changed")
	}
	if err := json.NewEncoder(out).Encode(report); err != nil {
		return err
	}
	if budget >= 0 && *next.Candidate.Steps > budget {
		return errors.New("candidate exceeded the VM instruction budget")
	}
	return nil
}
