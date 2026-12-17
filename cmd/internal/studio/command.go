package studio

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/googleapis/mcp-toolbox/cmd/internal"
	"github.com/googleapis/mcp-toolbox/internal/studio"
	"github.com/googleapis/mcp-toolbox/internal/util"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// Options holds Studio-specific CLI flags.
type Options struct {
	DBDriver          string
	DBDSN             string
	MasterKey         string
	AdminToken        string
	TrustProxyHeaders bool
}

// AttachFlags binds Studio flags onto the given FlagSet.
func AttachFlags(flags *pflag.FlagSet, opts *Options) {
	flags.StringVar(&opts.DBDriver, "studio-db-driver", "sqlite", "Studio metadata database driver (sqlite or postgres).")
	flags.StringVar(&opts.DBDSN, "studio-db-dsn", "toolbox-studio.db", "Studio metadata database DSN or SQLite file path.")
	flags.StringVar(&opts.MasterKey, "studio-master-key", "", "Master encryption key for stored source secrets (or set TOOLBOX_STUDIO_MASTER_KEY).")
	flags.StringVar(&opts.AdminToken, "studio-admin-token", "", "Deprecated: optional legacy admin bearer token for /api/v1 compatibility (or set TOOLBOX_STUDIO_ADMIN_TOKEN). Defaults to disabled.")
	flags.BoolVar(&opts.TrustProxyHeaders, "studio-trust-proxy-headers", false, "Trust X-Forwarded-Proto from a configured reverse proxy for HTTPS cookie flags and origin checks.")
}

// NewCommand creates the `studio` CLI subcommand.
func NewCommand(baseOpts *internal.ToolboxOptions) *cobra.Command {
	studioOpts := &Options{}
	cmd := &cobra.Command{
		Use:   "studio",
		Short: "Start the Database MCP Studio multi-tenant management and MCP server",
		Long:  "Start the Database MCP Studio multi-tenant management API and per-tenant MCP server.",
	}
	flags := cmd.Flags()
	internal.ServeFlags(flags, baseOpts)
	AttachFlags(flags, studioOpts)
	if f := flags.Lookup("port"); f != nil {
		f.DefValue = "8080"
		baseOpts.Cfg.Port = 8080
	}
	cmd.RunE = func(*cobra.Command, []string) error {
		return Run(cmd, baseOpts, studioOpts)
	}
	return cmd
}

// Run starts the Database MCP Studio server and blocks until shutdown.
func Run(cmd *cobra.Command, baseOpts *internal.ToolboxOptions, studioOpts *Options) error {
	ctx, cancel := context.WithCancel(cmd.Context())
	defer cancel()

	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGTERM, syscall.SIGINT)
	go func() {
		select {
		case <-ctx.Done():
			return
		case <-signals:
			cancel()
		}
	}()

	ctx, shutdownOTel, err := baseOpts.Setup(ctx)
	if err != nil {
		return err
	}
	defer func() {
		_ = shutdownOTel(context.Background())
	}()

	cfg := studio.ServerConfig{
		Version:               baseOpts.Cfg.Version,
		Address:               baseOpts.Cfg.Address,
		Port:                  baseOpts.Cfg.Port,
		DBDriver:              studioOpts.DBDriver,
		DBDSN:                 studioOpts.DBDSN,
		MasterKey:             studioOpts.MasterKey,
		AdminToken:            studioOpts.AdminToken,
		TrustProxyHeaders:     studioOpts.TrustProxyHeaders,
		AllowedOrigins:        baseOpts.Cfg.AllowedOrigins,
		HttpMaxRequestBytes:   baseOpts.Cfg.HttpMaxRequestBytes,
		EnableDraftSpecs:      baseOpts.Cfg.EnableDraftSpecs,
		DisableExtensionCheck: baseOpts.Cfg.DisableExtensionCheck,
		DisableExt:            baseOpts.Cfg.DisableExt,
	}
	if cfg.Port == 0 {
		cfg.Port = 8080
	}

	inst, err := util.InstrumentationFromContext(ctx)
	if err != nil {
		return err
	}

	srv, err := studio.NewServer(ctx, cfg, baseOpts.Logger, inst)
	if err != nil {
		return fmt.Errorf("failed to initialize studio server: %w", err)
	}

	if err := srv.Listen(ctx); err != nil {
		return fmt.Errorf("studio server failed to listen: %w", err)
	}
	baseOpts.Logger.InfoContext(ctx, fmt.Sprintf("Database MCP Studio listening on http://%s", srv.Addr()))

	srvErr := make(chan error, 1)
	go func() {
		defer close(srvErr)
		if err := srv.Serve(); err != nil {
			srvErr <- err
		}
	}()

	select {
	case err := <-srvErr:
		return err
	case <-ctx.Done():
		shutCtx, shutCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer shutCancel()
		return srv.Shutdown(shutCtx)
	}
}
