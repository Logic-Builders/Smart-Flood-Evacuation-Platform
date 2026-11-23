# Run locally (without Docker for the app itself)

## Prerequisites
- Go 1.25+
- Node.js 18+
- Docker Desktop (only to run the PostGIS database)

## 1. Start the database and load the road network

From the project root:

```powershell
docker compose up -d db roads-import
```

The `migrate` step creates or updates the schema, then `roads-import` loads the Ampara road network the first time (it reuses the committed `cache/`
folder, so no internet is needed) and does nothing on later runs. Wait for it to finish:

```powershell
docker compose logs roads-import
```

## 2. Start the backend (it also applies any pending database migrations)

```powershell
cd backend\app
$env:APP_ENV = "development"   # allows the built-in dev login: admin / admin123
go run .\cmd\api\main.go
```

API: http://localhost:8080 - check http://localhost:8080/health (it reports the size of the road network).

## 3. Start the web frontend (new terminal)

```powershell
cd frontend
npm install
npm run dev
```

App: http://localhost:5173 (or run `npm run build` and `npx serve dist -l 3000`).

## Demo flow
1. **Route tab** - pick start & end on the map, then *Find Safest Route*. The route, distance and time all come from the backend.
2. **Report tab** - pick a flooded location and submit a report.
3. **Admin tab** - log in and approve the report.
4. Go back to **Route** - approved hazards now affect the route. A *blocked road* report of severity 3+ closes the road outright.

## API endpoints
- `GET /health` (database and road-network status)
- `GET /api/v1/network`
- `POST /api/v1/route` `{ start_lat, start_lng, end_lat, end_lng }` (also `GET` with query parameters, or `start`/`goal` node ids)
- `POST /api/v1/reports`, `GET /api/v1/reports/active`
- `GET /api/v1/flood-zones`, `GET /api/v1/dams`, `GET /api/v1/weather`
- `POST /auth/login`
- Admin (Bearer token): `GET /api/v1/admin/reports/pending`, `PATCH .../reports/:id/approve|reject|archive`,
  `POST /api/v1/admin/flood-zones`, `PATCH .../flood-zones/:id/deactivate`, dam and weather endpoints

## Tests
```powershell
cd backend\app
go test ./...
```
