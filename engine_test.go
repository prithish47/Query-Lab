package main

import (
	"context"
	"errors"
	"testing"

	"github.com/ncruces/go-sqlite3"
)

func TestSQLiteReplayCompatibility(t *testing.T) {
	// Independent protocol 1 fingerprints from the original Python engine.
	const fixture = "52349869cba1efb64d45434bb2cd00fda1c9ffd9d655f53a1f146004a9104f53"
	results := map[string]string{
		"feed":    "8f19b313a4ed65b2a03606e0efa652492d99e7865b4c213d323f49b74b9ef435",
		"queue":   "ea0b9c964a9cb44299f632ca63256494e626da4c242e598d9da1efa87f229844",
		"revenue": "e2b89458cdb09c7358be1c9ab200c23d4cfda0ceb093764bb3c01dd71699fbf5",
	}
	for scenario, digest := range results {
		for _, strategy := range []string{"tenant", "compound", "covering"} {
			t.Run(scenario+"/"+strategy, func(t *testing.T) {
				cfg := Config{Scenario: scenario, Strategy: strategy, Seed: 42, Skew: 50, Rows: 10000}
				report, err := sqliteRun(t.Context(), cfg)
				if err != nil {
					t.Fatal(err)
				}
				if report["fixture_digest"] != fixture || report["digest"] != digest || report["tenant_rows"] != 4990 {
					t.Fatalf("protocol mismatch: %v %v %v", report["fixture_digest"], report["digest"], report["tenant_rows"])
				}
				left, right := report["baseline"].(Report), report["candidate"].(Report)
				if right["bytes"].(int) <= left["bytes"].(int) {
					t.Fatal("missing index footprint")
				}
				for _, side := range []Report{left, right} {
					if len(side["plan"].([]string)) == 0 || side["vm_steps"].(int) <= 0 {
						t.Fatal("missing diagnostics")
					}
					for samples, summary := range map[string]string{"reads_ms": "median_ms", "writes_ms": "write_ms"} {
						values := side[samples].([]float64)
						if len(values) != 8 || side[summary] != trialMedian(values) {
							t.Fatalf("bad %s summary", samples)
						}
					}
				}
				if scenario == "feed" && strategy == "compound" {
					if left["sort_ops"] != 1 || right["sort_ops"] != 0 || left["fullscan_steps"] != 9999 ||
						right["vm_steps"].(int) >= left["vm_steps"].(int) {
						t.Fatalf("unexpected scan or sort work: %v %v", left, right)
					}
				}
			})
		}
	}
}

func TestSQLiteCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := sqliteRun(ctx, Config{Scenario: "feed", Strategy: "tenant", Seed: 1, Skew: 10, Rows: 10000})
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestSQLiteRollbackAfterPartialFailure(t *testing.T) {
	db, err := sqlite3.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.Exec(orderSchema); err != nil {
		t.Fatal(err)
	}
	stmt, _, err := db.Prepare(insertOrder)
	if err != nil {
		t.Fatal(err)
	}
	defer stmt.Close()
	batch := generate(42, 2, 50)
	if _, err := rolledBackInsert(t.Context(), db, stmt, []Order{batch[0], batch[0]}); err == nil {
		t.Fatal("duplicate order id accepted")
	}
	for range 2 {
		if _, err := rolledBackInsert(t.Context(), db, stmt, batch); err != nil {
			t.Fatal(err)
		}
	}
}
