package graph

import (
	"encoding/json"
	"testing"
)

func impactEdge(source, target, kind, policy string) ImpactEdge {
	return ImpactEdge{Edge: Edge{source, target, kind}, Properties: json.RawMessage(policy)}
}

func TestAvailabilitySimulation(t *testing.T) {
	group := `{"availability":{"group":"pool","min_available":1}}`
	quorum := `{"availability":{"group":"pool","min_available":2}}`
	primary := `{"availability":{"group":"db","min_available":1,"role":"primary"}}`
	standby := `{"availability":{"group":"db","min_available":1,"role":"standby"}}`
	hard := func(source, target, kind string) ImpactEdge { return impactEdge(source, target, kind, "") }
	tests := []struct {
		name, root   string
		edges        []ImpactEdge
		contains     bool
		depth, limit int
		want         map[string]string
		truncated    bool
	}{
		{
			name: "redundant routes keep downstream usable", root: "a",
			edges: []ImpactEdge{impactEdge("lb", "a", "routes_to", group), impactEdge("lb", "b", "routes_to", group), hard("client", "lb", "depends_on")},
			depth: 10, limit: 10, want: map[string]string{"lb": "degraded"},
		},
		{
			name: "shared site failure exhausts quorum", root: "site", contains: true,
			edges: []ImpactEdge{hard("site", "a", "contains"), hard("site", "b", "contains"), impactEdge("cluster", "a", "depends_on", quorum), impactEdge("cluster", "b", "depends_on", quorum), impactEdge("cluster", "c", "depends_on", quorum), hard("app", "cluster", "depends_on")},
			depth: 10, limit: 10, want: map[string]string{"a": "unavailable", "b": "unavailable", "cluster": "unavailable", "app": "unavailable"},
		},
		{
			name: "primary failure is conditional", root: "a",
			edges: []ImpactEdge{impactEdge("db", "a", "depends_on", primary), impactEdge("db", "b", "depends_on", standby), hard("app", "db", "depends_on")},
			depth: 10, limit: 10, want: map[string]string{"db": "failover_required", "app": "unknown"},
		},
		{
			name: "both failover members fail through separate paths", root: "site", contains: true,
			edges: []ImpactEdge{hard("site", "a", "contains"), hard("site", "host", "contains"), hard("host", "b", "hosts"), impactEdge("db", "a", "depends_on", primary), impactEdge("db", "b", "depends_on", standby), hard("app", "db", "depends_on")},
			depth: 10, limit: 10, want: map[string]string{"host": "unavailable", "a": "unavailable", "b": "unavailable", "db": "unavailable", "app": "unavailable"},
		},
		{
			name: "standby loss degrades primary pool", root: "b",
			edges: []ImpactEdge{impactEdge("db", "a", "depends_on", primary), impactEdge("db", "b", "depends_on", standby)},
			depth: 10, limit: 10, want: map[string]string{"db": "degraded"},
		},
		{
			name: "cycle terminates and depth is truncated", root: "a",
			edges: []ImpactEdge{hard("b", "a", "depends_on"), hard("c", "b", "depends_on"), hard("a", "c", "depends_on")},
			depth: 1, limit: 10, want: map[string]string{"b": "unavailable"}, truncated: true,
		},
		{
			name: "missing routing policy is uncertain", root: "a",
			edges: []ImpactEdge{hard("lb", "a", "routes_to"), hard("app", "lb", "depends_on"), hard("a", "replica", "replicates_to"), hard("a", "backup", "backs_up_to")},
			depth: 10, limit: 10, want: map[string]string{"lb": "unknown", "app": "unknown"},
		},
		{
			name: "inconsistent quorum is uncertain", root: "a",
			edges: []ImpactEdge{impactEdge("pool", "a", "depends_on", group), impactEdge("pool", "b", "depends_on", quorum)},
			depth: 10, limit: 10, want: map[string]string{"pool": "unknown"},
		},
		{
			name: "required hosting with alternative", root: "a",
			edges: []ImpactEdge{impactEdge("a", "app", "hosts", group), impactEdge("b", "app", "hosts", group)},
			depth: 10, limit: 10, want: map[string]string{"app": "degraded"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := SimulateImpact(tt.edges, tt.root, tt.contains, tt.depth, tt.limit)
			if res.Truncated != tt.truncated || len(res.Nodes) != len(tt.want) {
				t.Fatalf("unexpected results: %+v", res)
			}
			for _, n := range res.Nodes {
				if n.Impact != tt.want[n.ID] || n.Reason == "" {
					t.Errorf("unexpected impact: %+v", n)
				}
			}
		})
	}
}
