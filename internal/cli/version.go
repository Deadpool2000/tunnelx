package cli

import (
	"fmt"
	"runtime"
	"runtime/debug"

	"github.com/spf13/cobra"
)

func newVersionCommand(g *globalOpts) *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print TunnelX version and dependency information",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			libp2pVer := detectDepVersion("github.com/libp2p/go-libp2p")
			fmt.Fprintf(g.out, "tunnelx %s\n", g.version.Version)
			fmt.Fprintf(g.out, "  commit:    %s\n", g.version.Commit)
			fmt.Fprintf(g.out, "  built:     %s\n", g.version.BuildDate)
			fmt.Fprintf(g.out, "  go:        %s (%s/%s)\n", runtime.Version(), runtime.GOOS, runtime.GOARCH)
			fmt.Fprintf(g.out, "  go-libp2p: %s\n", libp2pVer)
			return nil
		},
	}
}

func detectDepVersion(modPath string) string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "unknown"
	}
	for _, dep := range info.Deps {
		if dep.Path == modPath {
			return dep.Version
		}
	}
	return "unknown"
}
