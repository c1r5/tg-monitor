package cmd

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/c1r5/tg-monitor/core/postgres"
	"github.com/jackc/pgx/v5"
)

func TestSessionFlag(t *testing.T) {
	if err := Run(nil); err == nil {
		t.Fatal("sem --session: erro ausente")
	}
	if err := Run([]string{"session"}); err == nil {
		t.Fatal("subcommand session: erro ausente")
	}
	if err := Run([]string{"--session", ""}); err == nil {
		t.Fatal("--session vazio: erro ausente")
	}
	if err := Run([]string{"--session", filepath.Join(t.TempDir(), "default")}); err == nil {
		t.Fatal("DATABASE_URL ausente: erro ausente")
	}
	previous := serve
	serve = func(context.Context, string, *postgres.Store) error { return nil }
	t.Cleanup(func() { serve = previous })
	t.Setenv("DATABASE_URL", cmdDatabase(t))
	if err := Run([]string{"--session", filepath.Join(t.TempDir(), "default")}); err != nil {
		t.Fatal(err)
	}
}

func cmdDatabase(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, "postgres://tgmonitor:tgmonitor@127.0.0.1:54329/postgres?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Close(ctx) })
	const name = "tgmonitor_cmd"
	var exists bool
	if err := admin.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)`, name).Scan(&exists); err != nil {
		t.Fatal(err)
	}
	if !exists {
		if _, err := admin.Exec(ctx, `CREATE DATABASE `+name); err != nil {
			t.Fatal(err)
		}
	}
	return "postgres://tgmonitor:tgmonitor@127.0.0.1:54329/" + name + "?sslmode=disable"
}
