package routing

import (
	"errors"
	"fmt"
	"log"
	"sync"
	"sync/atomic"
	"time"

	"github.com/logicbuilders/flood-evacuation-backend/internal/domain"
	"github.com/logicbuilders/flood-evacuation-backend/internal/infrastructure/repositories"
	"github.com/logicbuilders/flood-evacuation-backend/pkg/graph"
)

var (
	// ErrNoPath means the two points are valid but no route connects them.
	ErrNoPath = errors.New("no path found between given points")
	// ErrUnknownNode means a given road node id is not part of the network.
	ErrUnknownNode = errors.New("unknown road node id")
	// ErrNoNetwork means the road network is empty (nothing has been imported).
	ErrNoNetwork = errors.New("road network is empty")
)

// OutOfCoverageError means a requested point is too far from any road that the
// system knows about (for example outside the district that was imported).
type OutOfCoverageError struct {
	Point      string // "start" or "destination"
	DistanceKM float64
	MaxKM      float64
}

func (e *OutOfCoverageError) Error() string {
	return fmt.Sprintf("%s is %.1f km from the nearest known road (limit %.1f km): outside the covered area",
		e.Point, e.DistanceKM, e.MaxKM)
}

// Options tunes the routing service. Zero values use the defaults.
type Options struct {
	// MaxSnapKM is how far a requested point may be from the nearest road node.
	MaxSnapKM float64
	// SpeedKMH is the assumed average evacuation speed, used only for the ETA.
	SpeedKMH float64
	// SnapshotTTL is the longest the cached road network is reused. Any hazard
	// or road-condition change invalidates it immediately via Invalidate().
	SnapshotTTL time.Duration
}

func (o Options) withDefaults() Options {
	if o.MaxSnapKM <= 0 {
		o.MaxSnapKM = 3
	}
	if o.SpeedKMH <= 0 {
		o.SpeedKMH = 30
	}
	if o.SnapshotTTL <= 0 {
		o.SnapshotTTL = 30 * time.Second
	}
	return o
}

type RoutingService struct {
	roadRepo  repositories.RoadRepository
	evaluator *RiskEvaluator
	opts      Options

	mu    sync.Mutex // guards snap and rebuilds
	snap  *snapshot
	dirty atomic.Bool
}

func NewRoutingService(roadRepo repositories.RoadRepository, opts Options) *RoutingService {
	s := &RoutingService{
		roadRepo:  roadRepo,
		evaluator: NewRiskEvaluator(),
		opts:      opts.withDefaults(),
	}
	s.dirty.Store(true)
	return s
}

// Invalidate marks the cached road network stale. Call it after anything that
// changes road conditions (flood zones, dam alerts, expiry).
func (s *RoutingService) Invalidate() {
	s.dirty.Store(true)
}

type RouteResult struct {
	Path        []string
	Coordinates [][]float64 // [lat, lng] polyline following the road geometry
	TotalCost   float64     // risk-weighted cost (km-equivalent), not a distance
	DistanceM   float64     // real length of the route
	EtaSeconds  float64     // estimate: DistanceM at the configured average speed
	StartNode   string
	GoalNode    string
	SnapStartM  float64 // distance from the requested start to its road node
	SnapGoalM   float64
	// CrossesBlocked is true when no fully open route exists and the route has
	// to use roads that are closed (e.g. the evacuee is inside a blocked zone).
	CrossesBlocked  bool
	BlockedSegments int
}

// GraphStats describes the cached road network (used by the health check).
type GraphStats struct {
	Segments      int
	Nodes         int
	MainlandNodes int
	BuiltAt       time.Time
}

func (s *RoutingService) Stats() (GraphStats, error) {
	sn, err := s.getSnapshot()
	if err != nil {
		return GraphStats{}, err
	}
	return GraphStats{
		Segments:      len(sn.segs),
		Nodes:         sn.totalNodes,
		MainlandNodes: len(sn.mainland),
		BuiltAt:       sn.builtAt,
	}, nil
}

