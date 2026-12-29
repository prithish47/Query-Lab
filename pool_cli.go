package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func poolCLI(args []string, output io.Writer) error {
	flags := flag.NewFlagSet("pool", flag.ContinueOnError)
	workers := flags.Int("workers", 8, "concurrent closed-loop clients")
	capacity := flags.Int("pool-size", 4, "candidate connection limit")
	hold := flags.Int("work-ms", 30, "server hold duration per operation")
	rate := flags.Int("rate", 0, "scheduled arrivals per second, or 0 for closed-loop")
	deadline := flags.Int("deadline-ms", 100, "end-to-end open-loop deadline")
	replay := flags.String("replay", "", "previous pool report JSON")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return invalid
	}
	cfg := Config{Scenario: "pool", Workers: *workers, PoolSize: *capacity, WorkMS: *hold}
	if *rate != 0 {
		cfg.Mode = "open"
		cfg.Rate = *rate
		cfg.DeadlineMS = *deadline
	}
	var prior struct {
		Config json.RawMessage `json:"config"`
	}
	if *replay != "" {
		if flags.NFlag() != 1 {
			return errors.New("replay uses the exported settings")
		}
		report, err := os.Open(*replay)
		if err != nil {
			return err
		}
		defer report.Close()
		const maxReportBytes = 1 << 20
		data, err := io.ReadAll(io.LimitReader(report, maxReportBytes+1))
		if err != nil || len(data) > maxReportBytes {
			return errors.New("could not read pool report within 1 MiB")
		}
		data = bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})
		if err := json.Unmarshal(data, &prior); err != nil {
			return err
		}
		cfg, err = readConfig(bytes.NewReader(prior.Config))
		if err != nil || cfg.Scenario != "pool" {
			return invalid
		}
	}
	if err := validate(cfg); err != nil {
		return err
	}
	stop, release := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer release()
	ctx, cancel := context.WithTimeout(stop, 25*time.Second)
	defer cancel()
	report, err := poolRun(ctx, cfg)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New("pool experiment failed; check the dedicated PostgreSQL instance and QUERYLAB_DSN")
	}
	encoder := json.NewEncoder(output)
	encoder.SetIndent("", "  ")
	return encoder.Encode(report)
}
