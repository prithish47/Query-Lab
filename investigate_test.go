package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func TestQueryManifestRejectsInvalidInput(t *testing.T) {
	const valid = `{"version":1,"hypothesis":"test","baseline":"select 1","candidate":"select 2","cases":[{"name":"one"}]}`
	for _, input := range []string{
		valid + "{}",
		strings.Replace(valid, `"version":1`, `"version":1,"VERSION":1`, 1),
		strings.Replace(valid, `"name":"one"`, `"name":"one","name":"two"`, 1),
		strings.Replace(valid, `"version":1`, `"version":1,"result_order":"auto"`, 1),
		strings.Repeat(" ", manifestLimit+1),
		strings.Replace(valid, "version", "dsn", 1),
		strings.Replace(valid, "select 2", "select 1", 1),
		strings.Replace(valid, `[{"name":"one"}]`, `[{"name":"one"},{"name":"one"}]`, 1),
	} {
		if _, err := loadQueryManifest(strings.NewReader(input)); err == nil {
			t.Fatal("invalid manifest accepted")
		}
	}
	if _, err := loadQueryManifest(strings.NewReader(valid)); err != nil {
		t.Fatalf("could not identify valid manifest: %v", err)
	}
}

func TestQueryManifestFingerprint(t *testing.T) {
	base := `{"version":1,"hypothesis":"test","baseline":"select 1","candidate":"select 2","cases":[{"name":"one"}]}`
	same := "\ufeff{\r\n" + `"cases":[{"args":[],"name":"one"}],"candidate":"select 2","baseline":"select 1","hypothesis":"test","version":1,"result_order":"ordered"}`
	digest := func(input string) string {
		t.Helper()
		m, err := loadQueryManifest(strings.NewReader(input))
		if err != nil {
			t.Fatal(err)
		}
		value, err := queryManifestSHA(m)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	want := digest(base)
	if digest(same) != want {
		t.Fatal("encoding and field order changed the manifest identity")
	}
	for _, change := range []string{
		strings.Replace(base, "select 2", "select 3", 1),
		strings.Replace(base, `"name":"one"`, `"name":"one","args":[null]`, 1),
		strings.Replace(same, `"ordered"`, `"unordered"`, 1),
	} {
		if digest(change) == want {
			t.Fatal("execution change left the identity unchanged")
		}
	}
}

func TestInvestigatePostgreSQL(t *testing.T) {
	dsn := os.Getenv("QUERYLAB_DSN")
	if dsn == "" {
		t.Skip("requires a dedicated QUERYLAB_DSN")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	db, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(context.Background())
	fixture, err := os.ReadFile("testdata/tenant-skew.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, string(fixture)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		cleanup, err := pgx.Connect(ctx, dsn)
		if err != nil {
			t.Error(err)
			return
		}
		defer cleanup.Close(ctx)
		if _, err := cleanup.Exec(ctx, "DROP TABLE ql_events"); err != nil {
			t.Error(err)
		}
	})
	input, err := os.ReadFile("testdata/tenant-skew.json")
	if err != nil {
		t.Fatal(err)
	}
	m, err := loadQueryManifest(bytes.NewReader(input))
	if err != nil {
		t.Fatal(err)
	}
	report, err := investigate(ctx, dsn, m)
	if err != nil {
		t.Fatal(err)
	}
	cases := report["cases"].([]queryCaseReport)
	if len(cases) != 2 || cases[0].Answer.Rows != 1 || cases[0].Answer == cases[1].Answer {
		t.Fatal("missing distinct parameter responses")
	}
	for _, result := range cases {
		if len(result.Baseline.MS) != 4 || len(result.Candidate.MS) != 4 {
			t.Fatal("missing paired timings")
		}
		for _, samples := range [][]*float64{result.Baseline.MS, result.Candidate.MS} {
			for _, sample := range samples {
				if sample == nil || *sample <= 0 {
					t.Fatal("database execution did not register positive elapsed time")
				}
			}
		}
	}
	if base, candidate := rootSharedWork(t, cases[0].Baseline.Plan), rootSharedWork(t, cases[0].Candidate.Plan); candidate <= 0 || candidate*4 >= base {
		t.Fatalf("rare tenant did not show expected buffer-work reduction: %d to %d", base, candidate)
	}
	for _, tc := range []struct {
		sql  string
		want string
	}{
		{"SELECT count(*) + 1 AS count, sum(length(payload)) FROM ql_events WHERE tenant = $1::int", "fingerprint"},
		{"DELETE FROM ql_events WHERE tenant = $1::int RETURNING tenant", "read-only"},
		{"SELECT $1::integer FROM pg_sleep(10)", "statement timeout"},
		{"SELECT $1::int FROM generate_series(1, 11000)", "10,000"},
		{"SELECT $1::int; SELECT 1", "multiple commands"},
	} {
		m.Candidate = tc.sql
		if partial, err := investigate(ctx, dsn, m); err == nil || partial != nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("expected failure containing %q, got %v", tc.want, err)
		}
	}
	m.Baseline = "SELECT x FROM (VALUES ($1::text), (''), ('a'), ('a')) v(x) ORDER BY x"
	m.Candidate = "SELECT x FROM (VALUES ($1::text), (''), ('a'), ('a')) v(x) ORDER BY x DESC"
	m.Cases = []queryCase{{Name: "NULL and duplicates", Args: []*string{nil}}}
	if _, err := investigate(ctx, dsn, m); err == nil || !strings.Contains(err.Error(), "fingerprint") {
		t.Fatalf("default ordered comparison must reject reverse order, got %v", err)
	}
	m.ResultOrder = "unordered"
	reverse := m.Candidate
	if _, err := investigate(ctx, dsn, m); err != nil {
		t.Fatal(err)
	}
	m.Candidate = strings.Replace(reverse, "SELECT x", "SELECT x AS renamed", 1)
	if _, err := investigate(ctx, dsn, m); err == nil || !strings.Contains(err.Error(), "fingerprint") {
		t.Fatalf("must reject a renamed result column, got %v", err)
	}
	m.Baseline, m.Candidate = "SELECT $1::text AS value", "SELECT coalesce($1::text, '') AS value"
	empty := ""
	m.Cases = []queryCase{{Name: "empty", Args: []*string{&empty}}, {Name: "nullable", Args: []*string{nil}}}
	if report, err := investigate(ctx, dsn, m); report != nil || err == nil || !strings.Contains(err.Error(), `case "nullable": candidate result fingerprint`) {
		t.Fatalf("later NULL mismatch must withhold all results and identify the candidate, got %v", err)
	}
	m.Baseline, m.Candidate = "SELECT $1::text AS value", "SELECT $1::int AS value"
	one := "1"
	m.Cases = []queryCase{{Name: "type difference", Args: []*string{&one}}}
	if _, err := investigate(ctx, dsn, m); err == nil || !strings.Contains(err.Error(), "fingerprint") {
		t.Fatalf("same text with different column type must fail, got %v", err)
	}
	m.Baseline = "SELECT x FROM (VALUES ($1::text), (''), ('a'), ('a')) v(x) ORDER BY x"
	m.Cases = []queryCase{{Name: "NULL and duplicates", Args: []*string{nil}}}
	m.Candidate = "SELECT DISTINCT x FROM (VALUES ($1::text), (''), ('a'), ('a')) v(x)"
	if _, err := investigate(ctx, dsn, m); err == nil || !strings.Contains(err.Error(), "fingerprint") {
		t.Fatalf("expected duplicate-sensitive comparison, got %v", err)
	}
}

func rootSharedWork(t *testing.T, data json.RawMessage) int {
	t.Helper()
	var plan []struct {
		Node struct {
			Hit  int `json:"Shared Hit Blocks"`
			Read int `json:"Shared Read Blocks"`
		} `json:"Plan"`
	}
	if err := json.Unmarshal(data, &plan); err != nil || len(plan) != 1 {
		t.Fatalf("invalid explain envelope: %v", err)
	}
	return plan[0].Node.Hit + plan[0].Node.Read
}
