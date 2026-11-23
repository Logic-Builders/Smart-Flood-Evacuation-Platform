# Flood Evacuation Backend

Go API for the Smart Flood Evacuation Platform. **Stack:** Go, Gin, PostgreSQL + PostGIS.

## What it does

- Finds the cheapest road route between two points (A\* over the imported OpenStreetMap network), avoiding
  closed roads and penalising risky ones.
- Keeps hazard state: admin flood zones, dam downstream alerts and approved citizen reports.
- Serves the clients (mobile app, web app, admin dashboard) over a JSON REST API.

## Layout

```
cmd/api/                  entry point: wiring, routes, server, `api migrate`
config/                   environment-based configuration and validation
database/                 schema: numbered SQL migrations (embedded) + the runner
  migrations/             0001_baseline.sql, 0002_road_network.sql, ...
  seeds/demo.sql          optional demo data (never applied automatically)
  reset.sql               DESTRUCTIVE: wipe the schema
internal/
  domain/                 entities: RoadSegment, FloodZone, Dam, HazardReport, ...
  application/            services
    routing/              cached road network, risk weights, route search
    floodzones/ dams/     hazard sources; both re-derive road conditions
    reports/              submit / approve / reject / archive workflow
    weather/ floodhub/    weather entries; optional Google Flood Hub poller
  infrastructure/         PostGIS repositories, external adapters
  interfaces/             HTTP handlers, middleware (auth, CORS, limits), DTOs
pkg/                      graph (A* / Dijkstra), geo, jwt
```

## Run

```bash
# database + schema + roads (from the repository root)
docker compose up -d db migrate roads-import

# the API (development mode allows the built-in dev login admin / admin123)
cd backend/app
APP_ENV=development go run ./cmd/api
```

Check `http://localhost:8080/health`: it reports the database and how many road segments are loaded.

## Configuration (environment variables)

| Variable | Default | Meaning |
|---|---|---|
| `APP_ENV` | `production` | `development` allows the built-in dev secrets; anything else is strict |
| `DATABASE_URL` | local Postgres | connection string |
| `JWT_SECRET` | dev default | required (32+ chars, not a placeholder) outside development |
| `ADMIN_USERNAME` / `ADMIN_PASSWORD` | `admin` / dev default | the single admin account |
| `CORS_ORIGIN` | `*` | one origin, a comma-separated list, or `*` |
| `PORT` | `8080` | listen port |
| `AUTO_MIGRATE` | `true` | apply pending migrations at start |
| `ROUTE_MAX_SNAP_KM` | `3` | farthest a point may be from a road before it is rejected as outside the covered area |
| `ROUTE_SPEED_KMH` | `30` | speed used for the estimated travel time |
| `TRUSTED_PROXIES` | loopback + private ranges | proxies whose `X-Forwarded-For` is trusted for rate limiting |
| `GOOGLE_FLOOD_HUB_API_KEY` | empty | enables the (untested) Flood Hub poller |

## Database migrations

The schema is owned by `database/migrations/`. The API applies pending migrations at start, or run
`api migrate` (docker compose has a `migrate` service) to apply them and exit.

- Add a change as the **next numbered file** (`0003_add_something.sql`). Numbers start at 0001 and have no gaps.
- **Never edit a migration that has been released.** The runner stores a checksum of every applied file and
  refuses to start if one changed.
- A database created before migrations existed is adopted at version 1 without re-running it, then brought up
  to date. Take a backup before running against a database you care about.
- Migrations never drop data. `database/reset.sql` is the separate, explicit way to start over.

## Routing in one paragraph

A road costs `length_km x (1 + flood_risk + 4 x hazard)`, times 5 when its condition is HIGH_RISK. Because every
factor is at least 1, the cost is never below the straight-line distance, which keeps the A\* heuristic
admissible, so the route found is the cheapest one. Blocked roads are skipped; if that leaves no route (for
example the person is inside a closed area) the search is repeated allowing closed roads at a heavy penalty and
the response is flagged `crosses_blocked`. Road conditions are always derived from every active flood zone and
dam alert together, so clearing one hazard never reopens a road another still closes; a background pass runs
every minute so expired zones reopen their roads.

## API

| Method | Path | Notes |
|---|---|---|
| GET | `/health` | database and road-network status |
| POST | `/auth/login` | admin login, returns `{token, role}` |
| POST / GET | `/api/v1/route` | body `{start_lat,start_lng,end_lat,end_lng}` (GET: query parameters or `start`/`goal` node ids) |
| GET | `/api/v1/network` | roads for map display (one entry per road, with its condition) |
| GET | `/api/v1/flood-zones`, `/dams`, `/weather` | public data |
| POST | `/api/v1/reports` | submit a hazard report (rate limited) |
| GET | `/api/v1/reports/active` | approved, unexpired reports |
| GET | `/api/v1/admin/reports/pending` | admin |
| PATCH | `/api/v1/admin/reports/:id/approve`, `/reject`, `/archive` | admin |
| POST / PATCH | `/api/v1/admin/flood-zones`, `/flood-zones/:id/deactivate` | admin |
| POST / PATCH | `/api/v1/admin/dams`, `/dams/:id` | admin |
| POST / DELETE | `/api/v1/admin/dams/:id/alert` | admin |
| POST | `/api/v1/admin/weather` | admin |

Responses use `{"success": true, "data": ...}` or `{"success": false, "error": "..."}`.

## Tests

```bash
go test ./...                       # unit tests (no database needed)

# database-backed tests (need a PostGIS server; see the comments at the top of each file)
FLOOD_TEST_DATABASE_URL=... go test -tags realdb -run RealNetwork -v ./internal/application/routing/
FLOOD_TEST_ADMIN_URL=...    go test -tags realdb -v ./database/
```
