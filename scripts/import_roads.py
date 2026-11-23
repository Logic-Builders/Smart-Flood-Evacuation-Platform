#!/usr/bin/env python3
"""Import the road network from OpenStreetMap into PostGIS.

Every directed edge OpenStreetMap/osmnx produces becomes one road_segments row,
and every intersection becomes one road_nodes row. Ids are derived from OSM ids
(UUIDv5), so re-importing the same data gives the same ids and never breaks
anything that stored one.

Typical use
    python import_roads.py --if-empty        # first start: import only if no roads yet
    python import_roads.py --replace --yes   # wipe the road network and re-import it

Downloads are cached in --cache-dir (default: <repo>/cache). With a warm cache
the import works offline.

Environment: DATABASE_URL (default: local development database).
Exit status is non-zero if the import fails or the result fails the checks.
"""
import argparse
import os
import sys
import time
import uuid

import networkx as nx
import osmnx as ox
import psycopg2
from psycopg2.extras import execute_values

DEFAULT_PLACE = "Ampara District, Eastern Province, Sri Lanka"
DEFAULT_DATABASE_URL = "postgres://postgres:password@localhost:5432/flood_evacuation?sslmode=disable"
HERE = os.path.dirname(os.path.abspath(__file__))
REPO_ROOT = os.path.dirname(HERE)

# Fixed namespace: the same OSM node/edge always maps to the same UUID.
NAMESPACE = uuid.UUID("6f1d8c52-4b0e-4c8a-9f43-5e7a2d9b1c10")

# The import is rejected if less of the network than this is mutually reachable.
MIN_ROUTABLE_FRACTION = 0.95


def first(value):
    """osmnx stores some attributes as lists when several OSM ways were merged."""
    if isinstance(value, (list, tuple)):
        return first(value[0]) if value else None
    if value != value:  # NaN
        return None
    return value


def node_uuid(osm_id):
    return str(uuid.uuid5(NAMESPACE, f"node:{osm_id}"))


def edge_uuid(u, v, key):
    return str(uuid.uuid5(NAMESPACE, f"edge:{u}:{v}:{key}"))


def build_rows(graph):
    """Turn an osmnx graph into node rows and directed segment rows."""
    nodes, edges = ox.graph_to_gdfs(graph)

    node_rows = [
        (node_uuid(osm_id), int(osm_id), float(row.x), float(row.y))
        for osm_id, row in nodes.iterrows()
    ]

    segment_rows = []
    for (u, v, key), row in edges.iterrows():
        geom = row.geometry
        x0, y0 = geom.coords[0]
        x1, y1 = geom.coords[-1]
        # osmnx draws every edge from u to v; make sure of it, because routing
        # relies on start_point being the u end.
        nu, nv = nodes.loc[u], nodes.loc[v]
        if (x0 - nu.x) ** 2 + (y0 - nu.y) ** 2 > (x0 - nv.x) ** 2 + (y0 - nv.y) ** 2:
            geom = type(geom)(list(geom.coords)[::-1])
        length = row.get("length")
        segment_rows.append((
            edge_uuid(u, v, key),
            first(row.get("name")),
            first(row.get("osmid")),
            geom.wkt,
            float(nu.x), float(nu.y),
            float(nv.x), float(nv.y),
            float(length) if length == length and length is not None else 0.0,
            first(row.get("highway")),
            # Rows are directed, so "one way" here means "no reverse edge is
            # implied": the opposite direction, if allowed, is its own row.
            True,
            node_uuid(u),
            node_uuid(v),
        ))
    return node_rows, segment_rows


def routable_fraction(graph):
    """Share of nodes inside the largest strongly connected component."""
    biggest = max((len(c) for c in nx.strongly_connected_components(graph)), default=0)
    return biggest / max(graph.number_of_nodes(), 1)


def connect_with_retry(url, attempts=30, delay=2.0):
    """The database container may still be finishing its first-run setup."""
    for attempt in range(1, attempts + 1):
        try:
            return psycopg2.connect(url)
        except psycopg2.OperationalError as exc:
            if attempt == attempts:
                raise
            print(f"Database not ready yet ({attempt}/{attempts}): {str(exc).splitlines()[0]}")
            time.sleep(delay)


