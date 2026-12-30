package cli

import (
	"io"
	"log/slog"

	"github.com/spf13/cobra"

	"github.com/Deadpool2000/tunnelx/internal/config"
	"github.com/Deadpool2000/tunnelx/internal/logging"
)

// VersionInfo holds build-time metadata printed by tunnelx version and banners.
type VersionInfo struct {
	Version   string
	Commit    string
	BuildDate string
}

type globalOpts struct {
	configPath string
	verbose    bool
	out        io.Writer
	errOut     io.Writer
	version    VersionInfo
}

func (g *globalOpts) loadConfigAndLogger() (config.Config, *slog.Logger, error) {
	cfg, err := config.Load(g.configPath)
	if err != nil {
		return cfg, nil, err
	}
	level := cfg.Logging.Level
	if g.verbose {
		level = "debug"
	}
	logTarget := io.Discard
	if g.verbose {
		logTarget = g.errOut
	}
	logger, err := logging.New(level, logTarget)
	if err != nil {
		return cfg, nil, err
	}
	return cfg, logger, nil
}

// NewRootCommand builds the tunnelx Cobra CLI tree.
func NewRootCommand(info VersionInfo, out, errOut io.Writer) *cobra.Command {
	if info.Version == "" {
		info.Version = "0.1.0-dev"
	}
	g := &globalOpts{
		out:     out,
		errOut:  errOut,
		version: info,
	}

	cmd := &cobra.Command{
		Use:   "tunnelx",
		Short: "Peer-to-peer CLI TCP tunnelling without hosted infrastructure",
		Long: "TunnelX shares a local TCP service with another TunnelX user over an " +
			"encrypted peer-to-peer connection (CLI-to-CLI, no hosted SaaS or public browser URLs).",
		SilenceUsage:  true,
		SilenceErrors: true,
	}

	cmd.SetOut(out)
	cmd.SetErr(errOut)

	cmd.PersistentFlags().StringVar(&g.configPath, "config", "", "path to config.yaml")
	cmd.PersistentFlags().BoolVar(&g.verbose, "verbose", false, "enable diagnostic logging (secrets redacted)")

	cmd.AddCommand(
		newShareCommand(g),
		newConnectCommand(g),
		newIdentityCommand(g),
		newConfigCommand(g),
		newVersionCommand(g),
	)

	return cmd
}
