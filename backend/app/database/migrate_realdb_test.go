//go:build realdb

package database

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// These tests need a PostGIS server where the given user may create databases:
//
//	docker run -d --name floodmig-pg -e POSTGRES_PASSWORD=pw -p 55433:5432 postgis/postgis:16-3.4
//	FLOOD_TEST_ADMIN_URL="postgres://postgres:pw@127.0.0.1:55433/postgres?sslmode=disable" \
//	  go test -tags realdb -v ./database/
//
// Every test works in its own throwaway database and drops it afterwards.

func adminURL(t *testing.T) string {
	t.Helper()
	u := os.Getenv("FLOOD_TEST_ADMIN_URL")
	if u == "" {
		t.Skip("FLOOD_TEST_ADMIN_URL not set")
	}
	return u
}

func withDB(base, name string) string {
	u, err := url.Parse(base)
	if err != nil {
		panic(err)
	}
	u.Path = "/" + name
	return u.String()
}

// newDB creates an empty database with PostGIS and returns a pool to it.
func newDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	admin := adminURL(t)
	ctx := context.Background()
	name := fmt.Sprintf("floodmig_%d", time.Now().UnixNano())

	ap, err := pgxpool.New(ctx, admin)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ap.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		ap.Close()
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, withDB(admin, name))
	if err != nil {
		ap.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Close()
		_, _ = ap.Exec(ctx, "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
		ap.Close()
	})
	return pool
}

func count(t *testing.T, pool *pgxpool.Pool, query string) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), query).Scan(&n); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return n
}

