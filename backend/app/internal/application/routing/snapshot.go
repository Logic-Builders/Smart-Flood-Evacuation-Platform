package routing

import (
	"math"
	"time"

	"github.com/logicbuilders/flood-evacuation-backend/internal/domain"
	"github.com/logicbuilders/flood-evacuation-backend/pkg/geo"
	"github.com/logicbuilders/flood-evacuation-backend/pkg/graph"
)

// gridCellDeg is the spatial-index cell size. It must be larger than the hazard
// influence radius expressed in degrees (1.5 km ~= 0.0135 deg at the equator,
// ~0.04 deg at 70N) so a report only needs to look at its own and neighbouring
// cells.
const gridCellDeg = 0.05

type cell struct{ r, c int32 }

func cellOf(lat, lng float64) cell {
	return cell{r: int32(math.Floor(lat / gridCellDeg)), c: int32(math.Floor(lng / gridCellDeg))}
}

type snapNode struct {
	id          string
	lat, lng    float64
	hasPassable bool // at least one incident road is not blocked
}

// snapshot is an immutable, ready-to-search copy of the road network. It is
// built once and shared by every request until the road network changes (see
// RoutingService.Invalidate) or it ages out.
type snapshot struct {
	graph    *graph.Graph
	segs     []*domain.RoadSegment
	grid     map[cell][]int // cell -> indexes into segs
	mainland []snapNode     // nodes of the largest connected component
	builtAt  time.Time

	totalNodes int
}

func (sn *snapshot) addToGrid(i int, seg *domain.RoadSegment) {
	minLat, maxLat := seg.StartPoint.Lat, seg.StartPoint.Lat
	minLng, maxLng := seg.StartPoint.Lng, seg.StartPoint.Lng
	grow := func(p domain.GeoPoint) {
		minLat, maxLat = math.Min(minLat, p.Lat), math.Max(maxLat, p.Lat)
		minLng, maxLng = math.Min(minLng, p.Lng), math.Max(maxLng, p.Lng)
	}
	grow(seg.EndPoint)
	for _, p := range seg.Geometry {
		grow(p)
	}
	lo, hi := cellOf(minLat, minLng), cellOf(maxLat, maxLng)
	for r := lo.r; r <= hi.r; r++ {
		for c := lo.c; c <= hi.c; c++ {
			k := cell{r, c}
			sn.grid[k] = append(sn.grid[k], i)
		}
	}
}

// nearestNode finds the closest mainland node to (lat, lng). Among nodes whose
// roads are not all blocked it prefers one that is at most 500 m farther than
// the absolute nearest, so a click beside a closed dead-end snaps to the open
// road next to it. It returns the chosen node and its distance in km.
func (sn *snapshot) nearestNode(lat, lng float64) (snapNode, float64, bool) {
	var any, open snapNode
	dAny, dOpen := math.MaxFloat64, math.MaxFloat64
	for _, n := range sn.mainland {
		d := geo.Haversine(lat, lng, n.lat, n.lng)
		if d < dAny {
			any, dAny = n, d
		}
		if n.hasPassable && d < dOpen {
			open, dOpen = n, d
		}
	}
	if dAny == math.MaxFloat64 {
		return snapNode{}, 0, false
	}
	if dOpen != math.MaxFloat64 && dOpen <= dAny+0.5 {
		return open, dOpen, true
	}
	return any, dAny, true
}

// overlay holds the per-request effect of active hazard reports on top of the
// snapshot's base weights.
type overlay struct {
	weight  map[int]float64 // segment index -> cost including report hazard
	blocked map[int]bool    // segment index -> closed by a report
}

func (sn *snapshot) overlayFor(ev *RiskEvaluator, reports []domain.HazardReport) overlay {
	ov := overlay{weight: map[int]float64{}, blocked: map[int]bool{}}
	near := map[int][]domain.HazardReport{}

	for _, rep := range reports {
		if !rep.IsActive() {
			continue
		}
		cc := cellOf(rep.Location.Lat, rep.Location.Lng)
		seen := map[int]bool{}
		for dr := int32(-1); dr <= 1; dr++ {
			for dc := int32(-1); dc <= 1; dc++ {
				for _, i := range sn.grid[cell{cc.r + dr, cc.c + dc}] {
					if seen[i] {
						continue
					}
					seen[i] = true
					if distanceToSegmentKM(*sn.segs[i], rep.Location) <= hazardInfluenceKM {
						near[i] = append(near[i], rep)
					}
				}
			}
		}
	}

	for i, reps := range near {
		seg := sn.segs[i]
		ov.weight[i] = ev.ComputeWeight(*seg, seg.FloodRisk, reps)
		for _, rep := range reps {
			if reportBlocksSegment(rep, *seg) {
				ov.blocked[i] = true
				break
			}
		}
	}
	return ov
}

// blockedPenaltyMultiplier is applied to closed roads in the fallback search
// that is used only when no fully open route exists.
const blockedPenaltyMultiplier = 100.0

func (ov overlay) weightFunc(allowBlocked bool) graph.WeightFunc {
	return func(_ string, e graph.Edge) (float64, bool) {
		seg := e.Ref >> 1
		w := e.Weight
		if ow, ok := ov.weight[seg]; ok {
			w = ow
		}
		if e.Blocked || ov.blocked[seg] {
			if !allowBlocked {
				return 0, false
			}
			return w * blockedPenaltyMultiplier, true
		}
		return w, true
	}
}

func (ov overlay) isBlocked(e graph.Edge) bool {
	return e.Blocked || ov.blocked[e.Ref>>1]
}

// unionFind is a small disjoint-set over string ids.
type unionFind struct{ parent map[string]string }

func newUnionFind() *unionFind { return &unionFind{parent: map[string]string{}} }

func (u *unionFind) find(x string) string {
	p, ok := u.parent[x]
	if !ok {
		u.parent[x] = x
		return x
	}
	if p == x {
		return x
	}
	root := u.find(p)
	u.parent[x] = root
	return root
}

func (u *unionFind) union(a, b string) {
	ra, rb := u.find(a), u.find(b)
	if ra != rb {
		u.parent[ra] = rb
	}
}
