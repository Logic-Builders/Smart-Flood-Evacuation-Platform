package handlers

import (
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/logicbuilders/flood-evacuation-backend/internal/application/floodzones"
	"github.com/logicbuilders/flood-evacuation-backend/internal/domain"
	"github.com/logicbuilders/flood-evacuation-backend/internal/infrastructure/repositories"
	"github.com/logicbuilders/flood-evacuation-backend/internal/interfaces/dto"
)

// FloodZoneHandler handles all HTTP requests related to flood risk zones.
type FloodZoneHandler struct {
	service *floodzones.FloodZoneService
}

func NewFloodZoneHandler(service *floodzones.FloodZoneService) *FloodZoneHandler {
	return &FloodZoneHandler{service: service}
}

func toZoneResponse(z *domain.FloodZone) dto.FloodZoneResponse {
	coords := make([]dto.CoordDTO, 0, len(z.Boundary.Coordinates))
	for _, p := range z.Boundary.Coordinates {
		coords = append(coords, dto.CoordDTO{Latitude: p.Lat, Longitude: p.Lng})
	}
	return dto.FloodZoneResponse{
		ID:       z.ID.String(),
		GaugeID:  z.GaugeID,
		Severity: string(z.Severity),
		Boundary: dto.BoundaryDTO{Coordinates: coords},
	}
}

// GetActive handles GET /api/v1/flood-zones
func (h *FloodZoneHandler) GetActive(c *gin.Context) {
	zones, err := h.service.GetActiveZones()
	if err != nil {
		respondInternal(c, "failed to load flood zones", err)
		return
	}

	response := make([]dto.FloodZoneResponse, 0, len(zones))
	for _, z := range zones {
		response = append(response, toZoneResponse(z))
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"zones":        response,
			"generated_at": formatTime(time.Now()),
		},
	})
}

// Deactivate handles PATCH /api/v1/admin/flood-zones/:id/deactivate
func (h *FloodZoneHandler) Deactivate(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		respondError(c, http.StatusBadRequest, "invalid zone ID")
		return
	}

	reopened, err := h.service.DeactivateZone(id)
	switch {
	case errors.Is(err, repositories.ErrNotFound):
		respondError(c, http.StatusNotFound, "flood zone not found")
		return
	case errors.Is(err, floodzones.ErrRoadsPending):
		c.JSON(http.StatusAccepted, gin.H{
			"success": true,
			"data":    gin.H{"message": "Flood zone deactivated; road conditions will update within a minute", "roads_reopened": 0},
		})
		return
	case err != nil:
		respondInternal(c, "failed to deactivate flood zone", err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    gin.H{"message": "Flood zone deactivated", "roads_reopened": reopened},
	})
}

type createZoneRequest struct {
	ZoneName  string   `json:"zone_name"`
	Severity  string   `json:"severity" binding:"required"`
	Latitude  *float64 `json:"latitude" binding:"required"`
	Longitude *float64 `json:"longitude" binding:"required"`
	RadiusKM  float64  `json:"radius_km" binding:"required"`
}

// Create handles POST /api/v1/admin/flood-zones — a manually-entered flood
// warning (dashboard admin picks a center point + radius on the map).
func (h *FloodZoneHandler) Create(c *gin.Context) {
	var req createZoneRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		respondError(c, http.StatusBadRequest, "severity, latitude, longitude and radius_km are required")
		return
	}

	zone, changed, err := h.service.CreateZone(req.ZoneName, domain.FloodSeverity(req.Severity), *req.Latitude, *req.Longitude, req.RadiusKM)
	pending := errors.Is(err, floodzones.ErrRoadsPending)
	if err != nil && !pending {
		var validation *floodzones.ValidationError
		if errors.As(err, &validation) {
			respondError(c, http.StatusBadRequest, validation.Error())
			return
		}
		respondInternal(c, "failed to create flood zone", err)
		return
	}

	status := http.StatusCreated
	if pending {
		status = http.StatusAccepted
	}
	c.JSON(status, gin.H{
		"success": true,
		"data": gin.H{
			"zone":          toZoneResponse(zone),
			"roads_blocked": changed,
			"roads_pending": pending,
		},
	})
}
