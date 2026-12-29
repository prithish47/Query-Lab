package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"testing"
	"time"
)

func TestPoolDisabled(t *testing.T) {
	t.Setenv("QUERYLAB_DSN", "")
	cfg := Config{Scenario: "pool", Workers: 4, PoolSize: 2, WorkMS: 10}
	if _, err := poolRun(t.Context(), cfg); err == nil {
		t.Fatal("pool ran without a DSN")
	}
}

func TestPoolSummaries(t *testing.T) {
	d := poolDistribution([]float64{7, 1, 6, 2, 5, 3, 4, 8})
	if d["p50"] != 4.0 || d["p95"] != 8.0 || d["max"] != 8.0 {
		t.Fatalf("bad nearest ranks: %v", d)
	}
	trials := make([]poolTrial, poolRounds)
	for i, rate := range []float64{30, 1000, 10} {
		trials[i].Throughput = rate
		for op := range poolOperations {
			trials[i].Samples = append(trials[i].Samples, poolSample{Worker: 1, Operation: op + 1, Checksum: poolChecksum})
		}
	}
	side, err := summarizePool(trials, 1, 1)
	if err != nil || side["throughput"] != 30.0 {
		t.Fatalf("bad median rate: %v, %v", side, err)
	}
	trials[1].Samples[0].Checksum++
	if _, err := summarizePool(trials, 1, 1); err == nil {
		t.Fatal("accepted wrong result")
	}
	trials[1].Samples = nil
	if _, err := summarizePool(trials, 1, 1); err == nil {
		t.Fatal("accepted partial trial")
	}
}

func TestPoolSchedule(t *testing.T) {
	dsn := os.Getenv("QUERYLAB_DSN")
	if dsn == "" {
		t.Skip("requires a dedicated QUERYLAB_DSN")
	}
	cfg := Config{Scenario: "pool", Workers: 4, PoolSize: 4, WorkMS: 10}
	report, err := poolRun(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(report)
	if err != nil || bytes.Contains(data, []byte(dsn)) {
		t.Fatal("expected JSON without connection details")
	}
	if report["verified"] != true || report["postgres"] == "" {
		t.Fatal("incomplete report")
	}
	for name, size := range map[string]int{"baseline": 1, "candidate": 4} {
		side := report[name].(Report)
		if side["pool_size"] != size || side["completed"] != 48 {
			t.Fatalf("unexpected %s configuration", name)
		}
		trials := side["trials"].([]poolTrial)
		if len(trials) != 3 {
			t.Fatal("missing trial")
		}
		for _, trial := range trials {
			if len(trial.Samples) != 16 || trial.Elapsed <= 0 || math.Abs(trial.Throughput*trial.Elapsed-16000) > 0.0001 {
				t.Fatal("inconsistent throughput")
			}
			for _, s := range trial.Samples {
				if s.Checksum != 500500 || s.Acquire < 0 || s.Service <= 0 || math.Abs(s.Service+s.Acquire-s.Total) > 0.0001 {
					t.Fatalf("invalid operation: %+v", s)
				}
			}
		}
	}
}

func TestPoolCancellation(t *testing.T) {
	dsn := os.Getenv("QUERYLAB_DSN")
	if dsn == "" {
		t.Skip("requires a dedicated QUERYLAB_DSN")
	}
	pool, err := openExperimentPool(t.Context(), dsn, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if pool.Stat().TotalConns() != 2 || pool.Stat().IdleConns() != 2 {
		t.Fatal("warm-up did not fill pool")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	cfg := Config{Scenario: "pool", Workers: 8, PoolSize: 2, WorkMS: 30}
	_, err = runPoolTrial(ctx, pool, cfg)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected deadline, got %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for pool.Stat().AcquiredConns() != 0 && time.Now().Before(deadline) {
		// pgxpool can destroy canceled connections asynchronously.
		time.Sleep(10 * time.Millisecond)
	}
	if pool.Stat().AcquiredConns() != 0 {
		t.Fatal("checkout leaked after cancellation")
	}
}
