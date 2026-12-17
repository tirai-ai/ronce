// ronced is the Ronce server binary: REST API, MCP transport, domain
// services and SQLite, plus the backup administration command.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/tirai/ronce/internal/httpapi"
	roncemcp "github.com/tirai/ronce/internal/mcp"
	"github.com/tirai/ronce/internal/service"
	"github.com/tirai/ronce/internal/store/sqlite"
	"github.com/tirai/ronce/migrations"
)

var version = "0.1.0-dev"

func main() {
	if err := root().Execute(); err != nil {
		os.Exit(1)
	}
}

func root() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "ronced",
		Short: "Ronce server daemon",
	}
	cmd.AddCommand(serveCmd(), backupCmd(), versionCmd())
	return cmd
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// bootstrapSecret reads the one-time setup secret from env or a Docker
// secret file (RONCE_BOOTSTRAP_SECRET_FILE).
func bootstrapSecret() string {
	if f := os.Getenv("RONCE_BOOTSTRAP_SECRET_FILE"); f != "" {
		if b, err := os.ReadFile(f); err == nil {
			return stringTrim(b)
		}
	}
	return os.Getenv("RONCE_BOOTSTRAP_SECRET")
}

func stringTrim(b []byte) string {
	for len(b) > 0 && (b[len(b)-1] == '\n' || b[len(b)-1] == '\r' || b[len(b)-1] == ' ') {
		b = b[:len(b)-1]
	}
	return string(b)
}

func serveCmd() *cobra.Command {
	var addr, dbPath string
	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Run the API server",
		RunE: func(cmd *cobra.Command, args []string) error {
			sqlite.SetMigrations(migrations.FS)
			ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
			defer stop()

			db, err := sqlite.Open(ctx, dbPath)
			if err != nil {
				return fmt.Errorf("open database: %w", err)
			}
			defer db.Close()

			secureCookies := envOr("RONCE_SECURE_COOKIES", "true") == "true"
			svc := service.New(db, service.Config{
				BootstrapSecret: bootstrapSecret(),
				SecureCookies:   secureCookies,
				SeedDemo:        envOr("RONCE_SEED_DEMO", "true") == "true",
			})

			mux := http.NewServeMux()
			mux.Handle("/", httpapi.New(svc, version).Handler())
			// MCP Streamable HTTP endpoint (authenticated).
			mcpHandler, err := roncemcp.New(svc)
			if err != nil {
				return fmt.Errorf("mcp server: %w", err)
			}
			// Origin validation for browser-sourced MCP requests.
			origins := strings.Split(envOr("RONCE_ALLOWED_ORIGINS", ""), ",")
			mcpHandler = httpapi.WithOriginCheck(origins, mcpHandler)
			mux.Handle("/mcp", mcpHandler)
			mux.Handle("/mcp/", mcpHandler)

			srv := &http.Server{
				Addr:              addr,
				Handler:           mux,
				ReadHeaderTimeout: 10 * time.Second,
				ReadTimeout:       60 * time.Second,
				// Writes may be long-lived for MCP SSE streams.
				WriteTimeout: 0,
				IdleTimeout:  120 * time.Second,
			}
			errCh := make(chan error, 1)
			go func() {
				slog.Info("listening", "addr", addr, "db", dbPath)
				if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
					errCh <- err
				}
			}()
			select {
			case <-ctx.Done():
				slog.Info("shutting down")
				shutCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
				defer cancel()
				return srv.Shutdown(shutCtx)
			case err := <-errCh:
				return err
			}
		},
	}
	cmd.Flags().StringVar(&addr, "addr", envOr("RONCE_ADDR", ":8080"), "listen address")
	cmd.Flags().StringVar(&dbPath, "db", envOr("RONCE_DB", "data/ronce.db"), "SQLite database path")
	return cmd
}

func backupCmd() *cobra.Command {
	var dbPath, output string
	cmd := &cobra.Command{
		Use:   "backup",
		Short: "Create a consistent online backup of the database",
		RunE: func(cmd *cobra.Command, args []string) error {
			sqlite.SetMigrations(migrations.FS)
			ctx := context.Background()
			db, err := sqlite.Open(ctx, dbPath)
			if err != nil {
				return fmt.Errorf("open database: %w", err)
			}
			defer db.Close()
			if output == "" {
				output = filepath.Join(filepath.Dir(dbPath),
					"backups", "ronce-backup-"+time.Now().UTC().Format("20060102T150405Z")+".db")
			}
			if err := os.MkdirAll(filepath.Dir(output), 0o700); err != nil {
				return err
			}
			if err := db.BackupTo(ctx, output); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "backup written to %s\n", output)
			return nil
		},
	}
	cmd.Flags().StringVar(&dbPath, "db", envOr("RONCE_DB", "data/ronce.db"), "SQLite database path")
	cmd.Flags().StringVar(&output, "output", "", "backup destination path")
	return cmd
}

func versionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print version",
		Run: func(cmd *cobra.Command, args []string) {
			fmt.Fprintln(cmd.OutOrStdout(), version)
		},
	}
}
