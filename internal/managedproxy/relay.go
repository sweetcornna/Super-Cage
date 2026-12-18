package managedproxy

import (
	"errors"
	"fmt"
	"slices"
)

const (
	RelayStrategyURLTest  = "url-test"
	RelayStrategyFallback = "fallback"
)

// A relay is either a live source or an ordered set of individual nodes.
type RelayGroup struct {
	Strategy string   `json:"strategy"`
	SourceID string   `json:"source_id,omitempty"`
	NodeIDs  []string `json:"node_ids,omitempty"`
}
type RouteHop struct {
	NodeID string      `json:"node_id,omitempty"`
	Relay  *RelayGroup `json:"relay,omitempty"`
}
type ResolvedHop struct {
	RouteHop
	GroupName      string   `json:"group_name,omitempty"`
	Candidates     []string `json:"-"`
	CandidateCount int      `json:"candidate_count,omitempty"`
	ActiveNodeID   string   `json:"active_node_id,omitempty"`
}

func (h ResolvedHop) target() string {
	if h.Relay != nil {
		return h.GroupName
	}
	return h.NodeID
}

func (s *Store) SetRouteHops(hops []RouteHop) error {
	if len(hops) == 0 || hops[len(hops)-1].Relay != nil {
		return errors.New("最终出口必须为单个固定节点")
	}
	next := *s
	next.Mode, next.AutoSource, next.Chain, next.RouteHops = "", "", nil, hops
	next.Selected = hops[len(hops)-1].NodeID
	if _, err := next.resolveHops(); err != nil {
		return err
	}
	*s = next
	return nil
}

// Each node has only one dialer-proxy. A node cannot participate in two
// different hops. Reserve all fixed nodes before expanding dynamic sources.
func (s Store) resolveHops() ([]ResolvedHop, error) {
	last := s.RouteHops[len(s.RouteHops)-1]
	if last.Relay != nil || last.NodeID != s.Selected {
		return nil, errors.New("代理链必须以所选的固定出口结束")
	}
	available := make(map[string]bool, s.Count())
	sources := make(map[string][]Node, len(s.Sources))
	for _, src := range s.Sources {
		sources[src.ID] = src.Nodes
		for _, n := range src.Nodes {
			available[n.ID] = true
		}
	}
	fixed := map[string]bool{}
	for _, h := range s.RouteHops {
		if (h.NodeID == "") == (h.Relay == nil) {
			return nil, errors.New("每一跳请选择固定节点或自动中转组")
		}
		if h.Relay != nil {
			continue
		}
		if !available[h.NodeID] {
			return nil, errors.New("代理链中的固定节点已被移除，请重新选择")
		}
		if fixed[h.NodeID] {
			return nil, errors.New("代理链不能重复使用同一个节点")
		}
		fixed[h.NodeID] = true
	}
	used := map[string]bool{}
	hops := make([]ResolvedHop, len(s.RouteHops))
	for i, h := range s.RouteHops {
		hops[i].RouteHop = h
		g := h.Relay
		if g == nil {
			continue
		}
		if g.Strategy != RelayStrategyURLTest && g.Strategy != RelayStrategyFallback {
			return nil, errors.New("请选择最低延迟或断线顺延")
		}
		if (g.SourceID == "") == (len(g.NodeIDs) == 0) {
			return nil, errors.New("中转组请选择一份来源或自选节点")
		}
		ids := g.NodeIDs
		if g.SourceID != "" {
			for _, n := range sources[g.SourceID] {
				if !fixed[n.ID] {
					ids = append(ids, n.ID)
				}
			}
		}
		if len(ids) == 0 {
			return nil, fmt.Errorf("第 %d 跳没有可用的中转节点，请检查来源和固定节点", i+1)
		}
		for _, id := range ids {
			if !available[id] {
				return nil, errors.New("自选中转节点已被移除，请重新选择")
			}
			if fixed[id] || used[id] {
				return nil, errors.New("中转组不能重复使用节点，也不能包含固定节点或其他组的成员")
			}
			used[id] = true
		}
		hops[i].GroupName = fmt.Sprintf("CAGE-RELAY-%d", i)
		hops[i].Candidates, hops[i].CandidateCount = ids, len(ids)
	}
	return hops, nil
}

// Refresh can retire individual candidates. Validate the proposed chain
// before replacing either the source or the custom pools.
func (s *Store) refreshHops(index int, src Source) error {
	next := *s
	next.Sources = slices.Clone(s.Sources)
	next.Sources[index] = src
	next.RouteHops = slices.Clone(s.RouteHops)
	removed := map[string]bool{}
	for _, n := range s.Sources[index].Nodes {
		removed[n.ID] = true
	}
	for _, n := range src.Nodes {
		delete(removed, n.ID)
	}
	for i, h := range next.RouteHops {
		if h.Relay == nil || len(h.Relay.NodeIDs) == 0 {
			continue
		}
		g := *h.Relay
		g.NodeIDs = slices.DeleteFunc(slices.Clone(g.NodeIDs), func(id string) bool { return removed[id] })
		if len(g.NodeIDs) == 0 {
			return errors.New("更新会移除中转组的全部候选节点，请先调整代理链")
		}
		next.RouteHops[i].Relay = &g
	}
	if _, err := next.resolveHops(); err != nil {
		return err
	}
	*s = next
	return nil
}

func testingGroup(name, strategy string, ids []string) map[string]any {
	group := map[string]any{"name": name, "type": strategy, "proxies": ids, "url": DelayURL, "interval": 300, "lazy": false}
	if strategy == RelayStrategyURLTest {
		group["tolerance"] = 50
	}
	return group
}
