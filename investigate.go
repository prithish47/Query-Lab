package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

const manifestLimit = 64 << 10

type queryCase struct {
	Name string    `json:"name"`
	Args []*string `json:"args"`
}

type queryManifest struct {
	Version     int         `json:"version"`
	Hypothesis  string      `json:"hypothesis"`
	Baseline    string      `json:"baseline"`
	Candidate   string      `json:"candidate"`
	ResultOrder string      `json:"result_order"`
	Cases       []queryCase `json:"cases"`
}

func loadQueryManifest(r io.Reader) (queryManifest, error) {
	var m queryManifest
	data, err := io.ReadAll(io.LimitReader(r, manifestLimit+1))
	if err != nil {
		return m, err
	}
	if len(data) > manifestLimit {
		return m, errors.New("manifest exceeds 64 KiB")
	}
	data = bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})
	if !utf8.Valid(data) {
		return m, errors.New("manifest must be UTF-8")
	}
	if err := checkManifestKeys(json.NewDecoder(bytes.NewReader(data)), 0); err != nil {
		return m, err
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(&m); err != nil {
		return m, err
	}
	if d.Decode(new(any)) != io.EOF {
		return m, errors.New("expected exactly one manifest")
	}
	if m.Version != 1 || strings.TrimSpace(m.Hypothesis) == "" ||
		strings.TrimSpace(m.Baseline) == "" || strings.TrimSpace(m.Candidate) == "" ||
		m.Baseline == m.Candidate || len(m.Cases) < 1 || len(m.Cases) > 6 {
		return m, errors.New("expected version 1, a hypothesis, two distinct statements and 1 to 6 cases")
	}
	if m.ResultOrder != "" && m.ResultOrder != "ordered" && m.ResultOrder != "unordered" {
		return m, errors.New("result_order must be ordered or unordered")
	}
	m = normalizedQueryManifest(m)
	seen := make(map[string]bool)
	for _, c := range m.Cases {
		if strings.TrimSpace(c.Name) == "" || seen[c.Name] || len(c.Args) > 16 {
			return m, errors.New("cases need unique names and at most 16 arguments")
		}
		seen[c.Name] = true
	}
	return m, nil
}

// Check duplicate keys before decoding into structs, where last value otherwise wins.
func checkManifestKeys(d *json.Decoder, depth int) error {
	if depth > 5 {
		return errors.New("manifest nesting exceeds schema")
	}
	token, err := d.Token()
	if err != nil {
		return err
	}
	switch token {
	case json.Delim('{'):
		seen := make(map[string]bool)
		for d.More() {
			key, err := d.Token()
			if err != nil {
				return err
			}
			field, ok := key.(string)
			if !ok {
				return errors.New("expected a manifest field name")
			}
			name := strings.ToLower(field)
			if seen[name] {
				return errors.New("duplicate manifest key")
			}
			seen[name] = true
			if err := checkManifestKeys(d, depth+1); err != nil {
				return err
			}
		}
	case json.Delim('['):
		for d.More() {
			if err := checkManifestKeys(d, depth+1); err != nil {
				return err
			}
		}
	default:
		return nil
	}
	_, err = d.Token()
	return err
}

func normalizedQueryManifest(m queryManifest) queryManifest {
	if m.ResultOrder == "" {
		m.ResultOrder = "ordered"
	}
	m.Cases = slices.Clone(m.Cases)
	for i := range m.Cases {
		if len(m.Cases[i].Args) == 0 {
			m.Cases[i].Args = nil
		}
	}
	return m
}

func queryManifestSHA(m queryManifest) (string, error) {
	data, err := json.Marshal(normalizedQueryManifest(m))
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:]), nil
}

type queryAnswer struct {
	Rows   int    `json:"rows"`
	SHA256 string `json:"sha256"`
}

type querySide struct {
	MS   []*float64      `json:"client_ms"`
	Plan json.RawMessage `json:"explain"`
}

type queryCaseReport struct {
	Name      string      `json:"name"`
	Answer    queryAnswer `json:"answer"`
	Baseline  querySide   `json:"baseline"`
	Candidate querySide   `json:"candidate"`
}

func queryArgs(c queryCase) []any {
	args := []any{pgx.QueryExecModeExec}
	for _, arg := range c.Args {
		if arg == nil {
			args = append(args, nil)
		} else {
			args = append(args, *arg)
		}
	}
	return args
}

// Compare named, typed wire-text rows, including NULLs and duplicates.
func measureQuery(ctx context.Context, tx pgx.Tx, sql string, args []any, unordered bool) (queryAnswer, float64, error) {
	start := startClock()
	rows, err := tx.Query(ctx, sql, args...)
	if err != nil {
		return queryAnswer{}, 0, err
	}
	defer rows.Close()
	fields := rows.FieldDescriptions()
	if len(fields) == 0 {
		rows.Close()
		if err := rows.Err(); err != nil {
			return queryAnswer{}, 0, err
		}
	}
	if len(fields) == 0 || len(fields) > 64 {
		return queryAnswer{}, 0, errors.New("expected 1 to 64 result columns")
	}
	hash := sha256.New()
	var frame [8]byte
	writeSize := func(n uint64) {
		binary.BigEndian.PutUint64(frame[:], n)
		_, _ = hash.Write(frame[:])
	}
	writeSize(uint64(len(fields)))
	for _, field := range fields {
		writeSize(uint64(field.DataTypeOID))
		writeSize(uint64(len(field.Name)))
		_, _ = io.WriteString(hash, field.Name)
	}
	header := hash.Sum(nil)
	var rowHashes [][sha256.Size]byte
	var total int
	for rows.Next() {
		if len(rowHashes) == 10000 {
			return queryAnswer{}, 0, errors.New("result exceeds 10,000 rows")
		}
		hash.Reset()
		for _, value := range rows.RawValues() {
			if value == nil {
				writeSize(^uint64(0))
				continue
			}
			total += len(value)
			if total > 4<<20 {
				return queryAnswer{}, 0, errors.New("result exceeds 4 MiB")
			}
			writeSize(uint64(len(value)))
			_, _ = hash.Write(value)
		}
		var digest [sha256.Size]byte
		hash.Sum(digest[:0])
		rowHashes = append(rowHashes, digest)
	}
	if err := rows.Err(); err != nil {
		return queryAnswer{}, 0, err
	}
	elapsed := elapsedMS(start)
	if unordered {
		slices.SortFunc(rowHashes, func(a, b [sha256.Size]byte) int { return bytes.Compare(a[:], b[:]) })
	}
	hash.Reset()
	_, _ = hash.Write(header)
	for _, digest := range rowHashes {
		_, _ = hash.Write(digest[:])
	}
	return queryAnswer{Rows: len(rowHashes), SHA256: hex.EncodeToString(hash.Sum(nil))}, elapsed, nil
}

