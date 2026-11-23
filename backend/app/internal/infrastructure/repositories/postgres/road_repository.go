package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/logicbuilders/flood-evacuation-backend/internal/domain"
)

// PostgresRoadRepository implements repositories.RoadRepository using the
// PostGIS-backed road_segments/road_nodes tables (real Ampara District OSM data,
// imported via scripts/import_roads.py + scripts/fix_node_ids_v2.sql).
type PostgresRoadRepository struct {
	pool *pgxpool.Pool
}

func NewPostgresRoadRepository(pool *pgxpool.Pool) *PostgresRoadRepository {
	return &PostgresRoadRepository{pool: pool}
}

// GetAllSegments loads the full routable graph. Segments missing a node backfill
// (start_node_id/end_node_id) or point geometry are skipped — they can't be placed
// in the graph.
func (r *PostgresRoadRepository) GetAllSegments() ([]*domain.RoadSegment, error) {
	query := `
		SELECT segment_id, start_node_id, end_node_id,
		       COALESCE(length_meters, 0), COALESCE(condition, 'PASSABLE'),
		       COALESCE(flood_risk, 0), COALESCE(hazard_score, 0), COALESCE(is_one_way, FALSE),
		       ST_Y(start_point), ST_X(start_point), ST_Y(end_point), ST_X(end_point),
		       COALESCE(ST_AsGeoJSON(geometry), '')
		FROM flood_system.road_segments
		WHERE start_node_id IS NOT NULL AND end_node_id IS NOT NULL
		  AND start_point IS NOT NULL AND end_point IS NOT NULL
	`
	rows, err := r.pool.Query(context.Background(), query)
	if err != nil {
		return nil, fmt.Errorf("failed to query road segments: %w", err)
	}
	defer rows.Close()

	var segments []*domain.RoadSegment
	for rows.Next() {
		var seg domain.RoadSegment
		var lengthMeters float64
		var startLat, startLng, endLat, endLng float64
		var geoJSON string

		if err := rows.Scan(
			&seg.ID, &seg.StartNodeID, &seg.EndNodeID,
			&lengthMeters, &seg.Condition, &seg.FloodRisk, &seg.HazardScore, &seg.IsOneWay,
			&startLat, &startLng, &endLat, &endLng, &geoJSON,
		); err != nil {
			return nil, fmt.Errorf("failed to scan road segment: %w", err)
		}

		seg.Distance = lengthMeters / 1000.0 // km, consistent with geo.Haversine's unit
		seg.StartPoint = domain.GeoPoint{Lat: startLat, Lng: startLng}
		seg.EndPoint = domain.GeoPoint{Lat: endLat, Lng: endLng}
		seg.Geometry = parseLineString(geoJSON)
		segments = append(segments, &seg)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return segments, nil
}

// GetRoadsByArea returns segments whose geometry intersects the given polygon.
func (r *PostgresRoadRepository) GetRoadsByArea(polygon domain.GeoPolygon) ([]*domain.RoadSegment, error) {
	wkt, err := polygonToWKT(polygon)
	if err != nil {
		return nil, err
	}

	query := `
		SELECT segment_id, start_node_id, end_node_id,
		       COALESCE(length_meters, 0), condition, flood_risk, hazard_score, is_one_way,
		       ST_Y(start_point), ST_X(start_point), ST_Y(end_point), ST_X(end_point)
		FROM flood_system.road_segments
		WHERE start_point IS NOT NULL AND end_point IS NOT NULL
		  AND ST_Intersects(geometry, ST_SetSRID(ST_GeomFromText($1), 4326))
	`
	rows, err := r.pool.Query(context.Background(), query, wkt)
	if err != nil {
		return nil, fmt.Errorf("failed to query roads by area: %w", err)
	}
	defer rows.Close()

	var segments []*domain.RoadSegment
	for rows.Next() {
		var seg domain.RoadSegment
		var lengthMeters float64
		var startLat, startLng, endLat, endLng float64

		if err := rows.Scan(
			&seg.ID, &seg.StartNodeID, &seg.EndNodeID,
			&lengthMeters, &seg.Condition, &seg.FloodRisk, &seg.HazardScore, &seg.IsOneWay,
			&startLat, &startLng, &endLat, &endLng,
		); err != nil {
			return nil, fmt.Errorf("failed to scan road segment: %w", err)
		}

		seg.Distance = lengthMeters / 1000.0
		seg.StartPoint = domain.GeoPoint{Lat: startLat, Lng: startLng}
		seg.EndPoint = domain.GeoPoint{Lat: endLat, Lng: endLng}
		segments = append(segments, &seg)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return segments, nil
}

// GetRoadByID fetches a single road segment.
func (r *PostgresRoadRepository) GetRoadByID(id uuid.UUID) (*domain.RoadSegment, error) {
	query := `
		SELECT segment_id, start_node_id, end_node_id,
		       COALESCE(length_meters, 0), condition, flood_risk, hazard_score, is_one_way,
		       ST_Y(start_point), ST_X(start_point), ST_Y(end_point), ST_X(end_point)
		FROM flood_system.road_segments
		WHERE segment_id = $1
	`
	var seg domain.RoadSegment
	var lengthMeters float64
	var startLat, startLng, endLat, endLng float64

	err := r.pool.QueryRow(context.Background(), query, id).Scan(
		&seg.ID, &seg.StartNodeID, &seg.EndNodeID,
		&lengthMeters, &seg.Condition, &seg.FloodRisk, &seg.HazardScore, &seg.IsOneWay,
		&startLat, &startLng, &endLat, &endLng,
	)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, fmt.Errorf("road segment not found: %s", id)
		}
		return nil, fmt.Errorf("failed to scan road segment: %w", err)
	}

	seg.Distance = lengthMeters / 1000.0
	seg.StartPoint = domain.GeoPoint{Lat: startLat, Lng: startLng}
	seg.EndPoint = domain.GeoPoint{Lat: endLat, Lng: endLng}
	return &seg, nil
}

