package service

import (
	"context"
	"strings"
	"time"

	"github.com/tirai/ronce/internal/domain"
	"github.com/tirai/ronce/internal/graph"
	"github.com/tirai/ronce/internal/store/sqlite"
)

const (
	defaultDepth = 2
	defaultLimit = 1000
)

func clampDepth(d int) int {
	if d <= 0 {
		return defaultDepth
	}
	if d > 10 {
		return 10
	}
	return d
}

func clampLimit(l int) int {
	if l <= 0 {
		return defaultLimit
	}
	if l > 5000 {
		return 5000
	}
	return l
}

func (s *Service) loadGraph(ctx context.Context, kinds ...string) (*graph.Graph, error) {
	edges, err := s.db.LoadEdges(ctx, kinds...)
	if err != nil {
		return nil, err
	}
	gs := make([]graph.Edge, 0, len(edges))
	for _, e := range edges {
		gs = append(gs, graph.Edge{Source: e.SourceID, Target: e.TargetID, Kind: e.Kind})
	}
	return graph.New(gs), nil
}

// NeighborResult includes edge and resource context for the UI drawer.
type NeighborResult struct {
	Resource  *domain.Resource      `json:"resource"`
	Edges     []domain.Relationship `json:"edges"`
	Nodes     []*domain.Resource    `json:"nodes"`
	Truncated bool                  `json:"truncated"`
}

func (s *Service) Neighbors(ctx context.Context, actor domain.Actor, id string, limit int) (*NeighborResult, error) {
	if err := s.requireRead(actor); err != nil {
		return nil, err
	}
	res, err := s.db.GetResource(ctx, id)
	if err != nil {
		return nil, err
	}
	edges, err := s.db.Neighbors(ctx, id)
	if err != nil {
		return nil, err
	}
	limit = clampLimit(limit)
	truncated := false
	if len(edges) > limit {
		edges = edges[:limit]
		truncated = true
	}
	// Node order follows edge order — iterating a map here would make
	// responses nondeterministic for identical graph states.
	seen := map[string]bool{}
	nodeIDs := []string{}
	for _, e := range edges {
		for _, nid := range []string{e.SourceID, e.TargetID} {
			if nid != id && !seen[nid] {
				seen[nid] = true
				nodeIDs = append(nodeIDs, nid)
			}
		}
	}
	nodes := []*domain.Resource{}
	for _, nid := range nodeIDs {
		if r, err := s.db.GetResource(ctx, nid); err == nil {
			nodes = append(nodes, r)
		}
	}
	return &NeighborResult{Resource: res, Edges: edges, Nodes: nodes, Truncated: truncated}, nil
}

// AnalysisResult is a traversal outcome with resolved resources.
type AnalysisResult struct {
	Root        string          `json:"root"`
	Nodes       []NodeWithDepth `json:"nodes"`
	Truncated   bool            `json:"truncated"`
	Depth       int             `json:"depth"`
	Kinds       []string        `json:"kinds"`
	Assumptions []string        `json:"assumptions"`
}

type NodeWithDepth struct {
	Resource *domain.Resource `json:"resource"`
	Depth    int              `json:"depth"`
	Via      string           `json:"via"`
	Impact   string           `json:"impact,omitempty"`
	Reason   string           `json:"reason,omitempty"`
}

func (s *Service) resolveVisits(ctx context.Context, v []graph.Visit) []NodeWithDepth {
	out := []NodeWithDepth{}
	for _, vis := range v {
		r, err := s.db.GetResource(ctx, vis.ID)
		if err != nil {
			continue
		}
		out = append(out, NodeWithDepth{Resource: r, Depth: vis.Depth, Via: vis.Via})
	}
	return out
}

