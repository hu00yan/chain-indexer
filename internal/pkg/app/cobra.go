package app

import (
	"github.com/spf13/cobra"
)

// NewRootCommand builds a Cobra root with shared --config flag.
func NewRootCommand(use, short string, runE func(cmd *cobra.Command, args []string) error) *cobra.Command {
	cmd := &cobra.Command{
		Use:   use,
		Short: short,
		RunE:  runE,
	}
	cmd.PersistentFlags().String("config", "", "path to config file (env vars override file values)")
	return cmd
}

// ConfigPath extracts --config from a command.
func ConfigPath(cmd *cobra.Command) string {
	v, _ := cmd.Flags().GetString("config")
	return v
}
