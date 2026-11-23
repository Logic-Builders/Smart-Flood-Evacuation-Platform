-- DESTRUCTIVE: wipes the whole flood_system schema and its types.
-- After running this, start the API (or run `api migrate`) to rebuild the schema from scratch.
DROP SCHEMA IF EXISTS flood_system CASCADE;
DROP TYPE IF EXISTS flood_severity CASCADE;
DROP TYPE IF EXISTS report_type CASCADE;
DROP TYPE IF EXISTS report_status CASCADE;
DROP TYPE IF EXISTS user_role CASCADE;
DROP TYPE IF EXISTS road_condition CASCADE;
DROP TYPE IF EXISTS dam_gate_status CASCADE;
DROP TYPE IF EXISTS route_type CASCADE;
DROP TYPE IF EXISTS alert_type CASCADE;
DROP TYPE IF EXISTS delivery_channel CASCADE;
DROP TYPE IF EXISTS delivery_status CASCADE;
-- forget the migration history so the next start rebuilds the schema
DROP TABLE IF EXISTS public.flood_schema_migrations;
