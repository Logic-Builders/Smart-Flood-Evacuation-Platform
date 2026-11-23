//go:build realdb

package routing

import (
	"math"
	"math/rand"
	"os"
	"testing"
	"time"

	"github.com/logicbuilders/flood-evacuation-backend/internal/domain"
	"github.com/logicbuilders/flood-evacuation-backend/internal/infrastructure/repositories/postgres"
	"github.com/logicbuilders/flood-evacuation-backend/pkg/graph"
)

// Run against a real, imported database:
//
//	FLOOD_TEST_DATABASE_URL=postgres://... go test -tags realdb -run RealNetwork -v ./internal/application/routing/
//
// It checks, on the actual road network, that A* returns exactly the same cost
// as Dijkstra (so the heuristic never costs a better route), both with no
// hazards and with a set of approved hazard reports in the way.
func TestRealNetworkAStarMatchesDijkstra(t *testing.T) {
	url := os.Getenv("FLOOD_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("FLOOD_TEST_DATABASE_URL not set")
	}
	pool, err := postgres.NewPool(url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	svc := NewRoutingService(postgres.NewPostgresRoadRepository(pool), Options{SnapshotTTL: time.Hour})
	sn, err := svc.getSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("network: %d segments, %d nodes, %d routable", len(sn.segs), sn.totalNodes, len(sn.mainland))

	rng := rand.New(rand.NewSource(2026))
	pick := func() string { return sn.mainland[rng.Intn(len(sn.mainland))].id }

	// hazards: 40 approved reports scattered over real road locations
	var reports []domain.HazardReport
	types := []domain.ReportType{domain.ReportTypeFloodedRoad, domain.ReportTypeBlockedRoad, domain.ReportTypeDamagedBridge}
	for i := 0; i < 40; i++ {
		seg := sn.segs[rng.Intn(len(sn.segs))]
		reports = append(reports, domain.HazardReport{
			Location: seg.StartPoint, ReportType: types[i%3], Severity: 1 + rng.Intn(5),
			ValidationStatus: domain.StatusApproved, ExpiresAt: time.Now().Add(time.Hour),
		})
	}

	for _, scenario := range []struct {
		name    string
		reports []domain.HazardReport
	}{{"no hazards", nil}, {"40 reports", reports}} {
		ov := sn.overlayFor(svc.evaluator, scenario.reports)
		wf := ov.weightFunc(false)
		const pairs = 300
		found, mismatches := 0, 0
		var maxDiff float64
		for i := 0; i < pairs; i++ {
			a, b := pick(), pick()
			astar := graph.Search(sn.graph, a, b, wf, true)
			dijk := graph.Search(sn.graph, a, b, wf, false)
			if (astar == nil) != (dijk == nil) {
				t.Fatalf("%s: A* found=%v Dijkstra found=%v for %s -> %s", scenario.name, astar != nil, dijk != nil, a, b)
			}
			if astar == nil {
				continue
			}
			found++
			diff := math.Abs(astar.Cost - dijk.Cost)
			if diff > maxDiff {
				maxDiff = diff
			}
			if diff > 1e-6*math.Max(1, dijk.Cost) {
				mismatches++
				t.Errorf("%s: cost differs for %s -> %s: A* %.6f vs Dijkstra %.6f", scenario.name, a, b, astar.Cost, dijk.Cost)
			}
		}
		t.Logf("%s: %d/%d pairs routable, %d mismatches, max cost difference %.3g", scenario.name, found, pairs, mismatches, maxDiff)
		if found < pairs/2 {
			t.Errorf("%s: only %d of %d random pairs were routable: the network looks fragmented", scenario.name, found, pairs)
		}
	}
}
