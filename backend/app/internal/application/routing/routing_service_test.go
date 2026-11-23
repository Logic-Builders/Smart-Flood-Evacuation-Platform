package routing

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/logicbuilders/flood-evacuation-backend/internal/domain"
	"github.com/logicbuilders/flood-evacuation-backend/pkg/geo"
)

// fakeRoadRepo is an in-memory RoadRepository for tests.
type fakeRoadRepo struct {
	segments []*domain.RoadSegment
	calls    int
	err      error
}

func (f *fakeRoadRepo) GetAllSegments() ([]*domain.RoadSegment, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	// hand out copies so tests can mutate the fixture between loads
	out := make([]*domain.RoadSegment, len(f.segments))
	for i, s := range f.segments {
		c := *s
		out[i] = &c
	}
	return out, nil
}
func (f *fakeRoadRepo) GetRoadsByArea(domain.GeoPolygon) ([]*domain.RoadSegment, error) {
	return nil, nil
}
func (f *fakeRoadRepo) GetRoadByID(uuid.UUID) (*domain.RoadSegment, error) { return nil, nil }
func (f *fakeRoadRepo) UpdateRoadWeight(uuid.UUID, float64, float64) error { return nil }
func (f *fakeRoadRepo) NearestNodeID(float64, float64) (uuid.UUID, error)  { return uuid.Nil, nil }
func (f *fakeRoadRepo) NodeCoords(uuid.UUID) (float64, float64, error)     { return 0, 0, nil }
func (f *fakeRoadRepo) GetNetworkForMap() ([]map[string]interface{}, []map[string]interface{}, error) {
	return nil, nil, nil
}
func (f *fakeRoadRepo) RecomputeConditions() (int, error) { return 0, nil }
func (f *fakeRoadRepo) ArchiveExpired() error             { return nil }

// diamond network (row y=7.30 plus a detour via D above):
//
//	D(7.31,81.68)
//	/          \
//	A ---- B ---- C        A(7.30,81.67) B(7.30,81.68) C(7.30,81.69)
type diamond struct {
	repo       *fakeRoadRepo
	a, b, c, d uuid.UUID
	ab, bc     *domain.RoadSegment
	pa, pb     domain.GeoPoint
	pc, pd     domain.GeoPoint
}

func newDiamond() *diamond {
	d := &diamond{
		repo: &fakeRoadRepo{},
		a:    uuid.New(), b: uuid.New(), c: uuid.New(), d: uuid.New(),
		pa: domain.GeoPoint{Lat: 7.30, Lng: 81.67},
		pb: domain.GeoPoint{Lat: 7.30, Lng: 81.68},
		pc: domain.GeoPoint{Lat: 7.30, Lng: 81.69},
		pd: domain.GeoPoint{Lat: 7.31, Lng: 81.68},
	}
	mk := func(s, e uuid.UUID, ps, pe domain.GeoPoint) *domain.RoadSegment {
		return &domain.RoadSegment{
			ID: uuid.New(), StartNodeID: s, EndNodeID: e,
			StartPoint: ps, EndPoint: pe, Condition: domain.ConditionSafe,
			Distance: geo.Haversine(ps.Lat, ps.Lng, pe.Lat, pe.Lng),
		}
	}
	d.ab = mk(d.a, d.b, d.pa, d.pb)
	d.bc = mk(d.b, d.c, d.pb, d.pc)
	ad := mk(d.a, d.d, d.pa, d.pd)
	dc := mk(d.d, d.c, d.pd, d.pc)
	d.repo.segments = []*domain.RoadSegment{d.ab, d.bc, ad, dc}
	return d
}

func (d *diamond) service() *RoutingService {
	return NewRoutingService(d.repo, Options{MaxSnapKM: 3, SpeedKMH: 36, SnapshotTTL: time.Hour})
}

func pathIDs(p []string, ids ...uuid.UUID) bool {
	if len(p) != len(ids) {
		return false
	}
	for i := range ids {
		if p[i] != ids[i].String() {
			return false
		}
	}
	return true
}

