package cmd

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/spf13/cobra"
	"github.com/ye-dev/multigravity-cli/internal/config"
	"github.com/ye-dev/multigravity-cli/internal/logbuf"
	"github.com/ye-dev/multigravity-cli/internal/server"
)

var (
	serveHost      string
	servePort      int
	serveAuthToken string
)

var serveCmd = &cobra.Command{
	Use:   "serve",
	Short: "Start local HTTP REST API server for Aggregator and UI clients",
	Long: `Start a local HTTP REST API server exposing profile management,
telemetry, doctor diagnostics, and AI conversation queries for Aggregator and UI clients.

By default, the server binds to 127.0.0.1:8989 for loopback security.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		portChanged := cmd.Flags().Changed("port")
		if !portChanged {
			if envPort := os.Getenv("MULTIGRAVITY_PORT"); envPort != "" {
				if p, err := strconv.Atoi(envPort); err == nil && p >= 0 {
					servePort = p
					portChanged = true
				}
			}
		}

		authToken := serveAuthToken
		if authToken == "" {
			authToken = os.Getenv("MULTIGRAVITY_API_TOKEN")
		}

		prevLogger := slog.Default()
		slog.SetDefault(slog.New(logbuf.NewSlogHandler(prevLogger.Handler(), logbuf.Default(), "server", slog.LevelWarn)))
		defer slog.SetDefault(prevLogger)

		srv := server.NewServer(server.Config{
			Host:               serveHost,
			Port:               servePort,
			AllowEphemeralPort: portChanged && servePort == 0,
			AuthToken:          authToken,
			Version:            config.Version,
			StartTime:          time.Now(),
			LogBuffer:          logbuf.Default(),
		})

		if err := srv.Listen(); err != nil {
			return err
		}

		stopCtx, stopCancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stopCancel()

		errCh := make(chan error, 1)
		go func() {
			errCh <- srv.Serve()
		}()

		fmt.Fprintf(cmd.OutOrStdout(), "🚀 Multigravity API Server listening at http://%s\n", srv.Addr())
		fmt.Fprintf(cmd.OutOrStdout(), "   Ready for Aggregator, UI, and agent queries.\n")
		fmt.Fprintf(cmd.OutOrStdout(), "   Press Ctrl+C to stop.\n")

		select {
		case <-stopCtx.Done():
			fmt.Fprintln(cmd.OutOrStdout(), "\nShutting down server gracefully...")
			shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer shutdownCancel()
			return srv.Shutdown(shutdownCtx)
		case err := <-errCh:
			return err
		}
	},
}

func init() {
	serveCmd.Flags().StringVar(&serveHost, "host", "127.0.0.1", "Host address to bind to")
	serveCmd.Flags().IntVarP(&servePort, "port", "p", 8989, "Port to listen on (0 for ephemeral, or MULTIGRAVITY_PORT env)")
	serveCmd.Flags().StringVar(&serveAuthToken, "auth-token", "", "Bearer API token (or MULTIGRAVITY_API_TOKEN env)")
}