func (s *RoutingService) getSnapshot() (*snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.snap != nil && !s.dirty.Load() && time.Since(s.snap.builtAt) < s.opts.SnapshotTTL {
		return s.snap, nil
	}
	// Clear the flag before building: an Invalidate() that lands mid-build
	// re-sets it, so the next request rebuilds again.
	s.dirty.Store(false)
	sn, err := s.buildSnapshot()
	if err != nil {
		s.dirty.Store(true)
		return nil, err
	}
	s.snap = sn
	return sn, nil
}

func (s *RoutingService) buildSnapshot() (*snapshot, error) {
	segs, err := s.roadRepo.GetAllSegments()
	if err != nil {
		return nil, fmt.Errorf("failed to load road segments: %w", err)
	}
	if len(segs) == 0 {
		return nil, ErrNoNetwork
	}

	sn := &snapshot{
		graph:   graph.NewGraph(),
		segs:    segs,
		grid:    make(map[cell][]int),
		builtAt: time.Now(),
	}
	uf := newUnionFind()
	passable := make(map[string]bool)

	for i, seg := range segs {
		startID, endID := seg.StartNodeID.String(), seg.EndNodeID.String()
		sn.graph.AddNode(graph.Node{ID: startID, Lat: seg.StartPoint.Lat, Lng: seg.StartPoint.Lng})
		sn.graph.AddNode(graph.Node{ID: endID, Lat: seg.EndPoint.Lat, Lng: seg.EndPoint.Lng})

		blocked := !seg.IsPassable()
		weight := s.evaluator.ComputeWeight(*seg, seg.FloodRisk, nil)
		length := segmentLengthKM(*seg)

		sn.graph.AddEdge(startID, graph.Edge{To: endID, Weight: weight, Dist: length, Ref: i * 2, Blocked: blocked})
		// Real OSM-imported segments are one row per direction; unless the road
		// is genuinely one-way the reverse edge is added here.
		if !seg.IsOneWay {
			sn.graph.AddEdge(endID, graph.Edge{To: startID, Weight: weight, Dist: length, Ref: i*2 + 1, Blocked: blocked})
		}

		sn.addToGrid(i, seg)
		uf.union(startID, endID)
		if !blocked {
			passable[startID] = true
			passable[endID] = true
		}
	}

	// Snapping is restricted to the largest connected component so a stray
	// disconnected fragment (import artefact, private road) is never chosen as
	// somebody's start or destination.
	size := make(map[string]int)
	for id := range sn.graph.Nodes {
		size[uf.find(id)]++
	}
	var mainRoot string
	for root, n := range size {
		if n > size[mainRoot] {
			mainRoot = root
		}
	}
	for id, n := range sn.graph.Nodes {
		if uf.find(id) == mainRoot {
			sn.mainland = append(sn.mainland, snapNode{id: id, lat: n.Lat, lng: n.Lng, hasPassable: passable[id]})
		}
	}
	sn.totalNodes = len(sn.graph.Nodes)

	if len(sn.mainland)*2 < sn.totalNodes {
		log.Printf("[routing] WARNING: the largest connected part of the road network holds only %d of %d nodes (%d components) - the import may be fragmented",
			len(sn.mainland), sn.totalNodes, len(size))
	}
	log.Printf("[routing] road network loaded: %d segments, %d nodes (%d in the main network)",
		len(segs), sn.totalNodes, len(sn.mainland))
	return sn, nil
}

// RouteBetweenPoints finds the route between two coordinates, snapping each to
// the nearest road node.
func (s *RoutingService) RouteBetweenPoints(reports []domain.HazardReport, startLat, startLng, goalLat, goalLng float64) (*RouteResult, error) {
	sn, err := s.getSnapshot()
	if err != nil {
		return nil, err
	}
	start, dStart, ok := sn.nearestNode(startLat, startLng)
	if !ok {
		return nil, ErrNoNetwork
	}
	if dStart > s.opts.MaxSnapKM {
		return nil, &OutOfCoverageError{Point: "start", DistanceKM: dStart, MaxKM: s.opts.MaxSnapKM}
	}
	goal, dGoal, ok := sn.nearestNode(goalLat, goalLng)
	if !ok {
		return nil, ErrNoNetwork
	}
	if dGoal > s.opts.MaxSnapKM {
		return nil, &OutOfCoverageError{Point: "destination", DistanceKM: dGoal, MaxKM: s.opts.MaxSnapKM}
	}

	res, err := s.findRoute(sn, reports, start.id, goal.id)
	if err != nil {
		return nil, err
	}
	res.SnapStartM = dStart * 1000
	res.SnapGoalM = dGoal * 1000
	return res, nil
}