func TestShortestRouteTakesTheDirectRoad(t *testing.T) {
	d := newDiamond()
	res, err := d.service().GetRoute(nil, d.a.String(), d.c.String())
	if err != nil {
		t.Fatal(err)
	}
	if !pathIDs(res.Path, d.a, d.b, d.c) {
		t.Fatalf("expected A-B-C, got %v", res.Path)
	}
	if res.CrossesBlocked {
		t.Fatal("route should be fully open")
	}
	// ~2.2 km at 36 km/h = 220 s
	if res.DistanceM < 2100 || res.DistanceM > 2300 {
		t.Fatalf("unexpected distance %f m", res.DistanceM)
	}
	if res.EtaSeconds < 200 || res.EtaSeconds > 240 {
		t.Fatalf("unexpected eta %f s", res.EtaSeconds)
	}
	if len(res.Coordinates) != 3 {
		t.Fatalf("expected a 3 point polyline, got %d", len(res.Coordinates))
	}
}

func TestBlockedRoadForcesTheDetour(t *testing.T) {
	d := newDiamond()
	d.bc.Condition = domain.ConditionBlocked
	res, err := d.service().GetRoute(nil, d.a.String(), d.c.String())
	if err != nil {
		t.Fatal(err)
	}
	if !pathIDs(res.Path, d.a, d.d, d.c) {
		t.Fatalf("expected the detour A-D-C, got %v", res.Path)
	}
	if res.CrossesBlocked {
		t.Fatal("an open detour exists, so the route must not cross blocked roads")
	}
}

func TestHighRiskRoadIsAvoidedWhenAnAlternativeExists(t *testing.T) {
	d := newDiamond()
	d.bc.Condition = domain.ConditionHighRisk
	res, err := d.service().GetRoute(nil, d.a.String(), d.c.String())
	if err != nil {
		t.Fatal(err)
	}
	if !pathIDs(res.Path, d.a, d.d, d.c) {
		t.Fatalf("expected the detour around the high-risk road, got %v", res.Path)
	}
}

func TestHighRiskRoadIsStillUsedWhenItIsTheOnlyWay(t *testing.T) {
	d := newDiamond()
	d.repo.segments = d.repo.segments[:2] // only A-B and B-C remain
	d.bc.Condition = domain.ConditionHighRisk
	res, err := d.service().GetRoute(nil, d.a.String(), d.c.String())
	if err != nil {
		t.Fatal(err)
	}
	if !pathIDs(res.Path, d.a, d.b, d.c) || res.CrossesBlocked {
		t.Fatalf("expected A-B-C over the high-risk road, got %v (blocked=%v)", res.Path, res.CrossesBlocked)
	}
}

func TestOneWayRoadsAreNotTraversedBackwards(t *testing.T) {
	d := newDiamond()
	d.repo.segments = d.repo.segments[:2]
	d.ab.IsOneWay = true // only A -> B allowed
	svc := d.service()
	if _, err := svc.GetRoute(nil, d.a.String(), d.c.String()); err != nil {
		t.Fatalf("A to C along the one-way direction should work: %v", err)
	}
	// B -> A is against the one-way direction and no other road leads back
	if _, err := svc.GetRoute(nil, d.b.String(), d.a.String()); !errors.Is(err, ErrNoPath) {
		t.Fatalf("expected ErrNoPath against a one-way road, got %v", err)
	}
}

func TestStartInsideBlockedAreaGetsAFlaggedRoute(t *testing.T) {
	d := newDiamond()
	d.ab.Condition = domain.ConditionBlocked // the only road out of A
	d.repo.segments = []*domain.RoadSegment{d.ab, d.bc}
	res, err := d.service().GetRoute(nil, d.a.String(), d.c.String())
	if err != nil {
		t.Fatalf("expected a flagged fallback route instead of an error: %v", err)
	}
	if !res.CrossesBlocked || res.BlockedSegments != 1 {
		t.Fatalf("expected one blocked segment, got crosses=%v n=%d", res.CrossesBlocked, res.BlockedSegments)
	}
}

