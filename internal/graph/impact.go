package graph

import (
	"encoding/json"
	"fmt"
	"sort"
)

type ImpactEdge struct {
	Edge
	Properties json.RawMessage
}

type AvailabilityPolicy struct {
	Group        string `json:"group"`
	MinAvailable int    `json:"min_available"`
	Role         string `json:"role,omitempty"`
}

func ParseAvailability(properties json.RawMessage) (*AvailabilityPolicy, error) {
	if len(properties) == 0 {
		return nil, nil
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(properties, &object); err != nil {
		return nil, err
	}
	raw, ok := object["availability"]
	if !ok {
		return nil, nil
	}
	var policy AvailabilityPolicy
	if err := json.Unmarshal(raw, &policy); err != nil {
		return nil, err
	}
	if policy.Group == "" || policy.MinAvailable < 1 ||
		(policy.Role != "" && policy.Role != "primary" && policy.Role != "standby") ||
		(policy.Role != "" && policy.MinAvailable != 1) {
		return nil, fmt.Errorf("availability requires group, positive min_available, and optional primary/standby role with min_available=1")
	}
	return &policy, nil
}

type impactStatus int

const (
	operational impactStatus = iota
	degraded
	failoverRequired
	unknown
	unavailable
)

// Failover and unknown both represent conditional availability to consumers.
func (s impactStatus) severity() impactStatus {
	if s == failoverRequired {
		return unknown
	}
	return s
}

func (s impactStatus) String() string {
	return [...]string{"operational", "degraded", "failover_required", "unknown", "unavailable"}[s]
}

type ImpactVisit struct {
	Visit
	Impact string `json:"impact"`
	Reason string `json:"reason"`
}

type ImpactResult struct {
	Nodes     []ImpactVisit
	Truncated bool
}

type requirement struct {
	provider, kind string
	policy         *AvailabilityPolicy
	invalid        bool
}

type requirementGroup struct {
	name    string
	members []requirement
}

func (g requirementGroup) evaluate(states map[string]impactStatus) (impactStatus, string) {
	first := g.members[0]
	if first.policy == nil {
		state := states[first.provider]
		if state <= degraded {
			return operational, ""
		}
		if first.invalid || first.kind == "routes_to" {
			return unknown, "availability policy missing or invalid for " + first.kind
		}
		if state == failoverRequired {
			return unknown, "required resource needs failover"
		}
		return state, "required resource affected via " + first.kind
	}
	minimum := first.policy.MinAvailable
	failover := first.policy.Role != ""
	valid := minimum <= len(g.members)
	primaryCount, healthy, conditional, lost := 0, 0, 0, 0
	primaryState := operational
	for _, member := range g.members {
		if member.policy.MinAvailable != minimum || (member.policy.Role != "") != failover {
			valid = false
		}
		state := states[member.provider]
		if member.policy.Role == "primary" {
			primaryCount++
			primaryState = state
		}
		switch state {
		case operational, degraded:
			healthy++
		case unavailable:
			lost++
		default:
			conditional++
		}
	}
	if lost+conditional == 0 {
		return operational, ""
	}
	reason := fmt.Sprintf("%s: %d/%d available, %d conditional, minimum %d", g.name, healthy, len(g.members), conditional, minimum)
	if !valid || (failover && (primaryCount != 1 || len(g.members) < 2)) {
		return unknown, "inconsistent availability group " + g.name
	}
	if healthy+conditional < minimum {
		return unavailable, reason
	}
	if healthy < minimum {
		return unknown, reason
	}
	if failover {
		if primaryState == unavailable {
			return failoverRequired, reason + "; standby promotion required"
		}
		if primaryState > degraded {
			return unknown, reason + "; primary availability uncertain"
		}
	}
	return degraded, reason
}

// SimulateImpact computes a monotone fixed point over the entire graph.
// Depth and limit bound displayed results, including when alternatives lie
// outside the requested scope. Each node can worsen only finitely many times.
func SimulateImpact(edges []ImpactEdge, root string, includeContains bool, depth, limit int) ImpactResult {
	groups := map[string][]requirementGroup{}
	groupIndex := map[string]map[string]int{}
	consumers := map[string][]string{}
	for _, edge := range edges {
		provider, consumer := edge.Target, edge.Source
		switch edge.Kind {
		case "depends_on", "routes_to":
		case "hosts":
			provider, consumer = edge.Source, edge.Target
		case "contains":
			if !includeContains {
				continue
			}
			provider, consumer = edge.Source, edge.Target
		default:
			continue
		}
		policy, err := ParseAvailability(edge.Properties)
		if edge.Kind == "contains" {
			policy, err = nil, nil
		}
		member := requirement{provider, edge.Kind, policy, err != nil}
		consumers[provider] = append(consumers[provider], consumer)
		if policy == nil {
			groups[consumer] = append(groups[consumer], requirementGroup{members: []requirement{member}})
			continue
		}
		key := edge.Kind + ":" + policy.Group
		if groupIndex[consumer] == nil {
			groupIndex[consumer] = map[string]int{}
		}
		idx, found := groupIndex[consumer][key]
		if !found {
			idx = len(groups[consumer])
			groupIndex[consumer][key] = idx
			groups[consumer] = append(groups[consumer], requirementGroup{name: key})
		}
		groups[consumer][idx].members = append(groups[consumer][idx].members, member)
	}
	states := map[string]impactStatus{root: unavailable}
	visits := map[string]ImpactVisit{}
	queue := []string{root}
	queued := map[string]bool{root: true}
	for len(queue) > 0 {
		provider := queue[0]
		queue = queue[1:]
		delete(queued, provider)
		for _, consumer := range consumers[provider] {
			if consumer == root {
				continue
			}
			worst := operational
			var reason, via string
			for _, group := range groups[consumer] {
				state, why := group.evaluate(states)
				if state > worst {
					worst, reason, via = state, why, group.members[0].kind
				}
			}
			if worst.severity() <= states[consumer].severity() {
				continue
			}
			states[consumer] = worst
			visit, exists := visits[consumer]
			if !exists {
				visit.Visit = Visit{ID: consumer, Depth: visits[provider].Depth + 1}
			}
			visit.Via, visit.Impact, visit.Reason = via, worst.String(), reason
			visits[consumer] = visit
			if !queued[consumer] {
				queue = append(queue, consumer)
				queued[consumer] = true
			}
		}
	}
	res := ImpactResult{Nodes: []ImpactVisit{}}
	for _, visit := range visits {
		// Re-evaluate explanations using the final states, including late failures.
		var worst impactStatus
		for _, group := range groups[visit.ID] {
			state, reason := group.evaluate(states)
			if state > worst {
				worst = state
				visit.Impact, visit.Reason, visit.Via = state.String(), reason, group.members[0].kind
			}
		}
		if visit.Depth > depth {
			res.Truncated = true
			continue
		}
		res.Nodes = append(res.Nodes, visit)
	}
	sort.Slice(res.Nodes, func(i, j int) bool {
		if res.Nodes[i].Depth != res.Nodes[j].Depth {
			return res.Nodes[i].Depth < res.Nodes[j].Depth
		}
		return res.Nodes[i].ID < res.Nodes[j].ID
	})
	if len(res.Nodes) > limit {
		res.Nodes = res.Nodes[:limit]
		res.Truncated = true
	}
	return res
}
