package dams

import (
	"errors"
	"fmt"
	"log"

	"github.com/google/uuid"
	"github.com/logicbuilders/flood-evacuation-backend/internal/domain"
	"github.com/logicbuilders/flood-evacuation-backend/internal/infrastructure/repositories"
)

// DamService manages dam station readings and downstream-risk alerts. When an
// admin marks a dam as posing downstream risk, roads within the alert radius
// are automatically marked BLOCKED so routing avoids them — and reverted to
// PASSABLE when the alert is cleared.
type DamService struct {
	repo     repositories.DamRepository
	roadRepo repositories.RoadRepository
	onChange func()
}

func NewDamService(repo repositories.DamRepository, roadRepo repositories.RoadRepository) *DamService {
	return &DamService{repo: repo, roadRepo: roadRepo}
}

// SetChangeHook registers a function called after road conditions may have
// changed, so cached routing data can be refreshed.
func (s *DamService) SetChangeHook(fn func()) { s.onChange = fn }

// ErrRoadsPending means the alert change was saved but updating road conditions
// failed; the background maintenance pass re-derives them within a minute.
var ErrRoadsPending = errors.New("alert saved but road conditions will update shortly")

// ValidationError marks an error caused by bad input.
type ValidationError struct{ Msg string }

func (e *ValidationError) Error() string { return e.Msg }

func (s *DamService) GetAll() ([]*domain.DamStation, error) {
	dams, err := s.repo.GetAll()
	if err != nil {
		return nil, fmt.Errorf("failed to fetch dam stations: %w", err)
	}
	return dams, nil
}

// DamInput carries the editable fields shared by CreateDam and UpdateDam.
type DamInput struct {
	Name              string
	RiverName         string
	Lat, Lng          float64
	CurrentWaterLevel float64
	MaxCapacityM3     float64
	AlertLevelM       float64
	MinorFloodLevelM  float64
	MajorFloodLevelM  float64
	GateStatus        domain.GateStatus
	DischargeRateM3S  float64
}

func (in DamInput) validate() error {
	if in.Name == "" {
		return &ValidationError{Msg: "station name is required"}
	}
	if in.Lat < -90 || in.Lat > 90 || in.Lng < -180 || in.Lng > 180 {
		return &ValidationError{Msg: fmt.Sprintf("invalid coordinates: lat=%f, lng=%f", in.Lat, in.Lng)}
	}
	if in.CurrentWaterLevel < 0 || in.MaxCapacityM3 < 0 || in.DischargeRateM3S < 0 {
		return &ValidationError{Msg: "levels and rates cannot be negative"}
	}
	// Mirrors the DB's chk_flood_levels constraint so we return a friendly
	// error instead of a raw Postgres constraint-violation message.
	if !(in.AlertLevelM < in.MinorFloodLevelM && in.MinorFloodLevelM < in.MajorFloodLevelM) {
		return &ValidationError{Msg: "flood thresholds must satisfy alert < minor < major"}
	}
	if !isValidGateStatus(in.GateStatus) {
		return &ValidationError{Msg: fmt.Sprintf("invalid gate status: %s", in.GateStatus)}
	}
	return nil
}

// CreateDam adds a new dam station (admin "Add Dam" form).
func (s *DamService) CreateDam(in DamInput) (*domain.DamStation, error) {
	if err := in.validate(); err != nil {
		return nil, err
	}
	dam := &domain.DamStation{
		ID:                uuid.New(),
		Name:              in.Name,
		RiverName:         in.RiverName,
		Location:          domain.GeoPoint{Lat: in.Lat, Lng: in.Lng},
		CurrentWaterLevel: in.CurrentWaterLevel,
		MaxCapacityM3:     in.MaxCapacityM3,
		AlertLevelM:       in.AlertLevelM,
		MinorFloodLevelM:  in.MinorFloodLevelM,
		MajorFloodLevelM:  in.MajorFloodLevelM,
		GateStatus:        in.GateStatus,
		DischargeRateM3S:  in.DischargeRateM3S,
	}
	if err := s.repo.Create(dam); err != nil {
		return nil, fmt.Errorf("failed to create dam station: %w", err)
	}
	return dam, nil
}

