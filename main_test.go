package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const feedBody = `{"scenario":"feed","strategy":"compound","seed":42,"rows":10000,"skew":10}`
const poolBody = `{"scenario":"pool","workers":8,"pool_size":4,"work_ms":30}`
const inventoryBody = `{"scenario":"inventory","stock":1,"quantity":1,"hold_ms":50}`

func requestRun(ctx context.Context, handler http.Handler, body, media string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/run", strings.NewReader(body)).WithContext(ctx)
	req.Header.Set("Content-Type", media)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	return w
}

func getPath(handler http.Handler, path string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
	return w
}

func TestHTTPValidation(t *testing.T) {
	t.Setenv("QUERYLAB_DSN", "")
	handler := routes(func(context.Context, Config) (Report, error) {
		t.Fatal("invalid request reached worker")
		return nil, nil
	})
	for _, tc := range []struct {
		body   string
		status int
	}{
		{"", 400}, {"{", 400}, {feedBody + " {}", 400},
		{strings.Replace(feedBody, "42", "true", 1), 400},
		{strings.Replace(feedBody, "42", "null", 1), 400},
		{strings.Replace(feedBody, "10000", "1000000", 1), 400},
		{strings.Replace(feedBody, "42", `42,"seed":4`, 1), 400},
		{strings.Replace(feedBody, "42", `42,"sql":"SELECT 1"`, 1), 400},
		{strings.Replace(inventoryBody, "50", "9999", 1), 400},
		{inventoryBody, 503},
		{poolBody, 503},
		{strings.Replace(poolBody, "8", "128", 1), 400},
		{strings.Replace(poolBody, "4", "1", 1), 400},
		{strings.Replace(poolBody, "30", "null", 1), 400},
		{strings.Replace(poolBody, "\"workers\":8", "\"rows\":10000", 1), 400},
		{feedBody + strings.Repeat(" ", 4097), 413},
	} {
		w := requestRun(context.Background(), handler, tc.body, "application/json")
		if w.Code != tc.status || !json.Valid(w.Body.Bytes()) {
			t.Errorf("expected %d, received %d: %s", tc.status, w.Code, w.Body)
		}
	}
	if w := requestRun(context.Background(), handler, feedBody, "text/plain"); w.Code != 415 {
		t.Errorf("unexpected media response %d", w.Code)
	}
}

func TestHTTPQuota(t *testing.T) {
	handler := routes(func(context.Context, Config) (Report, error) { return Report{}, nil })
	for i := 0; i < 30; i++ {
		if w := requestRun(context.Background(), handler, feedBody, "application/json; charset=utf-8"); w.Code != 200 {
			t.Fatalf("start %d returned %d", i, w.Code)
		}
	}
	denied := requestRun(context.Background(), handler, feedBody, "application/json")
	if denied.Code != 429 || denied.Header().Get("Retry-After") == "" {
		t.Fatal("expected 429 with retry interval")
	}
	now := time.Now()
	l := &lab{starts: make([]time.Time, 30)}
	for i := range l.starts {
		l.starts[i] = now
	}
	if l.admit(now.Add(time.Minute-time.Nanosecond)) != 429 || l.admit(now.Add(time.Minute)) != 0 {
		t.Fatal("rolling window boundary")
	}
}

func TestHTTPBusyAndCancellationRecovery(t *testing.T) {
	t.Setenv("QUERYLAB_DSN", "test-secret")
	started := make(chan struct{})
	handler := routes(func(ctx context.Context, c Config) (Report, error) {
		if c.Scenario == "inventory" {
			close(started)
			<-ctx.Done()
			return nil, ctx.Err()
		}
		return Report{"config": c}, nil
	})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	done := make(chan int, 1)
	go func() { done <- requestRun(ctx, handler, inventoryBody, "application/json").Code }()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("worker did not start")
	}
	health := getPath(handler, "/health")
	var status struct {
		Busy, Postgres bool
		Counters       map[string]int64
	}
	if health.Code != 200 || json.Unmarshal(health.Body.Bytes(), &status) != nil || !status.Busy || !status.Postgres || strings.Contains(health.Body.String(), "test-secret") {
		t.Fatal("unexpected health during work")
	}
	if requestRun(ctx, handler, feedBody, "application/json").Code != 409 {
		t.Fatal("overlap accepted")
	}
	cancel()
	select {
	case code := <-done:
		if code != 503 {
			t.Fatalf("interrupted status %d", code)
		}
	case <-time.After(time.Second):
		t.Fatal("worker stuck after cancel")
	}
	if requestRun(context.Background(), handler, feedBody, "application/json").Code != 200 {
		t.Fatal("slot unavailable after cancel")
	}
	if json.Unmarshal(getPath(handler, "/health").Body.Bytes(), &status) != nil || status.Busy || status.Counters["feed_completed"] != 1 || status.Counters["http_409"] != 1 || status.Counters["http_503"] != 1 {
		t.Fatalf("unexpected counters %+v", status)
	}
}

func TestHTTPWorkerFailureRedaction(t *testing.T) {
	handler := routes(func(context.Context, Config) (Report, error) { return nil, errors.New("private connection detail") })
	w := requestRun(context.Background(), handler, feedBody, "application/json")
	if w.Code != 500 || strings.Contains(w.Body.String(), "private") {
		t.Fatal("unsafe error response")
	}
}

func TestHTTPAssets(t *testing.T) {
	handler := routes(nil)
	for _, path := range []string{"/", "/lab", "/static/home.js", "/static/home.css", "/static/flow.js", "/static/app.js", "/static/inventory.js", "/static/style.css", "/static/inventory.css", "/static/icon.svg"} {
		w := getPath(handler, path)
		if w.Code != 200 || w.Body.Len() == 0 || w.Header().Get("Content-Security-Policy") == "" || w.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s status %d or missing security headers", path, w.Code)
		}
	}
	if getPath(handler, "/main.go").Code != 404 || getPath(handler, "/api/run").Code != 405 {
		t.Fatal("unexpected route exposed")
	}
}

func TestHTTPPacedConfiguration(t *testing.T) {
	t.Setenv("QUERYLAB_DSN", "test-secret")
	valid := `{"scenario":"pool","workers":8,"pool_size":4,"work_ms":30,"mode":"open","rate":100,"deadline_ms":50}`
	calls := 0
	handler := routes(func(_ context.Context, cfg Config) (Report, error) {
		calls++
		if cfg.Mode != "open" || cfg.Rate != 100 || cfg.DeadlineMS != 50 {
			t.Fatalf("incorrect paced configuration: %+v", cfg)
		}
		return Report{}, nil
	})
	for _, input := range []string{
		strings.Replace(valid, "100", "100000", 1),
		strings.Replace(valid, "50", "null", 1),
		strings.Replace(valid, `"mode":"open"`, `"mode":"closed"`, 1),
		strings.Replace(valid, `"rate":100,`, "", 1),
		strings.Replace(valid, `"rate":100,`, `"rate":100,"rate":100,`, 1),
	} {
		if w := requestRun(t.Context(), handler, input, "application/json"); w.Code != 400 {
			t.Fatalf("invalid paced configuration reached engine: %s", input)
		}
	}
	if w := requestRun(t.Context(), handler, valid, "application/json"); w.Code != 200 || calls != 1 {
		t.Fatalf("expected one paced execution, got %d calls and HTTP %d", calls, w.Code)
	}
}
