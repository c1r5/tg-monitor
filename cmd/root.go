package cmd

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/c1r5/tg-monitor/core/broker"
	"github.com/c1r5/tg-monitor/core/model"
	"github.com/c1r5/tg-monitor/core/postgres"
	"github.com/c1r5/tg-monitor/core/telegram"
	"github.com/c1r5/tg-monitor/internal/monitor"
	"github.com/c1r5/tg-monitor/pkgs/module"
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
			ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
			defer stop()
			return start(ctx, sessionPath)
		},
	}
	root.Flags().StringVar(&sessionPath, "session", "", "caminho do bolt da sessão tdl")
	root.SetArgs(args)
	root.SetOut(os.Stdout)
	root.SetErr(os.Stderr)
	return root.Execute()
}

func start(ctx context.Context, sessionPath string) error {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		return fmt.Errorf("DATABASE_URL obrigatória")
	}
	store, err := postgres.Open(ctx, dsn)
	if err != nil {
		return err
	}
	defer store.Close()
	if err := store.Migrate(ctx); err != nil {
		return err
	}
	return serve(ctx, sessionPath, store)
}

func defaultServe(ctx context.Context, sessionPath string, store *postgres.Store) error {
	natsURL := os.Getenv("NATS_URL")
	if natsURL == "" {
		return fmt.Errorf("NATS_URL obrigatória")
	}
	feed, err := broker.Open(ctx, natsURL)
	if err != nil {
		return err
	}
	defer feed.Close()
	client := telegram.NewTelegramClient(nil)
	client.Configure(telegram.Options{Path: sessionPath})
	mod := monitor.NewModule(module.ModuleOptions{
		Store:     store,
		Dialogs:   client,
		Joiner:    client,
		History:   client,
		Publisher: feed,
	})
	client.HandleLive(func(ctx context.Context, peer model.Peer, msg model.HistoryMessage) error {
		return mod.Live(ctx, peer, msg, time.Now().Unix())
	})
	client.HandleGap(func(ctx context.Context, channelID int64) error {
		return mod.CatchUp(ctx, channelID, time.Now().Unix())
	})
	reconnect := monitor.NewPace(nil)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		err := client.Run(ctx, func(ctx context.Context) error {
			return monitor.Loop(ctx, monitor.NewPace(nil), monitor.Sleep, func(ctx context.Context) error {
				err := mod.Run(ctx, time.Now().Unix())
				if err != nil {
					fmt.Fprintln(os.Stderr, err)
				}
				return err
			})
		})
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err == nil {
			return nil
		}
		fmt.Fprintln(os.Stderr, err)
		if err := monitor.Sleep(ctx, reconnect.Next(err)); err != nil {
			return err
		}
	}
}

// serve is the pass after migration. Tests replace it.
var serve = defaultServe
