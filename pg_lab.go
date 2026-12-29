package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

type inventoryTables struct {
	stock, ledger string
}

type inventoryEvent struct {
	Session string  `json:"session"`
	Label   string  `json:"label"`
	MS      float64 `json:"ms"`
}

func inventoryConnect(ctx context.Context, dsn string) (*pgx.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	db, err := pgx.Connect(ctx, dsn)
	if err != nil {
		// Connection errors may contain credentials.
		return nil, errors.New("inventory connection unavailable")
	}
	_, err = db.Exec(ctx, `SET application_name = 'querylab-inventory';
		SET statement_timeout = '5s';
		SET lock_timeout = '4s';
		SET idle_in_transaction_session_timeout = '8s'`)
	if err != nil {
		closeInventory(db)
		return nil, err
	}
	return db, nil
}

func closeInventory(db *pgx.Conn) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = db.Close(ctx)
}

func rollbackInventory(tx pgx.Tx) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = tx.Rollback(ctx)
}

func inventory(ctx context.Context, cfg Config) (report Report, err error) {
	dsn := os.Getenv("QUERYLAB_DSN")
	if dsn == "" {
		return nil, errors.New("inventory lab is disabled")
	}
	a, err := inventoryConnect(ctx, dsn)
	if err != nil {
		return nil, err
	}
	defer closeInventory(a)
	b, err := inventoryConnect(ctx, dsn)
	if err != nil {
		return nil, err
	}
	defer closeInventory(b)
	var schema, version string
	if err := a.QueryRow(ctx, "SELECT current_schema(), current_setting('server_version')").Scan(&schema, &version); err != nil {
		return nil, err
	}
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return nil, err
	}
	suffix := hex.EncodeToString(id[:])
	tables := inventoryTables{
		stock:  pgx.Identifier{schema, "ql_stock_" + suffix}.Sanitize(),
		ledger: pgx.Identifier{schema, "ql_reservations_" + suffix}.Sanitize(),
	}
	// Register cleanup before DDL. Disconnects can obscure a successful commit.
	defer func() {
		// A canceled query can close its connection. Give cleanup its own deadline.
		cleanup, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		db := a
		if db.IsClosed() {
			db = b
		}
		if db.IsClosed() {
			replacement, connectErr := inventoryConnect(cleanup, dsn)
			if connectErr != nil {
				err = errors.Join(err, connectErr)
				return
			}
			defer closeInventory(replacement)
			db = replacement
		}
		_, dropErr := db.Exec(cleanup, "DROP TABLE IF EXISTS "+tables.ledger+", "+tables.stock)
		err = errors.Join(err, dropErr)
	}()
	_, err = a.Exec(ctx, "CREATE TABLE "+tables.stock+" (id integer PRIMARY KEY, stock integer NOT NULL CHECK (stock >= 0)); "+
		"CREATE TABLE "+tables.ledger+" (buyer text PRIMARY KEY, quantity integer NOT NULL)")
	if err != nil {
		return nil, err
	}
	baseline, err := tables.trial(ctx, a, b, cfg, false)
	if err != nil {
		return nil, err
	}
	candidate, err := tables.trial(ctx, a, b, cfg, true)
	if err != nil {
		return nil, err
	}
	return Report{"config": cfg, "postgres": version, "created_at": time.Now().UTC().Format(time.RFC3339Nano),
		"baseline": baseline, "candidate": candidate}, nil
}

// EXPLAIN ANALYZE actually executes the write. Keep it outside the timed race.
func inventoryPlan(ctx context.Context, db *pgx.Conn, update string, args []any) (map[string]any, error) {
	tx, err := db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer rollbackInventory(tx)
	var plans []map[string]any
	if err := tx.QueryRow(ctx, "EXPLAIN (ANALYZE, BUFFERS, FORMAT JSON) "+update, args...).Scan(&plans); err != nil {
		return nil, err
	}
	if len(plans) != 1 {
		return nil, errors.New("expected one inventory plan")
	}
	if err := tx.Rollback(ctx); err != nil {
		return nil, err
	}
	return plans[0], nil
}

func observeInventoryBlock(ctx context.Context, a pgx.Tx, pidB uint32, done <-chan struct{}) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for {
		var blocked bool
		if err := a.QueryRow(ctx, "SELECT pg_backend_pid() = ANY(pg_blocking_pids($1))", int(pidB)).Scan(&blocked); err != nil {
			return err
		}
		if blocked {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-done:
			return errors.New("missing inventory lock conflict")
		case <-tick.C:
		}
	}
}