func TestFreshDatabaseGetsEverythingAndRerunIsANoOp(t *testing.T) {
	pool := newDB(t)
	ctx := context.Background()

	ran, err := Migrate(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	if len(ran) != 2 || ran[0] != 1 || ran[1] != 2 {
		t.Fatalf("expected versions [1 2] on a fresh database, got %v", ran)
	}
	for _, table := range []string{"road_segments", "road_nodes", "hazard_reports", "flood_risk_zones", "dam_stations", "shelters", "users"} {
		if n := count(t, pool, fmt.Sprintf("SELECT CASE WHEN to_regclass('flood_system.%s') IS NULL THEN 0 ELSE 1 END", table)); n != 1 {
			t.Errorf("table flood_system.%s was not created", table)
		}
	}
	if n := count(t, pool, "SELECT COUNT(*) FROM flood_system.users WHERE user_id = '00000000-0000-0000-0000-000000000099'"); n != 1 {
		t.Error("the anonymous reporter row (needed to accept public reports) is missing")
	}

	again, err := Migrate(ctx, pool)
	if err != nil || len(again) != 0 {
		t.Fatalf("second run must do nothing, got %v err=%v", again, err)
	}
	if n := count(t, pool, "SELECT COUNT(*) FROM public.flood_schema_migrations"); n != 2 {
		t.Fatalf("expected 2 recorded migrations, got %d", n)
	}
}

func readTestdata(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// legacyDB builds a database exactly as deployments looked before migrations existed:
// the old database.sql plus the old manual node-id scripts, with some real data in it.
func legacyDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool := newDB(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, readTestdata(t, "legacy_v0_schema.sql")); err != nil {
		t.Fatalf("legacy schema: %v", err)
	}
	if _, err := pool.Exec(ctx, readTestdata(t, "legacy_road_scripts.sql")); err != nil {
		t.Fatalf("legacy road scripts: %v", err)
	}
	// user data that must survive: a hazard report and a road with a node
	if _, err := pool.Exec(ctx, `
		INSERT INTO flood_system.hazard_reports (reporter_id, report_type, status, location, severity, description)
		VALUES ('00000000-0000-0000-0000-000000000099', 'BLOCKED_ROAD', 'APPROVED',
		        ST_SetSRID(ST_MakePoint(81.67, 7.29), 4326), 4, 'legacy report');
		INSERT INTO flood_system.road_segments (road_name, osm_id, geometry, start_point, end_point, length_meters)
		VALUES ('Legacy Rd', 111, ST_GeomFromText('LINESTRING(81.67 7.29, 81.68 7.29)', 4326),
		        ST_SetSRID(ST_MakePoint(81.67, 7.29), 4326), ST_SetSRID(ST_MakePoint(81.68, 7.29), 4326), 1100);
	`); err != nil {
		t.Fatalf("legacy data: %v", err)
	}
	return pool
}

func TestExistingDatabaseIsAdoptedNotRebuilt(t *testing.T) {
	pool := legacyDB(t)
	ctx := context.Background()
	reportsBefore := count(t, pool, "SELECT COUNT(*) FROM flood_system.hazard_reports")
	segmentsBefore := count(t, pool, "SELECT COUNT(*) FROM flood_system.road_segments")
	usersBefore := count(t, pool, "SELECT COUNT(*) FROM flood_system.users")

	ran, err := Migrate(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	if len(ran) != 1 || ran[0] != 2 {
		t.Fatalf("version 1 must be adopted, not re-run: only 2 should apply, got %v", ran)
	}
	if n := count(t, pool, "SELECT COUNT(*) FROM public.flood_schema_migrations WHERE version = 1"); n != 1 {
		t.Fatal("the baseline was not recorded as adopted")
	}

	// nothing was lost
	if got := count(t, pool, "SELECT COUNT(*) FROM flood_system.hazard_reports"); got != reportsBefore {
		t.Errorf("hazard reports: %d before, %d after", reportsBefore, got)
	}
	if got := count(t, pool, "SELECT COUNT(*) FROM flood_system.road_segments"); got != segmentsBefore {
		t.Errorf("road segments: %d before, %d after", segmentsBefore, got)
	}
	if got := count(t, pool, "SELECT COUNT(*) FROM flood_system.users"); got != usersBefore {
		t.Errorf("users: %d before, %d after", usersBefore, got)
	}

	// and the road schema now matches the current shape
	if n := count(t, pool, "SELECT COUNT(*) FROM information_schema.columns WHERE table_schema='flood_system' AND table_name='road_nodes' AND column_name='osm_id'"); n != 1 {
		t.Error("road_nodes.osm_id was not added")
	}
	// many directed segments share one OSM way, so osm_id must no longer be unique
	if _, err := pool.Exec(ctx, `
		INSERT INTO flood_system.road_segments (road_name, osm_id, geometry, start_point, end_point, length_meters)
		VALUES ('Second part of the same way', 111, ST_GeomFromText('LINESTRING(81.68 7.29, 81.69 7.29)', 4326),
		        ST_SetSRID(ST_MakePoint(81.68, 7.29), 4326), ST_SetSRID(ST_MakePoint(81.69, 7.29), 4326), 1100)`); err != nil {
		t.Errorf("osm_id is still unique: %v", err)
	}
}

func shape(t *testing.T, pool *pgxpool.Pool) []string {
	t.Helper()
	ctx := context.Background()
	var out []string
	rows, err := pool.Query(ctx, `
		SELECT 'col ' || table_name || '.' || column_name || ' ' || data_type
		FROM information_schema.columns WHERE table_schema = 'flood_system'
		UNION ALL
		SELECT 'constraint ' || conrelid::regclass::text || ' ' || conname
		FROM pg_constraint WHERE connamespace = 'flood_system'::regnamespace`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

func TestAdoptedDatabaseMatchesAFreshOne(t *testing.T) {
	fresh := newDB(t)
	if _, err := Migrate(context.Background(), fresh); err != nil {
		t.Fatal(err)
	}
	legacy := legacyDB(t)
	if _, err := Migrate(context.Background(), legacy); err != nil {
		t.Fatal(err)
	}

	a, b := shape(t, fresh), shape(t, legacy)
	inA, inB := map[string]bool{}, map[string]bool{}
	for _, s := range a {
		inA[s] = true
	}
	for _, s := range b {
		inB[s] = true
	}
	var diff []string
	for _, s := range a {
		if !inB[s] {
			diff = append(diff, "only in a fresh database:   "+s)
		}
	}
	for _, s := range b {
		if !inA[s] {
			diff = append(diff, "only in an adopted database: "+s)
		}
	}
	if len(diff) > 0 {
		t.Fatalf("adopted and fresh schemas differ:\n  %s", strings.Join(diff, "\n  "))
	}
}

func TestEditedMigrationIsRefused(t *testing.T) {
	pool := newDB(t)
	ctx := context.Background()
	if _, err := Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "UPDATE public.flood_schema_migrations SET checksum = repeat('0', 64) WHERE version = 2"); err != nil {
		t.Fatal(err)
	}
	_, err := Migrate(ctx, pool)
	if err == nil || !strings.Contains(err.Error(), "edited") {
		t.Fatalf("expected the edited-migration error, got %v", err)
	}
}

func TestNewerSchemaIsRefused(t *testing.T) {
	pool := newDB(t)
	ctx := context.Background()
	if _, err := Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO public.flood_schema_migrations (version, name, checksum) VALUES (99, '0099_from_the_future', 'x')"); err != nil {
		t.Fatal(err)
	}
	_, err := Migrate(ctx, pool)
	if err == nil || !strings.Contains(err.Error(), "does not know") {
		t.Fatalf("an older build must refuse a newer schema, got %v", err)
	}
}

func TestFailedMigrationLeavesNothingBehind(t *testing.T) {
	pool := newDB(t)
	ctx := context.Background()
	if _, err := Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	bad := []Migration{}
	real, _ := Load()
	bad = append(bad, real...)
	sql := "CREATE TABLE flood_system.half_done (id int); SELECT * FROM flood_system.table_that_does_not_exist;"
	bad = append(bad, Migration{Version: 3, Name: "0003_broken", SQL: sql, Checksum: Checksum(sql)})

	if _, err := apply(ctx, pool, bad); err == nil {
		t.Fatal("expected the broken migration to fail")
	}
	if n := count(t, pool, "SELECT CASE WHEN to_regclass('flood_system.half_done') IS NULL THEN 0 ELSE 1 END"); n != 0 {
		t.Error("a failed migration left a partial table behind")
	}
	if n := count(t, pool, "SELECT COUNT(*) FROM public.flood_schema_migrations WHERE version = 3"); n != 0 {
		t.Error("a failed migration was recorded as applied")
	}
}

func TestConcurrentStartsApplyEachMigrationOnce(t *testing.T) {
	pool := newDB(t)
	var wg sync.WaitGroup
	errs := make(chan error, 6)
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := Migrate(context.Background(), pool)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent migrate failed: %v", err)
		}
	}
	if n := count(t, pool, "SELECT COUNT(*) FROM public.flood_schema_migrations"); n != 2 {
		t.Fatalf("expected exactly 2 recorded migrations, got %d", n)
	}
}
