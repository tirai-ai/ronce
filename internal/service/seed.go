package service

import (
	"context"
	_ "embed"
	"encoding/json"
	"log/slog"

	"github.com/tirai/ronce/internal/domain"
)

//go:embed seed-graph.json
var seedGraphJSON []byte

// SeedGraph imports the bundled demo topology — a small production
// stack spanning infra through L7 — so a fresh install isn't empty.
// Idempotent: existing IDs are skipped. Failures are logged, never
// fatal; setup must not break over demo data.
func (s *Service) SeedGraph(ctx context.Context, actor domain.Actor, requestID string) {
	var doc GraphDocument
	if err := json.Unmarshal(seedGraphJSON, &doc); err != nil {
		slog.Error("seed document failed to decode", "err", err)
		return
	}
	rep, err := s.ImportGraph(ctx, actor, requestID, &doc, true, "")
	if err != nil {
		slog.Warn("seed import failed", "err", err)
		return
	}
	slog.Info("seeded demo graph",
		"resources", rep.ResourcesCreated, "edges", rep.EdgesCreated)
}
