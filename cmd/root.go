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
	"github.com/c1r5/tg-monitor/internal/images"
	"github.com/c1r5/tg-monitor/internal/monitor"
	"github.com/c1r5/tg-monitor/pkgs/module"
	"github.com/spf13/cobra"
	"golang.org/x/sync/errgroup"
)

// Execute runs the process and exits on error.
func Execute() {
	if err := Run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// options carries the flags that switch the image features on.
type options struct {
	withImages  bool
	serveImages bool
}

// Run parses --session and returns. The path is required and non-empty.
func Run(args []string) error {
	var sessionPath string
	var opts options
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
			return start(ctx, sessionPath, opts)
		},
	}
	root.Flags().StringVar(&sessionPath, "session", "", "caminho do bolt da sessão tdl")
	root.Flags().BoolVar(&opts.withImages, "with-images", false, "publica o path das imagens nas mensagens")
	root.Flags().BoolVar(&opts.serveImages, "serve-images", false, "sobe o servidor que serve as imagens por path")
	root.SetArgs(args)
	root.SetOut(os.Stdout)
	root.SetErr(os.Stderr)
	return root.Execute()
}

func start(ctx context.Context, sessionPath string, opts options) error {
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
	return serve(ctx, sessionPath, store, opts)
}

func defaultServe(ctx context.Context, sessionPath string, store *postgres.Store, opts options) error {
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
	moduleOpts := module.ModuleOptions{
		Store:     store,
		Dialogs:   client,
		Joiner:    client,
		History:   client,
		Publisher: feed,
	}
	if opts.withImages {
		moduleOpts.WithImages = true
		moduleOpts.Images = store
	}

	group, groupCtx := errgroup.WithContext(ctx)
	if opts.serveImages {
		imageServer := images.New(images.Options{
			Addr:     os.Getenv("IMAGES_ADDR"),
			Source:   client,
			Registry: store,
			Chats:    store,
		})
		group.Go(func() error {
			if err := imageServer.Run(groupCtx); err != nil {
				return fmt.Errorf("servidor de imagens em %s: %w", imageServer.Addr(), err)
			}
			return nil
		})
	}

	mod := monitor.NewModule(moduleOpts)
	client.HandleLive(func(ctx context.Context, peer model.Peer, msg model.HistoryMessage) error {
		return mod.Live(ctx, peer, msg, time.Now().Unix())
	})
	client.HandleGap(func(ctx context.Context, channelID int64) error {
		return mod.CatchUp(ctx, channelID, time.Now().Unix())
	})
	group.Go(func() error {
		return follow(groupCtx, client, mod)
	})
	return group.Wait()
}

// follow keeps the session open, rerunning the round with a backoff after a
// disconnect. It returns only when the context ends or the session fails.
func follow(ctx context.Context, client *telegram.TelegramClient, mod *monitor.Module) error {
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
