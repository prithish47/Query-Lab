package main

import (
	"context"
	"errors"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	poolSQL = `SELECT (SELECT sum(i) FROM generate_series(1, 1000) AS g(i))
FROM pg_sleep($1::double precision / 1000.0)`
	poolChecksum   = 1000 * 1001 / 2
	poolOperations = 4
	poolRounds     = 3
)

type poolSample struct {
	Worker    int     `json:"worker"`
	Operation int     `json:"operation"`
	Acquire   float64 `json:"acquire_ms"`
	Service   float64 `json:"service_ms"`
	Total     float64 `json:"total_ms"`
	Checksum  int     `json:"checksum"`
}

type poolTrial struct {
	Elapsed    float64      `json:"elapsed_ms"`
	Throughput float64      `json:"throughput"`
	Samples    []poolSample `json:"samples"`
}

func openExperimentPool(ctx context.Context, dsn string, size int) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, errors.New("invalid pool connection configuration")
	}
	cfg.MaxConns = int32(size)
	cfg.MinConns = 0
	cfg.MinIdleConns = 0
	// Keep the timed batches focused on leases and workload service.
	cfg.ShouldPing = func(context.Context, pgxpool.ShouldPingParams) bool { return false }
	cfg.MaxConnLifetime = time.Hour
	cfg.MaxConnLifetimeJitter = 0
	cfg.MaxConnIdleTime = time.Hour
	cfg.ConnConfig.ConnectTimeout = 3 * time.Second
	cfg.ConnConfig.RuntimeParams["application_name"] = "querylab-pool"
	cfg.ConnConfig.RuntimeParams["statement_timeout"] = "3000"
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, errors.New("pool unavailable")
	}
	if err := warmPool(ctx, pool, size); err != nil {
		pool.Close()
		return nil, errors.New("pool warm-up failed")
	}
	return pool, nil
}

func warmPool(ctx context.Context, pool *pgxpool.Pool, size int) error {
	// Hold all checkouts together. Sequential acquire/release could warm only
	// one physical connection. Exercise the same prepared SQL without waiting.
	for range size {
		conn, err := pool.Acquire(ctx)
		if err != nil {
			return err
		}
		defer conn.Release()
		var checksum int
		if err := conn.QueryRow(ctx, poolSQL, 0.0).Scan(&checksum); err != nil {
			return err
		}
		if checksum != poolChecksum {
			return errors.New("warm-up checksum mismatch")
		}
	}
	return nil
}

func measurePoolOp(ctx context.Context, pool *pgxpool.Pool, workMS int, sample *poolSample) error {
	start := startClock()
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return errors.New("connection acquisition failed")
	}
	sample.Acquire = elapsedMS(start)
	err = servePoolOp(ctx, conn, workMS, sample)
	sample.Total = elapsedMS(start)
	sample.Service = sample.Total - sample.Acquire
	return err
}

func servePoolOp(ctx context.Context, conn *pgxpool.Conn, workMS int, sample *poolSample) error {
	// Each SELECT runs in its own implicit PostgreSQL transaction.
	defer conn.Release()
	err := conn.QueryRow(ctx, poolSQL, float64(workMS)).Scan(&sample.Checksum)
	if err != nil {
		return errors.New("pool operation failed")
	}
	if sample.Checksum != poolChecksum {
		return errors.New("pool checksum mismatch")
	}
	return nil
}

func runPoolTrial(ctx context.Context, pool *pgxpool.Pool, c Config) (poolTrial, error) {
	work, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	samples := make([]poolSample, c.Workers*poolOperations)
	var ready, done sync.WaitGroup
	ready.Add(c.Workers)
	gate := make(chan struct{})
	for worker := range c.Workers {
		done.Go(func() {
			ready.Done()
			<-gate
			// A client submits its next request only after returning the
			// previous connection. Each client owns disjoint sample slots.
			for op := range poolOperations {
				sample := &samples[worker*poolOperations+op]
				sample.Worker = worker + 1
				sample.Operation = op + 1
				if err := measurePoolOp(work, pool, c.WorkMS, sample); err != nil {
					cancel(err)
					return
				}
			}
		})
	}
	ready.Wait()
	start := startClock()
	close(gate)
	done.Wait()
	elapsed := elapsedMS(start)
	if err := context.Cause(work); err != nil {
		return poolTrial{}, err
	}
	if elapsed <= 0 {
		return poolTrial{}, errors.New("invalid trial duration")
	}
	return poolTrial{Elapsed: elapsed, Throughput: float64(len(samples)) * 1000 / elapsed, Samples: samples}, nil
}

