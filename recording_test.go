package main

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
)

func TestLandingRecording(t *testing.T) {
	type series struct {
		PoolSize int          `json:"pool_size"`
		Trials   []pacedTrial `json:"trials"`
	}
	var runs []struct {
		Config              Config
		Baseline, Candidate series
	}
	raw, err := os.ReadFile("docs/paced-evidence.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &runs); err != nil {
		t.Fatal(err)
	}
	var traces map[int]map[int][]string
	raw, err = assets.ReadFile("static/arrivals.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &traces); err != nil {
		t.Fatal(err)
	}
	if len(runs) != 3 || len(traces) != 3 {
		t.Fatal("expected three recorded rates")
	}
	for _, run := range runs {
		for _, side := range []series{run.Baseline, run.Candidate} {
			var outcomes []string
			for _, trial := range side.Trials {
				for _, sample := range trial.Samples {
					outcomes = append(outcomes, sample.Outcome)
				}
			}
			if len(outcomes) != 96 || !slices.Equal(traces[run.Config.Rate][side.PoolSize], outcomes) {
				t.Fatalf("recording differs at %d/s with %d connections", run.Config.Rate, side.PoolSize)
			}
		}
	}
}
