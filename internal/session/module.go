package session

import (
	"github.com/c1r5/tg-feed/pkgs/module"
	"github.com/spf13/cobra"
)

// Module is the session command and its subcommands.
type Module struct {
	command *cobra.Command
}

// NewModule builds the session command. Missing required options panic at construction.
func NewModule(opts module.ModuleOptions) *Module {
	if err := opts.Require(module.FieldSession); err != nil {
		panic(err)
	}
	svc := newService(opts)
	command := &cobra.Command{
		Use:           "session",
		Short:         "Session management",
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmd.Help()
		},
	}
	command.AddCommand(newInfo(svc))
	return &Module{command: command}
}

func (m *Module) Command() *cobra.Command { return m.command }
