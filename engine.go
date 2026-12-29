package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/ncruces/go-sqlite3"
	"github.com/ncruces/go-sqlite3/vfs/memdb"
)

const (
	orderSchema = "CREATE TABLE orders (\n    id INTEGER PRIMARY KEY, tenant INTEGER NOT NULL, status TEXT NOT NULL,\n    created INTEGER NOT NULL, cents INTEGER NOT NULL, customer INTEGER NOT NULL\n)"
	insertOrder = "INSERT INTO orders VALUES (?, ?, ?, ?, ?, ?)"
	trialCount  = 8
	insertCount = 200
)

var workloads = map[string]struct{ query, key, payload string }{
	"feed": {
		"SELECT id, created, cents, customer FROM orders\nWHERE tenant = ? ORDER BY created DESC, id DESC LIMIT 50",
		"tenant, created DESC, id DESC", "cents, customer",
	},
	"queue": {
		"SELECT id, created, customer FROM orders\nWHERE tenant = ? AND status = 'pending'\nORDER BY created, id LIMIT 50",
		"tenant, status, created, id", "customer",
	},
	"revenue": {
		"SELECT status, sum(cents) FROM orders\nWHERE tenant = ? GROUP BY status ORDER BY status",
		"tenant, status", "cents",
	},
}

func fixtureDigest(rows []Order) string {
	// Protocol 1 hashes concatenated compact JSON arrays of 5,000 orders.
	hash := sha256.New()
	for chunk := range slices.Chunk(rows, 5000) {
		hash.Write([]byte("["))
		for i, r := range chunk {
			if i > 0 {
				hash.Write([]byte(","))
			}
			fmt.Fprintf(hash, "[%d,%d,%q,%d,%d,%d]", r.ID, r.Tenant, r.Status, r.Created, r.Cents, r.Customer)
		}
		hash.Write([]byte("]"))
	}
	return fmt.Sprintf("%x", hash.Sum(nil))
}

func resultDigest(rows [][]any) (string, error) {
	// Every projected value is an integer or a fixed status without commas.
	// Match Python json.dumps' delimiter spaces in existing protocol 1 exports.
	data, err := json.Marshal(rows)
	if err != nil {
		return "", err
	}
	spaced := strings.ReplaceAll(string(data), ",", ", ")
	return fmt.Sprintf("%x", sha256.Sum256([]byte(spaced))), nil
}

func insertOrders(ctx context.Context, stmt *sqlite3.Stmt, rows []Order) error {
	for _, r := range rows {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := errors.Join(stmt.BindInt(1, r.ID), stmt.BindInt(2, r.Tenant), stmt.BindText(3, r.Status),
			stmt.BindInt(4, r.Created), stmt.BindInt(5, r.Cents), stmt.BindInt(6, r.Customer)); err != nil {
			return err
		}
		if err := stmt.Exec(); err != nil {
			return err
		}
	}
	return nil
}

var snapshotSequence atomic.Uint64

func setupPair(ctx context.Context, left, right *sqlite3.Conn, rows []Order) error {
	if err := left.Exec(orderSchema + "; BEGIN"); err != nil {
		return err
	}
	insert, _, err := left.Prepare(insertOrder)
	if err != nil {
		return err
	}
	defer insert.Close()
	if err := insertOrders(ctx, insert, rows); err != nil {
		return err
	}
	if err := left.Exec("COMMIT"); err != nil {
		return err
	}

	// The driver's backup API accepts a URI. Use a transient in-process VFS
	// snapshot so both measured connections use the same private :memory: mode.
	name := fmt.Sprintf("querylab-%d", snapshotSequence.Add(1))
	memdb.Create(name, nil)
	defer memdb.Delete(name)
	uri := "file:/" + name + "?vfs=memdb"
	if err := left.Backup("main", uri); err != nil {
		return err
	}
	return right.Restore("main", uri)
}

func fetchRows(stmt *sqlite3.Stmt) ([][]any, error) {
	rows := make([][]any, 0, 50)
	width := stmt.ColumnCount()
	for stmt.Step() {
		values := make([]any, width)
		if err := stmt.Columns(values...); err != nil {
			return nil, err
		}
		rows = append(rows, values)
	}
	return rows, stmt.Reset()
}

