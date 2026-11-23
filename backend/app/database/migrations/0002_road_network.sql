-- Migration 2: road network schema (road_nodes, node links, non-unique osm_id).
--
-- Idempotent on purpose: a database created before migrations existed (by the old
-- database.sql plus the old node-id scripts) is adopted at version 1 and brought up
-- to the current road-network shape by this file. On a fresh database, which the
-- baseline already created in this shape, it changes nothing.

CREATE TABLE IF NOT EXISTS flood_system.road_nodes (
    node_id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    osm_id  BIGINT,
    geom    GEOMETRY(Point, 4326) NOT NULL
);
ALTER TABLE flood_system.road_nodes ADD COLUMN IF NOT EXISTS osm_id BIGINT;
DROP INDEX IF EXISTS flood_system.idx_road_nodes_geom_text;
CREATE INDEX IF NOT EXISTS idx_road_nodes_geom ON flood_system.road_nodes USING GIST (geom);

ALTER TABLE flood_system.road_segments
    ADD COLUMN IF NOT EXISTS start_node_id UUID,
    ADD COLUMN IF NOT EXISTS end_node_id   UUID;

-- Many directed segments share one OSM way, so osm_id must not be unique.
ALTER TABLE flood_system.road_segments DROP CONSTRAINT IF EXISTS road_segments_osm_id_key;

DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_start_node') THEN
        ALTER TABLE flood_system.road_segments
            ADD CONSTRAINT fk_start_node FOREIGN KEY (start_node_id)
            REFERENCES flood_system.road_nodes(node_id) ON DELETE SET NULL;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_end_node') THEN
        ALTER TABLE flood_system.road_segments
            ADD CONSTRAINT fk_end_node FOREIGN KEY (end_node_id)
            REFERENCES flood_system.road_nodes(node_id) ON DELETE SET NULL;
    END IF;
END $$;

CREATE INDEX IF NOT EXISTS idx_roads_osm_id     ON flood_system.road_segments(osm_id);
CREATE INDEX IF NOT EXISTS idx_roads_start_node ON flood_system.road_segments(start_node_id);
CREATE INDEX IF NOT EXISTS idx_roads_end_node   ON flood_system.road_segments(end_node_id);
