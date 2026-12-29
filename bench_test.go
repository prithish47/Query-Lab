package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBenchmarkReplayPythonProtocolOne(t *testing.T) {
	// First report in docs/feed.jsonl, produced before fixture hashing or exact counters.
	prior := "\ufeff" + `{"protocol":1,"config":{"scenario":"feed","rows":50000,"skew":10,"seed":42,"strategy":"tenant"},
        "digest":"1b4c56f1e217b058f4a9b411c1a78d1b33f1edd2b299ed63d56d0cca3fd6dbb4"}`
	path := filepath.Join(t.TempDir(), "legacy.json")
	if err := os.WriteFile(path, []byte(prior), 0600); err != nil {
		t.Fatal(err)
	}
	if err := runBenchmark([]string{"bench", "--replay", path, "--strategy", "compound"}, io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
}

func TestBenchmarkReferenceControls(t *testing.T) {
	path := filepath.Join(t.TempDir(), "reference.json")
	if err := runBenchmark([]string{"bench", "--record", path, "--rows", "10000"}, io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	for _, strategy := range []string{"compound", "tenant"} {
		output.Reset()
		err := runBenchmark([]string{"bench", "--compare", path, "--strategy", strategy}, &output, io.Discard)
		var result struct {
			Passed      bool `json:"passed"`
			Comparisons []struct {
				Passed bool `json:"passed"`
				Seed   int  `json:"seed"`
			} `json:"comparisons"`
		}
		if parseErr := json.Unmarshal(output.Bytes(), &result); parseErr != nil {
			t.Fatalf("invalid comparison JSON: %v, command returned %v", parseErr, err)
		}
		want := strategy == "compound"
		if (err == nil) != want || result.Passed != want || len(result.Comparisons) != len(studySeeds) {
			t.Fatalf("strategy %s passed=%t error=%v", strategy, result.Passed, err)
		}
		for i, item := range result.Comparisons {
			if item.Seed != studySeeds[i] || item.Passed != want {
				t.Errorf("unexpected comparison %+v", item)
			}
		}
	}
	var ref workReference
	if err := readEvidence(path, &ref); err != nil {
		t.Fatal(err)
	}
	ref.Reports[0] = ref.Reports[1]
	if err := compareWork(ref, "", io.Discard); err == nil {
		t.Fatal("duplicated seed accepted")
	}
}

func TestBenchmarkRejectsIncompatibleEvidence(t *testing.T) {
	work := 500
	prior := evidence{Digest: "abc", Fixture: "def", Count: 50, Protocol: 1, Candidate: measuredPath{Steps: &work}}
	prior.Runtime.Source = "source"
	prior.Runtime.Options = []string{"option"}
	for _, change := range []func(*evidence){
		func(r *evidence) { r.Digest = "changed" },
		func(r *evidence) { r.Fixture = "changed" },
		func(r *evidence) { r.Protocol++ },
		func(r *evidence) { r.Runtime.Source = "different" },
		func(r *evidence) { r.Runtime.Options = nil },
	} {
		next := prior
		change(&next)
		if err := verifyReference(prior, next); err == nil {
			t.Error("accepted changed evidence")
		}
	}
}

func TestBenchmarkBudget(t *testing.T) {
	err := runBenchmark([]string{"bench", "--rows", "10000", "--max-steps", "0"}, io.Discard, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "budget") {
		t.Fatalf("expected budget failure, got %v", err)
	}
}
