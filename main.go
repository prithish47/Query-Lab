package main

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"sync"
	"syscall"
	"time"
)

//go:embed static/*
var assets embed.FS

type lab struct {
	mu       sync.Mutex
	active   bool
	starts   []time.Time
	counters map[string]int64
	execute  func(context.Context, Config) (Report, error)
}

func (l *lab) admit(now time.Time) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.active {
		return 409
	}
	for len(l.starts) > 0 && now.Sub(l.starts[0]) >= time.Minute {
		l.starts = l.starts[1:]
	}
	if len(l.starts) >= 30 {
		return 429
	}
	l.starts = append(l.starts, now)
	l.active = true
	return 0
}

func respond(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func (l *lab) health(w http.ResponseWriter, r *http.Request) {
	l.mu.Lock()
	counters := make(map[string]int64)
	for key, value := range l.counters {
		counters[key] = value
	}
	busy := l.active
	l.mu.Unlock()
	respond(w, 200, Report{"status": "ok", "busy": busy, "postgres": os.Getenv("QUERYLAB_DSN") != "", "counters": counters})
}

func (l *lab) run(w http.ResponseWriter, r *http.Request) {
	fail := func(code int, msg string) {
		l.mu.Lock()
		l.counters[fmt.Sprintf("http_%d", code)]++
		l.mu.Unlock()
		respond(w, code, Report{"error": msg})
	}
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		fail(415, "Send JSON.")
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4096))
	if err != nil {
		fail(413, "Body exceeds 4096 bytes.")
		return
	}
	cfg, err := readConfig(bytes.NewReader(data))
	if err != nil {
		fail(400, "Invalid experiment settings.")
		return
	}
	if postgresScenario(cfg.Scenario) && os.Getenv("QUERYLAB_DSN") == "" {
		fail(503, "PostgreSQL lab is offline.")
		return
	}
	start := time.Now()
	switch l.admit(start) {
	case 409:
		fail(409, "Another experiment is running. Retry shortly.")
		return
	case 429:
		w.Header().Set("Retry-After", "60")
		fail(429, "Lab at capacity. Retry in one minute.")
		return
	}
	defer func() { l.mu.Lock(); l.active = false; l.mu.Unlock() }()
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	result, err := l.execute(ctx, cfg)
	if err != nil {
		if ctx.Err() != nil || errors.Is(err, context.DeadlineExceeded) {
			fail(503, "Experiment interrupted.")
			return
		}
		fail(500, "Experiment failed. Results withheld.")
		return
	}
	elapsed := time.Since(start).Milliseconds()
	result["elapsed_ms"] = elapsed
	l.mu.Lock()
	l.counters[cfg.Scenario+"_completed"]++
	l.counters["worker_ms"] += elapsed
	l.mu.Unlock()
	respond(w, 200, result)
}

func routes(execute func(context.Context, Config) (Report, error)) http.Handler {
	l := &lab{execute: execute, counters: make(map[string]int64)}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", l.health)
	mux.HandleFunc("POST /api/run", l.run)
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) { http.ServeFileFS(w, r, assets, "static/home.html") })
	mux.HandleFunc("GET /lab", func(w http.ResponseWriter, r *http.Request) { http.ServeFileFS(w, r, assets, "static/index.html") })
	mux.Handle("GET /static/", http.FileServerFS(assets))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		mux.ServeHTTP(w, r)
	})
}

func execute(ctx context.Context, c Config) (Report, error) {
	// PostgreSQL needs cooperative cancellation to unwind transactions and clean up.
	if c.Scenario == "pool" {
		return poolRun(ctx, c)
	}
	if c.Scenario == "inventory" {
		return inventory(ctx, c)
	}
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, exe, "sqlite-worker")
	cmd.Env = []string{"GOMAXPROCS=1", "GOMEMLIMIT=160MiB"}
	payload, err := json.Marshal(c)
	if err != nil {
		return nil, err
	}
	cmd.Stdin = bytes.NewReader(payload)
	output, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	var report Report
	err = json.Unmarshal(output, &report)
	return report, err
}

func command(args []string) error {
	if len(args) == 0 {
		args = []string{"serve"}
	}
	switch args[0] {
	case "local":
		return local(args[1:])
	case "hot":
		return hotCLI(args[1:], os.Stdout)
	case "investigate":
		return investigateCLI(args[1:], os.Stdout)
	case "pool":
		return poolCLI(args[1:], os.Stdout)
	case "bench", "study":
		return benchmarkCLI(args)
	case "sqlite-worker":
		cfg, err := readConfig(os.Stdin)
		if err != nil || postgresScenario(cfg.Scenario) {
			return invalid
		}
		result, err := sqliteRun(context.Background(), cfg)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(result)
	case "serve":
		flags := flag.NewFlagSet("serve", flag.ContinueOnError)
		addr := flags.String("addr", "127.0.0.1:8000", "HTTP listen address")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		server := &http.Server{Addr: *addr, Handler: routes(execute), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 8 * time.Second, WriteTimeout: 35 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 8192}
		stop, release := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer release()
		exited := make(chan error, 1)
		go func() { exited <- server.ListenAndServe() }()
		log.Printf("QueryLab listening on %s", *addr)
		select {
		case err := <-exited:
			return err
		case <-stop.Done():
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			return server.Shutdown(ctx)
		}
	default:
		return errors.New("expected serve, local, bench, study, pool, hot or investigate")
	}
}

func main() {
	if err := command(os.Args[1:]); err != nil {
		log.Fatal(err)
	}
}
