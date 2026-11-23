package graph

import (
	"fmt"
	"math"
	"math/rand"
	"testing"

	"github.com/logicbuilders/flood-evacuation-backend/pkg/geo"
)

// randomGrid builds a w x h grid of nodes ~1 km apart with random directed
// edges. Every edge cost is haversine * (1 + random extra), so costs never fall
// below the straight-line distance (the condition for the A* heuristic to be
// admissible).
func randomGrid(rng *rand.Rand, w, h int, dropProb float64) *Graph {
	g := NewGraph()
	id := func(x, y int) string { return fmt.Sprintf("n%d_%d", x, y) }
	for x := 0; x < w; x++ {
		for y := 0; y < h; y++ {
			g.AddNode(Node{ID: id(x, y), Lat: 7.0 + float64(y)*0.009, Lng: 81.0 + float64(x)*0.009})
		}
	}
	add := func(x1, y1, x2, y2 int) {
		a, b := g.Nodes[id(x1, y1)], g.Nodes[id(x2, y2)]
		base := geo.Haversine(a.Lat, a.Lng, b.Lat, b.Lng)
		for _, dir := range [][2]string{{id(x1, y1), id(x2, y2)}, {id(x2, y2), id(x1, y1)}} {
			if rng.Float64() < dropProb {
				continue
			}
			g.AddEdge(dir[0], Edge{To: dir[1], Weight: base * (1 + rng.Float64()*4), Dist: base})
		}
	}
	for x := 0; x < w; x++ {
		for y := 0; y < h; y++ {
			if x+1 < w {
				add(x, y, x+1, y)
			}
			if y+1 < h {
				add(x, y, x, y+1)
			}
		}
	}
	return g
}

func TestAStarMatchesDijkstraOnRandomGraphs(t *testing.T) {
	rng := rand.New(rand.NewSource(42))
	for trial := 0; trial < 60; trial++ {
		g := randomGrid(rng, 12, 12, 0.15)
		for q := 0; q < 25; q++ {
			s := fmt.Sprintf("n%d_%d", rng.Intn(12), rng.Intn(12))
			e := fmt.Sprintf("n%d_%d", rng.Intn(12), rng.Intn(12))
			_, aCost := AStar(g, s, e)
			dPath, dCost := Dijkstra(g, s, e)
			aPath, _ := AStar(g, s, e)
			if (aPath == nil) != (dPath == nil) {
				t.Fatalf("trial %d %s->%s: A* found=%v Dijkstra found=%v", trial, s, e, aPath != nil, dPath != nil)
			}
			if aPath != nil && math.Abs(aCost-dCost) > 1e-9 {
				t.Fatalf("trial %d %s->%s: A* cost %.9f != Dijkstra cost %.9f", trial, s, e, aCost, dCost)
			}
		}
	}
}

func TestSearchPathIsContiguousAndCostMatchesEdges(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	g := randomGrid(rng, 8, 8, 0)
	res := Search(g, "n0_0", "n7_7", DefaultWeight, true)
	if res == nil {
		t.Fatal("expected a path")
	}
	if len(res.Edges) != len(res.Path)-1 {
		t.Fatalf("edges %d vs path %d", len(res.Edges), len(res.Path))
	}
	var sum float64
	for i, e := range res.Edges {
		if e.To != res.Path[i+1] {
			t.Fatalf("edge %d goes to %s but path continues to %s", i, e.To, res.Path[i+1])
		}
		sum += e.Weight
	}
	if math.Abs(sum-res.Cost) > 1e-9 {
		t.Fatalf("edge costs sum to %f but result cost is %f", sum, res.Cost)
	}
}

func TestSearchEdgeCases(t *testing.T) {
	g := NewGraph()
	g.AddNode(Node{ID: "a", Lat: 7, Lng: 81})
	g.AddNode(Node{ID: "b", Lat: 7.01, Lng: 81})
	g.AddNode(Node{ID: "island", Lat: 7.5, Lng: 81.5})
	g.AddEdge("a", Edge{To: "b", Weight: 2, Dist: 1.1})

	if p, c := AStar(g, "a", "a"); len(p) != 1 || c != 0 {
		t.Fatalf("start==goal should be a single node at zero cost, got %v %v", p, c)
	}
	if p, _ := AStar(g, "a", "island"); p != nil {
		t.Fatalf("disconnected goal should have no path, got %v", p)
	}
	if p, _ := AStar(g, "b", "a"); p != nil {
		t.Fatalf("one-way edge must not be traversed backwards, got %v", p)
	}
	if p, _ := AStar(g, "a", "missing"); p != nil {
		t.Fatalf("unknown node should return nil, got %v", p)
	}
	if p, _ := AStar(g, "missing", "a"); p != nil {
		t.Fatalf("unknown start should return nil, got %v", p)
	}
}

func TestBlockedEdgesAreSkippedByDefault(t *testing.T) {
	g := NewGraph()
	g.AddNode(Node{ID: "a", Lat: 7, Lng: 81})
	g.AddNode(Node{ID: "b", Lat: 7.01, Lng: 81})
	g.AddNode(Node{ID: "c", Lat: 7.02, Lng: 81})
	g.AddEdge("a", Edge{To: "b", Weight: 1.2, Dist: 1.1, Blocked: true})
	g.AddEdge("b", Edge{To: "c", Weight: 1.2, Dist: 1.1})
	if p, _ := AStar(g, "a", "c"); p != nil {
		t.Fatalf("route through a blocked edge must not be returned, got %v", p)
	}
}

// With the old heuristic (raw km vs edge cost of 0.2 per km) A* could pick a
// worse route. This guards the invariant that edge cost >= straight-line km.
func TestHeuristicNeverOverestimatesOnGeneratedEdges(t *testing.T) {
	rng := rand.New(rand.NewSource(99))
	g := randomGrid(rng, 10, 10, 0)
	for from, edges := range g.Edges {
		for _, e := range edges {
			a, b := g.Nodes[from], g.Nodes[e.To]
			if e.Weight < geo.Haversine(a.Lat, a.Lng, b.Lat, b.Lng)-1e-12 {
				t.Fatalf("edge %s->%s costs less than the straight line", from, e.To)
			}
		}
	}
}