// UpdateRoadWeight updates a segment's flood risk / hazard score (e.g. after a
// report is approved nearby).
func (r *PostgresRoadRepository) UpdateRoadWeight(id uuid.UUID, floodRisk, hazardScore float64) error {
	query := `
		UPDATE flood_system.road_segments
		SET flood_risk = $1, hazard_score = $2, last_updated = NOW()
		WHERE segment_id = $3
	`
	_, err := r.pool.Exec(context.Background(), query, floodRisk, hazardScore, id)
	if err != nil {
		return fmt.Errorf("failed to update road weight: %w", err)
	}
	return nil
}

// NearestNodeID finds the closest road_nodes row to (lat, lng) using the GIST index
// on geom for a fast KNN lookup (see scripts/fix_node_ids_v2.sql).
func (r *PostgresRoadRepository) NearestNodeID(lat, lng float64) (uuid.UUID, error) {
	query := `
		SELECT node_id
		FROM flood_system.road_nodes
		ORDER BY geom <-> ST_SetSRID(ST_MakePoint($1, $2), 4326)
		LIMIT 1
	`
	var id uuid.UUID
	err := r.pool.QueryRow(context.Background(), query, lng, lat).Scan(&id)
	if err != nil {
		if err == pgx.ErrNoRows {
			return uuid.Nil, fmt.Errorf("no road nodes found near (%f, %f)", lat, lng)
		}
		return uuid.Nil, fmt.Errorf("failed to find nearest node: %w", err)
	}
	return id, nil
}

// NodeCoords returns the lat/lng for a given road_nodes row.
func (r *PostgresRoadRepository) NodeCoords(nodeID uuid.UUID) (lat, lng float64, err error) {
	query := `SELECT ST_Y(geom), ST_X(geom) FROM flood_system.road_nodes WHERE node_id = $1`
	err = r.pool.QueryRow(context.Background(), query, nodeID).Scan(&lat, &lng)
	if err != nil {
		if err == pgx.ErrNoRows {
			return 0, 0, fmt.Errorf("node not found: %s", nodeID)
		}
		return 0, 0, fmt.Errorf("failed to fetch node coords: %w", err)
	}
	return lat, lng, nil
}

