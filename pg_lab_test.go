package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"reflect"
	"testing"
	"time"
)

func TestInventoryDisabled(t *testing.T) {
	t.Setenv("QUERYLAB_DSN", "")
	cfg := Config{Scenario: "inventory", Stock: 1, Quantity: 1, HoldMS: 50}
	if _, err := inventory(context.Background(), cfg); err == nil {
		t.Fatal("expected disabled inventory lab to return an error")
	}
}

func TestInventorySchedule(t *testing.T) {
	dsn := os.Getenv("QUERYLAB_DSN")
	if dsn == "" {
		t.Skip("requires a dedicated QUERYLAB_DSN")
	}
	for _, tc := range []struct{ stock, quantity, accepted int }{{1, 1, 1}, {5, 2, 2}, {20, 11, 1}} {
		cfg := Config{Scenario: "inventory", Stock: tc.stock, Quantity: tc.quantity, HoldMS: 50}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		report, err := inventory(ctx, cfg)
		cancel()
		if err != nil {
			t.Fatal(err)
		}
		data, err := json.Marshal(report)
		if err != nil || bytes.Contains(data, []byte(dsn)) {
			t.Fatal("expected JSON without connection details")
		}
		if !reflect.DeepEqual(report["config"], cfg) {
			t.Fatal("configuration mismatch")
		}
		base, candidate := report["baseline"].(Report), report["candidate"].(Report)
		if base["consistent"] != false || base["reservations"] != 2 || base["final_stock"] != tc.stock-tc.quantity {
			t.Fatalf("expected one lost update for %+v", cfg)
		}
		if candidate["consistent"] != true || candidate["reservations"] != tc.accepted || candidate["final_stock"] != tc.stock-tc.accepted*tc.quantity {
			t.Fatalf("wrong conditional outcome for %+v", cfg)
		}
		for _, trial := range []Report{base, candidate} {
			if !reflect.DeepEqual(trial["observed"], []int{tc.stock, tc.stock}) ||
				trial["blocked"] != true || trial["wait_ms"].(float64) < 45 {
				t.Fatal("failed to reproduce the intended schedule")
			}
			node := trial["plan"].(map[string]any)["Plan"].(map[string]any)
			if node["Shared Hit Blocks"] == nil || node["Actual Rows"] == nil {
				t.Fatal("missing actual execution or buffer data")
			}
			sawBlock := false
			previous := 0.0
			for _, e := range trial["events"].([]inventoryEvent) {
				if e.MS < previous {
					t.Fatal("unordered events")
				}
				previous = e.MS
				if e.Session == "B" && e.Label == "Blocked by A" {
					sawBlock = true
				}
			}
			if !sawBlock {
				t.Fatal("missing lock evidence")
			}
		}
	}
}

func TestInventoryCancelDuringWait(t *testing.T) {
	dsn := os.Getenv("QUERYLAB_DSN")
	if dsn == "" {
		t.Skip("requires a dedicated QUERYLAB_DSN")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	observer, err := inventoryConnect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer closeInventory(observer)
	tables := func() string {
		var names string
		err := observer.QueryRow(ctx, `SELECT coalesce(string_agg(tablename, ',' ORDER BY tablename), '')
			FROM pg_tables WHERE schemaname = current_schema() AND tablename LIKE 'ql_%'`).Scan(&names)
		if err != nil {
			t.Fatal(err)
		}
		return names
	}
	before := tables()
	work, stop := context.WithCancel(ctx)
	defer stop()
	result := make(chan error, 1)
	go func() {
		_, err := inventory(work, Config{Scenario: "inventory", Stock: 1, Quantity: 1, HoldMS: 500})
		result <- err
	}()
	ticker := time.NewTicker(15 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case err := <-result:
			t.Fatalf("race finished before cancellation: %v", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-ticker.C:
		}
		var blocked bool
		err := observer.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity
			WHERE application_name = 'querylab-inventory' AND datname = current_database()
			AND cardinality(pg_blocking_pids(pid)) > 0)`).Scan(&blocked)
		if err != nil {
			t.Fatal(err)
		}
		if blocked {
			break
		}
	}
	stop()
	select {
	case err := <-result:
		if err == nil {
			t.Fatal("canceled run should fail")
		}
	case <-ctx.Done():
		t.Fatal("canceled run leaked a worker")
	}
	if tables() != before {
		t.Fatal("cancellation leaked experiment tables")
	}
}
