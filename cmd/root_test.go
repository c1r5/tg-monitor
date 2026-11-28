package cmd

import (
	"path/filepath"
	"testing"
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
	path := filepath.Join(t.TempDir(), "default")
	if err := Run([]string{"--session", path}); err != nil {
		t.Fatal(err)
	}
}