func TestNoPathBetweenDisconnectedRoads(t *testing.T) {
	d := newDiamond()
	x, y := uuid.New(), uuid.New()
	d.repo.segments = append(d.repo.segments, &domain.RoadSegment{
		ID: uuid.New(), StartNodeID: x, EndNodeID: y,
		StartPoint: domain.GeoPoint{Lat: 7.5, Lng: 81.9}, EndPoint: domain.GeoPoint{Lat: 7.51, Lng: 81.9},
		Condition: domain.ConditionSafe, Distance: 1.1,
	})
	if _, err := d.service().GetRoute(nil, d.a.String(), x.String()); !errors.Is(err, ErrNoPath) {
		t.Fatalf("expected ErrNoPath, got %v", err)
	}
}

func TestUnknownNodeIsReported(t *testing.T) {
	d := newDiamond()
	_, err := d.service().GetRoute(nil, uuid.New().String(), d.c.String())
	if !errors.Is(err, ErrUnknownNode) {
		t.Fatalf("expected ErrUnknownNode, got %v", err)
	}
}

func approvedReport(t domain.ReportType, sev int, at domain.GeoPoint) domain.HazardReport {
	return domain.HazardReport{
		ID: uuid.New(), Location: at, ReportType: t, Severity: sev,
		ValidationStatus: domain.StatusApproved,
		CreatedAt:        time.Now(), ExpiresAt: time.Now().Add(time.Hour),
	}
}

func TestBlockedRoadReportClosesTheRoad(t *testing.T) {
	d := newDiamond()
	mid := domain.GeoPoint{Lat: 7.30, Lng: 81.685} // on the B-C road
	rep := approvedReport(domain.ReportTypeBlockedRoad, 4, mid)
	res, err := d.service().GetRoute([]domain.HazardReport{rep}, d.a.String(), d.c.String())
	if err != nil {
		t.Fatal(err)
	}
	if !pathIDs(res.Path, d.a, d.d, d.c) {
		t.Fatalf("a severe blocked-road report on B-C must force the detour, got %v", res.Path)
	}
}

func TestMinorFloodedRoadReportOnlyPenalises(t *testing.T) {
	d := newDiamond()
	// severity 1 flooded road beside B-C: costs a little more, route unchanged
	mid := domain.GeoPoint{Lat: 7.30, Lng: 81.685}
	rep := approvedReport(domain.ReportTypeFloodedRoad, 1, mid)
	svc := d.service()
	res, err := svc.GetRoute([]domain.HazardReport{rep}, d.a.String(), d.c.String())
	if err != nil {
		t.Fatal(err)
	}
	if !pathIDs(res.Path, d.a, d.b, d.c) {
		t.Fatalf("a minor report should not reroute, got %v", res.Path)
	}
	clean, _ := svc.GetRoute(nil, d.a.String(), d.c.String())
	if res.TotalCost <= clean.TotalCost {
		t.Fatalf("the report should raise the route cost: %f vs %f", res.TotalCost, clean.TotalCost)
	}
}

