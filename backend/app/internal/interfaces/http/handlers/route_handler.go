package handlers

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/logicbuilders/flood-evacuation-backend/internal/application/reports"
	"github.com/logicbuilders/flood-evacuation-backend/internal/application/routing"
	"github.com/logicbuilders/flood-evacuation-backend/internal/domain"
	"github.com/logicbuilders/flood-evacuation-backend/internal/infrastructure/repositories"
	"github.com/logicbuilders/flood-evacuation-backend/internal/interfaces/dto"
)

type RouteHandler struct {
	service       *routing.RoutingService
	reportService *reports.ReportService
	roadRepo      repositories.RoadRepository
}

func NewRouteHandler(service *routing.RoutingService, reportService *reports.ReportService, roadRepo repositories.RoadRepository) *RouteHandler {
	return &RouteHandler{service: service, reportService: reportService, roadRepo: roadRepo}
}

func (h *RouteHandler) GetNetwork(c *gin.Context) {
	nodes, segments, err := h.roadRepo.GetNetworkForMap()
	if err != nil {
		respondInternal(c, "failed to load road network", err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"nodes":    nodes,
			"segments": segments,
		},
	})
}

// PostRoute handles POST /api/v1/route with start/end coordinates in the body.
func (h *RouteHandler) PostRoute(c *gin.Context) {
	var req dto.RouteRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		respondError(c, http.StatusBadRequest, "start_lat, start_lng, end_lat, end_lng must be numbers")
		return
	}
	if req.StartLat == nil || req.StartLng == nil || req.EndLat == nil || req.EndLng == nil {
		respondError(c, http.StatusBadRequest, "start_lat, start_lng, end_lat and end_lng are all required")
		return
	}
	if err := validateCoord("start", *req.StartLat, *req.StartLng); err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}
	if err := validateCoord("end", *req.EndLat, *req.EndLng); err != nil {
		respondError(c, http.StatusBadRequest, err.Error())
		return
	}

	h.respondRoute(c, func(active []domain.HazardReport) (*routing.RouteResult, error) {
		return h.service.RouteBetweenPoints(active, *req.StartLat, *req.StartLng, *req.EndLat, *req.EndLng)
	})
}

// GetRoute handles GET /api/v1/route, either with start_lat/start_lng/end_lat/
// end_lng query parameters or with start/goal road node ids.
func (h *RouteHandler) GetRoute(c *gin.Context) {
	q := c.Request.URL.Query()
	hasCoordParam := q.Has("start_lat") || q.Has("start_lng") || q.Has("end_lat") || q.Has("end_lng")

	if hasCoordParam {
		startLat, err1 := parseCoordParam(c, "start_lat")
		startLng, err2 := parseCoordParam(c, "start_lng")
		endLat, err3 := parseCoordParam(c, "end_lat")
		endLng, err4 := parseCoordParam(c, "end_lng")
		for _, err := range []error{err1, err2, err3, err4} {
			if err != nil {
				respondError(c, http.StatusBadRequest, err.Error())
				return
			}
		}
		if err := validateCoord("start", startLat, startLng); err != nil {
			respondError(c, http.StatusBadRequest, err.Error())
			return
		}
		if err := validateCoord("end", endLat, endLng); err != nil {
			respondError(c, http.StatusBadRequest, err.Error())
			return
		}
		h.respondRoute(c, func(active []domain.HazardReport) (*routing.RouteResult, error) {
			return h.service.RouteBetweenPoints(active, startLat, startLng, endLat, endLng)
		})
		return
	}

	startID, goalID := c.Query("start"), c.Query("goal")
	if startID == "" || goalID == "" {
		respondError(c, http.StatusBadRequest, "provide start_lat/start_lng/end_lat/end_lng or start/goal node ids")
		return
	}
	if _, err := uuid.Parse(startID); err != nil {
		respondError(c, http.StatusBadRequest, "start must be a node id (uuid)")
		return
	}
	if _, err := uuid.Parse(goalID); err != nil {
		respondError(c, http.StatusBadRequest, "goal must be a node id (uuid)")
		return
	}
	h.respondRoute(c, func(active []domain.HazardReport) (*routing.RouteResult, error) {
		return h.service.GetRoute(active, startID, goalID)
	})
}

func (h *RouteHandler) respondRoute(c *gin.Context, find func([]domain.HazardReport) (*routing.RouteResult, error)) {
	// A failure to read hazard reports must not silently turn into "no hazards":
	// that would route people over reported washed-out roads.
	active, err := h.activeReports()
	if err != nil {
		respondUnavailable(c, "hazard data is temporarily unavailable, please retry", err)
		return
	}

	result, err := find(active)
	if err != nil {
		var coverage *routing.OutOfCoverageError
		switch {
		case errors.As(err, &coverage):
			respondError(c, http.StatusUnprocessableEntity, coverage.Error())
		case errors.Is(err, routing.ErrNoPath), errors.Is(err, routing.ErrUnknownNode):
			respondError(c, http.StatusNotFound, err.Error())
		case errors.Is(err, routing.ErrNoNetwork):
			respondUnavailable(c, "the road network has not been loaded yet", err)
		default:
			respondInternal(c, "route calculation failed", err)
		}
		return
	}

	data := gin.H{
		"path":             result.Path,
		"coordinates":      result.Coordinates,
		"total_cost":       result.TotalCost,
		"distance_m":       math.Round(result.DistanceM),
		"eta_s":            math.Round(result.EtaSeconds),
		"start_node":       result.StartNode,
		"goal_node":        result.GoalNode,
		"snap_start_m":     math.Round(result.SnapStartM),
		"snap_goal_m":      math.Round(result.SnapGoalM),
		"crosses_blocked":  result.CrossesBlocked,
		"blocked_segments": result.BlockedSegments,
		"generated_at":     formatTime(time.Now()),
	}
	if result.CrossesBlocked {
		data["warning"] = fmt.Sprintf("No fully open route exists. This route uses %d closed road segment(s): follow official instructions.", result.BlockedSegments)
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": data})
}

func (h *RouteHandler) activeReports() ([]domain.HazardReport, error) {
	active, err := h.reportService.GetActiveReports()
	if err != nil {
		return nil, err
	}
	out := make([]domain.HazardReport, 0, len(active))
	for _, r := range active {
		out = append(out, *r)
	}
	return out, nil
}

func parseCoordParam(c *gin.Context, name string) (float64, error) {
	raw := c.Query(name)
	if raw == "" {
		return 0, fmt.Errorf("%s is required when routing by coordinates", name)
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, fmt.Errorf("%s must be a number", name)
	}
	return v, nil
}

func validateCoord(label string, lat, lng float64) error {
	if math.IsNaN(lat) || math.IsNaN(lng) || math.IsInf(lat, 0) || math.IsInf(lng, 0) {
		return fmt.Errorf("%s coordinates must be finite numbers", label)
	}
	if lat < -90 || lat > 90 || lng < -180 || lng > 180 {
		return fmt.Errorf("%s coordinates out of range (lat -90..90, lng -180..180)", label)
	}
	return nil
}
