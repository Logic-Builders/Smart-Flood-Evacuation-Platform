-- OPTIONAL demo data. Never applied automatically.
--   psql "$DATABASE_URL" -f backend/app/database/seeds/demo.sql
-- Loads one demo shelter (Kelaniya) and one demo dam station. Real deployments
-- should load their own shelters and dams instead.

INSERT INTO flood_system.shelters (
    name, shelter_type, location, capacity, has_medical, has_food, has_water
)
VALUES (
    'Kelaniya University Safe Zone',
    'university',
    ST_SetSRID(ST_MakePoint(79.9208, 7.0008), 4326),
    500,
    TRUE,
    TRUE,
    TRUE
);

-- alert_level_m must be < minor_flood_level_m < major_flood_level_m (enforced by CHECK)
INSERT INTO flood_system.dam_stations (
    station_name, river_name, location, alert_level_m, minor_flood_level_m, major_flood_level_m, gate_status
)
VALUES (
    'Rajanganaya Dam',
    'Malwathu Oya',
    ST_SetSRID(ST_MakePoint(80.3972, 8.3881), 4326),
    12.5,
    15.0,
    18.0,
    'CLOSED'::dam_gate_status
);
