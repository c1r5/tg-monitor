package cmd

import (
	"context"
	"fmt"
	"os"

	"github.com/c1r5/tg-monitor/core/postgres"
	"github.com/spf13/cobra"
)

// Execute runs the process and exits on error.
func Execute() {
	if err := Run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// Run parses --session and returns. The path is required and non-empty.
func Run(args []string) error {
	var sessionPath string
	root := &cobra.Command{
		Use:           "tg-monitor",
		Short:         "Monitora os chats da sessão Telegram",
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			if sessionPath == "" {
				return fmt.Errorf("session obrigatória")
			}
			return start(context.Background())
		},
	}
	root.Flags().StringVar(&sessionPath, "session", "", "caminho do bolt da sessão tdl")
	root.SetArgs(args)
	root.SetOut(os.Stdout)
	root.SetErr(os.Stderr)
	return root.Execute()
}

func start(ctx context.Context) error {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		return fmt.Errorf("DATABASE_URL obrigatória")
	}
	store, err := postgres.Open(ctx, dsn)
	if err != nil {
		return err
	}
	defer store.Close()
	return store.Migrate(ctx)
}
