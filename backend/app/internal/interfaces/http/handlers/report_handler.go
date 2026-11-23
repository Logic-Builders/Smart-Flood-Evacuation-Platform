package handlers

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/logicbuilders/flood-evacuation-backend/internal/application/reports"
	"github.com/logicbuilders/flood-evacuation-backend/internal/domain"
	"github.com/logicbuilders/flood-evacuation-backend/internal/infrastructure/repositories"
	"github.com/logicbuilders/flood-evacuation-backend/internal/interfaces/dto"
)

// ReportHandler handles all HTTP requests related to hazard reports
type ReportHandler struct {
	service *reports.ReportService
}

// NewReportHandler creates new ReportHandler
func NewReportHandler(service *reports.ReportService) *ReportHandler {
	return &ReportHandler{service: service}
}

func toReportResponse(r *domain.HazardReport) dto.ReportResponse {
	return dto.ReportResponse{
		ID:          r.ID.String(),
		ReportType:  string(r.ReportType),
		Severity:    r.Severity,
		Description: r.Description,
		Status:      string(r.ValidationStatus),
		Location:    dto.LocationDTO{Latitude: r.Location.Lat, Longitude: r.Location.Lng},
		SubmittedAt: formatTime(r.CreatedAt),
		ExpiresAt:   formatTime(r.ExpiresAt),
	}
}

func toReportResponses(list []*domain.HazardReport) []dto.ReportResponse {
	out := make([]dto.ReportResponse, 0, len(list)) // not nil, so an empty result marshals to [] not null
	for _, r := range list {
		out = append(out, toReportResponse(r))
	}
	return out
}

// respondReportError maps repository/service errors to HTTP status codes.
func respondReportError(c *gin.Context, err error) {
	var validation *reports.ValidationError
	switch {
	case errors.As(err, &validation):
		respondError(c, http.StatusBadRequest, validation.Error())
	case errors.Is(err, repositories.ErrNotFound):
		respondError(c, http.StatusNotFound, "report not found")
	case errors.Is(err, repositories.ErrConflict):
		respondError(c, http.StatusConflict, "the report is not in a state that allows this action")
	default:
		respondInternal(c, "report operation failed", err)
	}
}

// Submit handles POST /api/v1/reports
func (h *ReportHandler) Submit(c *gin.Context) {
	var input dto.SubmitReportRequest
	if err := c.ShouldBindJSON(&input); err != nil {
		respondError(c, http.StatusBadRequest, "latitude, longitude, report_type and severity (1-5) are required")
		return
	}

	// The mobile app has no authenticated user accounts yet, so public submissions
	// are attributed to a fixed, seeded "anonymous public reporter" row (see
	// domain.AnonymousReporterID and the baseline migration) rather than a real JWT user ID.
	report, err := h.service.SubmitReport(
		domain.AnonymousReporterID,
		*input.Latitude,
		*input.Longitude,
		domain.ReportType(input.ReportType),
		input.Severity,
		input.Description,
	)
	if err != nil {
		respondReportError(c, err)
		return
	}

	c.JSON(http.StatusCreated, gin.H{"success": true, "data": toReportResponse(report)})
}

// GetActive handles GET /api/v1/reports/active
func (h *ReportHandler) GetActive(c *gin.Context) {
	active, err := h.service.GetActiveReports()
	if err != nil {
		respondInternal(c, "failed to load active reports", err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    gin.H{"reports": toReportResponses(active)},
	})
}

// GetPending handles GET /api/v1/admin/reports/pending
func (h *ReportHandler) GetPending(c *gin.Context) {
	pending, err := h.service.GetPendingReports()
	if err != nil {
		respondInternal(c, "failed to load pending reports", err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    gin.H{"reports": toReportResponses(pending)},
	})
}

func reportID(c *gin.Context) (uuid.UUID, bool) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		respondError(c, http.StatusBadRequest, "invalid report ID")
		return uuid.Nil, false
	}
	return id, true
}

// Approve handles PATCH /api/v1/admin/reports/:id/approve
func (h *ReportHandler) Approve(c *gin.Context) {
	id, ok := reportID(c)
	if !ok {
		return
	}
	if err := h.service.ApproveReport(id); err != nil {
		respondReportError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"message": "Report approved successfully"}})
}

// Reject handles PATCH /api/v1/admin/reports/:id/reject
func (h *ReportHandler) Reject(c *gin.Context) {
	id, ok := reportID(c)
	if !ok {
		return
	}
	if err := h.service.RejectReport(id); err != nil {
		respondReportError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"message": "Report rejected successfully"}})
}

// Archive handles PATCH /api/v1/admin/reports/:id/archive: it retires an
// approved report whose hazard has cleared, so it stops affecting routing.
func (h *ReportHandler) Archive(c *gin.Context) {
	id, ok := reportID(c)
	if !ok {
		return
	}
	if err := h.service.ArchiveReport(id); err != nil {
		respondReportError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"message": "Report removed successfully"}})
}