func (s *Service) Dependencies(ctx context.Context, actor domain.Actor, id string, kinds []string, depth, limit int) (*AnalysisResult, error) {
	if err := s.requireRead(actor); err != nil {
		return nil, err
	}
	if _, err := s.db.GetResource(ctx, id); err != nil {
		return nil, err
	}
	if len(kinds) == 0 {
		kinds = []string{domain.RelDependsOn}
	}
	g, err := s.loadGraph(ctx, kinds...)
	if err != nil {
		return nil, err
	}
	depth = clampDepth(depth)
	limit = clampLimit(limit)
	res := g.Dependencies(id, kinds, depth, limit)
	return &AnalysisResult{
		Root: id, Nodes: s.resolveVisits(ctx, res.Nodes),
		Truncated: res.Truncated, Depth: depth, Kinds: kinds,
		Assumptions: []string{
			"traversed forward along " + join(kinds),
			"depth and result size are bounded; truncation is reported, not implied complete",
		},
	}, nil
}

func (s *Service) Dependents(ctx context.Context, actor domain.Actor, id string, kinds []string, depth, limit int) (*AnalysisResult, error) {
	if err := s.requireRead(actor); err != nil {
		return nil, err
	}
	if _, err := s.db.GetResource(ctx, id); err != nil {
		return nil, err
	}
	if len(kinds) == 0 {
		kinds = []string{domain.RelDependsOn}
	}
	g, err := s.loadGraph(ctx, kinds...)
	if err != nil {
		return nil, err
	}
	depth = clampDepth(depth)
	limit = clampLimit(limit)
	res := g.Dependents(id, kinds, depth, limit)
	return &AnalysisResult{
		Root: id, Nodes: s.resolveVisits(ctx, res.Nodes),
		Truncated: res.Truncated, Depth: depth, Kinds: kinds,
		Assumptions: []string{
			"traversed reverse along " + join(kinds),
			"depth and result size are bounded; truncation is reported, not implied complete",
		},
	}, nil
}

func (s *Service) BlastRadius(ctx context.Context, actor domain.Actor, id string, includeContains bool, depth, limit int) (*AnalysisResult, error) {
	if err := s.requireRead(actor); err != nil {
		return nil, err
	}
	if _, err := s.db.GetResource(ctx, id); err != nil {
		return nil, err
	}
	kinds := []string{domain.RelDependsOn, domain.RelHosts, domain.RelRoutesTo}
	if includeContains {
		kinds = append(kinds, domain.RelContains)
	}
	edges, err := s.db.LoadEdges(ctx, kinds...)
	if err != nil {
		return nil, err
	}
	input := make([]graph.ImpactEdge, 0, len(edges))
	for _, e := range edges {
		input = append(input, graph.ImpactEdge{
			Edge:       graph.Edge{Source: e.SourceID, Target: e.TargetID, Kind: e.Kind},
			Properties: e.Properties,
		})
	}
	depth, limit = clampDepth(depth), clampLimit(limit)
	res := graph.SimulateImpact(input, id, includeContains, depth, limit)
	nodes := make([]NodeWithDepth, 0, len(res.Nodes))
	for _, visit := range res.Nodes {
		resource, err := s.db.GetResource(ctx, visit.ID)
		if err != nil {
			return nil, err
		}
		nodes = append(nodes, NodeWithDepth{
			Resource: resource, Depth: visit.Depth, Via: visit.Via,
			Impact: visit.Impact, Reason: visit.Reason,
		})
	}
	assumptions := []string{
		"simulation assumes the selected resource fails and other resources start available; live health is unknown",
		"ungrouped depends_on and hosts relationships are required; routes_to without an availability policy yields unknown impact",
		"availability groups use documented minimum member counts and primary/standby roles; standby promotion is conditional",
		"connectivity, replication and backup relationships supply context; recovery time, capacity and replication lag are not simulated",
		"all reachable failure effects are evaluated; depth and limit constrain displayed results",
	}
	directions := []string{domain.RelDependsOn + " (reverse)", domain.RelHosts + " (forward)", domain.RelRoutesTo + " (reverse)"}
	if includeContains {
		assumptions = append(assumptions, "forward contains included for site/provider outage scenario")
		directions = append(directions, domain.RelContains+" (forward)")
	}
	if res.Truncated {
		assumptions = append(assumptions, "additional impacted resources are outside the displayed depth or result limit")
	}
	return &AnalysisResult{
		Root: id, Nodes: nodes, Truncated: res.Truncated, Depth: depth,
		Kinds: directions, Assumptions: assumptions,
	}, nil
}

