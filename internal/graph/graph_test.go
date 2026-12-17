package graph

import "testing"

// fixture:
//
//	site --contains--> host
//	host --hosts--> svc
//	svc --depends_on--> db
//	db  --depends_on--> svc     (dependency cycle)
//	svc --connects_to--> cache
//	svc --backs_up_to--> store
func fixture() *Graph {
	return New([]Edge{
		{"site", "host", "contains"},
		{"host", "svc", "hosts"},
		{"svc", "db", "depends_on"},
		{"db", "svc", "depends_on"}, // cycle must terminate
		{"svc", "cache", "connects_to"},
		{"svc", "store", "backs_up_to"},
	})
}

func TestDependenciesForward(t *testing.T) {
	g := fixture()
	res := g.Dependencies("svc", nil, 5, 100)
	got := map[string]int{}
	for _, v := range res.Nodes {
		got[v.ID] = v.Depth
	}
	if _, ok := got["db"]; !ok {
		t.Fatalf("expected db in deps, got %v", got)
	}
	// root is not its own dependency even with the svc<->db cycle.
	if _, ok := got["svc"]; ok {
		t.Fatalf("root must not appear in its own result: %v", got)
	}
	if len(res.Nodes) != 1 {
		t.Fatalf("expected exactly {db}, got %v", got)
	}
	// cache is only connected, not a dependency
	if _, ok := got["cache"]; ok {
		t.Fatalf("connects_to must not appear in dependencies: %v", got)
	}
}

func TestDependentsReverse(t *testing.T) {
	g := fixture()
	res := g.Dependents("db", nil, 5, 100)
	got := map[string]bool{}
	for _, v := range res.Nodes {
		got[v.ID] = true
	}
	if !got["svc"] {
		t.Fatalf("svc should be a dependent of db: %v", got)
	}
}

func TestBlastRadiusSemantics(t *testing.T) {
	g := fixture()
	res := g.BlastRadius("host", false, 10, 100)
	got := map[string]string{}
	for _, v := range res.Nodes {
		got[v.ID] = v.Via
	}
	// host fails -> svc (hosted), then db+svc cycle via depends_on.
	if got["svc"] != "hosts" {
		t.Fatalf("svc should be reached via hosts, got %v", got)
	}
	// db depends on svc, so db is impacted via reverse depends_on.
	if got["db"] != "depends_on" {
		t.Fatalf("db should be reached via depends_on, got %v", got)
	}
	// site is the container: NOT included without contains.
	if _, ok := got["site"]; ok {
		t.Fatalf("site must not be in blast radius without include_contains: %v", got)
	}
	// cache/store: connects_to and backs_up_to never propagate.
	if _, ok := got["cache"]; ok {
		t.Fatalf("connects_to must not propagate impact: %v", got)
	}
	if _, ok := got["store"]; ok {
		t.Fatalf("backs_up_to must not propagate impact: %v", got)
	}
}

func TestBlastRadiusContains(t *testing.T) {
	g := fixture()
	res := g.BlastRadius("site", true, 10, 100)
	got := map[string]bool{}
	for _, v := range res.Nodes {
		got[v.ID] = true
	}
	if !got["host"] || !got["svc"] || !got["db"] {
		t.Fatalf("site outage should cascade through contains+hosts+deps: %v", got)
	}
}

func TestCycleTermination(t *testing.T) {
	g := fixture()
	// svc<->db is a cycle; traversal must terminate, not loop.
	res := g.Dependencies("svc", nil, 20, 100)
	if len(res.Nodes) != 1 || res.Nodes[0].ID != "db" {
		t.Fatalf("cycle should terminate with only {db}, got %v", res.Nodes)
	}
}

func TestTruncation(t *testing.T) {
	g := fixture()
	res := g.BlastRadius("host", true, 10, 1)
	if !res.Truncated {
		t.Fatal("expected truncated result at limit=1")
	}
	if len(res.Nodes) != 1 {
		t.Fatalf("expected exactly 1 node, got %d", len(res.Nodes))
	}
}

func TestWouldCreateCycle(t *testing.T) {
	edges := []Edge{
		{"a", "b", "contains"},
		{"b", "c", "contains"},
	}
	if !WouldCreateCycle(edges, "contains", "c", "a") {
		t.Fatal("c->a should close a containment cycle")
	}
	if WouldCreateCycle(edges, "contains", "a", "c") {
		t.Fatal("a->c is not a cycle")
	}
	// The checker filters by kind: contains edges don't affect depends_on.
	if WouldCreateCycle(edges, "depends_on", "c", "a") {
		t.Fatal("contains edges must not influence depends_on checks")
	}
}

func TestSubgraph(t *testing.T) {
	g := fixture()
	nodes, edges, truncated := g.Subgraph("svc", nil, 1, 100)
	if truncated {
		t.Fatal("unexpected truncation")
	}
	want := map[string]bool{"svc": true, "host": true, "db": true, "cache": true, "store": true}
	for _, n := range nodes {
		delete(want, n)
	}
	if len(want) > 0 {
		t.Fatalf("missing nodes: %v", want)
	}
	if len(edges) != 5 {
		t.Fatalf("expected 5 incident edges (cycle adds dup), got %d", len(edges))
	}
}