// UpdateDam overwrites an existing dam station's editable fields (admin
// "Edit" form). Downstream-alert state is untouched — use Set/ClearDownstreamAlert.
func (s *DamService) UpdateDam(id uuid.UUID, in DamInput) error {
	if err := in.validate(); err != nil {
		return err
	}
	dam := &domain.DamStation{
		ID:                id,
		Name:              in.Name,
		RiverName:         in.RiverName,
		Location:          domain.GeoPoint{Lat: in.Lat, Lng: in.Lng},
		CurrentWaterLevel: in.CurrentWaterLevel,
		MaxCapacityM3:     in.MaxCapacityM3,
		AlertLevelM:       in.AlertLevelM,
		MinorFloodLevelM:  in.MinorFloodLevelM,
		MajorFloodLevelM:  in.MajorFloodLevelM,
		GateStatus:        in.GateStatus,
		DischargeRateM3S:  in.DischargeRateM3S,
	}
	existing, err := s.repo.GetByID(id)
	if err != nil {
		return err
	}
	if err := s.repo.Update(dam); err != nil {
		return err
	}
	// Moving a dam that has an active alert moves the closed area with it.
	if existing.DownstreamAlert && existing.Location != dam.Location {
		if _, err := s.refreshRoads(); err != nil {
			return err
		}
	}
	return nil
}

// DefaultAlertRadiusKM is used when an admin sets an alert without a radius.
const DefaultAlertRadiusKM = 10

// MaxAlertRadiusKM is the largest accepted alert radius.
const MaxAlertRadiusKM = 100

// SetDownstreamAlert flags the dam as a downstream hazard and closes every road
// within radiusKM of it (0 means the default radius). Re-alerting with a new
// radius replaces the old one: roads are re-derived from the current alerts,
// so a smaller radius reopens the roads outside it.
func (s *DamService) SetDownstreamAlert(id uuid.UUID, radiusKM float64) (int, error) {
	if radiusKM == 0 {
		radiusKM = DefaultAlertRadiusKM
	}
	if radiusKM < 0 || radiusKM > MaxAlertRadiusKM {
		return 0, &ValidationError{Msg: fmt.Sprintf("radius_km must be between 0 and %d", MaxAlertRadiusKM)}
	}
	if _, err := s.repo.GetByID(id); err != nil {
		return 0, err
	}
	if err := s.repo.SetDownstreamAlert(id, radiusKM); err != nil {
		return 0, fmt.Errorf("failed to set downstream alert: %w", err)
	}
	return s.refreshRoads()
}

// ClearDownstreamAlert un-flags the dam. Roads it had closed reopen only if no
// other dam alert or flood zone still closes them. Clearing a dam that has no
// active alert changes nothing.
func (s *DamService) ClearDownstreamAlert(id uuid.UUID) (int, error) {
	dam, err := s.repo.GetByID(id)
	if err != nil {
		return 0, err
	}
	if !dam.DownstreamAlert {
		return 0, nil
	}
	if err := s.repo.ClearDownstreamAlert(id); err != nil {
		return 0, fmt.Errorf("failed to clear downstream alert: %w", err)
	}
	return s.refreshRoads()
}

// refreshRoads re-derives all road conditions and notifies the change hook.
func (s *DamService) refreshRoads() (int, error) {
	changed, err := s.roadRepo.RecomputeConditions()
	if s.onChange != nil {
		s.onChange()
	}
	if err != nil {
		log.Printf("[dams] alert saved but road update failed: %v", err)
		return 0, ErrRoadsPending
	}
	return changed, nil
}

func isValidGateStatus(g domain.GateStatus) bool {
	switch g {
	case domain.GateClosed, domain.GatePartiallyOpen, domain.GateOpen, domain.GateEmergencyOpen:
		return true
	}
	return false
}