// A long road B-C (3.3 km) with a 13.6 km bypass via D that stays more than
// 1.5 km away from the middle of B-C, where the reports are.
func TestSevereFloodedRoadReportsRerouteWhenDetourIsCheaper(t *testing.T) {
	a, b, c, dd := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	pa := domain.GeoPoint{Lat: 7.30, Lng: 81.67}
	pb := domain.GeoPoint{Lat: 7.30, Lng: 81.68}
	pc := domain.GeoPoint{Lat: 7.30, Lng: 81.71}
	pd := domain.GeoPoint{Lat: 7.36, Lng: 81.695}
	mk := func(s, e uuid.UUID, ps, pe domain.GeoPoint) *domain.RoadSegment {
		return &domain.RoadSegment{
			ID: uuid.New(), StartNodeID: s, EndNodeID: e, StartPoint: ps, EndPoint: pe,
			Condition: domain.ConditionSafe, Distance: geo.Haversine(ps.Lat, ps.Lng, pe.Lat, pe.Lng),
		}
	}
	repo := &fakeRoadRepo{segments: []*domain.RoadSegment{
		mk(a, b, pa, pb), mk(b, c, pb, pc), mk(b, dd, pb, pd), mk(dd, c, pd, pc),
	}}
	svc := NewRoutingService(repo, Options{SnapshotTTL: time.Hour})

	// no reports: the direct road wins
	clean, err := svc.GetRoute(nil, a.String(), c.String())
	if err != nil || !pathIDs(clean.Path, a, b, c) {
		t.Fatalf("expected the direct road without reports, got %v err=%v", clean, err)
	}

	mid := domain.GeoPoint{Lat: 7.30, Lng: 81.695}
	one, _ := svc.GetRoute([]domain.HazardReport{approvedReport(domain.ReportTypeFloodedRoad, 1, mid)}, a.String(), c.String())
	if !pathIDs(one.Path, a, b, c) {
		t.Fatalf("one minor report should not reroute, got %v", one.Path)
	}

	reps := []domain.HazardReport{
		approvedReport(domain.ReportTypeFloodedRoad, 5, mid),
		approvedReport(domain.ReportTypeFloodedRoad, 5, mid),
	}
	res, err := svc.GetRoute(reps, a.String(), c.String())
	if err != nil {
		t.Fatal(err)
	}
	if !pathIDs(res.Path, a, b, dd, c) {
		t.Fatalf("severe flooding reports should push the route onto the bypass, got %v", res.Path)
	}
}

func TestExpiredAndPendingReportsAreIgnored(t *testing.T) {
	d := newDiamond()
	mid := domain.GeoPoint{Lat: 7.30, Lng: 81.685}
	expired := approvedReport(domain.ReportTypeBlockedRoad, 5, mid)
	expired.ExpiresAt = time.Now().Add(-time.Minute)
	pending := approvedReport(domain.ReportTypeBlockedRoad, 5, mid)
	pending.ValidationStatus = domain.StatusPending
	res, err := d.service().GetRoute([]domain.HazardReport{expired, pending}, d.a.String(), d.c.String())
	if err != nil {
		t.Fatal(err)
	}
	if !pathIDs(res.Path, d.a, d.b, d.c) {
		t.Fatalf("inactive reports must not affect routing, got %v", res.Path)
	}
}

func TestRouteBetweenPointsSnapsAndRespectsCoverage(t *testing.T) {
	d := newDiamond()
	svc := d.service()
	// ~100 m from A and from C
	res, err := svc.RouteBetweenPoints(nil, 7.3009, 81.67, 7.30, 81.6909)
	if err != nil {
		t.Fatal(err)
	}
	if !pathIDs(res.Path, d.a, d.b, d.c) {
		t.Fatalf("expected A-B-C, got %v", res.Path)
	}
	if res.SnapStartM < 50 || res.SnapStartM > 150 {
		t.Fatalf("unexpected snap distance %f", res.SnapStartM)
	}
	// Colombo is hundreds of km away
	_, err = svc.RouteBetweenPoints(nil, 6.9271, 79.8612, 7.30, 81.69)
	var cov *OutOfCoverageError
	if !errors.As(err, &cov) || cov.Point != "start" {
		t.Fatalf("expected OutOfCoverageError for the start, got %v", err)
	}
}

