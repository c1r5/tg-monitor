package cmd

import (
	"fmt"

	telegramclient "github.com/c1r5/tg-feed/internal/client"
	"github.com/spf13/cobra"
)

var sessionCmd = &cobra.Command{
	Use:   "session",
	Short: "Session management",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		return cmd.Help()
	},
}

var infoSessionCmd = &cobra.Command{
	Use:   "info",
	Short: "Show session information",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		client := telegramclient.NewTelegramClient()
		info, err := client.Info()
		if err != nil {
			return err
		}
		fmt.Println(info)
		return nil
	},
}

func init() {
	sessionCmd.AddCommand(infoSessionCmd)
}
