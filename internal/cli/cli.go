// Package cli implements the ronce remote CLI: a thin non-interactive
// client over the REST API. It holds no SQLite, no server code and no
// web assets.
package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"

	"github.com/tirai/ronce/internal/domain"
	roncemcp "github.com/tirai/ronce/internal/mcp"
	"github.com/tirai/ronce/internal/service"
	"github.com/tirai/ronce/internal/store/sqlite"
	"github.com/tirai/ronce/pkg/client"
)

// Exit codes: 0 ok, 1 error, 2 usage/bad request, 3 unauthorized,
// 4 forbidden, 5 not found, 6 conflict/stale.
func Execute() {
	root := rootCmd()
	if err := root.Execute(); err != nil {
		var ae *client.APIError
		if errors.As(err, &ae) {
			fmt.Fprintf(os.Stderr, "error: %s [%s]\n", ae.Message, ae.Code)
			os.Exit(ae.ExitCode())
		}
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

var (
	flagURL, flagToken, flagOutput string
)

func rootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:           "ronce",
		Short:         "Ronce remote CLI — thin client over the REST API",
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.PersistentFlags().StringVar(&flagURL, "url", os.Getenv("RONCE_URL"), "server URL (or RONCE_URL)")
	root.PersistentFlags().StringVar(&flagToken, "token", os.Getenv("RONCE_TOKEN"), "API token (or RONCE_TOKEN)")
	root.PersistentFlags().StringVarP(&flagOutput, "output", "o", "json", "output format: json|text")

	root.AddCommand(resourceCmd())
	root.AddCommand(relationshipCmd())
	root.AddCommand(topologyCmd())
	root.AddCommand(impactCmd())
	root.AddCommand(exportCmd())
	root.AddCommand(importCmd())
	root.AddCommand(scratchpadCmd())
	root.AddCommand(mcpCmd())
	root.AddCommand(versionCmd())
	return root
}

func getClient() (*client.Client, error) {
	return client.New(flagURL, flagToken)
}

// print emits the result; JSON by default.
func print(cmd *cobra.Command, v any) error {
	out := cmd.OutOrStdout()
	if flagOutput == "text" {
		return printText(out, v)
	}
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}

// printText renders a compact human view for tables of resources/edges.
func printText(w io.Writer, v any) error {
	switch t := v.(type) {
	case *sqlite.Page[domain.Resource]:
		hdr := fmt.Sprintf("%-38s %-14s %-24s %-12s %-10s %-16s", "ID", "KIND", "NAME", "ENV", "STATUS", "OWNER")
		fmt.Fprintln(w, hdr)
		for _, r := range t.Data {
			fmt.Fprintf(w, "%-38s %-14s %-24s %-12s %-10s %-16s\n",
				r.ID, r.Kind, r.Name, r.Environment, r.Status, r.Owner)
		}
		return nil
	case *sqlite.Page[domain.ScratchpadSummary]:
		fmt.Fprintf(w, "%-38s %-42s %-9s %-25s\n", "ID", "TITLE", "ARCHIVED", "UPDATED")
		for _, sp := range t.Data {
			archived := "no"
			if sp.ArchivedAt != nil {
				archived = "yes"
			}
			fmt.Fprintf(w, "%-38s %-42s %-9s %-25s\n",
				sp.ID, sp.Title, archived, sp.UpdatedAt.Format("2006-01-02T15:04:05Z"))
		}
		return nil
	default:
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(v)
	}
}

func readFileOrStdin(path string) ([]byte, error) {
	if path == "" || path == "-" {
		return io.ReadAll(os.Stdin)
	}
	return os.ReadFile(path)
}

func resourceCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "resource", Short: "Manage resources"}

	list := &cobra.Command{
		Use:   "list",
		Short: "List/search resources",
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := getClient()
			if err != nil {
				return err
			}
			f := sqlite.ResourceFilter{
				Kind:        must(cmd, "kind"),
				Environment: must(cmd, "environment"),
				Status:      must(cmd, "status"),
				Owner:       must(cmd, "owner"),
				Tag:         must(cmd, "tag"),
				Query:       must(cmd, "query"),
				Limit:       intFlag(cmd, "limit", 100),
			}
			page, err := c.ListResources(context.Background(), emptyActor, f)
			if err != nil {
				return err
			}
			return print(cmd, page)
		},
	}
	list.Flags().String("kind", "", "filter by kind")
	list.Flags().String("environment", "", "filter by environment")
	list.Flags().String("status", "", "filter by status")
	list.Flags().String("owner", "", "filter by owner")
	list.Flags().String("tag", "", "filter by tag")
	list.Flags().String("query", "", "full-text search")
	list.Flags().Int("limit", 100, "max results")

	get := &cobra.Command{
		Use:   "get <id>",
		Short: "Get one resource",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := getClient()
			if err != nil {
				return err
			}
			r, err := c.GetResource(context.Background(), emptyActor, args[0])
			if err != nil {
				return err
			}
			return print(cmd, r)
		},
	}

	create := &cobra.Command{
		Use:   "create --file resource.json",
		Short: "Create a resource from a JSON file or stdin",
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := getClient()
			if err != nil {
				return err
			}
			raw, err := readFileOrStdin(must(cmd, "file"))
			if err != nil {
				return err
			}
			var in service.ResourceInput
			if err := json.Unmarshal(raw, &in); err != nil {
				return fmt.Errorf("parse resource JSON: %w", err)
			}
			_, body, err := c.CreateResource(context.Background(), emptyActor, "", in,
				must(cmd, "idempotency-key"))
			if err != nil {
				return err
			}
			var v any
			_ = json.Unmarshal(body, &v)
			return print(cmd, v)
		},
	}
	create.Flags().String("file", "-", "JSON file path (or - for stdin)")
	create.Flags().String("idempotency-key", "", "idempotency key for safe retries")

	update := &cobra.Command{
		Use:   "update <id> --file patch.json --version N",
		Short: "Patch a resource with expected version",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := getClient()
			if err != nil {
				return err
			}
			raw, err := readFileOrStdin(must(cmd, "file"))
			if err != nil {
				return err
			}
			var in service.ResourceInput
			if err := json.Unmarshal(raw, &in); err != nil {
				return fmt.Errorf("parse patch JSON: %w", err)
			}
			r, err := c.UpdateResource(context.Background(), emptyActor, "",
				args[0], in, intFlag(cmd, "version", 0))
			if err != nil {
				return err
			}
			return print(cmd, r)
		},
	}
	update.Flags().String("file", "-", "JSON patch file (or - for stdin)")
	update.Flags().Int("version", 0, "expected version (required, If-Match)")
	_ = update.MarkFlagRequired("version")

	retire := &cobra.Command{
		Use:   "retire <id> --version N",
		Short: "Retire (soft-delete) a resource",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := getClient()
			if err != nil {
				return err
			}
			return c.RetireResource(context.Background(), emptyActor, "",
				args[0], intFlag(cmd, "version", 0))
		},
	}
	retire.Flags().Int("version", 0, "expected version (required)")
	_ = retire.MarkFlagRequired("version")

	cmd.AddCommand(list, get, create, update, retire)
	return cmd
}

func relationshipCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "relationship", Short: "Manage relationships"}

	list := &cobra.Command{
		Use:   "list",
		Short: "List relationships",
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := getClient()
			if err != nil {
				return err
			}
			page, err := c.ListRelationships(context.Background(), emptyActor, sqlite.RelationshipFilter{
				ResourceID: must(cmd, "resource"),
				Kind:       must(cmd, "kind"),
				Limit:      intFlag(cmd, "limit", 100),
			})
			if err != nil {
				return err
			}
			return print(cmd, page)
		},
	}
	list.Flags().String("resource", "", "filter by endpoint resource ID")
	list.Flags().String("kind", "", "filter by kind")
	list.Flags().Int("limit", 100, "max results")

	create := &cobra.Command{
		Use:   "create --from <id> --to <id> --kind <kind>",
		Short: "Create a typed edge",
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := getClient()
			if err != nil {
				return err
			}
			src, dst, kind := must(cmd, "from"), must(cmd, "to"), must(cmd, "kind")
			in := service.RelationshipInput{
				SourceID: &src, TargetID: &dst, Kind: &kind,
			}
			if pf := must(cmd, "properties"); pf != "" {
				raw, err := readFileOrStdin(pf)
				if err != nil {
					return err
				}
				var p json.RawMessage
				if err := json.Unmarshal(raw, &p); err != nil {
					return err
				}
				in.Properties = &p
			}
			rel, err := c.CreateRelationship(context.Background(), emptyActor, "", in)
			if err != nil {
				return err
			}
			return print(cmd, rel)
		},
	}
	create.Flags().String("from", "", "source resource ID")
	create.Flags().String("to", "", "target resource ID")
	create.Flags().String("kind", "", "relationship kind")
	create.Flags().String("properties", "", "JSON properties file")
	_ = create.MarkFlagRequired("from")
	_ = create.MarkFlagRequired("to")
	_ = create.MarkFlagRequired("kind")

	del := &cobra.Command{
		Use:   "delete <id> --version N",
		Short: "Remove an edge",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := getClient()
			if err != nil {
				return err
			}
			return c.DeleteRelationship(context.Background(), emptyActor, "",
				args[0], intFlag(cmd, "version", 0))
		},
	}
	del.Flags().Int("version", 0, "expected version (required)")
	_ = del.MarkFlagRequired("version")

	cmd.AddCommand(list, create, del)
	return cmd
}

func topologyCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "topology",
		Short: "Bounded subgraph around a root (or bounded full graph)",
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := getClient()
			if err != nil {
				return err
			}
			var kinds []string
			if ks := must(cmd, "kinds"); ks != "" {
				kinds = strings.Split(ks, ",")
			}
			res, err := c.Topology(context.Background(), emptyActor,
				must(cmd, "root"), kinds, intFlag(cmd, "depth", 2), intFlag(cmd, "limit", 500))
			if err != nil {
				return err
			}
			return print(cmd, res)
		},
	}
	cmd.Flags().String("root", "", "focus resource ID")
	cmd.Flags().String("kinds", "", "comma-separated edge kinds")
	cmd.Flags().Int("depth", 2, "BFS depth")
	cmd.Flags().Int("limit", 500, "max nodes")
	return cmd
}

func impactCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "impact <id>",
		Short: "Potential impact (blast radius) of a resource failing",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := getClient()
			if err != nil {
				return err
			}
			res, err := c.BlastRadius(context.Background(), emptyActor, args[0],
				boolFlag(cmd, "include-contains"), intFlag(cmd, "depth", 5), intFlag(cmd, "limit", 1000))
			if err != nil {
				return err
			}
			if flagOutput == "text" {
				fmt.Fprintf(cmd.OutOrStdout(), "potential impact of %s failure:\n\n", args[0])
				byDepth := map[int][]string{}
				maxD := 0
				for _, n := range res.Nodes {
					byDepth[n.Depth] = append(byDepth[n.Depth], fmt.Sprintf("  %s (%s) [%s] via %s — %s", n.Resource.Name, n.Resource.Kind, n.Impact, n.Via, n.Reason))
				}
				depths := []int{}
				for d := range byDepth {
					depths = append(depths, d)
				}
				sort.Ints(depths)
				for _, d := range depths {
					fmt.Fprintf(cmd.OutOrStdout(), "depth %d:\n", d)
					for _, l := range byDepth[d] {
						fmt.Fprintln(cmd.OutOrStdout(), l)
					}
					if d > maxD {
						maxD = d
					}
				}
				fmt.Fprintf(cmd.OutOrStdout(), "\n%d resources potentially impacted (truncated=%v)\n\nassumptions:\n", len(res.Nodes), res.Truncated)
				for _, a := range res.Assumptions {
					fmt.Fprintf(cmd.OutOrStdout(), "  - %s\n", a)
				}
				return nil
			}
			return print(cmd, res)
		},
	}
	cmd.Flags().Int("depth", 5, "maximum displayed impact depth")
	cmd.Flags().Int("limit", 1000, "max results")
	cmd.Flags().Bool("include-contains", false, "include forward contains edges (site/provider outage)")
	return cmd
}

func exportCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "export",
		Short: "Export the graph as a versioned JSON document",
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := getClient()
			if err != nil {
				return err
			}
			doc, err := c.ExportGraph(context.Background(), domain.Actor{})
			if err != nil {
				return err
			}
			data, err := json.MarshalIndent(doc, "", "  ")
			if err != nil {
				return err
			}
			if f := must(cmd, "file"); f != "" && f != "-" {
				if err := os.WriteFile(f, data, 0o600); err != nil {
					return err
				}
				fmt.Fprintf(cmd.ErrOrStderr(), "exported to %s\n", f)
				return nil
			}
			fmt.Fprintln(cmd.OutOrStdout(), string(data))
			return nil
		},
	}
	cmd.Flags().String("file", "-", "output file (or - for stdout)")
	return cmd
}

func importCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "import <file>",
		Short: "Import a versioned JSON graph document",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := getClient()
			if err != nil {
				return err
			}
			raw, err := readFileOrStdin(args[0])
			if err != nil {
				return err
			}
			var doc service.GraphDocument
			if err := json.Unmarshal(raw, &doc); err != nil {
				return fmt.Errorf("parse document: %w", err)
			}
			if boolFlag(cmd, "dry-run") {
				rep, err := c.ValidateImport(context.Background(), domain.Actor{}, &doc)
				if err != nil {
					return err
				}
				return print(cmd, rep)
			}
			rep, err := c.ImportGraph(context.Background(), domain.Actor{}, "", &doc,
				boolFlag(cmd, "skip-conflicts"), must(cmd, "idempotency-key"))
			if err != nil {
				return err
			}
			return print(cmd, rep)
		},
	}
	cmd.Flags().Bool("dry-run", false, "validate only, no changes")
	cmd.Flags().Bool("skip-conflicts", false, "skip resources/edges whose IDs already exist")
	cmd.Flags().String("idempotency-key", "", "idempotency key")
	return cmd
}

func scratchpadCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "scratchpad", Short: "Manage agent-authored visual scratchpads"}

	readDocument := func(cmd *cobra.Command) (json.RawMessage, error) {
		raw, err := readFileOrStdin(must(cmd, "file"))
		if err != nil {
			return nil, err
		}
		if !json.Valid(raw) {
			return nil, fmt.Errorf("scratchpad document is not valid JSON")
		}
		return json.RawMessage(raw), nil
	}

	list := &cobra.Command{
		Use:   "list",
		Short: "List scratchpads",
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := getClient()
			if err != nil {
				return err
			}
			page, err := c.ListScratchpads(context.Background(), emptyActor, sqlite.ScratchpadFilter{
				Query:           must(cmd, "query"),
				IncludeArchived: boolFlag(cmd, "include-archived"),
				Limit:           intFlag(cmd, "limit", 100),
			})
			if err != nil {
				return err
			}
			return print(cmd, page)
		},
	}
	list.Flags().String("query", "", "title search")
	list.Flags().Bool("include-archived", false, "include archived scratchpads")
	list.Flags().Int("limit", 100, "max results")

	get := &cobra.Command{
		Use:   "get <id>",
		Short: "Get one scratchpad envelope including version and document",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := getClient()
			if err != nil {
				return err
			}
			sp, err := c.GetScratchpad(context.Background(), emptyActor, args[0])
			if err != nil {
				return err
			}
			return print(cmd, sp)
		},
	}

	validate := &cobra.Command{
		Use:   "validate --file scratchpad.json",
		Short: "Strictly validate a scratchpad document without writing",
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := getClient()
			if err != nil {
				return err
			}
			raw, err := readDocument(cmd)
			if err != nil {
				return err
			}
			report, err := c.ValidateScratchpad(context.Background(), emptyActor, raw)
			if err != nil {
				return err
			}
			return print(cmd, report)
		},
	}
	validate.Flags().String("file", "-", "scratchpad document JSON file (or - for stdin)")

	create := &cobra.Command{
		Use:   "create --file scratchpad.json",
		Short: "Create a visual scratchpad from a schema v1 document",
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := getClient()
			if err != nil {
				return err
			}
			raw, err := readDocument(cmd)
			if err != nil {
				return err
			}
			_, body, err := c.CreateScratchpad(context.Background(), emptyActor, "", raw,
				must(cmd, "idempotency-key"))
			if err != nil {
				return err
			}
			var v any
			_ = json.Unmarshal(body, &v)
			return print(cmd, v)
		},
	}
	create.Flags().String("file", "-", "scratchpad document JSON file (or - for stdin)")
	create.Flags().String("idempotency-key", "", "idempotency key for safe retries")

	update := &cobra.Command{
		Use:   "update <id> --file scratchpad.json --version N",
		Short: "Replace a scratchpad document; pins survive for matching node IDs",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := getClient()
			if err != nil {
				return err
			}
			raw, err := readDocument(cmd)
			if err != nil {
				return err
			}
			sp, err := c.UpdateScratchpadDocument(context.Background(), emptyActor, "",
				args[0], raw, intFlag(cmd, "version", 0))
			if err != nil {
				return err
			}
			return print(cmd, sp)
		},
	}
	update.Flags().String("file", "-", "scratchpad document JSON file (or - for stdin)")
	update.Flags().Int("version", 0, "expected version (required, If-Match)")
	_ = update.MarkFlagRequired("version")

	export := &cobra.Command{
		Use:   "export <id>",
		Short: "Export only the canonical scratchpad document as JSON",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := getClient()
			if err != nil {
				return err
			}
			sp, err := c.GetScratchpad(context.Background(), emptyActor, args[0])
			if err != nil {
				return err
			}
			var doc any
			if err := json.Unmarshal(sp.Document, &doc); err != nil {
				return err
			}
			data, err := json.MarshalIndent(doc, "", "  ")
			if err != nil {
				return err
			}
			if f := must(cmd, "file"); f != "" && f != "-" {
				if err := os.WriteFile(f, data, 0o600); err != nil {
					return err
				}
				fmt.Fprintf(cmd.ErrOrStderr(), "exported to %s\n", f)
				return nil
			}
			fmt.Fprintln(cmd.OutOrStdout(), string(data))
			return nil
		},
	}
	export.Flags().String("file", "-", "output file (or - for stdout)")

	archive := &cobra.Command{
		Use:   "archive <id> --version N",
		Short: "Archive a scratchpad",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := getClient()
			if err != nil {
				return err
			}
			sp, err := c.ArchiveScratchpad(context.Background(), emptyActor, "",
				args[0], intFlag(cmd, "version", 0))
			if err != nil {
				return err
			}
			return print(cmd, sp)
		},
	}
	archive.Flags().Int("version", 0, "expected version (required)")
	_ = archive.MarkFlagRequired("version")

	unarchive := &cobra.Command{
		Use:   "unarchive <id> --version N",
		Short: "Unarchive a scratchpad",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := getClient()
			if err != nil {
				return err
			}
			sp, err := c.UnarchiveScratchpad(context.Background(), emptyActor, "",
				args[0], intFlag(cmd, "version", 0))
			if err != nil {
				return err
			}
			return print(cmd, sp)
		},
	}
	unarchive.Flags().Int("version", 0, "expected version (required)")
	_ = unarchive.MarkFlagRequired("version")

	cmd.AddCommand(list, get, validate, create, update, export, archive, unarchive)
	return cmd
}

func mcpCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "mcp",
		Short: "Run an MCP stdio server bridging to the remote API",
		Long:  "Exposes the same Ronce tools over stdio; the server enforces the configured token's permissions.",
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := getClient()
			if err != nil {
				return err
			}
			return runStdio(c)
		},
	}
}

func versionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print CLI and server versions",
		RunE: func(cmd *cobra.Command, args []string) error {
			fmt.Fprintf(cmd.OutOrStdout(), "ronce CLI %s\n", version)
			if flagURL != "" {
				if c, err := client.New(flagURL, firstNonEmpty(flagToken, "none")); err == nil {
					if v, err := c.Version(context.Background()); err == nil {
						fmt.Fprintf(cmd.OutOrStdout(), "server %s\n", v)
					}
				}
			}
			return nil
		},
	}
}

// runStdio serves the MCP tools over stdio.
func runStdio(c *client.Client) error {
	srv := roncemcp.NewServer(c)
	return srv.Run(context.Background(), &sdkmcp.StdioTransport{})
}

func must(cmd *cobra.Command, name string) string {
	v, _ := cmd.Flags().GetString(name)
	return v
}

func intFlag(cmd *cobra.Command, name string, def int) int {
	v, err := cmd.Flags().GetInt(name)
	if err != nil {
		return def
	}
	return v
}

func boolFlag(cmd *cobra.Command, name string) bool {
	v, _ := cmd.Flags().GetBool(name)
	return v
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

var version = "0.1.0-dev"

// emptyActor is a placeholder actor: the REST client authenticates via
// its bearer token and ignores the actor argument.
var emptyActor = domain.Actor{Type: "token"}