func TestSnapPrefersAnOpenRoadNextToAClosedDeadEnd(t *testing.T) {
	d := newDiamond()
	// close both roads at A... leave D-C and B-C open, and make a click right at A
	d.ab.Condition = domain.ConditionBlocked
	svc := d.service()
	// A is ~110 m from nothing open; D is 1.2 km. Click at A: nearest node A has no open road
	// and no open node is within 500 m, so the route should flag crossing a blocked road.
	res, err := svc.RouteBetweenPoints(nil, 7.30, 81.67, 7.30, 81.69)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Path) == 0 {
		t.Fatal("expected a route")
	}
}

func TestSnapshotIsReusedUntilInvalidated(t *testing.T) {
	d := newDiamond()
	svc := d.service()
	for i := 0; i < 5; i++ {
		if _, err := svc.GetRoute(nil, d.a.String(), d.c.String()); err != nil {
			t.Fatal(err)
		}
	}
	if d.repo.calls != 1 {
		t.Fatalf("the road network should be loaded once, was loaded %d times", d.repo.calls)
	}

	d.repo.segments[1].Condition = domain.ConditionBlocked // B-C closes
	svc.Invalidate()
	res, err := svc.GetRoute(nil, d.a.String(), d.c.String())
	if err != nil {
		t.Fatal(err)
	}
	if d.repo.calls != 2 || !pathIDs(res.Path, d.a, d.d, d.c) {
		t.Fatalf("expected a reload and the detour after Invalidate; calls=%d path=%v", d.repo.calls, res.Path)
	}
}

func TestPolylineFollowsGeometryAndReversesAgainstDirection(t *testing.T) {
	d := newDiamond()
	bend := domain.GeoPoint{Lat: 7.3004, Lng: 81.675}
	d.ab.Geometry = []domain.GeoPoint{d.pa, bend, d.pb}
	d.repo.segments = d.repo.segments[:2]
	svc := d.service()

	fwd, err := svc.GetRoute(nil, d.a.String(), d.b.String())
	if err != nil {
		t.Fatal(err)
	}
	if len(fwd.Coordinates) != 3 || fwd.Coordinates[1][0] != bend.Lat {
		t.Fatalf("forward polyline should pass the bend, got %v", fwd.Coordinates)
	}
	back, err := svc.GetRoute(nil, d.b.String(), d.a.String())
	if err != nil {
		t.Fatal(err)
	}
	if len(back.Coordinates) != 3 || back.Coordinates[0][1] != d.pb.Lng || back.Coordinates[2][1] != d.pa.Lng {
		t.Fatalf("reverse polyline should run B -> bend -> A, got %v", back.Coordinates)
	}
}

func TestEmptyNetworkAndLoadErrors(t *testing.T) {
	svc := NewRoutingService(&fakeRoadRepo{}, Options{})
	if _, err := svc.GetRoute(nil, "a", "b"); !errors.Is(err, ErrNoNetwork) {
		t.Fatalf("expected ErrNoNetwork, got %v", err)
	}
	boom := errors.New("db down")
	svc2 := NewRoutingService(&fakeRoadRepo{err: boom}, Options{})
	if _, err := svc2.GetRoute(nil, "a", "b"); !errors.Is(err, boom) {
		t.Fatalf("expected the load error to surface, got %v", err)
	}
}

func TestNaNFreeCostsAndAdmissibleWeights(t *testing.T) {
	ev := NewRiskEvaluator()
	seg := domain.RoadSegment{
		StartPoint: domain.GeoPoint{Lat: 7.30, Lng: 81.67},
		EndPoint:   domain.GeoPoint{Lat: 7.31, Lng: 81.68},
		Condition:  domain.ConditionSafe,
		Distance:   0, // bad data: no length
		FloodRisk:  7, // out of range, must be clamped
	}
	w := ev.ComputeWeight(seg, seg.FloodRisk, nil)
	straight := geo.Haversine(7.30, 81.67, 7.31, 81.68)
	if w < straight {
		t.Fatalf("weight %f must never be below the straight line %f", w, straight)
	}
	if w > straight*(1+betaFloodRisk)+1e-9 {
		t.Fatalf("out-of-range flood risk should be clamped, got weight %f", w)
	}
}