// GetNetworkForMap returns the road network in the same shape as the old
// data.GetDemoNodes()/data.SegmentsForMap() so GetNetwork's JSON contract is
// unchanged for existing consumers (dashboard Map.jsx).
func (r *PostgresRoadRepository) GetNetworkForMap() (nodes, segments []map[string]interface{}, err error) {
	nodeRows, err := r.pool.Query(context.Background(), `
		SELECT node_id, ST_Y(geom), ST_X(geom) FROM flood_system.road_nodes
	`)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to query road nodes: %w", err)
	}
	defer nodeRows.Close()

	for nodeRows.Next() {
		var id uuid.UUID
		var lat, lng float64
		if err := nodeRows.Scan(&id, &lat, &lng); err != nil {
			return nil, nil, fmt.Errorf("failed to scan road node: %w", err)
		}
		nodes = append(nodes, map[string]interface{}{
			"id":  id.String(),
			"lat": lat,
			"lng": lng,
		})
	}
	if err := nodeRows.Err(); err != nil {
		return nil, nil, err
	}

	// One row per road between two intersections: two-way streets are stored as
	// one row per direction, which would otherwise be drawn twice.
	segRows, err := r.pool.Query(context.Background(), `
		SELECT DISTINCT ON (LEAST(start_node_id, end_node_id), GREATEST(start_node_id, end_node_id))
		       ST_Y(start_point), ST_X(start_point), ST_Y(end_point), ST_X(end_point),
		       COALESCE(condition::text, 'PASSABLE')
		FROM flood_system.road_segments
		WHERE start_point IS NOT NULL AND end_point IS NOT NULL
		  AND start_node_id IS NOT NULL AND end_node_id IS NOT NULL
		ORDER BY LEAST(start_node_id, end_node_id), GREATEST(start_node_id, end_node_id),
		         (condition::text <> 'PASSABLE') DESC
	`)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to query road segments: %w", err)
	}
	defer segRows.Close()

	for segRows.Next() {
		var startLat, startLng, endLat, endLng float64
		var condition string
		if err := segRows.Scan(&startLat, &startLng, &endLat, &endLng, &condition); err != nil {
			return nil, nil, fmt.Errorf("failed to scan road segment: %w", err)
		}
		segments = append(segments, map[string]interface{}{
			"start":     []float64{startLat, startLng},
			"end":       []float64{endLat, endLng},
			"condition": condition,
		})
	}
	if err := segRows.Err(); err != nil {
		return nil, nil, err
	}

	return nodes, segments, nil
}

// recomputeConditionsSQL derives each road's condition from every active hazard
// source at once:
//
//   - active flood zone, severity WARNING/EXTREME  -> BLOCKED
//   - active flood zone, severity WATCH            -> HIGH_RISK
//   - dam with an active downstream alert (radius)  -> BLOCKED
//
// The most severe source wins, and only rows whose condition actually changes
// are written. Expired zones drop out through the active_flood_zones view.
const buildDesiredConditionsSQL = `
CREATE TEMP TABLE desired_conditions ON COMMIT DROP AS
WITH zone_level AS (
    SELECT s.segment_id,
           MAX(CASE z.severity::text
                   WHEN 'EXTREME' THEN 2
                   WHEN 'WARNING' THEN 2
                   WHEN 'WATCH'   THEN 1
                   ELSE 0 END) AS lvl
    FROM flood_system.road_segments s
    JOIN flood_system.active_flood_zones z ON ST_Intersects(s.geometry, z.geometry)
    GROUP BY s.segment_id
),
dam_level AS (
    SELECT s.segment_id, 2 AS lvl
    FROM flood_system.road_segments s
    JOIN flood_system.dam_stations d
      ON d.is_active AND d.downstream_alert
     -- cheap index-friendly box filter first, then the exact geodesic distance
     AND s.geometry && ST_Expand(d.location, COALESCE(d.alert_radius_km, 10) / 80.0)
     AND ST_DWithin(s.geometry::geography, d.location::geography, COALESCE(d.alert_radius_km, 10) * 1000)
    GROUP BY s.segment_id
)
SELECT s.segment_id,
       GREATEST(COALESCE(z.lvl, 0), COALESCE(d.lvl, 0)) AS lvl
FROM flood_system.road_segments s
LEFT JOIN zone_level z ON z.segment_id = s.segment_id
LEFT JOIN dam_level  d ON d.segment_id = s.segment_id
`

