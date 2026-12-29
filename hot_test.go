package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"testing"
)

func TestHotInput(t *testing.T) {
	t.Setenv("QUERYLAB_DSN", "")
	for _, args := range [][]string{{"--rows", "0"}, {"--rows", "20001"}, {"unexpected"}} {
		if err := hotCLI(args, io.Discard); !errors.Is(err, invalid) {
			t.Fatalf("expected rejection for %v, got %v", args, err)
		}
	}
	if err := hotCLI(nil, io.Discard); err == nil {
		t.Fatal("accepted missing DSN")
	}
}

func TestHotEvidence(t *testing.T) {
	dsn := os.Getenv("QUERYLAB_DSN")
	if dsn == "" {
		t.Skip("requires a dedicated QUERYLAB_DSN")
	}
	var output bytes.Buffer
	if err := hotCLI(nil, &output); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(output.Bytes(), []byte(dsn)) {
		t.Fatal("connection details in report")
	}
	var report map[string]any
	if err := json.Unmarshal(output.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if report["verified"] != true {
		t.Fatal("missing result verification")
	}
	for _, side := range []string{"baseline", "candidate"} {
		r := report[side].(map[string]any)
		if r["n_tup_upd"] != 2000.0 || r["selected_rows"] != 100.0 || r["verified_rows"] != 10000.0 || r["index_bytes"].(float64) <= 0 {
			t.Fatalf("incomplete evidence for %s", side)
		}
		if (r["n_tup_hot_upd"].(float64) > 0) != (side == "baseline") {
			t.Fatalf("unexpected HOT count for %s: %v", side, r["n_tup_hot_upd"])
		}
		for _, key := range []string{"select_plan", "update_plan"} {
			plan := r[key].(map[string]any)["Plan"].(map[string]any)
			if plan["Actual Rows"] == nil || plan["Local Hit Blocks"] == nil {
				t.Fatalf("missing execution or buffer counters for %s", key)
			}
			if key == "update_plan" && plan["WAL Records"] == nil {
				t.Fatal("missing WAL evidence")
			}
		}
	}
}
