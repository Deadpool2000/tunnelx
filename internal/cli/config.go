package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/Deadpool2000/tunnelx/internal/config"
)

func newConfigCommand(g *globalOpts) *cobra.Command {
	cfgCmd := &cobra.Command{
		Use:   "config",
		Short: "Inspect TunnelX configuration",
	}

	pathCmd := &cobra.Command{
		Use:   "path",
		Short: "Print the config file path for the current OS",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			p := g.configPath
			if p == "" {
				var err error
				p, err = config.FilePath()
				if err != nil {
					return err
				}
			}
			fmt.Fprintln(g.out, p)
			return nil
		},
	}

	cfgCmd.AddCommand(pathCmd)
	return cfgCmd
}