// applyDesiredConditionSQL writes one condition ($1) to every road whose
// desired level ($2: 0 passable, 1 high risk, 2 blocked) differs from what is
// stored. Passing the condition as a typed parameter avoids naming the enum type.
const applyDesiredConditionSQL = `
UPDATE flood_system.road_segments s
SET condition = $1, last_updated = NOW()
FROM desired_conditions d
WHERE d.segment_id = s.segment_id
  AND d.lvl = $2
  AND s.condition IS DISTINCT FROM $1
`

// RecomputeConditions rebuilds every road's condition from all active hazard
// sources in one transaction. An advisory lock serialises concurrent calls so
// two admins acting at once cannot interleave half-applied states.
func (r *PostgresRoadRepository) RecomputeConditions() (int, error) {
	ctx := context.Background()
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("failed to start road condition update: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // no-op after Commit

	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(727001)`); err != nil {
		return 0, fmt.Errorf("failed to lock road condition update: %w", err)
	}
	if _, err := tx.Exec(ctx, buildDesiredConditionsSQL); err != nil {
		return 0, fmt.Errorf("failed to compute desired road conditions: %w", err)
	}

	changed := 0
	for _, step := range []struct {
		condition domain.RoadCondition
		level     int
	}{
		{domain.ConditionBlocked, 2},
		{domain.ConditionHighRisk, 1},
		{domain.ConditionSafe, 0},
	} {
		tag, err := tx.Exec(ctx, applyDesiredConditionSQL, string(step.condition), step.level)
		if err != nil {
			return 0, fmt.Errorf("failed to apply %s road conditions: %w", step.condition, err)
		}
		changed += int(tag.RowsAffected())
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("failed to commit road conditions: %w", err)
	}
	return changed, nil
}

// ArchiveExpired runs the database maintenance function that retires expired
// reports, zones and alerts and deletes stale cached routes.
func (r *PostgresRoadRepository) ArchiveExpired() error {
	if _, err := r.pool.Exec(context.Background(), `SELECT flood_system.archive_expired_reports()`); err != nil {
		return fmt.Errorf("failed to archive expired data: %w", err)
	}
	return nil
}

// parseLineString converts ST_AsGeoJSON output for a LineString
// ({"type":"LineString","coordinates":[[lng,lat],...]}) into points. Anything
// that is not a usable LineString yields nil so callers fall back to the
// straight line between the segment's end points.
func parseLineString(geoJSON string) []domain.GeoPoint {
	if geoJSON == "" {
		return nil
	}
	var parsed struct {
		Type        string       `json:"type"`
		Coordinates [][2]float64 `json:"coordinates"`
	}
	if err := json.Unmarshal([]byte(geoJSON), &parsed); err != nil || parsed.Type != "LineString" || len(parsed.Coordinates) < 2 {
		return nil
	}
	pts := make([]domain.GeoPoint, 0, len(parsed.Coordinates))
	for _, c := range parsed.Coordinates {
		pts = append(pts, domain.GeoPoint{Lat: c[1], Lng: c[0]})
	}
	return pts
}

// polygonToWKT renders a domain.GeoPolygon as a WKT POLYGON string, closing the
// ring if the caller didn't repeat the first point as the last.
func polygonToWKT(polygon domain.GeoPolygon) (string, error) {
	if len(polygon.Coordinates) < 3 {
		return "", fmt.Errorf("polygon must have at least 3 points, got %d", len(polygon.Coordinates))
	}

	points := polygon.Coordinates
	first, last := points[0], points[len(points)-1]
	closed := first.Lat == last.Lat && first.Lng == last.Lng

	var b strings.Builder
	b.WriteString("POLYGON((")
	for i, p := range points {
		if i > 0 {
			b.WriteString(", ")
		}
		fmt.Fprintf(&b, "%f %f", p.Lng, p.Lat)
	}
	if !closed {
		fmt.Fprintf(&b, ", %f %f", first.Lng, first.Lat)
	}
	b.WriteString("))")
	return b.String(), nil
}