func compareQueryCase(ctx context.Context, tx pgx.Tx, m queryManifest, c queryCase) (queryCaseReport, error) {
	r := queryCaseReport{Name: c.Name}
	args := queryArgs(c)
	sql := [2]string{m.Baseline, m.Candidate}
	sides := [2]*querySide{&r.Baseline, &r.Candidate}
	labels := [2]string{"baseline", "candidate"}
	// One warmup per side, then four paired rounds with balanced order.
	for round, order := range [][2]int{{0, 1}, {0, 1}, {1, 0}, {0, 1}, {1, 0}} {
		for _, side := range order {
			answer, elapsed, err := measureQuery(ctx, tx, sql[side], args, m.ResultOrder == "unordered")
			if err != nil {
				return r, fmt.Errorf("%s: %w", labels[side], err)
			}
			if round == 0 && side == 0 {
				r.Answer = answer
			}
			if r.Answer != answer {
				return r, fmt.Errorf("%s result fingerprint differs from initial baseline (%s comparison, expected %d rows, got %d)",
					labels[side], m.ResultOrder, r.Answer.Rows, answer.Rows)
			}
			if round > 0 {
				// A below-resolution elapsed interval is unavailable.
				var sample *float64
				if elapsed > 0 {
					sample = &elapsed
				}
				sides[side].MS = append(sides[side].MS, sample)
			}
		}
	}
	for side, statement := range sql {
		err := tx.QueryRow(ctx, "EXPLAIN (ANALYZE, BUFFERS, TIMING OFF, FORMAT JSON) "+statement, args...).Scan(&sides[side].Plan)
		if err != nil {
			return r, fmt.Errorf("%s plan: %w", labels[side], err)
		}
	}
	return r, nil
}

func investigate(ctx context.Context, dsn string, m queryManifest) (Report, error) {
	m = normalizedQueryManifest(m)
	fingerprint, err := queryManifestSHA(m)
	if err != nil {
		return nil, err
	}
	db, err := pgx.Connect(ctx, dsn)
	if err != nil {
		return nil, errors.New("could not connect to the investigation database")
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 3*time.Second)
		defer stop()
		_ = db.Close(cleanup)
	}()
	tx, err := db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, err
	}
	defer rollbackInventory(tx)
	for _, setting := range []string{"SET LOCAL statement_timeout = '2500ms'", "SET LOCAL lock_timeout = '500ms'"} {
		if _, err := tx.Exec(ctx, setting); err != nil {
			return nil, err
		}
	}
	var runtime json.RawMessage
	if err := tx.QueryRow(ctx, `SELECT json_build_object(
		'server_version', current_setting('server_version'),
		'work_mem', current_setting('work_mem'),
		'search_path', current_setting('search_path'),
		'jit', current_setting('jit'),
		'max_parallel_workers_per_gather', current_setting('max_parallel_workers_per_gather'))`).Scan(&runtime); err != nil {
		return nil, err
	}
	var cases []queryCaseReport
	for _, c := range m.Cases {
		result, err := compareQueryCase(ctx, tx, m, c)
		if err != nil {
			return nil, fmt.Errorf("case %q: %w", c.Name, err)
		}
		cases = append(cases, result)
	}
	if err := tx.Rollback(ctx); err != nil {
		return nil, err
	}
	return Report{"format": "querylab-investigation-v2", "manifest_sha256": fingerprint,
		"result_order": m.ResultOrder,
		"hypothesis":   m.Hypothesis, "runtime": runtime, "cases": cases}, nil
}

func investigateCLI(args []string, out io.Writer) error {
	flags := flag.NewFlagSet("investigate", flag.ContinueOnError)
	path := flags.String("manifest", "", "trusted local query manifest")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 || *path == "" {
		return errors.New("expected investigate --manifest path")
	}
	dsn := os.Getenv("QUERYLAB_INVESTIGATION_DSN")
	if dsn == "" {
		return errors.New("set QUERYLAB_INVESTIGATION_DSN to a dedicated, disposable PostgreSQL database")
	}
	file, err := os.Open(*path)
	if err != nil {
		return err
	}
	defer file.Close()
	m, err := loadQueryManifest(file)
	if err != nil {
		return err
	}
	stop, release := signal.NotifyContext(context.Background(), os.Interrupt)
	defer release()
	ctx, cancel := context.WithTimeout(stop, 45*time.Second)
	defer cancel()
	report, err := investigate(ctx, dsn, m)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(report)
}