func (t inventoryTables) trial(ctx context.Context, a, b *pgx.Conn, cfg Config, conditional bool) (Report, error) {
	if _, err := a.Exec(ctx, "DELETE FROM "+t.ledger+"; DELETE FROM "+t.stock); err != nil {
		return nil, err
	}
	if _, err := a.Exec(ctx, "INSERT INTO "+t.stock+" VALUES (1, $1)", cfg.Stock); err != nil {
		return nil, err
	}
	read := "SELECT stock FROM " + t.stock + " WHERE id = 1"
	update := "UPDATE " + t.stock + " SET stock = $1 WHERE id = 1 RETURNING stock"
	parameters := func(observed int) []any { return []any{observed - cfg.Quantity} }
	if conditional {
		update = "UPDATE " + t.stock + " SET stock = stock - $1 WHERE id = 1 AND stock >= $2 RETURNING stock"
		parameters = func(int) []any { return []any{cfg.Quantity, cfg.Quantity} }
	}
	plan, err := inventoryPlan(ctx, a, update, parameters(cfg.Stock))
	if err != nil {
		return nil, err
	}
	options := pgx.TxOptions{IsoLevel: pgx.ReadCommitted}
	left, err := a.BeginTx(ctx, options)
	if err != nil {
		return nil, err
	}
	defer rollbackInventory(left)
	right, err := b.BeginTx(ctx, options)
	if err != nil {
		return nil, err
	}
	defer rollbackInventory(right)

	start := time.Now()
	var mu sync.Mutex
	var events []inventoryEvent
	mark := func(session, label string) float64 {
		mu.Lock()
		defer mu.Unlock()
		ms := float64(time.Since(start)) / float64(time.Millisecond)
		events = append(events, inventoryEvent{session, label, ms})
		return ms
	}
	var first, second int
	if err := left.QueryRow(ctx, read).Scan(&first); err != nil {
		return nil, err
	}
	mark("A", "Read stock")
	if err := right.QueryRow(ctx, read).Scan(&second); err != nil {
		return nil, err
	}
	mark("B", "Read stock")
	if first != cfg.Stock || second != cfg.Stock {
		return nil, errors.New("unexpected starting inventory")
	}
	attempt := func(ctx context.Context, tx pgx.Tx, buyer string, observed int) (float64, error) {
		sent := mark(buyer, "UPDATE sent")
		var remaining int
		err := tx.QueryRow(ctx, update, parameters(observed)...).Scan(&remaining)
		elapsed := mark(buyer, "UPDATE returned") - sent
		if errors.Is(err, pgx.ErrNoRows) {
			mark(buyer, "Rejected")
			return elapsed, nil
		}
		if err != nil {
			return 0, err
		}
		if _, err := tx.Exec(ctx, "INSERT INTO "+t.ledger+" VALUES ($1, $2)", buyer, cfg.Quantity); err != nil {
			return 0, err
		}
		mark(buyer, "Reserved")
		return elapsed, nil
	}
	if _, err := attempt(ctx, left, "A", first); err != nil {
		return nil, err
	}
	pidB := b.PgConn().PID()
	work, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	var waitMS float64
	var attemptErr error
	go func() {
		defer close(done)
		waitMS, attemptErr = attempt(work, right, "B", second)
	}()
	// Join before any deferred rollback touches B's connection.
	defer func() {
		cancel()
		<-done
	}()
	if err := observeInventoryBlock(ctx, left, pidB, done); err != nil {
		return nil, err
	}
	mark("B", "Blocked by A")
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(time.Duration(cfg.HoldMS) * time.Millisecond):
	}
	if err := left.Commit(ctx); err != nil {
		return nil, err
	}
	mark("A", "Committed")
	<-done
	if attemptErr != nil {
		return nil, attemptErr
	}
	if err := right.Commit(ctx); err != nil {
		return nil, err
	}
	mark("B", "Committed")
	var final, count, units int
	if err := a.QueryRow(ctx, read).Scan(&final); err != nil {
		return nil, err
	}
	if err := a.QueryRow(ctx, "SELECT count(*), coalesce(sum(quantity), 0) FROM "+t.ledger).Scan(&count, &units); err != nil {
		return nil, err
	}
	expected := cfg.Stock - units
	return Report{
		"sql": update, "params": parameters(first), "events": events, "observed": []int{first, second},
		"blocked": true, "wait_ms": waitMS, "final_stock": final, "reservations": count,
		"expected_stock": expected, "consistent": final == expected && final >= 0, "plan": plan,
	}, nil
}
