package routing

import (
	"math"

	"github.com/logicbuilders/flood-evacuation-backend/internal/domain"
	"github.com/logicbuilders/flood-evacuation-backend/pkg/geo"
)

// A road's cost is its real length in km, scaled UP by risk:
//
//	cost = length_km * (1 + betaFloodRisk*floodRisk + gammaHazard*hazard) [* highRiskPenalty]
//
// Every factor is >= 1, so cost >= length_km >= straight-line distance. That
// keeps the A* heuristic (straight-line km to the goal) admissible, so the
// route found is genuinely the cheapest one. floodRisk and hazard are in [0,1].
const (
	betaFloodRisk = 1.0 // a fully flood-prone road costs up to 2x its length
	gammaHazard   = 4.0 // a road next to a severe hazard costs up to 5x its length

	// HIGH_RISK roads (e.g. inside a WATCH-severity zone) stay routable but are
	// penalized so A* strongly prefers an alternative when one exists.
	highRiskPenaltyMultiplier = 5.0

	// A report only affects a road within hazardInfluenceKM of it. The same
	// threshold is used to pick candidate reports and to score proximity.
	hazardInfluenceKM = 1.5

	// Approved BLOCKED_ROAD / DAMAGED_BRIDGE reports of at least this severity,
	// within blockingReportRadiusKM of a road, close that road to routing.
	blockingReportMinSeverity = 3
	blockingReportRadiusKM    = 0.25
)

type RiskEvaluator struct{}

func NewRiskEvaluator() *RiskEvaluator {
	return &RiskEvaluator{}
}

// segmentLengthKM is the road length used for costing. It is never shorter than
// the straight line between the end points (guards against bad data, and is
// what keeps the A* heuristic admissible).
func segmentLengthKM(seg domain.RoadSegment) float64 {
	straight := geo.Haversine(seg.StartPoint.Lat, seg.StartPoint.Lng, seg.EndPoint.Lat, seg.EndPoint.Lng)
	if seg.Distance > straight {
		return seg.Distance
	}
	return straight
}

func clamp01(v float64) float64 {
	if math.IsNaN(v) || v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// ComputeWeight returns the routing cost of a segment given its flood risk and
// the hazard reports near it. Only active (approved, unexpired) reports count.
func (r *RiskEvaluator) ComputeWeight(segment domain.RoadSegment, floodRisk float64, reports []domain.HazardReport) float64 {
	length := segmentLengthKM(segment)

	hazard := r.computeHazardScore(segment, reports)
	if dbHazard := clamp01(segment.HazardScore); dbHazard > hazard {
		hazard = dbHazard
	}

	weight := length * (1 + betaFloodRisk*clamp01(floodRisk) + gammaHazard*hazard)
	if segment.Condition == domain.ConditionHighRisk {
		weight *= highRiskPenaltyMultiplier
	}
	return weight
}

// computeHazardScore combines the nearby active reports into a 0..1 score:
// the sum of severity (1-5 -> 0.2-1.0) times proximity, capped at 1, so several
// moderate reports can add up to a severe hazard and one severe report counts
// for more than one minor report.
func (r *RiskEvaluator) computeHazardScore(segment domain.RoadSegment, reports []domain.HazardReport) float64 {
	var total float64
	for _, report := range reports {
		if !report.IsActive() {
			continue
		}
		severity := float64(report.Severity) / 5.0
		if severity <= 0 {
			continue
		}
		total += severity * proximityScore(distanceToSegmentKM(segment, report.Location))
	}
	return clamp01(total)
}

// reportBlocksSegment reports whether an active report closes the road outright.
func reportBlocksSegment(report domain.HazardReport, segment domain.RoadSegment) bool {
	if !report.IsActive() || report.Severity < blockingReportMinSeverity {
		return false
	}
	if report.ReportType != domain.ReportTypeBlockedRoad && report.ReportType != domain.ReportTypeDamagedBridge {
		return false
	}
	return distanceToSegmentKM(segment, report.Location) <= blockingReportRadiusKM
}

// distanceToSegmentKM is the distance from p to the road, following its real
// geometry when known and the straight line between its end points otherwise.
func distanceToSegmentKM(segment domain.RoadSegment, p domain.GeoPoint) float64 {
	pts := segment.Geometry
	if len(pts) < 2 {
		return geo.PointToSegmentKM(p.Lat, p.Lng,
			segment.StartPoint.Lat, segment.StartPoint.Lng,
			segment.EndPoint.Lat, segment.EndPoint.Lng)
	}
	best := math.MaxFloat64
	for i := 0; i+1 < len(pts); i++ {
		d := geo.PointToSegmentKM(p.Lat, p.Lng, pts[i].Lat, pts[i].Lng, pts[i+1].Lat, pts[i+1].Lng)
		if d < best {
			best = d
		}
	}
	return best
}

func proximityScore(distKM float64) float64 {
	switch {
	case distKM <= 0.25:
		return 1.0
	case distKM <= 0.75:
		return 0.7
	case distKM <= hazardInfluenceKM:
		return 0.35
	default:
		return 0.0
	}
}
