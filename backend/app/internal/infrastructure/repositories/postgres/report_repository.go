package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/logicbuilders/flood-evacuation-backend/internal/domain"
	"github.com/logicbuilders/flood-evacuation-backend/internal/infrastructure/repositories"
)

// PostgresReportRepository implements repositories.ReportRepository
// using a real PostgreSQL/PostGIS backend instead of the in-memory mock.
type PostgresReportRepository struct {
	pool *pgxpool.Pool
}

func NewPostgresReportRepository(pool *pgxpool.Pool) *PostgresReportRepository {
	return &PostgresReportRepository{pool: pool}
}

// Save inserts a new hazard report.
// location is stored as PostGIS geometry via ST_SetSRID(ST_MakePoint(lng, lat), 4326).
func (r *PostgresReportRepository) Save(report *domain.HazardReport) error {
	query := `
		INSERT INTO flood_system.hazard_reports
			(report_id, reporter_id, report_type, status, location, severity, description, submitted_at, expires_at)
		VALUES
			($1, $2, $3, $4, ST_SetSRID(ST_MakePoint($5, $6), 4326), $7, $8, $9, $10)
	`
	_, err := r.pool.Exec(context.Background(), query,
		report.ID,
		report.ReporterID,
		report.ReportType,
		report.ValidationStatus,
		report.Location.Lng, // lng first — matches ST_MakePoint(lng, lat) convention used in the migrations
		report.Location.Lat,
		report.Severity,
		report.Description,
		report.CreatedAt,
		report.ExpiresAt,
	)
	if err != nil {
		return fmt.Errorf("failed to save hazard report: %w", err)
	}
	return nil
}

// GetByID fetches a single report by its ID.
func (r *PostgresReportRepository) GetByID(id uuid.UUID) (*domain.HazardReport, error) {
	query := `
		SELECT report_id, reporter_id, report_type, status,
		       ST_Y(location) AS lat, ST_X(location) AS lng,
		       severity, description, submitted_at, expires_at
		FROM flood_system.hazard_reports
		WHERE report_id = $1
	`
	row := r.pool.QueryRow(context.Background(), query, id)
	return scanReport(row)
}

// GetPending fetches all reports awaiting admin review.
func (r *PostgresReportRepository) GetPending() ([]*domain.HazardReport, error) {
	query := `
		SELECT report_id, reporter_id, report_type, status,
		       ST_Y(location) AS lat, ST_X(location) AS lng,
		       severity, description, submitted_at, expires_at
		FROM flood_system.hazard_reports
		WHERE status = 'PENDING'
		ORDER BY submitted_at ASC
	`
	return queryReports(r.pool, query)
}

// GetActive fetches all approved, non-expired reports.
func (r *PostgresReportRepository) GetActive() ([]*domain.HazardReport, error) {
	query := `
		SELECT report_id, reporter_id, report_type, status,
		       ST_Y(location) AS lat, ST_X(location) AS lng,
		       severity, description, submitted_at, expires_at
		FROM flood_system.hazard_reports
		WHERE status = 'APPROVED' AND expires_at > NOW()
		ORDER BY submitted_at DESC
	`
	return queryReports(r.pool, query)
}

// transition atomically moves a report from one status to another. The status
// check is part of the UPDATE, so two admins acting at once can't both succeed.
// When nothing is updated it tells "no such report" (ErrNotFound) apart from
// "wrong state" (ErrConflict).
func (r *PostgresReportRepository) transition(id uuid.UUID, from, to domain.ValidationStatus, expiresAt *time.Time) error {
	query := `
		UPDATE flood_system.hazard_reports
		SET status = $1, expires_at = COALESCE($2, expires_at), reviewed_at = NOW()
		WHERE report_id = $3 AND status = $4
	`
	tag, err := r.pool.Exec(context.Background(), query, to, expiresAt, id, from)
	if err != nil {
		return fmt.Errorf("failed to update report status: %w", err)
	}
	if tag.RowsAffected() > 0 {
		return nil
	}

	var current string
	err = r.pool.QueryRow(context.Background(),
		`SELECT status::text FROM flood_system.hazard_reports WHERE report_id = $1`, id).Scan(&current)
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("report %s: %w", id, repositories.ErrNotFound)
	}
	if err != nil {
		return fmt.Errorf("failed to read report status: %w", err)
	}
	return fmt.Errorf("report is %s, expected %s: %w", current, from, repositories.ErrConflict)
}

// Approve moves a PENDING report to APPROVED and restarts its TTL from now, so
// a report approved hours after submission is not already expired.
func (r *PostgresReportRepository) Approve(id uuid.UUID, expiresAt time.Time) error {
	return r.transition(id, domain.StatusPending, domain.StatusApproved, &expiresAt)
}

// Reject moves a PENDING report to REJECTED.
func (r *PostgresReportRepository) Reject(id uuid.UUID) error {
	return r.transition(id, domain.StatusPending, domain.StatusRejected, nil)
}

// Archive retires an APPROVED report before it expires.
func (r *PostgresReportRepository) Archive(id uuid.UUID) error {
	return r.transition(id, domain.StatusApproved, domain.StatusArchived, nil)
}

// --- helpers ---

type rowScanner interface {
	Scan(dest ...any) error
}

func scanReport(row rowScanner) (*domain.HazardReport, error) {
	var rep domain.HazardReport
	var lat, lng float64

	err := row.Scan(
		&rep.ID,
		&rep.ReporterID,
		&rep.ReportType,
		&rep.ValidationStatus,
		&lat,
		&lng,
		&rep.Severity,
		&rep.Description,
		&rep.CreatedAt,
		&rep.ExpiresAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, fmt.Errorf("report: %w", repositories.ErrNotFound)
		}
		return nil, fmt.Errorf("failed to scan hazard report: %w", err)
	}

	rep.Location = domain.GeoPoint{Lat: lat, Lng: lng}
	return &rep, nil
}

func queryReports(pool *pgxpool.Pool, query string, args ...any) ([]*domain.HazardReport, error) {
	rows, err := pool.Query(context.Background(), query, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to query hazard reports: %w", err)
	}
	defer rows.Close()

	var reports []*domain.HazardReport
	for rows.Next() {
		rep, err := scanReport(rows)
		if err != nil {
			return nil, err
		}
		reports = append(reports, rep)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return reports, nil
}