func sqliteColumn(db *sqlite3.Conn, query string, column int) ([]string, error) {
	stmt, _, err := db.Prepare(query)
	if err != nil {
		return nil, err
	}
	defer stmt.Close()
	if stmt.BindCount() > 0 {
		if err := stmt.BindInt(1, 1); err != nil {
			return nil, err
		}
	}
	var values []string
	for stmt.Step() {
		values = append(values, stmt.ColumnText(column))
	}
	return values, stmt.Err()
}

func sqliteInfo(db *sqlite3.Conn) (Report, error) {
	options, err := sqliteColumn(db, "PRAGMA compile_options", 0)
	if err != nil {
		return nil, err
	}
	slices.Sort(options)
	stmt, _, err := db.Prepare("SELECT sqlite_version(),sqlite_source_id(),(SELECT count(*) FROM orders WHERE tenant=1)")
	if err != nil {
		return nil, err
	}
	defer stmt.Close()
	if !stmt.Step() {
		return nil, errors.Join(errors.New("missing SQLite metadata"), stmt.Err())
	}
	return Report{"sqlite": stmt.ColumnText(0), "go": runtime.Version(), "tenant_rows": stmt.ColumnInt(2),
		"runtime": Report{"source": stmt.ColumnText(1), "options": options}}, nil
}

func profileSQLite(db *sqlite3.Conn, query string, stmt *sqlite3.Stmt, build float64) (Report, error) {
	plan, err := sqliteColumn(db, "EXPLAIN QUERY PLAN "+query, 3)
	if err != nil {
		return nil, err
	}
	size, _, err := db.Prepare("SELECT page_count * page_size FROM pragma_page_count, pragma_page_size")
	if err != nil {
		return nil, err
	}
	defer size.Close()
	if !size.Step() {
		return nil, errors.Join(errors.New("missing SQLite page statistics"), size.Err())
	}
	return Report{
		"plan": plan, "bytes": size.ColumnInt(0), "build_ms": build,
		"vm_steps":       stmt.Status(sqlite3.STMTSTATUS_VM_STEP, false),
		"fullscan_steps": stmt.Status(sqlite3.STMTSTATUS_FULLSCAN_STEP, false),
		"sort_ops":       stmt.Status(sqlite3.STMTSTATUS_SORT, false),
	}, nil
}

func rolledBackInsert(ctx context.Context, db *sqlite3.Conn, insert *sqlite3.Stmt, orders []Order) (float64, error) {
	if err := db.Exec("BEGIN"); err != nil {
		return 0, err
	}
	before := db.TotalChanges()
	start := startClock()
	err := insertOrders(ctx, insert, orders)
	elapsed := elapsedMS(start)
	if err == nil && db.TotalChanges()-before != int64(len(orders)) {
		err = errors.New("incomplete write batch")
	}
	return elapsed, errors.Join(err, db.Exec("ROLLBACK"))
}

func trialMedian(samples []float64) float64 {
	values := slices.Clone(samples)
	slices.Sort(values)
	return (values[trialCount/2-1] + values[trialCount/2]) / 2
}

