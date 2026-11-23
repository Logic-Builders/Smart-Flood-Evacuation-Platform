package graph

import (
	"container/heap"
	"math"

	"github.com/logicbuilders/flood-evacuation-backend/pkg/geo"
)

// WeightFunc returns the cost of traversing edge e leaving node `from`.
// ok=false means the edge cannot be used at all.
type WeightFunc func(from string, e Edge) (cost float64, ok bool)

// DefaultWeight uses the edge's base weight and skips blocked edges.
func DefaultWeight(_ string, e Edge) (float64, bool) {
	if e.Blocked {
		return 0, false
	}
	return e.Weight, true
}

// Result is a found route: node ids in order, the edge used between each
// consecutive pair (len(Edges) == len(Path)-1) and the total cost.
type Result struct {
	Path  []string
	Edges []Edge
	Cost  float64
}

type item struct {
	nodeID string
	f      float64 // cost-so-far + heuristic
	g      float64 // cost-so-far when this entry was pushed
}

type priorityQueue []*item

func (pq priorityQueue) Len() int            { return len(pq) }
func (pq priorityQueue) Less(i, j int) bool  { return pq[i].f < pq[j].f }
func (pq priorityQueue) Swap(i, j int)       { pq[i], pq[j] = pq[j], pq[i] }
func (pq *priorityQueue) Push(x interface{}) { *pq = append(*pq, x.(*item)) }
func (pq *priorityQueue) Pop() interface{} {
	old := *pq
	n := len(old)
	it := old[n-1]
	old[n-1] = nil
	*pq = old[:n-1]
	return it
}

type prevStep struct {
	node string
	edge Edge
}

// Search finds the cheapest route from startID to goalID. With useHeuristic it
// is A* (straight-line km to the goal); without it, it is Dijkstra. The
// heuristic is admissible and consistent as long as every edge cost is at
// least the haversine distance between its end points (see Edge).
func Search(g *Graph, startID, goalID string, wf WeightFunc, useHeuristic bool) *Result {
	if wf == nil {
		wf = DefaultWeight
	}
	startNode, ok := g.Nodes[startID]
	if !ok {
		return nil
	}
	goalNode, ok := g.Nodes[goalID]
	if !ok {
		return nil
	}
	_ = startNode

	h := func(id string) float64 {
		if !useHeuristic {
			return 0
		}
		n, ok := g.Nodes[id]
		if !ok {
			return 0
		}
		return geo.Haversine(n.Lat, n.Lng, goalNode.Lat, goalNode.Lng)
	}

	if startID == goalID {
		return &Result{Path: []string{startID}}
	}

	gScore := map[string]float64{startID: 0}
	prev := make(map[string]prevStep)
	closed := make(map[string]bool)

	pq := &priorityQueue{}
	heap.Push(pq, &item{nodeID: startID, f: h(startID), g: 0})

	for pq.Len() > 0 {
		cur := heap.Pop(pq).(*item)
		if closed[cur.nodeID] {
			continue
		}
		if cur.g > gScore[cur.nodeID] {
			continue // stale queue entry
		}
		if cur.nodeID == goalID {
			return buildResult(prev, startID, goalID, gScore[goalID])
		}
		closed[cur.nodeID] = true

		for _, e := range g.Edges[cur.nodeID] {
			if closed[e.To] {
				continue
			}
			cost, usable := wf(cur.nodeID, e)
			if !usable || math.IsNaN(cost) || cost < 0 {
				continue
			}
			tentative := cur.g + cost
			if existing, seen := gScore[e.To]; seen && tentative >= existing {
				continue
			}
			gScore[e.To] = tentative
			prev[e.To] = prevStep{node: cur.nodeID, edge: e}
			heap.Push(pq, &item{nodeID: e.To, f: tentative + h(e.To), g: tentative})
		}
	}
	return nil
}

func buildResult(prev map[string]prevStep, startID, goalID string, cost float64) *Result {
	var path []string
	var edges []Edge
	cur := goalID
	path = append(path, cur)
	for cur != startID {
		step, ok := prev[cur]
		if !ok {
			return nil
		}
		edges = append(edges, step.edge)
		path = append(path, step.node)
		cur = step.node
	}
	for i, j := 0, len(path)-1; i < j; i, j = i+1, j-1 {
		path[i], path[j] = path[j], path[i]
	}
	for i, j := 0, len(edges)-1; i < j; i, j = i+1, j-1 {
		edges[i], edges[j] = edges[j], edges[i]
	}
	return &Result{Path: path, Edges: edges, Cost: cost}
}

// AStar finds the cheapest path using each edge's base weight, skipping
// blocked edges. It returns (nil, 0) when no path exists.
func AStar(g *Graph, startID, goalID string) ([]string, float64) {
	r := Search(g, startID, goalID, DefaultWeight, true)
	if r == nil {
		return nil, 0
	}
	return r.Path, r.Cost
}

// Dijkstra is the reference implementation used to verify A*.
func Dijkstra(g *Graph, startID, goalID string) ([]string, float64) {
	r := Search(g, startID, goalID, DefaultWeight, false)
	if r == nil {
		return nil, 0
	}
	return r.Path, r.Cost
}
