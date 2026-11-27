package telegramclient

import (
	"os"
	"path/filepath"
)

type TelegramClient struct {
	SessionFile string
}

func (c *TelegramClient) Info() (string, error) {
	return "info", nil
}

type TelegramClientOptions struct {
	SessionFile string
}

func NewTelegramClient(opts *TelegramClientOptions) *TelegramClient {
	if opts.SessionFile == "" {
		opts.SessionFile = defaultSessionFile()
	}
	return &TelegramClient{
		SessionFile: opts.SessionFile,
	}
}

func defaultSessionFile() string {
	home, err := os.UserHomeDir()
	if err != nil {
		panic(err)
	}
	return filepath.Join(home, ".tdl", "data", "default")
}
