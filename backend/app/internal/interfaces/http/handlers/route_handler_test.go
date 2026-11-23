package handlers

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/logicbuilders/flood-evacuation-backend/internal/application/reports"
	"github.com/logicbuilders/flood-evacuation-backend/internal/application/routing"
	"github.com/logicbuilders/flood-evacuation-backend/internal/domain"
	"github.com/logicbuilders/flood-evacuation-backend/internal/infrastructure/repositories"
	"github.com/logicbuilders/flood-evacuation-backend/pkg/geo"
)

type fakeRoads struct{ segs []*domain.RoadSegment }

func (f *fakeRoads) GetAllSegments() ([]*domain.RoadSegment, error) { return f.segs, nil }
func (f *fakeRoads) GetRoadsByArea(domain.GeoPolygon) ([]*domain.RoadSegment, error) {
	return nil, nil
}
func (f *fakeRoads) GetRoadByID(uuid.UUID) (*domain.RoadSegment, error) { return nil, nil }
func (f *fakeRoads) UpdateRoadWeight(uuid.UUID, float64, float64) error { return nil }
func (f *fakeRoads) NearestNodeID(float64, float64) (uuid.UUID, error)  { return uuid.Nil, nil }
func (f *fakeRoads) NodeCoords(uuid.UUID) (float64, float64, error)     { return 0, 0, nil }
func (f *fakeRoads) GetNetworkForMap() ([]map[string]interface{}, []map[string]interface{}, error) {
	return nil, nil, nil
}
func (f *fakeRoads) RecomputeConditions() (int, error) { return 0, nil }
func (f *fakeRoads) ArchiveExpired() error             { return nil }

// brokenReports fails to load active reports.
type brokenReports struct {
	repositories.MockReportRepository
}

func (b *brokenReports) GetActive() ([]*domain.HazardReport, error) {
	return nil, errors.New("db down")
}

func line() (*fakeRoads, uuid.UUID, uuid.UUID) {
	a, b := uuid.New(), uuid.New()
	pa, pb := domain.GeoPoint{Lat: 7.30, Lng: 81.67}, domain.GeoPoint{Lat: 7.30, Lng: 81.68}
	return &fakeRoads{segs: []*domain.RoadSegment{{
		ID: uuid.New(), StartNodeID: a, EndNodeID: b, StartPoint: pa, EndPoint: pb,
		Condition: domain.ConditionSafe, Distance: geo.Haversine(pa.Lat, pa.Lng, pb.Lat, pb.Lng),
	}}}, a, b
}

func newRouter(roads *fakeRoads, repo repositories.ReportRepository) *gin.Engine {
	gin.SetMode(gin.TestMode)
	svc := routing.NewRoutingService(roads, routing.Options{MaxSnapKM: 3})
	h := NewRouteHandler(svc, reports.NewReportService(repo), roads)
	r := gin.New()
	r.GET("/route", h.GetRoute)
	r.POST("/route", h.PostRoute)
	return r
}

func do(r *gin.Engine, method, url, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, url, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func decode(t *testing.T, w *httptest.ResponseRecorder) map[string]interface{} {
	t.Helper()
	var m map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
		t.Fatalf("response is not JSON: %v: %s", err, w.Body.String())
	}
	return m
}

func TestRouteByCoordinatesReturnsTheFullContract(t *testing.T) {
	roads, a, b := line()
	r := newRouter(roads, repositories.NewMockReportRepository())

	w := do(r, http.MethodPost, "/route", `{"start_lat":7.30,"start_lng":81.67,"end_lat":7.30,"end_lng":81.68}`)
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	body := decode(t, w)
	data := body["data"].(map[string]interface{})
	for _, key := range []string{"path", "coordinates", "total_cost", "distance_m", "eta_s", "start_node", "goal_node", "crosses_blocked"} {
		if _, ok := data[key]; !ok {
			t.Errorf("response is missing %q", key)
		}
	}
	if data["start_node"] != a.String() || data["goal_node"] != b.String() {
		t.Fatalf("wrong nodes: %v -> %v", data["start_node"], data["goal_node"])
	}
	if len(data["coordinates"].([]interface{})) < 2 {
		t.Fatal("expected a polyline")
	}
}

