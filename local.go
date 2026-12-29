package main

import (
	"context"
	"crypto/rand"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"time"

	"github.com/jackc/pgx/v5"
)

// local owns one disposable cluster. Never target a caller-provided data directory.
func local(args []string) (err error) {
	flags := flag.NewFlagSet("local", flag.ContinueOnError)
	bin := flags.String("bin", filepath.Join(".runtime", "pgserver", "pginstall", "bin"), "PostgreSQL bin directory")
	addr := flags.String("addr", "127.0.0.1:8010", "loopback HTTP address")
	if err := flags.Parse(args); err != nil {
		return err
	}
	endpoint, err := netip.ParseAddrPort(*addr)
	if flags.NArg() != 0 || err != nil || !endpoint.Addr().IsLoopback() || endpoint.Port() == 0 {
		return errors.New("expected --addr with a loopback IP and a nonzero port")
	}
	dir, err := filepath.Abs(*bin)
	if err != nil {
		return err
	}
	for _, tool := range []string{"initdb", "pg_ctl"} {
		if _, err := exec.LookPath(filepath.Join(dir, tool)); err != nil {
			return fmt.Errorf("missing %s in %s; set --bin to the PostgreSQL bin directory", tool, dir)
		}
	}
	ctx, release := signal.NotifyContext(context.Background(), os.Interrupt)
	defer release()
	root, err := os.MkdirTemp("", "querylab-")
	if err != nil {
		return err
	}
	data := filepath.Join(root, "cluster")
	secret := filepath.Join(root, "password")
	control := func(args ...string) error {
		// Give shutdown an independent deadline even after an interrupt.
		limit, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		opts := append([]string{"-D", data, "-w", "-t", "20"}, args...)
		cmd := exec.CommandContext(limit, filepath.Join(dir, "pg_ctl"), opts...)
		cmd.Stderr = os.Stderr
		return cmd.Run()
	}
	startAttempted := false
	defer func() {
		// A failed start may have spawned a live server before timing out.
		if startAttempted {
			if stopErr := control("stop", "-m", "fast"); stopErr != nil {
				err = errors.Join(err, fmt.Errorf("PostgreSQL stop failed; retained %s: %w", root, stopErr))
				return
			}
		}
		err = errors.Join(err, os.RemoveAll(root))
	}()

	admin, password := rand.Text(), rand.Text()
	if err := os.WriteFile(secret, []byte(admin+"\n"), 0600); err != nil {
		return err
	}
	initCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	initDB := exec.CommandContext(initCtx, filepath.Join(dir, "initdb"), "-D", data,
		"--auth=scram-sha-256", "--no-locale", "--encoding=UTF8", "-U", "lab_admin", "--pwfile="+secret)
	initDB.Stderr = os.Stderr
	if err := initDB.Run(); err != nil {
		return fmt.Errorf("initdb failed: %w", err)
	}
	if err := os.Remove(secret); err != nil {
		return err
	}

	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	port := listener.Addr().(*net.TCPAddr).Port
	if err := listener.Close(); err != nil {
		return err
	}
	options := fmt.Sprintf("-h 127.0.0.1 -p %d -B 16MB -N 12 -c jit=off", port)
	startAttempted = true
	if err := control("start", "-l", filepath.Join(root, "server.log"), "-o", options); err != nil {
		return fmt.Errorf("PostgreSQL startup failed: %w", err)
	}

	dsn := func(user, token string) string {
		return fmt.Sprintf("postgresql://%s:%s@127.0.0.1:%d/postgres?sslmode=disable", user, token, port)
	}
	setup, finish := context.WithTimeout(ctx, 10*time.Second)
	defer finish()
	db, err := pgx.Connect(setup, dsn("lab_admin", admin))
	if err != nil {
		return errors.New("local PostgreSQL administrator connection failed")
	}
	// CREATE ROLE cannot bind parameters. rand.Text emits only base32 characters.
	_, err = db.Exec(setup, "CREATE ROLE experiment LOGIN PASSWORD '"+password+"' CONNECTION LIMIT 5; "+
		"REVOKE CONNECT, TEMP ON DATABASE postgres FROM PUBLIC; "+
		"GRANT CONNECT, TEMP ON DATABASE postgres TO experiment; "+
		"REVOKE ALL ON SCHEMA public FROM PUBLIC; "+
		"CREATE SCHEMA experiments AUTHORIZATION experiment; "+
		"ALTER ROLE experiment SET search_path TO experiments")
	closeInventory(db)
	if err != nil {
		return errors.New("local PostgreSQL role setup failed")
	}
	previous, exists := os.LookupEnv("QUERYLAB_DSN")
	if err := os.Setenv("QUERYLAB_DSN", dsn("experiment", password)); err != nil {
		return err
	}
	defer func() {
		if exists {
			_ = os.Setenv("QUERYLAB_DSN", previous)
		} else {
			_ = os.Unsetenv("QUERYLAB_DSN")
		}
	}()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return command([]string{"serve", "--addr", endpoint.String()})
}