def run(args):
    ox.settings.cache_folder = args.cache_dir
    ox.settings.use_cache = True
    ox.settings.log_console = False

    conn = connect_with_retry(args.database_url)
    conn.autocommit = False
    try:
        with conn.cursor() as cur:
            # The schema is owned by the API's migrations; this script only fills the tables.
            cur.execute("SELECT to_regclass('flood_system.road_nodes') IS NOT NULL "
                        "AND to_regclass('flood_system.road_segments') IS NOT NULL")
            if not cur.fetchone()[0]:
                print("The database schema has not been created yet. Apply the migrations first:\n"
                      "  docker compose run --rm migrate      (or start the API once)", file=sys.stderr)
                conn.rollback()
                return 5
            # leftovers of the old demo data (rows without nodes can never be routed)
            cur.execute("DELETE FROM flood_system.road_segments WHERE start_node_id IS NULL OR end_node_id IS NULL")
            cur.execute("SELECT COUNT(*) FROM flood_system.road_segments")
            existing = cur.fetchone()[0]

            if existing and args.if_empty:
                print(f"Road network already present ({existing} segments); nothing to do.")
                conn.commit()
                return 0
            if existing and not args.replace:
                print(f"{existing} road segments already exist. Use --replace --yes to wipe and re-import, "
                      "or --if-empty to skip.", file=sys.stderr)
                conn.rollback()
                return 2
            if existing and not args.yes:
                print("--replace deletes the current road network. Add --yes to confirm.", file=sys.stderr)
                conn.rollback()
                return 2

        print(f"Loading road network for {args.place!r} (cache: {args.cache_dir}) ...")
        graph = ox.graph_from_place(args.place, network_type="drive")
        node_rows, segment_rows = build_rows(graph)
        fraction = routable_fraction(graph)
        print(f"Network: {len(node_rows)} intersections, {len(segment_rows)} directed road segments, "
              f"{fraction:.1%} mutually reachable.")
        if fraction < MIN_ROUTABLE_FRACTION:
            print(f"Refusing to import: only {fraction:.1%} of the network is mutually reachable "
                  f"(need {MIN_ROUTABLE_FRACTION:.0%}).", file=sys.stderr)
            conn.rollback()
            return 3

        with conn.cursor() as cur:
            if existing:
                print(f"Removing {existing} existing segments ...")
                cur.execute("DELETE FROM flood_system.road_segments")
            cur.execute("DELETE FROM flood_system.road_nodes")

            execute_values(
                cur,
                "INSERT INTO flood_system.road_nodes (node_id, osm_id, geom) VALUES %s",
                node_rows,
                template="(%s, %s, ST_SetSRID(ST_MakePoint(%s, %s), 4326))",
                page_size=2000,
            )
            execute_values(
                cur,
                """INSERT INTO flood_system.road_segments
                   (segment_id, road_name, osm_id, geometry, start_point, end_point,
                    length_meters, road_type, is_one_way, start_node_id, end_node_id)
                   VALUES %s""",
                segment_rows,
                template="""(%s, %s, %s, ST_SetSRID(ST_GeomFromText(%s), 4326),
                             ST_SetSRID(ST_MakePoint(%s, %s), 4326),
                             ST_SetSRID(ST_MakePoint(%s, %s), 4326),
                             %s, %s, %s, %s, %s)""",
                page_size=2000,
            )

            # Verify what actually landed in the database.
            cur.execute("SELECT COUNT(*) FROM flood_system.road_segments")
            seg_count = cur.fetchone()[0]
            cur.execute("SELECT COUNT(*) FROM flood_system.road_nodes")
            node_count = cur.fetchone()[0]
            cur.execute("""SELECT COUNT(*) FROM flood_system.road_segments
                           WHERE start_node_id IS NULL OR end_node_id IS NULL""")
            orphans = cur.fetchone()[0]
            cur.execute("SELECT COUNT(*) FROM flood_system.road_segments WHERE COALESCE(length_meters, 0) <= 0")
            zero_length = cur.fetchone()[0]

        problems = []
        if seg_count != len(segment_rows):
            problems.append(f"expected {len(segment_rows)} segments, database has {seg_count}")
        if node_count != len(node_rows):
            problems.append(f"expected {len(node_rows)} nodes, database has {node_count}")
        if orphans:
            problems.append(f"{orphans} segments are not linked to both of their nodes")
        if zero_length > len(segment_rows) * 0.01:
            problems.append(f"{zero_length} segments have no length")
        if problems:
            print("Import verification failed, rolling back:\n  - " + "\n  - ".join(problems), file=sys.stderr)
            conn.rollback()
            return 4

        conn.commit()
        print(f"Imported {seg_count} segments and {node_count} nodes. All checks passed.")
        return 0
    except Exception as exc:  # noqa: BLE001 - report and fail the run
        conn.rollback()
        print(f"Import failed: {exc}", file=sys.stderr)
        return 1
    finally:
        conn.close()


def main():
    p = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    p.add_argument("--place", default=DEFAULT_PLACE)
    p.add_argument("--cache-dir", default=os.path.join(REPO_ROOT, "cache"))
    p.add_argument("--database-url", default=os.environ.get("DATABASE_URL", DEFAULT_DATABASE_URL))
    p.add_argument("--if-empty", action="store_true", help="do nothing if a road network is already imported")
    p.add_argument("--replace", action="store_true", help="replace an existing road network (needs --yes)")
    p.add_argument("--yes", action="store_true", help="confirm destructive --replace")
    sys.exit(run(p.parse_args()))


if __name__ == "__main__":
    main()