// GetRoute finds the route between two road node ids.
func (s *RoutingService) GetRoute(reports []domain.HazardReport, startID, goalID string) (*RouteResult, error) {
	sn, err := s.getSnapshot()
	if err != nil {
		return nil, err
	}
	return s.findRoute(sn, reports, startID, goalID)
}

func (s *RoutingService) findRoute(sn *snapshot, reports []domain.HazardReport, startID, goalID string) (*RouteResult, error) {
	if _, ok := sn.graph.Nodes[startID]; !ok {
		return nil, fmt.Errorf("%w: %s", ErrUnknownNode, startID)
	}
	if _, ok := sn.graph.Nodes[goalID]; !ok {
		return nil, fmt.Errorf("%w: %s", ErrUnknownNode, goalID)
	}

	ov := sn.overlayFor(s.evaluator, reports)

	// First look for a route that uses only open roads.
	res := graph.Search(sn.graph, startID, goalID, ov.weightFunc(false), true)
	if res == nil {
		// Nothing fully open: the evacuee may be inside a closed area. Allow
		// closed roads at a heavy penalty and flag it so clients can warn.
		res = graph.Search(sn.graph, startID, goalID, ov.weightFunc(true), true)
		if res == nil {
			return nil, ErrNoPath
		}
	}

	out := &RouteResult{
		Path:      res.Path,
		TotalCost: res.Cost,
		StartNode: startID,
		GoalNode:  goalID,
	}
	var distKM float64
	for _, e := range res.Edges {
		distKM += e.Dist
		if ov.isBlocked(e) {
			out.BlockedSegments++
		}
	}
	out.CrossesBlocked = out.BlockedSegments > 0
	out.DistanceM = distKM * 1000
	out.EtaSeconds = distKM / s.opts.SpeedKMH * 3600
	out.Coordinates = buildPolyline(sn, res)
	return out, nil
}

// buildPolyline walks the chosen edges and joins each road's geometry (reversed
// when the road is travelled against its stored direction) into one [lat, lng]
// line. Roads without stored geometry fall back to a straight line.
func buildPolyline(sn *snapshot, res *graph.Result) [][]float64 {
	coords := make([][]float64, 0, len(res.Path)*2)
	add := func(p domain.GeoPoint) {
		if n := len(coords); n > 0 && coords[n-1][0] == p.Lat && coords[n-1][1] == p.Lng {
			return
		}
		coords = append(coords, []float64{p.Lat, p.Lng})
	}

	if len(res.Edges) == 0 {
		if n, ok := sn.graph.Nodes[res.Path[0]]; ok {
			add(domain.GeoPoint{Lat: n.Lat, Lng: n.Lng})
		}
		return coords
	}
	for _, e := range res.Edges {
		seg := sn.segs[e.Ref>>1]
		pts := seg.Geometry
		if len(pts) < 2 {
			pts = []domain.GeoPoint{seg.StartPoint, seg.EndPoint}
		}
		if e.Ref&1 == 1 { // travelled end -> start
			for i := len(pts) - 1; i >= 0; i-- {
				add(pts[i])
			}
		} else {
			for _, p := range pts {
				add(p)
			}
		}
	}
	return coords
}

// filterReportsForSegment returns the reports close enough to affect a segment.
func filterReportsForSegment(reports []domain.HazardReport, seg domain.RoadSegment) []domain.HazardReport {
	var filtered []domain.HazardReport
	for _, r := range reports {
		if distanceToSegmentKM(seg, r.Location) <= hazardInfluenceKM {
			filtered = append(filtered, r)
		}
	}
	return filtered
}
