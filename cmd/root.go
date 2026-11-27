package cmd

import (
	"fmt"
	"os"

	"github.com/c1r5/tg-feed/core/telegram"
	"github.com/c1r5/tg-feed/internal/session"
	"github.com/c1r5/tg-feed/pkgs/module"
	"github.com/spf13/cobra"
)

func Execute() {
	client := telegram.NewTelegramClient(nil)
	opts := module.ModuleOptions{Session: client}
	sessionModule := session.NewModule(opts)

	var sessionPath string
	root := &cobra.Command{
		Use:   "tg-feed",
		Short: "Telegram feed CLI",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmd.Help()
		},
		PersistentPreRunE: func(command *cobra.Command, _ []string) error {
			client.Configure(telegram.Options{Path: sessionPath})
			return nil
		},
	}
	root.PersistentFlags().StringVar(&sessionPath, "session", "", "path to the tdl bolt session")
	root.AddCommand(sessionModule.Command())

	if err := root.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
