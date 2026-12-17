// Package graph holds Ronce's traversal algorithms. They operate on a
// plain edge list so they are independently testable and never touch
// the database directly.
package graph

// Edge is a directed, typed relationship between resource IDs.
type Edge struct {
	Source string
	Target string
	Kind   string
}

// Graph is an in-memory adjacency view of edges.
type Graph struct {
	edges   []Edge
	forward map[string][]Edge // source -> edges
	reverse map[string][]Edge // target -> edges
}

func New(edges []Edge) *Graph {
	g := &Graph{
		edges:   edges,
		forward: map[string][]Edge{},
		reverse: map[string][]Edge{},
	}
	for _, e := range edges {
		g.forward[e.Source] = append(g.forward[e.Source], e)
		g.reverse[e.Target] = append(g.reverse[e.Target], e)
	}
	return g
}

// AllEdges returns the raw edge list.
func (g *Graph) AllEdges() []Edge { return g.edges }

// Visit is a reached node with the BFS depth at which it was first found.
type Visit struct {
	ID    string `json:"id"`
	Depth int    `json:"depth"`
	Via   string `json:"via"` // edge kind used to reach it
}

// Result is a bounded traversal outcome.
type Result struct {
	Root      string   `json:"root"`
	Nodes     []Visit  `json:"nodes"`
	Truncated bool     `json:"truncated"`
	MaxDepth  int      `json:"max_depth"`
	Kinds     []string `json:"kinds"`
}

// step is one traversal rule: which adjacency to follow for a kind.
type step struct {
	kind     string
	follow   map[string][]Edge
	endpoint func(Edge) string
}

func (g *Graph) walk(root string, steps []step, maxDepth, limit int) Result {
	if maxDepth <= 0 {
		maxDepth = 2
	}
	if limit <= 0 {
		limit = 1000
	}
	visited := map[string]bool{root: true}
	res := Result{Root: root, MaxDepth: maxDepth}
	for _, s := range steps {
		res.Kinds = append(res.Kinds, s.kind)
	}
	type item struct {
		id    string
		depth int
	}
	queue := []item{{root, 0}}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if cur.depth >= maxDepth {
			continue
		}
		for _, s := range steps {
			for _, e := range s.follow[cur.id] {
				if e.Kind != s.kind {
					continue
				}
				next := s.endpoint(e)
				if visited[next] {
					continue
				}
				if len(res.Nodes) >= limit {
					res.Truncated = true
					return res
				}
				visited[next] = true
				res.Nodes = append(res.Nodes, Visit{ID: next, Depth: cur.depth + 1, Via: s.kind})
				queue = append(queue, item{next, cur.depth + 1})
			}
		}
	}
	return res
}

// Dependencies traverses forward along the given kinds (default
// depends_on): what root requires, transitively.
func (g *Graph) Dependencies(root string, kinds []string, maxDepth, limit int) Result {
	if len(kinds) == 0 {
		kinds = []string{"depends_on"}
	}
	steps := make([]step, 0, len(kinds))
	for _, k := range kinds {
		steps = append(steps, step{k, g.forward, func(e Edge) string { return e.Target }})
	}
	return g.walk(root, steps, maxDepth, limit)
}

// Dependents traverses backward along the given kinds: what relies on
// root, transitively.
func (g *Graph) Dependents(root string, kinds []string, maxDepth, limit int) Result {
	if len(kinds) == 0 {
		kinds = []string{"depends_on"}
	}
	steps := make([]step, 0, len(kinds))
	for _, k := range kinds {
		steps = append(steps, step{k, g.reverse, func(e Edge) string { return e.Source }})
	}
	return g.walk(root, steps, maxDepth, limit)
}

// BlastRadius computes potential impact if root fails. Semantics per the
// spec: reverse depends_on (consumers lose a dependency) plus forward
// hosts (hosted workloads go down). Forward contains is included only
// when includeContains is set (site/provider outage scenario).
// Connectivity, replication and backup edges never propagate impact.
func (g *Graph) BlastRadius(root string, includeContains bool, maxDepth, limit int) Result {
	steps := []step{
		{"depends_on", g.reverse, func(e Edge) string { return e.Source }},
		{"hosts", g.forward, func(e Edge) string { return e.Target }},
	}
	if includeContains {
		steps = append(steps, step{"contains", g.forward, func(e Edge) string { return e.Target }})
	}
	return g.walk(root, steps, maxDepth, limit)
}

// Neighbors returns all edges incident to id in either direction,
// bounded by limit.
func (g *Graph) Neighbors(id string, limit int) []Edge {
	if limit <= 0 {
		limit = 500
	}
	out := []Edge{}
	for _, e := range g.forward[id] {
		out = append(out, e)
	}
	for _, e := range g.reverse[id] {
		out = append(out, e)
	}
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

// Subgraph returns the bounded neighborhood subgraph around root:
// BFS up to maxDepth over the given kinds in both directions.
func (g *Graph) Subgraph(root string, kinds []string, maxDepth, limit int) (nodes []string, edges []Edge, truncated bool) {
	if maxDepth <= 0 {
		maxDepth = 2
	}
	if limit <= 0 {
		limit = 500
	}
	inKinds := map[string]bool{}
	for _, k := range kinds {
		inKinds[k] = true
	}
	match := func(e Edge) bool { return len(inKinds) == 0 || inKinds[e.Kind] }

	seen := map[string]bool{root: true}
	edgeSeen := map[Edge]bool{}
	nodes = []string{root}
	type item struct {
		id    string
		depth int
	}
	queue := []item{{root, 0}}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if cur.depth >= maxDepth {
			continue
		}
		adjacent := append(append([]Edge{}, g.forward[cur.id]...), g.reverse[cur.id]...)
		for _, e := range adjacent {
			if !match(e) || edgeSeen[e] {
				continue
			}
			edgeSeen[e] = true
			edges = append(edges, e)
			next := e.Source
			if next == cur.id {
				next = e.Target
			}
			if seen[next] {
				continue
			}
			if len(nodes) >= limit {
				return nodes, edges, true
			}
			seen[next] = true
			nodes = append(nodes, next)
			queue = append(queue, item{next, cur.depth + 1})
		}
	}
	return nodes, edges, false
}

// WouldCreateCycle reports whether adding a directed edge source->target
// of kind would close a cycle within edges of that same kind.
func WouldCreateCycle(edges []Edge, kind, source, target string) bool {
	adj := map[string][]string{}
	for _, e := range edges {
		if e.Kind == kind {
			adj[e.Source] = append(adj[e.Source], e.Target)
		}
	}
	// Cycle exists iff target already reaches source.
	stack := []string{target}
	seen := map[string]bool{}
	for len(stack) > 0 {
		n := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if n == source {
			return true
		}
		if seen[n] {
			continue
		}
		seen[n] = true
		stack = append(stack, adj[n]...)
	}
	return false
}
