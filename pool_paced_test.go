package main

import (
	"context"
	"errors"
	"math"
	"os"
	"slices"
	"testing"
	"time"
)

func TestPacedPumpNeverWaitsForCapacity(t *testing.T) {
	cfg := Config{Rate: 100, DeadlineMS: 50}
	slots := make(chan int, 1)
	slots <- 1
	var targets, accepted []int
	samples := make([]pacedSample, 10)
	wait := func(target float64) (float64, error) {
		targets = append(targets, int(target))
		// The first operation occupies the sole slot. The scheduler wakes
		// 55ms late on the fourth arrival. Following targets never drift.
		if target == 30 {
			slots <- 1
		}
		if target >= 30 {
			return max(target, 85), nil
		}
		return target, nil
	}
	err := pumpArrivals(cfg, samples, slots, wait, func(s *pacedSample) {
		accepted = append(accepted, s.Operation)
	})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(targets, []int{0, 10, 20, 30, 40, 50, 60, 70, 80, 90}) || !slices.Equal(accepted, []int{1, 5}) {
		t.Fatalf("targets %v, accepted %v", targets, accepted)
	}
	if samples[1].Outcome != "dropped" || samples[3].Outcome != "expired" || samples[4].Lag != 45 {
		t.Fatalf("unexpected outcomes: %+v", samples)
	}
}

func TestPacedSummaryChecks(t *testing.T) {
	cfg := Config{Rate: 100, DeadlineMS: 50}
	trials := make([]pacedTrial, poolRounds)
	for i := range trials {
		for j := range pacedArrivals {
			s := pacedSample{poolSample: poolSample{Operation: j + 1}, Arrival: float64(j * 10), Outcome: "dropped"}
			trials[i].Samples = append(trials[i].Samples, s)
		}
	}
	report, err := summarizePaced(trials, 1, cfg)
	if err != nil || report["completed"] != 0 || report["scheduled_ms"] != nil || report["dropped"] != 96 {
		t.Fatalf("missing outcomes or invented timings: %v %v", report, err)
	}
	s := &trials[0].Samples[0]
	s.Outcome = "on_time"
	s.Checksum = poolChecksum
	s.Scheduled = 51
	if _, err := summarizePaced(trials, 1, cfg); err == nil {
		t.Fatal("accepted a false on-time result")
	}
	s.Outcome = "late"
	s.Checksum = 0
	if _, err := summarizePaced(trials, 1, cfg); err == nil {
		t.Fatal("accepted missing checksum")
	}
	s.Outcome = "dropped"
	s.Arrival++
	if _, err := summarizePaced(trials, 1, cfg); err == nil {
		t.Fatal("accepted a shifted arrival")
	}
}

func TestPoolPacedSchedule(t *testing.T) {
	if os.Getenv("QUERYLAB_DSN") == "" {
		t.Skip("requires a dedicated QUERYLAB_DSN")
	}
	cfg := Config{Scenario: "pool", Mode: "open", Rate: 200, DeadlineMS: 50, Workers: 4, PoolSize: 4, WorkMS: 30}
	report, err := poolRun(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"baseline", "candidate"} {
		side := report[name].(Report)
		if side["offered"] != 96 || side["completed"] != side["on_time"].(int)+side["late"].(int) ||
			side["offered"] != side["completed"].(int)+side["expired"].(int)+side["dropped"].(int) {
			t.Fatal("unaccounted arrival")
		}
		for _, trial := range side["trials"].([]pacedTrial) {
			if trial.Elapsed < 160 {
				t.Fatal("missing scheduling window")
			}
			var completed, onTime int
			for i, s := range trial.Samples {
				if s.Arrival != float64(i*5) || s.Lag < 0 || s.Acquire < 0 || s.Service < 0 ||
					math.Abs(s.Lag+s.Acquire+s.Service-s.Scheduled) > 1e-6 || s.Arrival+s.Scheduled > trial.Elapsed {
					t.Fatalf("invalid timing %+v", s)
				}
				switch s.Outcome {
				case "on_time":
					onTime++
					completed++
				case "late":
					completed++
				case "dropped":
					if s.Worker != 0 {
						t.Fatal("dropped job consumed a worker")
					}
				case "expired":
					if s.Service != 0 {
						t.Fatal("expired job entered service")
					}
				default:
					t.Fatal("unknown outcome")
				}
			}
			if trial.Throughput != float64(completed)*1000/trial.Elapsed || trial.Goodput != float64(onTime)*1000/trial.Elapsed {
				t.Fatal("inconsistent rate")
			}
		}
	}
}

func TestPoolPacedAcquireDeadline(t *testing.T) {
	dsn := os.Getenv("QUERYLAB_DSN")
	if dsn == "" {
		t.Skip("requires a dedicated QUERYLAB_DSN")
	}
	pool, err := openExperimentPool(t.Context(), dsn, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	blocker, err := pool.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer blocker.Release()
	cfg := Config{Scenario: "pool", Mode: "open", Rate: 200, DeadlineMS: 50, Workers: 4, PoolSize: 2, WorkMS: 10}
	start := startClock()
	var sample pacedSample
	if err := pacedOperation(t.Context(), pool, cfg, &sample, func() float64 { return elapsedMS(start) }); err != nil {
		t.Fatal(err)
	}
	if sample.Outcome != "expired" || sample.Service != 0 || sample.Checksum != 0 {
		t.Fatalf("unexpected service: %+v", sample)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	if _, err := runPacedTrial(ctx, pool, cfg); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("canceled arrival pump: %v", err)
	}
}
