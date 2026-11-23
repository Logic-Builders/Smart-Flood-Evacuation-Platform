package floodzones

import (
	"errors"
	"fmt"
	"log"

	"github.com/google/uuid"
	"github.com/logicbuilders/flood-evacuation-backend/internal/domain"
	"github.com/logicbuilders/flood-evacuation-backend/internal/infrastructure/repositories"
)

// ErrRoadsPending means the zone itself was saved but updating road conditions
// failed. It is not lost: the background maintenance pass re-derives road
// conditions from all active zones within a minute.
var ErrRoadsPending = errors.New("zone saved but road conditions will update shortly")

// ValidationError marks an error caused by bad input.
type ValidationError struct{ Msg string }

func (e *ValidationError) Error() string { return e.Msg }

func invalid(format string, a ...any) error {
	return &ValidationError{Msg: fmt.Sprintf(format, a...)}
}

// FloodZoneService handles business logic for active flood risk zones. Creating
// or removing a zone re-derives every road's condition from ALL active hazard
// sources (zones and dam alerts), so overlapping hazards never reopen a road
// that something else still closes. EXTREME/WARNING zones block roads, WATCH
// zones mark them high-risk, NORMAL leaves them untouched.
type FloodZoneService struct {
	repo     repositories.FloodDataSource
	roadRepo repositories.RoadRepository
	onChange func()
}

func NewFloodZoneService(repo repositories.FloodDataSource, roadRepo repositories.RoadRepository) *FloodZoneService {
	return &FloodZoneService{repo: repo, roadRepo: roadRepo}
}

// SetChangeHook registers a function called after road conditions may have
// changed, so cached routing data can be refreshed.
func (s *FloodZoneService) SetChangeHook(fn func()) { s.onChange = fn }

// refreshRoads re-derives road conditions and notifies the change hook. It
// returns how many roads changed.
func (s *FloodZoneService) refreshRoads() (int, error) {
	changed, err := s.roadRepo.RecomputeConditions()
	if s.onChange != nil {
		s.onChange() // even on error: the zone set changed, so cached data is stale
	}
	return changed, err
}

// GetActiveZones returns all currently active flood risk zones.
func (s *FloodZoneService) GetActiveZones() ([]*domain.FloodZone, error) {
	zones, err := s.repo.GetFloodZones(domain.GeoPolygon{})
	if err != nil {
		return nil, fmt.Errorf("failed to fetch active flood zones: %w", err)
	}
	return zones, nil
}

// CreateZone adds a manually-entered flood warning (dashboard admin, center +
// radius).
func (s *FloodZoneService) CreateZone(zoneName string, severity domain.FloodSeverity, lat, lng, radiusKM float64) (*domain.FloodZone, int, error) {
	return s.createZone(zoneName, severity, lat, lng, radiusKM, "", "")
}

// CreateAutoZone is the same as CreateZone but tags the zone with a gaugeID +
// data source, so the Flood Hub poller can find it again on later polls
// instead of creating a duplicate. See floodhub.Poller.
func (s *FloodZoneService) CreateAutoZone(zoneName string, severity domain.FloodSeverity, lat, lng, radiusKM float64, gaugeID string) (*domain.FloodZone, int, error) {
	return s.createZone(zoneName, severity, lat, lng, radiusKM, gaugeID, "Google Flood Hub")
}

func (s *FloodZoneService) createZone(zoneName string, severity domain.FloodSeverity, lat, lng, radiusKM float64, gaugeID, dataSource string) (*domain.FloodZone, int, error) {
	if !isValidSeverity(severity) {
		return nil, 0, invalid("invalid severity: %s", severity)
	}
	if radiusKM <= 0 || radiusKM > 100 {
		return nil, 0, invalid("radius must be between 0 and 100 km")
	}
	if lat < -90 || lat > 90 || lng < -180 || lng > 180 {
		return nil, 0, invalid("invalid coordinates: lat=%f, lng=%f", lat, lng)
	}

	zone, err := s.repo.CreateZone(zoneName, severity, domain.GeoPoint{Lat: lat, Lng: lng}, radiusKM, gaugeID, dataSource)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to create flood zone: %w", err)
	}

	changed, err := s.refreshRoads()
	if err != nil {
		log.Printf("[floodzones] zone %s created but road update failed: %v", zone.ID, err)
		return zone, 0, ErrRoadsPending
	}
	return zone, changed, nil
}

// HasActiveZoneForGauge reports whether a gauge already has an active zone. A
// database failure is returned as an error rather than being mistaken for "no
// zone", which would create duplicates.
func (s *FloodZoneService) HasActiveZoneForGauge(gaugeID string) (bool, error) {
	_, err := s.repo.FindActiveZoneByGauge(gaugeID)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, repositories.ErrNotFound) {
		return false, nil
	}
	return false, err
}

// SyncGauge brings the zone for a gauge in line with its latest severity:
// WARNING/EXTREME create a zone (or update the existing one in place);
// NORMAL/WATCH clear it. It returns a short description of what happened and
// how many roads changed.
func (s *FloodZoneService) SyncGauge(gaugeID, label string, severity domain.FloodSeverity, lat, lng, radiusKM float64) (string, int, error) {
	id, err := s.repo.FindActiveZoneByGauge(gaugeID)
	exists := err == nil
	if err != nil && !errors.Is(err, repositories.ErrNotFound) {
		return "", 0, err // database trouble: do nothing rather than duplicate or wrongly clear
	}

	switch severity {
	case domain.SeverityWarning, domain.SeverityExtreme:
		if !exists {
			zone, changed, err := s.CreateAutoZone(label+" (auto)", severity, lat, lng, radiusKM, gaugeID)
			if err != nil && !errors.Is(err, ErrRoadsPending) {
				return "", 0, err
			}
			return fmt.Sprintf("created %s zone %s", severity, zone.ID), changed, nil
		}
		updated, err := s.repo.UpdateZoneSeverity(id, severity)
		if err != nil {
			return "", 0, err
		}
		if !updated {
			return "unchanged", 0, nil
		}
		changed, err := s.refreshRoads()
		if err != nil {
			return "", 0, err
		}
		return fmt.Sprintf("updated zone %s to %s", id, severity), changed, nil

	case domain.SeverityNormal, domain.SeverityWatch:
		if !exists {
			return "no zone to clear", 0, nil
		}
		changed, err := s.DeactivateZone(id)
		if err != nil {
			return "", 0, err
		}
		return fmt.Sprintf("cleared zone %s", id), changed, nil
	}
	return "", 0, invalid("unrecognized severity %q", severity)
}

// DeactivateZone removes a flood zone from the active set (e.g. an admin
// clearing it from the map once conditions have subsided). Roads it had closed
// reopen only if no other active zone or dam alert still closes them.
func (s *FloodZoneService) DeactivateZone(id uuid.UUID) (int, error) {
	if err := s.repo.DeactivateZone(id); err != nil {
		return 0, err
	}
	changed, err := s.refreshRoads()
	if err != nil {
		log.Printf("[floodzones] zone %s deactivated but road update failed: %v", id, err)
		return 0, ErrRoadsPending
	}
	return changed, nil
}

func isValidSeverity(s domain.FloodSeverity) bool {
	switch s {
	case domain.SeverityNormal, domain.SeverityWatch, domain.SeverityWarning, domain.SeverityExtreme:
		return true
	}
	return false
}