// TopologyResult is a bounded subgraph for rendering.
type TopologyResult struct {
	Nodes     []*domain.Resource    `json:"nodes"`
	Edges     []domain.Relationship `json:"edges"`
	Truncated bool                  `json:"truncated"`
	Depth     int                   `json:"depth"`
}

func (s *Service) Topology(ctx context.Context, actor domain.Actor, root string, kinds []string, depth, limit int) (*TopologyResult, error) {
	if err := s.requireRead(actor); err != nil {
		return nil, err
	}
	depth = clampDepth(depth)
	limit = clampLimit(limit)
	g, err := s.loadGraph(ctx, kinds...)
	if err != nil {
		return nil, err
	}
	var nodeIDs []string
	var edges []graph.Edge
	var truncated bool
	if root != "" {
		if _, err := s.db.GetResource(ctx, root); err != nil {
			return nil, err
		}
		nodeIDs, edges, truncated = g.Subgraph(root, kinds, depth, limit)
	} else {
		// Full bounded graph: all resources up to limit.
		page, err := s.db.ListResources(ctx, sqlite.ResourceFilter{Limit: limit})
		if err != nil {
			return nil, err
		}
		res := &TopologyResult{Depth: depth, Truncated: page.HasMore}
		for i := range page.Data {
			r := page.Data[i]
			res.Nodes = append(res.Nodes, &r)
		}
		// Fetch edges between the returned nodes.
		set := map[string]bool{}
		for _, n := range res.Nodes {
			set[n.ID] = true
		}
		for _, e := range g.AllEdges() {
			if set[e.Source] && set[e.Target] {
				res.Edges = append(res.Edges, domain.Relationship{
					SourceID: e.Source, TargetID: e.Target, Kind: e.Kind})
			}
		}
		return res, nil
	}

	res := &TopologyResult{Depth: depth, Truncated: truncated}
	idSet := map[string]bool{}
	for _, id := range nodeIDs {
		idSet[id] = true
		if r, err := s.db.GetResource(ctx, id); err == nil {
			res.Nodes = append(res.Nodes, r)
		}
	}
	for _, e := range edges {
		if idSet[e.Source] && idSet[e.Target] {
			res.Edges = append(res.Edges, domain.Relationship{
				SourceID: e.Source, TargetID: e.Target, Kind: e.Kind})
		}
	}
	return res, nil
}

// DocumentationGap contains active and ignored checks for a resource.
type DocumentationGap struct {
	Resource *domain.Resource   `json:"resource"`
	Issues   []string           `json:"issues"`
	Ignored  []sqlite.GapIgnore `json:"ignored,omitempty"`
}

type GapSummary struct {
	Active   int `json:"active"`
	Ignored  int `json:"ignored"`
	Resolved int `json:"resolved"`
}

func (s *Service) DocumentationGaps(ctx context.Context, actor domain.Actor, staleDays int, limit int) ([]DocumentationGap, error) {
	return s.ListDocumentationGaps(ctx, actor, staleDays, limit, false)
}

func (s *Service) ListDocumentationGaps(ctx context.Context, actor domain.Actor, staleDays, limit int, includeIgnored bool) ([]DocumentationGap, error) {
	gaps, _, err := s.documentationGapReport(ctx, actor, staleDays, limit)
	if err != nil {
		return nil, err
	}
	out := make([]DocumentationGap, 0, len(gaps))
	for _, g := range gaps {
		if len(g.Issues) > 0 || (includeIgnored && len(g.Ignored) > 0) {
			if !includeIgnored {
				g.Ignored = nil
			}
			out = append(out, g)
		}
	}
	return out, nil
}

