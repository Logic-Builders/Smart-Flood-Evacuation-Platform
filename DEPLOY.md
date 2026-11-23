# Deploy

Dockerized stack: **Go API** + **PostGIS** (Postgres) + **nginx** (React dashboard + API proxy), plus two one-shot jobs:
**migrate** (schema) and **roads-import** (road network).

## Prerequisites

- [Docker Desktop](https://www.docker.com/products/docker-desktop/) installed and running (or Docker + Docker Compose on a server)
- Git repo cloned locally

## 1. Configure environment

From the **project root**:

```powershell
copy .env.example .env
```

Then edit `.env`. **The API refuses to start until you have replaced the placeholders:**

| Variable | Requirement |
|----------|-------------|
| `JWT_SECRET` | unique random string, at least 32 characters (for example `openssl rand -hex 32`) |
| `ADMIN_USERNAME` / `ADMIN_PASSWORD` | your admin login; password at least 8 characters, not a placeholder |
| `POSTGRES_PASSWORD` | the database password |

## 2. Build and run

```powershell
docker compose up --build -d
```

This starts:
- `db` - Postgres + PostGIS
- `migrate` - runs once: creates or updates the schema from the numbered migrations in `backend/app/database/migrations/` (safe to repeat; the API also does this when it starts)
- `roads-import` - runs once: loads the OpenStreetMap road network (about 16,000 intersections and 44,000
  directed road segments for Ampara District) if the database has none. It reads the committed `cache/` folder, so it
  works offline; without that cache it needs internet access on the first run.
- `api` - the Go backend. It starts after the import finishes
- `web` - the React dashboard (built static files served by nginx, which also reverse-proxies `/api/*`, `/auth/*`, `/health` to `api`)

Open: **http://localhost** (or `http://localhost:$WEB_PORT` if you changed `WEB_PORT`)

Check: **http://localhost/health** - it reports the database state and how many road segments are loaded.

## 3. Re-importing the road network

To wipe the road network and import it again (this removes the current roads):

```powershell
docker compose run --rm roads-import --replace --yes
```

Ids are derived from OpenStreetMap ids, so they are the same after every import.

## 4. Stop

```powershell
docker compose down
```

(Add `-v` to also delete the database volume - don't do this if you want to keep your data.)

To rebuild the database from scratch, run `backend/app/database/reset.sql` against it and start the stack again: the migrations recreate the schema.

### Keeping an existing database

If you already have a database volume with data (for example from the older compose file), create a `docker-compose.override.yml` next to `docker-compose.yml` (it is git-ignored) that points `db_data` at it, so a plain `docker compose up` keeps using it:

```yaml
volumes:
  db_data:
    external: true
    name: <your existing volume name>   # see `docker volume ls`
```

The API adopts such a database at migration version 1 without re-running it and then applies any newer migrations. **Back it up first** (`pg_dump`).

---

## How hazards and roads interact

Road conditions (passable / high risk / blocked) are always *derived* from everything currently active:
active flood zones (WARNING/EXTREME block, WATCH marks high risk) and dam downstream alerts (block). Clearing one
hazard only reopens a road if no other hazard still closes it. A background pass runs every minute so expired
zones reopen their roads. Approved `BLOCKED_ROAD` / `DAMAGED_BRIDGE` reports (severity 3+) close a road in route
calculations while they are active.

---

## Deploy to a VPS (DigitalOcean, Hetzner, etc.)

1. SSH into your server
2. Install Docker + Docker Compose
3. Clone the repo
4. Copy `.env.example` -> `.env` and set real secrets (see above)
5. Run `docker compose up --build -d`
6. Open port 80 in the firewall (`ufw allow 80`)
7. Visit `http://YOUR_SERVER_IP`

### Optional: HTTPS with Caddy (recommended)

Install [Caddy](https://caddyserver.com/) in front of Docker on port 80, or map Docker to another port and let Caddy proxy:

```
yourdomain.com {
    reverse_proxy localhost:80
}
```

Update `.env`:

```env
CORS_ORIGIN=https://yourdomain.com
```

---

## Mobile app

The Expo app isn't part of this Docker stack. Point `app/.env`'s `EXPO_PUBLIC_API_URL` at the API's public URL (a
phone cannot reach `localhost`) and rebuild/restart the app. Routes shown in the app come only from this backend.

---

## Deploy to split cloud services (alternative to a single VPS)

- **Database**: [Supabase](https://supabase.com) or [Neon](https://neon.tech) - both support PostGIS. Run
  the API once against it (or `api migrate`), which creates the schema, then load the roads:
  `python scripts/import_roads.py --database-url "<your connection string>"` (needs `pip install -r scripts/requirements.txt`). To use an existing hosted database, take a backup first; it is adopted at version 1 and brought up to date.
- **API**: [Render](https://render.com) or [Railway](https://railway.app) - deploy `backend/app` as a Dockerfile-based web service. Set `DATABASE_URL`, `JWT_SECRET`, `ADMIN_USERNAME`, `ADMIN_PASSWORD`, `APP_ENV=production`, and `CORS_ORIGIN` (your dashboard's URL).
- **Dashboard**: [Vercel](https://vercel.com) or [Netlify](https://netlify.com) - deploy `dashboard/` as a static site. Build command: `npm run build`, output dir: `build`. Set `VITE_API_URL` (the old name `REACT_APP_API_URL` still works) to your deployed API's URL (not empty - the nginx same-origin proxy only applies to the Docker path).

**Recommended for most cases:** a single VPS with `docker compose`.

---

## Architecture (Docker)

```
Browser -> nginx:80 (web)
            |-- /          -> React static files (dashboard/)
            |-- /api/*     -> proxy -> api:8080
            |-- /auth/*    -> proxy -> api:8080
            `-- /health    -> proxy -> api:8080
                                  |
                             api:8080 -> db:5432 (PostGIS)
                                  ^
                  roads-import (runs once, fills db)
```

The dashboard uses **same-origin** API calls in Docker (no CORS issues) - `VITE_API_URL` is built as an empty
string, so every request is a relative path nginx proxies through.

---

## Admin login

The admin account is whatever you set in `.env`:

| Variable | Meaning |
|----------|---------|
| `ADMIN_USERNAME` | login name |
| `ADMIN_PASSWORD` | login password (never commit it) |

There are no default credentials in a Docker/production deployment. For local development only, run the API with
`APP_ENV=development` to get the built-in `admin` / `admin123`.

---

## Troubleshooting

| Issue | Fix |
|-------|-----|
| `api` keeps restarting | Run `docker compose logs api`. Usually `JWT_SECRET` or `ADMIN_PASSWORD` in `.env` is still a placeholder |
| `migrate` failed | `docker compose logs migrate`. Typical causes: the database is unreachable, or a released migration file was edited (the message says which) |
| `roads-import` failed | `docker compose logs roads-import`. First run without the `cache/` folder needs internet access |
| Port 80 in use | Set `WEB_PORT=8081` in `.env` |
| `Cannot reach API` in UI | Ensure `docker compose ps` shows `api` and `web` healthy |
| Admin login fails | Check `ADMIN_USERNAME` / `ADMIN_PASSWORD` in `.env`, restart: `docker compose up -d --force-recreate` |
| "Too many attempts" | Login is limited to 10 tries per minute per client |
| `/health` says `degraded` | The road network is not loaded - run the road import (section 3) |
| Route request says "outside the covered area" | The point is more than `ROUTE_MAX_SNAP_KM` (default 3 km) from any imported road |
| Local dev without Docker | `cd backend/app && APP_ENV=development go run ./cmd/api` (needs local Postgres/PostGIS) + `cd dashboard && npm start` |
