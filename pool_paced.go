package main

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

const pacedArrivals = 32

type pacedSample struct {
	poolSample
	Arrival   float64 `json:"arrival_ms"`
	Lag       float64 `json:"lag_ms"`
	Scheduled float64 `json:"scheduled_ms"`
	Outcome   string  `json:"outcome"`
}

type pacedTrial struct {
	Elapsed    float64       `json:"elapsed_ms"`
	Throughput float64       `json:"throughput"`
	Goodput    float64       `json:"goodput"`
	Samples    []pacedSample `json:"samples"`
}

// Absolute targets avoid coordinated omission. A late wakeup consumes the
// original request budget and never moves any subsequent arrival forward.
func pumpArrivals(c Config, samples []pacedSample, slots chan int,
	waitUntil func(float64) (float64, error), dispatch func(*pacedSample)) error {
	for i := range samples {
		s := &samples[i]
		s.Operation = i + 1
		s.Arrival = float64(i*1000) / float64(c.Rate)
		now, err := waitUntil(s.Arrival)
		if err != nil {
			return err
		}
		s.Lag = now - s.Arrival
		s.Scheduled = s.Lag
		if s.Lag >= float64(c.DeadlineMS) {
			s.Outcome = "expired"
			continue
		}
		select {
		case s.Worker = <-slots:
			dispatch(s)
		default:
			// No goroutine, queue entry or retry for a rejected arrival.
			s.Outcome = "dropped"
		}
	}
	return nil
}

func pacedOperation(ctx context.Context, pool *pgxpool.Pool, c Config, s *pacedSample, now func() float64) error {
	// Include goroutine dispatch delay in the scheduler lag.
	s.Lag = now() - s.Arrival
	s.Scheduled = s.Lag
	remaining := float64(c.DeadlineMS) - s.Lag
	if remaining <= 0 {
		s.Outcome = "expired"
		return nil
	}
	lease, cancel := context.WithTimeout(ctx, time.Duration(remaining*float64(time.Millisecond)))
	conn, err := pool.Acquire(lease)
	s.Scheduled = now() - s.Arrival
	s.Acquire = s.Scheduled - s.Lag
	s.Total = s.Acquire
	timeout := errors.Is(lease.Err(), context.DeadlineExceeded)
	cancel()
	if err != nil && !timeout {
		return errors.New("paced acquisition failed")
	}
	if timeout || s.Scheduled >= float64(c.DeadlineMS) {
		if conn != nil {
			conn.Release()
		}
		s.Outcome = "expired"
		return nil
	}
	// Once service begins, finish and verify the result even if it becomes
	// late. The enclosing run timeout still cancels actual PostgreSQL work.
	if err := servePoolOp(ctx, conn, c.WorkMS, &s.poolSample); err != nil {
		return err
	}
	s.Scheduled = now() - s.Arrival
	s.Total = s.Scheduled - s.Lag
	s.Service = s.Total - s.Acquire
	s.Outcome = "on_time"
	if s.Scheduled > float64(c.DeadlineMS) {
		s.Outcome = "late"
	}
	return nil
}

func runPacedTrial(ctx context.Context, pool *pgxpool.Pool, c Config) (pacedTrial, error) {
	work, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	slots := make(chan int, c.Workers)
	for i := range c.Workers {
		slots <- i + 1
	}
	samples := make([]pacedSample, pacedArrivals)
	start := startClock()
	now := func() float64 { return elapsedMS(start) }
	waitUntil := func(target float64) (float64, error) {
		for {
			current := now()
			if current >= target {
				return current, work.Err()
			}
			select {
			case <-work.Done():
				return 0, work.Err()
			case <-time.After(time.Duration((target - current) * float64(time.Millisecond))):
			}
		}
	}
	var active sync.WaitGroup
	err := pumpArrivals(c, samples, slots, waitUntil, func(s *pacedSample) {
		active.Go(func() {
			defer func() { slots <- s.Worker }()
			if err := pacedOperation(work, pool, c, s, now); err != nil {
				cancel(err)
			}
		})
	})
	active.Wait()
	if cause := context.Cause(work); cause != nil {
		return pacedTrial{}, cause
	}
	if err != nil {
		return pacedTrial{}, err
	}
	// Keep the final arrival interval in the denominator for light loads.
	// Under saturation the observation window extends through the final drain.
	window := float64(pacedArrivals*1000) / float64(c.Rate)
	elapsed, err := waitUntil(window)
	if err != nil {
		return pacedTrial{}, err
	}
	trial := pacedTrial{Elapsed: elapsed, Samples: samples}
	var onTime, completed int
	for _, s := range samples {
		if s.Outcome == "on_time" {
			onTime++
		}
		if s.Outcome == "on_time" || s.Outcome == "late" {
			completed++
		}
	}
	trial.Goodput = float64(onTime) * 1000 / trial.Elapsed
	trial.Throughput = float64(completed) * 1000 / trial.Elapsed
	return trial, nil
}

func summarizePaced(trials []pacedTrial, size int, c Config) (Report, error) {
	if len(trials) != poolRounds {
		return nil, errors.New("missing paced trial")
	}
	counts := map[string]int{}
	var rates, goodputs, lag, scheduled, acquire, service, total []float64
	for _, trial := range trials {
		if len(trial.Samples) != pacedArrivals {
			return nil, errors.New("incomplete arrival schedule")
		}
		rates = append(rates, trial.Throughput)
		goodputs = append(goodputs, trial.Goodput)
		for i, s := range trial.Samples {
			if s.Operation != i+1 || s.Arrival != float64(i*1000)/float64(c.Rate) {
				return nil, errors.New("unmatched scheduled operation")
			}
			counts[s.Outcome]++
			lag = append(lag, s.Lag)
			switch s.Outcome {
			case "on_time", "late":
				if s.Checksum != poolChecksum || (s.Scheduled <= float64(c.DeadlineMS)) != (s.Outcome == "on_time") {
					return nil, errors.New("unverified paced completion")
				}
				scheduled = append(scheduled, s.Scheduled)
				acquire = append(acquire, s.Acquire)
				service = append(service, s.Service)
				total = append(total, s.Total)
			case "expired", "dropped":
				if s.Checksum != 0 || s.Service != 0 {
					return nil, errors.New("rejected operation entered service")
				}
			default:
				return nil, errors.New("missing paced outcome")
			}
		}
	}
	slices.Sort(rates)
	slices.Sort(goodputs)
	report := Report{"pool_size": size, "trials": trials, "offered": len(lag), "completed": len(total),
		"throughput": rates[len(rates)/2], "goodput": goodputs[len(goodputs)/2], "lag_ms": poolDistribution(lag)}
	for _, key := range []string{"on_time", "late", "expired", "dropped"} {
		report[key] = counts[key]
	}
	for key, values := range map[string][]float64{"acquire_ms": acquire, "service_ms": service, "total_ms": total, "scheduled_ms": scheduled} {
		if len(values) == 0 {
			report[key] = nil
		} else {
			report[key] = poolDistribution(values)
		}
	}
	return report, nil
}
