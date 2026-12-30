package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/Deadpool2000/tunnelx/internal/identity"
)

func newIdentityCommand(g *globalOpts) *cobra.Command {
	return &cobra.Command{
		Use:   "identity",
		Short: "Display the local Peer ID and identity key file path",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, _, err := g.loadConfigAndLogger()
			if err != nil {
				return err
			}
			idPath, err := cfg.ResolvedIdentityPath()
			if err != nil {
				return err
			}
			_, peerID, created, err := identity.LoadOrCreate(idPath)
			if err != nil {
				return err
			}
			if created {
				fmt.Fprintf(g.out, "Created new peer identity.\n")
			}
			fmt.Fprintf(g.out, "Peer ID: %s\n", peerID.String())
			fmt.Fprintf(g.out, "Path:    %s\n", idPath)
			return nil
		},
	}
}
