package cmd

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/c1r5/tg-monitor/core/postgres"
	pgdriver "gorm.io/driver/postgres"
	"gorm.io/gorm"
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
	var imagesFlag bool
	var served int
	serve = func(_ context.Context, _ string, _ *postgres.Store, withImages bool) error {
		served++
		imagesFlag = withImages
		return nil
	}
	t.Cleanup(func() { serve = previous })
	t.Setenv("DATABASE_URL", cmdDatabase(t))
	if err := Run([]string{"--session", filepath.Join(t.TempDir(), "default")}); err != nil {
		t.Fatal(err)
	}
	if served != 1 || imagesFlag {
		t.Fatalf("sem --with-images: chamadas=%d flag=%t", served, imagesFlag)
	}
	if err := Run([]string{"--session", filepath.Join(t.TempDir(), "default"), "--with-images"}); err != nil {
		t.Fatal(err)
	}
	if served != 2 || !imagesFlag {
		t.Fatalf("com --with-images: chamadas=%d flag=%t", served, imagesFlag)
	}
}

func cmdDatabase(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	admin, err := gorm.Open(pgdriver.Open("postgres://tgmonitor:tgmonitor@127.0.0.1:54329/postgres?sslmode=disable"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := admin.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := sqlDB.Close(); err != nil {
			t.Errorf("fecha conexão: %v", err)
		}
	})
	const name = "tgmonitor_cmd"
	var exists bool
	if err := admin.WithContext(ctx).Raw(`SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = ?)`, name).Scan(&exists).Error; err != nil {
		t.Fatal(err)
	}
	if !exists {
		if err := admin.Exec(`CREATE DATABASE ` + name).Error; err != nil {
			t.Fatal(err)
		}
	}
	return "postgres://tgmonitor:tgmonitor@127.0.0.1:54329/" + name + "?sslmode=disable"
}
