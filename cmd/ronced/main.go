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
	"github.com/tirai/ronce/internal/oauth"
	"github.com/tirai/ronce/internal/service"
	"github.com/tirai/ronce/internal/store/sqlite"
	"github.com/tirai/ronce/migrations"
)

var version = "0.1.0-dev"

func main() {
	loadDotEnv(".env")
	if err := root().Execute(); err != nil {
		os.Exit(1)
	}
}

// loadDotEnv reads KEY=VALUE lines from a local .env file (dev
// convenience — compose/deploy inject real env vars). Existing env vars
// win; blank lines, # comments and `export ` prefixes are skipped.
func loadDotEnv(path string) {
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	for line := range strings.Lines(string(b)) {
		line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, val, ok := strings.Cut(line, "=")
		if key = strings.TrimSpace(key); !ok || key == "" {
			continue
		}
		val = strings.Trim(strings.TrimSpace(val), `"'`)
		if _, set := os.LookupEnv(key); !set {
			_ = os.Setenv(key, val)
		}
	}
}

func root() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "ronced",
		Short: "Ronce server daemon",
	}
	cmd.AddCommand(serveCmd(), backupCmd(), migrateCmd(), versionCmd())
	return cmd
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// secretFromEnv reads a secret from env or a Docker secret file
// (<KEY>_FILE), e.g. RONCE_BOOTSTRAP_SECRET_FILE.
func secretFromEnv(key string) string {
	if f := os.Getenv(key + "_FILE"); f != "" {
		b, err := os.ReadFile(f)
		if err != nil {
			slog.Warn("cannot read secret file; falling back to env", "path", f, "key", key, "err", err)
		} else {
			return stringTrim(b)
		}
	}
	return os.Getenv(key)
}

func bootstrapSecret() string {
	return secretFromEnv("RONCE_BOOTSTRAP_SECRET")
}

// csvList splits a comma-separated env value into trimmed entries.
func csvList(s string) []string {
	out := []string{}
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// oauthProviders builds the configured OAuth login providers. Google is
// enabled when RONCE_GOOGLE_CLIENT_ID is set; RONCE_PUBLIC_URL is then
// required because Google's registered redirect URI must be exact.
func oauthProviders() (map[string]service.OAuthProvider, error) {
	providers := map[string]service.OAuthProvider{}
	if cid := os.Getenv("RONCE_GOOGLE_CLIENT_ID"); cid != "" {
		pub := strings.TrimRight(os.Getenv("RONCE_PUBLIC_URL"), "/")
		if pub == "" {
			return nil, fmt.Errorf("RONCE_PUBLIC_URL (e.g. https://ronce.example.com) is required when RONCE_GOOGLE_CLIENT_ID is set")
		}
		secret := secretFromEnv("RONCE_GOOGLE_CLIENT_SECRET")
		if secret == "" {
			return nil, fmt.Errorf("RONCE_GOOGLE_CLIENT_SECRET (or _FILE) is required when RONCE_GOOGLE_CLIENT_ID is set")
		}
		providers["google"] = service.OAuthProvider{
			Provider: oauth.NewGoogle(cid, secret,
				pub+"/api/v1/auth/oauth/google/callback"),
			AllowedDomains: csvList(os.Getenv("RONCE_GOOGLE_DOMAINS")),
		}
		slog.Info("oauth provider enabled", "id", "google",
			"domains", providers["google"].AllowedDomains)
	}
	return providers, nil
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
			providers, err := oauthProviders()
			if err != nil {
				return err
			}
			svc := service.New(db, service.Config{
				BootstrapSecret: bootstrapSecret(),
				SecureCookies:   secureCookies,
				SeedDemo:        envOr("RONCE_SEED_DEMO", "true") == "true",
				OAuthProviders:  providers,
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

// migrateCmd applies pending schema migrations without serving traffic.
// Upgrades can run it explicitly (new image against the old data volume)
// before swapping the live container; serve applies the same migrations
// on startup anyway.
func migrateCmd() *cobra.Command {
	var dbPath string
	cmd := &cobra.Command{
		Use:   "migrate",
		Short: "Apply pending schema migrations and exit",
		RunE: func(cmd *cobra.Command, args []string) error {
			sqlite.SetMigrations(migrations.FS)
			ctx := context.Background()
			db, err := sqlite.Open(ctx, dbPath)
			if err != nil {
				return fmt.Errorf("open database: %w", err)
			}
			defer db.Close()
			v, err := db.MigrationVersion(ctx)
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "schema version %d\n", v)
			return nil
		},
	}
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
