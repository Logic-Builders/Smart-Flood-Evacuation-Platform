package floodzones

import (
	"errors"
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/logicbuilders/flood-evacuation-backend/internal/domain"
	"github.com/logicbuilders/flood-evacuation-backend/internal/infrastructure/repositories"
)

// fakeZones is an in-memory FloodDataSource.
type fakeZones struct {
	zones     map[uuid.UUID]*domain.FloodZone
	findErr   error
	createErr error
}

func newFakeZones() *fakeZones { return &fakeZones{zones: map[uuid.UUID]*domain.FloodZone{}} }

func (f *fakeZones) GetFloodZones(domain.GeoPolygon) ([]*domain.FloodZone, error) {
	var out []*domain.FloodZone
	for _, z := range f.zones {
		out = append(out, z)
	}
	return out, nil
}
func (f *fakeZones) GetFloodStatus(string) (*domain.FloodStatus, error) { return nil, nil }
func (f *fakeZones) DeactivateZone(id uuid.UUID) error {
	if _, ok := f.zones[id]; !ok {
		return fmt.Errorf("zone: %w", repositories.ErrNotFound)
	}
	delete(f.zones, id)
	return nil
}
func (f *fakeZones) CreateZone(name string, sev domain.FloodSeverity, c domain.GeoPoint, r float64, gauge, src string) (*domain.FloodZone, error) {
	if f.createErr != nil {
		return nil, f.createErr
	}
	z := &domain.FloodZone{ID: uuid.New(), GaugeID: gauge, Severity: sev}
	f.zones[z.ID] = z
	return z, nil
}
func (f *fakeZones) FindActiveZoneByGauge(gauge string) (uuid.UUID, error) {
	if f.findErr != nil {
		return uuid.Nil, f.findErr
	}
	for id, z := range f.zones {
		if z.GaugeID == gauge {
			return id, nil
		}
	}
	return uuid.Nil, fmt.Errorf("none: %w", repositories.ErrNotFound)
}
func (f *fakeZones) UpdateZoneSeverity(id uuid.UUID, sev domain.FloodSeverity) (bool, error) {
	z, ok := f.zones[id]
	if !ok || z.Severity == sev {
		return false, nil
	}
	z.Severity = sev
	return true, nil
}

// fakeRoads counts recomputes; it satisfies repositories.RoadRepository.
type fakeRoads struct {
	recomputes int
	err        error
}

func (f *fakeRoads) GetAllSegments() ([]*domain.RoadSegment, error)                  { return nil, nil }
func (f *fakeRoads) GetRoadsByArea(domain.GeoPolygon) ([]*domain.RoadSegment, error) { return nil, nil }
func (f *fakeRoads) GetRoadByID(uuid.UUID) (*domain.RoadSegment, error)              { return nil, nil }
func (f *fakeRoads) UpdateRoadWeight(uuid.UUID, float64, float64) error              { return nil }
func (f *fakeRoads) NearestNodeID(float64, float64) (uuid.UUID, error)               { return uuid.Nil, nil }
func (f *fakeRoads) NodeCoords(uuid.UUID) (float64, float64, error)                  { return 0, 0, nil }
func (f *fakeRoads) GetNetworkForMap() ([]map[string]interface{}, []map[string]interface{}, error) {
	return nil, nil, nil
}
func (f *fakeRoads) RecomputeConditions() (int, error) {
	f.recomputes++
	return 7, f.err
}
func (f *fakeRoads) ArchiveExpired() error { return nil }

func newService() (*FloodZoneService, *fakeZones, *fakeRoads, *int) {
	zones, roads := newFakeZones(), &fakeRoads{}
	svc := NewFloodZoneService(zones, roads)
	hooks := 0
	svc.SetChangeHook(func() { hooks++ })
	return svc, zones, roads, &hooks
}

func TestCreateZoneRecomputesRoadsAndNotifies(t *testing.T) {
	svc, zones, roads, hooks := newService()
	zone, changed, err := svc.CreateZone("Kelani", domain.SeverityWarning, 7.3, 81.67, 5)
	if err != nil {
		t.Fatal(err)
	}
	if changed != 7 || roads.recomputes != 1 || *hooks != 1 || len(zones.zones) != 1 || zone == nil {
		t.Fatalf("changed=%d recomputes=%d hooks=%d zones=%d", changed, roads.recomputes, *hooks, len(zones.zones))
	}
}

