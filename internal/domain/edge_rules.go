package domain

// EdgeRules constrains which (source kind → target kind) pairs each
// relationship kind may connect. Kinds are frozen (built-in only), so the
// matrix is exhaustive: a missing edge kind means unconstrained; a missing
// source kind means no allowed targets.
var EdgeRules = map[string]map[string][]string{
	// Logical/physical containment (also enforced acyclic in the service).
	RelContains: {
		"provider":    {"region", "site", "network"},
		"region":      {"site", "network"},
		"site":        {"network", "server", "storage", "firewall", "cluster"},
		"network":     {"subnet", "firewall"},
		"subnet":      {"server", "vm", "load_balancer", "storage", "ip_address"},
		"cluster":     {"server", "vm", "container", "cluster"},
		"server":      {"vm", "container", "server", "ip_address", "port_listener"},
		"vm":          {"container", "ip_address"},
		"application": {"api_endpoint"},
		"service":     {"api_endpoint"},
	},
	// Workload runs on host — direction is infra → workload.
	RelHosts: {
		"provider":      {"region", "site"},
		"region":        {"site", "server", "cluster", "network", "storage"},
		"site":          {"server", "cluster", "network", "storage", "firewall"},
		"network":       {"subnet", "load_balancer", "firewall"},
		"subnet":        {"server", "vm", "load_balancer", "database"},
		"cluster":       {"container", "application", "service", "database"},
		"server":        {"vm", "container", "application", "service", "database"},
		"vm":            {"container", "application", "service", "database"},
		"load_balancer": {"ip_address", "port_listener", "certificate"},
	},
	// depends_on is deliberately unconstrained: any resource may depend on
	// any other (consumer → dependency).
	RelConnectsTo: connectable(),
	RelBacksUpTo: {
		"server":      {"backup", "storage", "database", "server"},
		"vm":          {"backup", "storage", "database", "server"},
		"container":   {"backup", "storage"},
		"application": {"backup", "storage", "database"},
		"service":     {"backup", "storage", "database"},
		"database":    {"backup", "storage", "database", "server"},
		"storage":     {"backup", "storage"},
		"cluster":     {"backup", "storage", "database"},
	},
	RelReplicatesTo: {
		"database":    {"database", "storage"},
		"storage":     {"storage", "database"},
		"application": {"application", "service"},
		"service":     {"service", "application"},
		"cluster":     {"cluster", "database", "storage"},
	},
	RelRoutesTo: {
		"load_balancer": {"port_listener", "service", "application", "server", "cluster", "container"},
		"port_listener": {"application", "service", "server", "container"},
		"dns_record":    {"ip_address", "load_balancer", "service", "application", "server", "cluster"},
		"firewall":      {"service", "application", "server", "cluster", "network", "subnet"},
	},
}

var connectableKinds = []string{
	"network", "subnet", "server", "vm", "cluster", "container",
	"application", "service", "database", "load_balancer",
	"dns_record", "storage", "firewall", "ip_address", "port_listener",
	"api_endpoint",
}

func connectable() map[string][]string {
	m := make(map[string][]string, len(connectableKinds))
	for _, k := range connectableKinds {
		m[k] = connectableKinds
	}
	return m
}

// EdgeAllowed reports whether a (kind, source kind, target kind) edge is
// permitted. Unknown edge kinds are rejected — callers must check kind
// existence first anyway; unconstrained kinds (no map entry) allow all
// source→target pairs, including custom/legacy kinds.
func EdgeAllowed(kind, source, target string) bool {
	srcs, ok := EdgeRules[kind]
	if !ok {
		return kind == RelDependsOn
	}
	targets, ok := srcs[source]
	if !ok {
		return false
	}
	for _, t := range targets {
		if t == target {
			return true
		}
	}
	return false
}

// EdgeTargets returns the allowed target kinds for (edge kind, source kind).
// nil means unconstrained; empty non-nil means no allowed targets.
func EdgeTargets(kind, source string) []string {
	srcs, ok := EdgeRules[kind]
	if !ok {
		return nil
	}
	return srcs[source]
}