func sqliteRun(ctx context.Context, cfg Config) (Report, error) {
	if err := validate(cfg); err != nil {
		return nil, err
	}
	workload, ok := workloads[cfg.Scenario]
	if !ok {
		return nil, errors.New("unsupported SQLite workload")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	columns := map[string]string{"tenant": "tenant", "compound": workload.key, "covering": workload.key + ", " + workload.payload}
	ddl := "CREATE INDEX idx_orders ON orders (" + columns[cfg.Strategy] + ")"
	var pair [2]*sqlite3.Conn
	for i := range pair {
		db, err := sqlite3.Open(":memory:")
		if err != nil {
			return nil, err
		}
		defer db.Close()
		db.SetInterrupt(ctx)
		if err := db.Exec("PRAGMA temp_store=MEMORY; PRAGMA automatic_index=OFF"); err != nil {
			return nil, err
		}
		pair[i] = db
	}
	orders := generate(cfg.Seed, cfg.Rows+trialCount*insertCount, cfg.Skew)
	if err := setupPair(ctx, pair[0], pair[1], orders[:cfg.Rows]); err != nil {
		return nil, err
	}
	start := startClock()
	if err := pair[1].Exec(ddl); err != nil {
		return nil, err
	}
	build := [2]float64{0, elapsedMS(start)}
	report, err := sqliteInfo(pair[0])
	if err != nil {
		return nil, err
	}
	var reads, writes [2]*sqlite3.Stmt
	var sides [2]Report
	var expected [][]any
	for i, db := range pair {
		if err := db.Exec("ANALYZE"); err != nil {
			return nil, err
		}
		read, _, err := db.Prepare(workload.query)
		if err != nil {
			return nil, err
		}
		defer read.Close()
		if err := read.BindInt(1, 1); err != nil {
			return nil, err
		}
		write, _, err := db.Prepare(insertOrder)
		if err != nil {
			return nil, err
		}
		defer write.Close()
		reads[i], writes[i] = read, write
		result, err := fetchRows(read)
		if err != nil {
			return nil, err
		}
		if i == 0 {
			expected = result
		} else if !reflect.DeepEqual(expected, result) {
			return nil, errors.New("ordered results diverged")
		}
		sides[i], err = profileSQLite(db, workload.query, read, build[i])
		if err != nil {
			return nil, err
		}
	}
	var readTimes, writeTimes [2][]float64
	for round := range trialCount {
		for offset := range 2 {
			side := (round + offset) % 2
			started := startClock()
			rows, err := fetchRows(reads[side])
			elapsed := elapsedMS(started)
			if err != nil {
				return nil, err
			}
			if !reflect.DeepEqual(rows, expected) {
				return nil, errors.New("ordered results diverged")
			}
			readTimes[side] = append(readTimes[side], elapsed)
		}
	}
	warmup := generate(0, insertCount, cfg.Skew)
	for i := range warmup {
		warmup[i].ID = cfg.Rows + i + 1
		warmup[i].Created += cfg.Rows / 4
	}
	for i, db := range pair {
		if _, err := rolledBackInsert(ctx, db, writes[i], warmup); err != nil {
			return nil, err
		}
	}
	for round := range trialCount {
		first := cfg.Rows + round*insertCount
		batch := orders[first : first+insertCount]
		// Each trial rolls back. Reuse the next 200 IDs and creation-time
		// window as in protocol 1, preserving only the random draw sequence.
		for i := range batch {
			batch[i].ID -= round * insertCount
			batch[i].Created -= round * insertCount / 4
		}
		for offset := range 2 {
			side := (round + offset) % 2
			elapsed, err := rolledBackInsert(ctx, pair[side], writes[side], batch)
			if err != nil {
				return nil, err
			}
			writeTimes[side] = append(writeTimes[side], elapsed)
		}
	}
	for i, side := range sides {
		side["reads_ms"], side["writes_ms"] = readTimes[i], writeTimes[i]
		side["median_ms"], side["write_ms"] = trialMedian(readTimes[i]), trialMedian(writeTimes[i])
	}
	digest, err := resultDigest(expected)
	if err != nil {
		return nil, err
	}
	report["config"], report["protocol"], report["schema"] = cfg, 1, orderSchema
	report["sql"], report["params"], report["ddl"] = workload.query, []int{1}, ddl
	report["fixture_digest"], report["write_warmups"] = fixtureDigest(orders[:cfg.Rows]), 1
	report["baseline"], report["candidate"] = sides[0], sides[1]
	report["digest"], report["count"] = digest, len(expected)
	if sides[1]["median_ms"].(float64) <= 0 {
		return nil, errors.New("candidate duration below clock resolution")
	}
	report["speedup"] = sides[0]["median_ms"].(float64) / sides[1]["median_ms"].(float64)
	report["created_at"] = time.Now().UTC().Format(time.RFC3339Nano)
	return report, ctx.Err()
}