func TestCreateZoneValidatesInput(t *testing.T) {
	svc, zones, roads, _ := newService()
	bad := []struct {
		sev     domain.FloodSeverity
		lat     float64
		lng, km float64
	}{
		{"BOGUS", 7, 81, 5}, {domain.SeverityWarning, 91, 81, 5}, {domain.SeverityWarning, 7, 181, 5},
		{domain.SeverityWarning, 7, 81, 0}, {domain.SeverityWarning, 7, 81, 101},
	}
	for _, b := range bad {
		_, _, err := svc.CreateZone("x", b.sev, b.lat, b.lng, b.km)
		var ve *ValidationError
		if !errors.As(err, &ve) {
			t.Errorf("%+v: expected ValidationError, got %v", b, err)
		}
	}
	if len(zones.zones) != 0 || roads.recomputes != 0 {
		t.Fatal("invalid input must not touch the database")
	}
}

func TestRoadUpdateFailureIsReportedAsPendingNotLost(t *testing.T) {
	svc, zones, roads, hooks := newService()
	roads.err = errors.New("db blip")
	zone, _, err := svc.CreateZone("Z", domain.SeverityExtreme, 7, 81, 3)
	if !errors.Is(err, ErrRoadsPending) || zone == nil {
		t.Fatalf("expected the zone plus ErrRoadsPending, got zone=%v err=%v", zone, err)
	}
	if len(zones.zones) != 1 {
		t.Fatal("the zone must stay saved; maintenance reconciles the roads")
	}
	if *hooks != 1 {
		t.Fatal("cached routing data must still be invalidated")
	}
}

func TestDeactivateUnknownZoneIsNotFound(t *testing.T) {
	svc, _, roads, _ := newService()
	if _, err := svc.DeactivateZone(uuid.New()); !errors.Is(err, repositories.ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
	if roads.recomputes != 0 {
		t.Fatal("nothing should be recomputed for a zone that does not exist")
	}
}

func TestSyncGaugeCreatesUpdatesAndClears(t *testing.T) {
	svc, zones, _, _ := newService()

	// WARNING with no zone creates one
	if _, _, err := svc.SyncGauge("G1", "Gauge", domain.SeverityWarning, 7, 81, 5); err != nil {
		t.Fatal(err)
	}
	if len(zones.zones) != 1 {
		t.Fatalf("expected one zone, got %d", len(zones.zones))
	}

	// WARNING again: no duplicate, no change
	if action, _, _ := svc.SyncGauge("G1", "Gauge", domain.SeverityWarning, 7, 81, 5); action != "unchanged" || len(zones.zones) != 1 {
		t.Fatalf("expected unchanged, got %q with %d zones", action, len(zones.zones))
	}

	// EXTREME: severity upgraded in place
	if _, _, err := svc.SyncGauge("G1", "Gauge", domain.SeverityExtreme, 7, 81, 5); err != nil {
		t.Fatal(err)
	}
	for _, z := range zones.zones {
		if z.Severity != domain.SeverityExtreme || len(zones.zones) != 1 {
			t.Fatalf("expected the single zone to be upgraded, got %v", z.Severity)
		}
	}

	// back to NORMAL clears it
	if _, _, err := svc.SyncGauge("G1", "Gauge", domain.SeverityNormal, 7, 81, 5); err != nil {
		t.Fatal(err)
	}
	if len(zones.zones) != 0 {
		t.Fatal("zone should be cleared")
	}
}

func TestSyncGaugeDoesNothingWhenTheDatabaseIsDown(t *testing.T) {
	svc, zones, roads, _ := newService()
	zones.findErr = errors.New("connection refused")
	if _, _, err := svc.SyncGauge("G1", "Gauge", domain.SeverityWarning, 7, 81, 5); err == nil {
		t.Fatal("expected the lookup failure to surface")
	}
	if len(zones.zones) != 0 || roads.recomputes != 0 {
		t.Fatal("a database error must not create a duplicate zone or touch roads")
	}
}
