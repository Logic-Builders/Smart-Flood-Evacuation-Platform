package graph

type Node struct {
	ID  string
	Lat float64
	Lng float64
}

// Edge is a directed connection between two nodes.
//
// Weight is the base traversal cost. For A* to return the cheapest route the
// cost of an edge must never be smaller than the straight-line (haversine)
// distance in km between its end points, because the heuristic is that distance.
// Callers that add risk penalties must therefore only ever scale the cost up.
type Edge struct {
	To      string
	Weight  float64 // base cost (>= haversine km between the end points)
	Dist    float64 // real road length in km, used for reporting only
	Ref     int     // caller-defined reference (e.g. index of the road segment)
	Blocked bool    // impassable under the default weight function
}

type Graph struct {
	Nodes map[string]Node
	Edges map[string][]Edge
}

func NewGraph() *Graph {
	return &Graph{
		Nodes: make(map[string]Node),
		Edges: make(map[string][]Edge),
	}
}

func (g *Graph) AddNode(node Node) {
	g.Nodes[node.ID] = node
}

func (g *Graph) AddEdge(fromID string, edge Edge) {
	g.Edges[fromID] = append(g.Edges[fromID], edge)
}
