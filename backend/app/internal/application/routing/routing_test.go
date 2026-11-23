package routing

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/logicbuilders/flood-evacuation-backend/internal/domain"
)

func TestFilterReportsForSegmentUsesSegmentProximity(t *testing.T) {
	seg := domain.RoadSegment{
		StartPoint: domain.GeoPoint{Lat: 7.3000, Lng: 81.6700},
		EndPoint:   domain.GeoPoint{Lat: 7.3010, Lng: 81.6710},
	}

	reports := []domain.HazardReport{
		{
			ID:               uuid.New(),
			Location:         domain.GeoPoint{Lat: 7.3005, Lng: 81.6705},
			ValidationStatus: domain.StatusApproved,
			CreatedAt:        time.Now(),
			ExpiresAt:        time.Now().Add(time.Hour),
			Severity:         5,
		},
		{
			ID:               uuid.New(),
			Location:         domain.GeoPoint{Lat: 7.3200, Lng: 81.6900},
			ValidationStatus: domain.StatusApproved,
			CreatedAt:        time.Now(),
			ExpiresAt:        time.Now().Add(time.Hour),
			Severity:         2,
		},
	}

	filtered := filterReportsForSegment(reports, seg)
	if len(filtered) != 1 {
		t.Fatalf("expected 1 nearby report, got %d", len(filtered))
	}
	if filtered[0].Location.Lat != reports[0].Location.Lat || filtered[0].Location.Lng != reports[0].Location.Lng {
		t.Fatalf("expected nearby report to be retained; got %+v", filtered[0].Location)
	}
}

func TestComputeHazardScorePrioritizesSevereNearbyReports(t *testing.T) {
	seg := domain.RoadSegment{
		StartPoint: domain.GeoPoint{Lat: 7.3000, Lng: 81.6700},
		EndPoint:   domain.GeoPoint{Lat: 7.3010, Lng: 81.6710},
	}

	nearSevere := domain.HazardReport{
		Severity:         5,
		Location:         domain.GeoPoint{Lat: 7.3005, Lng: 81.6705},
		ValidationStatus: domain.StatusApproved,
		CreatedAt:        time.Now(),
		ExpiresAt:        time.Now().Add(time.Hour),
	}
	farMinor := domain.HazardReport{
		Severity:         1,
		Location:         domain.GeoPoint{Lat: 7.3200, Lng: 81.6900},
		ValidationStatus: domain.StatusApproved,
		CreatedAt:        time.Now(),
		ExpiresAt:        time.Now().Add(time.Hour),
	}

	evaluator := NewRiskEvaluator()
	nearScore := evaluator.ComputeWeight(seg, 0.2, []domain.HazardReport{nearSevere})
	farScore := evaluator.ComputeWeight(seg, 0.2, []domain.HazardReport{farMinor})

	if nearScore <= farScore {
		t.Fatalf("expected severe nearby report to increase route weight, got near=%v far=%v", nearScore, farScore)
	}
}
