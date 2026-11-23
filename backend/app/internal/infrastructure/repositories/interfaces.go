package repositories

import (
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/logicbuilders/flood-evacuation-backend/internal/domain"
)

var (
	// ErrNotFound means the requested row does not exist.
	ErrNotFound = errors.New("not found")
	// ErrConflict means the row exists but is not in a state that allows the
	// requested change (e.g. approving a report that is not pending).
	ErrConflict = errors.New("conflicting state")
)

// ReportRepository — Database implements this with real SQL
type ReportRepository interface {
	Save(report *domain.HazardReport) error
	GetByID(id uuid.UUID) (*domain.HazardReport, error)
	GetPending() ([]*domain.HazardReport, error)
	GetActive() ([]*domain.HazardReport, error)
	// Approve moves a PENDING report to APPROVED and sets its expiry. It
	// returns ErrNotFound / ErrConflict when the report is missing / not pending.
	Approve(id uuid.UUID, expiresAt time.Time) error
	// Reject moves a PENDING report to REJECTED.
	Reject(id uuid.UUID) error
	// Archive retires an APPROVED report before its expiry (admin removal).
	Archive(id uuid.UUID) error
}

// RoadRepository — roads and their current risk weights
type RoadRepository interface {
	GetAllSegments() ([]*domain.RoadSegment, error)
	GetRoadsByArea(polygon domain.GeoPolygon) ([]*domain.RoadSegment, error)
	GetRoadByID(id uuid.UUID) (*domain.RoadSegment, error)
	UpdateRoadWeight(id uuid.UUID, floodRisk float64, hazardScore float64) error
	NearestNodeID(lat, lng float64) (uuid.UUID, error)
	NodeCoords(nodeID uuid.UUID) (lat, lng float64, err error)
	GetNetworkForMap() (nodes, segments []map[string]interface{}, err error)
	// RecomputeConditions derives every road's condition from ALL currently
	// active hazard sources (active flood zones and dam downstream alerts) in
	// one transaction and writes back only the roads that changed. Because the
	// result depends on the full set of sources, clearing one source can never
	// reopen a road that another source still closes. Returns rows changed.
	RecomputeConditions() (int, error)
	// ArchiveExpired retires expired reports/zones/alerts (see the SQL function
	// archive_expired_reports()).
	ArchiveExpired() error
}

// UserRepository — user management
type UserRepository interface {
	Save(user *domain.User) error
	GetByID(id uuid.UUID) (*domain.User, error)
	GetByEmail(email string) (*domain.User, error)
}

// FloodDataSource — flood risk zones stored in PostGIS
type FloodDataSource interface {
	GetFloodZones(region domain.GeoPolygon) ([]*domain.FloodZone, error)
	GetFloodStatus(gaugeID string) (*domain.FloodStatus, error)
	// DeactivateZone soft-deletes the zone. It returns ErrNotFound when the
	// zone does not exist.
	DeactivateZone(id uuid.UUID) error
	// CreateZone adds a flood warning as a circular zone (center + radius)
	// rather than requiring admins to draw a polygon. gaugeID/dataSource let
	// the Flood Hub poller tag zones it created (vs. "" for manual entries).
	CreateZone(zoneName string, severity domain.FloodSeverity, center domain.GeoPoint, radiusKM float64, gaugeID, dataSource string) (*domain.FloodZone, error)
	// FindActiveZoneByGauge returns the ID of the current active zone for a
	// gauge. It returns ErrNotFound when there is none (any other error is a
	// real failure, e.g. the database being down).
	FindActiveZoneByGauge(gaugeID string) (uuid.UUID, error)
	// UpdateZoneSeverity changes an active zone's severity, reporting whether
	// anything changed.
	UpdateZoneSeverity(id uuid.UUID, severity domain.FloodSeverity) (bool, error)
}

// WeatherRepository — manually-entered rainfall/weather readings
type WeatherRepository interface {
	Save(reading *domain.WeatherReading) error
	GetRecent(limit int) ([]*domain.WeatherReading, error)
}

// DamRepository — dam station monitoring and downstream-risk alerts
type DamRepository interface {
	GetAll() ([]*domain.DamStation, error)
	GetByID(id uuid.UUID) (*domain.DamStation, error)
	Create(dam *domain.DamStation) error
	Update(dam *domain.DamStation) error
	SetDownstreamAlert(id uuid.UUID, radiusKM float64) error
	ClearDownstreamAlert(id uuid.UUID) error
}