func (s *Service) documentationGapReport(ctx context.Context, actor domain.Actor, staleDays, limit int) ([]DocumentationGap, GapSummary, error) {
	var summary GapSummary
	if err := s.requireRead(actor); err != nil {
		return nil, summary, err
	}
	if staleDays <= 0 {
		staleDays = 90
	}
	limit = clampLimit(limit)
	edges, err := s.db.LoadEdges(ctx, domain.RelBacksUpTo)
	if err != nil {
		return nil, summary, err
	}
	hasBackup := map[string]bool{}
	for _, e := range edges {
		hasBackup[e.SourceID] = true
	}
	now := time.Now().UTC()
	ignores, err := s.db.ActiveGapIgnores(ctx, now)
	if err != nil {
		return nil, summary, err
	}
	ignored := map[string]map[string]sqlite.GapIgnore{}
	for _, g := range ignores {
		if ignored[g.ResourceID] == nil {
			ignored[g.ResourceID] = map[string]sqlite.GapIgnore{}
		}
		ignored[g.ResourceID][g.Issue] = g
	}
	staleBefore := now.AddDate(0, 0, -staleDays)
	gaps := []DocumentationGap{}
	cursor := ""
	for limit > 0 {
		page, err := s.db.ListResources(ctx, sqlite.ResourceFilter{Limit: min(limit, 500), Cursor: cursor})
		if err != nil {
			return nil, summary, err
		}
		for i := range page.Data {
			r := &page.Data[i]
			g := DocumentationGap{Resource: r, Issues: []string{}}
			check := func(issue string, missing bool) {
				ignore, isIgnored := ignored[r.ID][issue]
				if isIgnored {
					ignore.CheckPassed = !missing
					g.Ignored = append(g.Ignored, ignore)
				}
				if !missing {
					summary.Resolved++
				} else if isIgnored {
					summary.Ignored++
				} else {
					g.Issues = append(g.Issues, issue)
					summary.Active++
				}
			}
			check("missing_owner", r.Owner == "")
			check("unknown_status", r.Status == domain.StatusUnknown)
			if backupCheckApplies(r.Kind) {
				check("missing_backup_documentation", !hasBackup[r.ID])
			} else if ignore, ok := ignored[r.ID]["missing_backup_documentation"]; ok {
				ignore.CheckPassed = true
				g.Ignored = append(g.Ignored, ignore)
			}
			check("stale_verification", r.VerifiedAt == nil || r.VerifiedAt.Before(staleBefore))
			if len(g.Issues) > 0 || len(g.Ignored) > 0 {
				gaps = append(gaps, g)
			}
		}
		limit -= len(page.Data)
		if !page.HasMore || len(page.Data) == 0 {
			break
		}
		cursor = page.NextCursor
	}
	return gaps, summary, nil
}

// Dashboard aggregates counts and gaps for the landing page.
type Dashboard struct {
	Counts            map[string]int     `json:"counts"`
	Total             int                `json:"total"`
	Edges             int                `json:"edges"`
	RecentlyChanged   []*domain.Resource `json:"recently_changed"`
	DocumentationGaps int                `json:"documentation_gaps"`
	GapSummary        GapSummary         `json:"gap_summary"`
}

func (s *Service) Dashboard(ctx context.Context, actor domain.Actor) (*Dashboard, error) {
	if err := s.requireRead(actor); err != nil {
		return nil, err
	}
	counts, err := s.db.CountResources(ctx)
	if err != nil {
		return nil, err
	}
	total := 0
	for _, n := range counts {
		total += n
	}
	edges, err := s.db.LoadEdges(ctx)
	if err != nil {
		return nil, err
	}
	recent, err := s.db.RecentResources(ctx, 10)
	if err != nil {
		return nil, err
	}
	gaps, summary, err := s.documentationGapReport(ctx, actor, 90, 5000)
	if err != nil {
		return nil, err
	}
	activeResources := 0
	for _, gap := range gaps {
		if len(gap.Issues) > 0 {
			activeResources++
		}
	}
	return &Dashboard{
		Counts: counts, Total: total, Edges: len(edges),
		RecentlyChanged: recent, DocumentationGaps: activeResources, GapSummary: summary,
	}, nil
}

func join(ss []string) string {
	return strings.Join(ss, ", ")
}