func TestZeroIsAValidCoordinate(t *testing.T) {
	roads, _, _ := line()
	r := newRouter(roads, repositories.NewMockReportRepository())
	// (0,0) is valid input; it is simply far from the network (422), not a 400
	w := do(r, http.MethodPost, "/route", `{"start_lat":0,"start_lng":0,"end_lat":7.30,"end_lng":81.68}`)
	if w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 out of coverage, got %d: %s", w.Code, w.Body.String())
	}
}

func TestBadInputIsRejectedWith400(t *testing.T) {
	roads, _, _ := line()
	r := newRouter(roads, repositories.NewMockReportRepository())
	cases := []struct{ name, method, url, body string }{
		{"missing field", http.MethodPost, "/route", `{"start_lat":7.3,"start_lng":81.67,"end_lat":7.3}`},
		{"not json", http.MethodPost, "/route", `nope`},
		{"lat out of range", http.MethodPost, "/route", `{"start_lat":95,"start_lng":81.67,"end_lat":7.3,"end_lng":81.68}`},
		{"string coordinate", http.MethodPost, "/route", `{"start_lat":"x","start_lng":81.67,"end_lat":7.3,"end_lng":81.68}`},
		{"get non-numeric", http.MethodGet, "/route?start_lat=abc&start_lng=81.67&end_lat=7.3&end_lng=81.68", ""},
		{"get partial coords", http.MethodGet, "/route?start_lat=7.3&start_lng=81.67", ""},
		{"get nothing", http.MethodGet, "/route", ""},
		{"get bad node id", http.MethodGet, "/route?start=abc&goal=def", ""},
		{"get NaN", http.MethodGet, "/route?start_lat=NaN&start_lng=81.67&end_lat=7.3&end_lng=81.68", ""},
	}
	for _, tc := range cases {
		w := do(r, tc.method, tc.url, tc.body)
		if w.Code != http.StatusBadRequest {
			t.Errorf("%s: expected 400, got %d: %s", tc.name, w.Code, w.Body.String())
			continue
		}
		if decode(t, w)["success"] != false {
			t.Errorf("%s: error responses must carry success=false", tc.name)
		}
	}
}

func TestRouteByNodeIdsAndNotFound(t *testing.T) {
	roads, a, b := line()
	r := newRouter(roads, repositories.NewMockReportRepository())

	if w := do(r, http.MethodGet, "/route?start="+a.String()+"&goal="+b.String(), ""); w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	if w := do(r, http.MethodGet, "/route?start="+a.String()+"&goal="+uuid.New().String(), ""); w.Code != http.StatusNotFound {
		t.Fatalf("unknown node should be 404, got %d", w.Code)
	}
}

func TestHazardReportFailureIsNotSilentlyIgnored(t *testing.T) {
	roads, _, _ := line()
	r := newRouter(roads, &brokenReports{})
	w := do(r, http.MethodPost, "/route", `{"start_lat":7.30,"start_lng":81.67,"end_lat":7.30,"end_lng":81.68}`)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when hazard data cannot be read, got %d: %s", w.Code, w.Body.String())
	}
}

func TestInternalErrorsDoNotLeakDetails(t *testing.T) {
	roads, _, _ := line()
	r := newRouter(roads, &brokenReports{})
	w := do(r, http.MethodPost, "/route", `{"start_lat":7.30,"start_lng":81.67,"end_lat":7.30,"end_lng":81.68}`)
	if strings.Contains(w.Body.String(), "db down") {
		t.Fatalf("raw error leaked to the client: %s", w.Body.String())
	}
}
