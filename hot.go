package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	hotSelect = "SELECT payload FROM pg_temp.ql_hot WHERE tenant = 1 ORDER BY payload"
	hotUpdate = "UPDATE pg_temp.ql_hot SET payload = payload + 1 WHERE id % 5 = 0"
)

func hotCLI(args []string, output io.Writer) error {
	flags := flag.NewFlagSet("hot", flag.ContinueOnError)
	rows := flags.Int("rows", 10000, "fixture rows (1000, 10000, 20000)")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 || (*rows != 1000 && *rows != 10000 && *rows != 20000) {
		return invalid
	}
	dsn := os.Getenv("QUERYLAB_DSN")
	if dsn == "" {
		return errors.New("set QUERYLAB_DSN to a dedicated PostgreSQL lab")
	}
	stop, release := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer release()
	ctx, cancel := context.WithTimeout(stop, 20*time.Second)
	defer cancel()
	report, err := hotRun(ctx, dsn, *rows)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New("HOT experiment failed; check PostgreSQL 13+, TEMP privilege and track_counts")
	}
	encoder := json.NewEncoder(output)
	encoder.SetIndent("", "  ")
	return encoder.Encode(report)
}

func hotRun(ctx context.Context, dsn string, rows int) (Report, error) {
	db, err := inventoryConnect(ctx, dsn)
	if err != nil {
		return nil, err
	}
	// A private session owns both temporary fixtures, including on cancellation.
	defer closeInventory(db)
	if _, err := db.Exec(ctx, "SET application_name = 'querylab-hot'"); err != nil {
		return nil, err
	}
	var version string
	if err := db.QueryRow(ctx, "SHOW server_version").Scan(&version); err != nil {
		return nil, err
	}
	report := Report{
		"config":   Report{"scenario": "hot", "rows": rows, "fillfactor": 70},
		"postgres": version, "select_sql": hotSelect, "update_sql": hotUpdate,
		"scope": "Temporary tables use local buffers. WAL figures cannot estimate durable table writes.",
	}
	for _, side := range []string{"baseline", "candidate"} {
		ddl := "CREATE INDEX ql_hot_tenant ON pg_temp.ql_hot (tenant)"
		if side == "candidate" {
			ddl += " INCLUDE (payload)"
		}
		trial, err := hotTrial(ctx, db, rows, ddl)
		if err != nil {
			return nil, err
		}
		report[side] = trial
	}
	report["verified"] = true
	report["created_at"] = time.Now().UTC().Format(time.RFC3339Nano)
	return report, nil
}

// Check both variants against a deterministic oracle. One in five rows changes,
// leaving room for same-page tuple versions at fillfactor 70.
func hotTrial(ctx context.Context, db *pgx.Conn, rows int, ddl string) (Report, error) {
	if _, err := db.Exec(ctx, "CREATE TEMP TABLE ql_hot (id int PRIMARY KEY, tenant int NOT NULL, payload int NOT NULL) WITH (fillfactor=70)"); err != nil {
		return nil, err
	}
	if _, err := db.Exec(ctx, "INSERT INTO pg_temp.ql_hot SELECT i, 1 + i % 100, 2*i FROM generate_series(1, $1::int) AS g(i)", rows); err != nil {
		return nil, err
	}
	if _, err := db.Exec(ctx, ddl); err != nil {
		return nil, err
	}
	// VACUUM must run outside a transaction. It establishes all-visible pages
	// before measuring whether the planner can avoid heap visits.
	if _, err := db.Exec(ctx, "VACUUM ANALYZE pg_temp.ql_hot"); err != nil {
		return nil, err
	}
	var size int64
	if err := db.QueryRow(ctx, "SELECT pg_relation_size('pg_temp.ql_hot_tenant')").Scan(&size); err != nil {
		return nil, err
	}
	var readPlan, writePlan []map[string]any
	if err := db.QueryRow(ctx, "EXPLAIN (ANALYZE, BUFFERS, FORMAT JSON) "+hotSelect).Scan(&readPlan); err != nil {
		return nil, err
	}
	results, err := db.Query(ctx, hotSelect)
	if err != nil {
		return nil, err
	}
	values, err := pgx.CollectRows(results, pgx.RowTo[int])
	if err != nil || len(values) != rows/100 {
		return nil, errors.New("unexpected tenant result count")
	}
	for i, value := range values {
		if value != (i+1)*200 {
			return nil, errors.New("unexpected ordered payload")
		}
	}

	tx, err := db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer rollbackInventory(tx)
	if err := tx.QueryRow(ctx, "EXPLAIN (ANALYZE, BUFFERS, WAL, FORMAT JSON) "+hotUpdate).Scan(&writePlan); err != nil {
		return nil, err
	}
	var updated, hot int
	if err := tx.QueryRow(ctx, "SELECT n_tup_upd, n_tup_hot_upd FROM pg_stat_xact_user_tables WHERE relid = 'pg_temp.ql_hot'::regclass").Scan(&updated, &hot); err != nil {
		return nil, err
	}
	var matched int
	if err := tx.QueryRow(ctx, "SELECT count(*) FROM pg_temp.ql_hot WHERE id BETWEEN 1 AND $1 AND tenant = 1 + id % 100 AND payload = 2*id + (id % 5 = 0)::int", rows).Scan(&matched); err != nil {
		return nil, err
	}
	if matched != rows || updated != rows/5 || hot < 0 || hot > updated || len(readPlan) != 1 || len(writePlan) != 1 {
		return nil, errors.New("inconsistent HOT evidence")
	}
	if err := tx.Rollback(ctx); err != nil {
		return nil, err
	}
	if _, err := db.Exec(ctx, "DROP TABLE pg_temp.ql_hot"); err != nil {
		return nil, err
	}
	return Report{
		"ddl": ddl, "index_bytes": size, "select_plan": readPlan[0], "update_plan": writePlan[0],
		"selected_rows": len(values), "verified_rows": matched, "n_tup_upd": updated, "n_tup_hot_upd": hot,
		"hot_fraction": float64(hot) / float64(updated),
	}, nil
}