// Nearest ranks use one-based ceil(p*N), including when the sample size is even.
func poolDistribution(values []float64) Report {
	slices.Sort(values)
	n := len(values)
	return Report{"p50": values[(50*n-1)/100], "p95": values[(95*n-1)/100], "max": values[n-1]}
}

func summarizePool(trials []poolTrial, size, workers int) (Report, error) {
	var acquire, service, total, rates []float64
	if len(trials) != poolRounds {
		return nil, errors.New("missing pool trial")
	}
	for _, trial := range trials {
		if len(trial.Samples) != workers*poolOperations {
			return nil, errors.New("incomplete pool trial")
		}
		rates = append(rates, trial.Throughput)
		for i, s := range trial.Samples {
			if s.Worker != i/poolOperations+1 || s.Operation != i%poolOperations+1 || s.Checksum != poolChecksum {
				return nil, errors.New("unmatched pool operation")
			}
			acquire = append(acquire, s.Acquire)
			service = append(service, s.Service)
			total = append(total, s.Total)
		}
	}
	slices.Sort(rates)
	return Report{"pool_size": size, "completed": len(total), "trials": trials, "throughput": rates[len(rates)/2],
		"acquire_ms": poolDistribution(acquire), "service_ms": poolDistribution(service), "total_ms": poolDistribution(total)}, nil
}

func poolRun(ctx context.Context, c Config) (Report, error) {
	if err := validate(c); err != nil || c.Scenario != "pool" {
		return nil, invalid
	}
	dsn := os.Getenv("QUERYLAB_DSN")
	if dsn == "" {
		return nil, errors.New("pool lab is disabled")
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	sizes := [2]int{1, c.PoolSize}
	var pools [2]*pgxpool.Pool
	for i, size := range sizes {
		pool, err := openExperimentPool(ctx, dsn, size)
		if err != nil {
			return nil, err
		}
		defer pool.Close()
		pools[i] = pool
	}
	var version string
	if err := pools[0].QueryRow(ctx, "SHOW server_version").Scan(&version); err != nil {
		return nil, errors.New("pool version check failed")
	}
	var trials [2][]poolTrial
	var paced [2][]pacedTrial
	for round := range poolRounds {
		for offset := range 2 {
			side := (round + offset) % 2
			if c.Mode == "open" {
				trial, err := runPacedTrial(ctx, pools[side], c)
				if err != nil {
					return nil, err
				}
				paced[side] = append(paced[side], trial)
				continue
			}
			trial, err := runPoolTrial(ctx, pools[side], c)
			if err != nil {
				return nil, err
			}
			trials[side] = append(trials[side], trial)
		}
	}
	var reports [2]Report
	for i, size := range sizes {
		var err error
		if c.Mode == "open" {
			reports[i], err = summarizePaced(paced[i], size, c)
		} else {
			reports[i], err = summarizePool(trials[i], size, c.Workers)
		}
		if err != nil {
			return nil, err
		}
	}
	report := Report{"config": c, "postgres": version, "sql": poolSQL, "created_at": time.Now().UTC().Format(time.RFC3339Nano),
		"rounds": poolRounds, "verified": true, "checksum": poolChecksum,
		"baseline": reports[0], "candidate": reports[1]}
	if c.Mode == "open" {
		report["arrivals_per_trial"] = pacedArrivals
	} else {
		report["operations_per_worker"] = poolOperations
	}
	return report, nil
}
