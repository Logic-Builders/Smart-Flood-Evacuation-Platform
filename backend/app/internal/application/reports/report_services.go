package reports

import (
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/logicbuilders/flood-evacuation-backend/internal/domain"
	"github.com/logicbuilders/flood-evacuation-backend/internal/infrastructure/repositories"
)

// MaxDescriptionLength caps the free-text description of a public report.
const MaxDescriptionLength = 1000

// ReportService handles all the business logic for hazard reports.
type ReportService struct {
	repo     repositories.ReportRepository
	onChange func()
}

func NewReportService(repo repositories.ReportRepository) *ReportService {
	return &ReportService{repo: repo}
}

// SetChangeHook registers a function called whenever the set of active reports
// changes (approval or removal), so cached routing data can be refreshed.
func (s *ReportService) SetChangeHook(fn func()) { s.onChange = fn }

func (s *ReportService) changed() {
	if s.onChange != nil {
		s.onChange()
	}
}

// ValidationError marks an error caused by bad input (as opposed to a failure).
type ValidationError struct{ Msg string }

func (e *ValidationError) Error() string { return e.Msg }

func invalid(format string, a ...any) error {
	return &ValidationError{Msg: fmt.Sprintf(format, a...)}
}

// SubmitReport validates and saves a new hazard report.
func (s *ReportService) SubmitReport(
	reporterID uuid.UUID,
	lat, lng float64,
	reportType domain.ReportType,
	severity int,
	description string,
) (*domain.HazardReport, error) {
	if severity < 1 || severity > 5 {
		return nil, invalid("severity must be between 1 and 5, got %d", severity)
	}
	if lat < -90 || lat > 90 || lng < -180 || lng > 180 {
		return nil, invalid("invalid coordinates: lat=%f, lng=%f", lat, lng)
	}
	if !isValidReportType(reportType) {
		return nil, invalid("invalid report type: %s", reportType)
	}
	description = strings.TrimSpace(description)
	if len([]rune(description)) > MaxDescriptionLength {
		return nil, invalid("description must be at most %d characters", MaxDescriptionLength)
	}

	report := domain.NewHazardReport(reporterID, domain.GeoPoint{Lat: lat, Lng: lng}, reportType, severity, description)
	if err := s.repo.Save(report); err != nil {
		return nil, fmt.Errorf("failed to save report: %w", err)
	}
	return report, nil
}

// GetReport fetches a single report by ID.
func (s *ReportService) GetReport(id uuid.UUID) (*domain.HazardReport, error) {
	report, err := s.repo.GetByID(id)
	if err != nil {
		return nil, fmt.Errorf("report not found: %w", err)
	}
	return report, nil
}

// GetPendingReports returns all reports waiting for admin review.
func (s *ReportService) GetPendingReports() ([]*domain.HazardReport, error) {
	reports, err := s.repo.GetPending()
	if err != nil {
		return nil, fmt.Errorf("failed to fetch pending reports: %w", err)
	}
	return reports, nil
}

// GetActiveReports returns all approved, non-expired reports. These are the
// reports that affect routing.
func (s *ReportService) GetActiveReports() ([]*domain.HazardReport, error) {
	reports, err := s.repo.GetActive()
	if err != nil {
		return nil, fmt.Errorf("failed to fetch active reports: %w", err)
	}
	return reports, nil
}

// ApproveReport is called by an admin to approve a pending report. The report's
// lifetime starts at approval, so a report that waited for review is not
// already expired the moment it goes live.
func (s *ReportService) ApproveReport(reportID uuid.UUID) error {
	if err := s.repo.Approve(reportID, time.Now().Add(domain.DefaultTTL)); err != nil {
		return err
	}
	s.changed()
	return nil
}

// RejectReport is called by an admin to reject a pending report.
func (s *ReportService) RejectReport(reportID uuid.UUID) error {
	return s.repo.Reject(reportID)
}

// ArchiveReport retires an approved report before it expires (an admin
// removing a hazard that has cleared).
func (s *ReportService) ArchiveReport(reportID uuid.UUID) error {
	if err := s.repo.Archive(reportID); err != nil {
		return err
	}
	s.changed()
	return nil
}

func isValidReportType(rt domain.ReportType) bool {
	switch rt {
	case domain.ReportTypeFloodedRoad,
		domain.ReportTypeDamagedBridge,
		domain.ReportTypeBlockedRoad:
		return true
	}
	return false
}
