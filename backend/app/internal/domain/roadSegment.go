package domain

import "github.com/google/uuid"

type RoadCondition string

const (
	ConditionSafe     RoadCondition = "PASSABLE"
	ConditionHighRisk RoadCondition = "HIGH_RISK"
	ConditionBlocked  RoadCondition = "BLOCKED"
)

type RoadSegment struct {
	ID          uuid.UUID
	StartNodeID uuid.UUID
	EndNodeID   uuid.UUID
	// Distance is the real road length in km.
	Distance    float64
	Condition   RoadCondition
	FloodRisk   float64
	HazardScore float64
	IsOneWay    bool
	StartPoint  GeoPoint
	EndPoint    GeoPoint
	// Geometry is the road's polyline from start to end (may be empty, in which
	// case callers fall back to the straight line StartPoint -> EndPoint).
	Geometry []GeoPoint
}

func (r *RoadSegment) IsPassable() bool {
	return r.Condition != ConditionBlocked
}
