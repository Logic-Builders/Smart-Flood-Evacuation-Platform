# Smart Flood Evacuation Platform

A full-stack system that routes people around flood risk in real time instead of just finding the shortest path — built by **Logic Builders** as our first full-stack project, as a semester project, for Ampara, Sri Lanka.

Admin-declared flood zones, dam downstream alerts and approved citizen hazard reports are combined into a live
risk layer over a real road network (about 16,000 intersections and 44,000 directed road segments for Ampara
District). Closed roads are skipped, risky roads cost more, and A* returns the cheapest route between two points.

## Repository structure

```
Smart-Flood-Evacuation-Platform/
|
|-- backend/app/                     Go API (clean architecture)
|   |-- cmd/api/main.go              entry point: wiring, routes, `api migrate`
|   |-- config/                      env-based config
|   |-- database/                    numbered SQL migrations (embedded) + runner
|   |-- internal/                    domain / application / infrastructure / interfaces
|   `-- pkg/                         graph (A*), geo, jwt
|
|-- dashboard/                       admin dashboard (React + Vite)
|-- frontend/                        public web app (React + Vite): route + report
|-- app/                             mobile app (React Native + Expo)
|-- packages/api-client/             single source of the API client used by the two web apps
|-- scripts/                         import_roads.py (OSM road import), sync-api-client.mjs
|-- cache/                           OpenStreetMap download cache (lets the road import run offline)
|-- docker-compose.yml               db + migrate + roads-import + api + web (dashboard behind nginx)
|-- .env.example
|-- DEPLOY.md                        Docker / VPS deployment
`-- MVP-RUN.md                       run everything locally
```

## System flow

```
Rainfall Data ─────────┐
Dam Water Level ───────┼──▶ Risk Evaluator ──▶ Combine Risk Layers
User Hazard Reports ────┤                              │
Flood Hub Gauges (opt.) ┘                              ▼
                                          Modify Graph Edge Weights
                                       (close blocked roads, penalize risky ones)
                                                        │
                                                        ▼
                                                     Run A*
                                                        │
                                                        ▼
                                              Return Safest Route
```

## Tech stack

| Layer | Tech |
|---|---|
| Backend API | Go, Gin, clean architecture (domain / application / infrastructure / interfaces) |
| Schema | numbered SQL migrations embedded in the API, applied automatically |
| Database | PostgreSQL + PostGIS |
| Web app | React + Vite |
| Admin dashboard | React + Vite (CSS Modules, Context API) |
| Shared code | `packages/api-client` copied into both web apps by `scripts/sync-api-client.mjs` |
| Mobile app | React Native (Expo) |
| Auth | JWT |
| Deployment | Docker Compose + nginx |

## API endpoints

See [backend/app/README.md](backend/app/README.md#api) for the full table. In short: public routes for routing, flood
zones, dams, weather and report submission; `/api/v1/admin/*` (JWT, admin role) for approving, rejecting and removing
reports and managing flood zones, dams and weather data.

## Running locally

See [MVP-RUN.md](MVP-RUN.md) for a local run (database in Docker, Go backend and Vite frontend on your machine) and [DEPLOY.md](DEPLOY.md) for the full Dockerized stack (Postgres/PostGIS + migrations + road import + API + dashboard behind nginx).

## Roadmap

- **Predictive flooding** — a Google Flood Hub gauge poller already exists (`internal/application/floodhub/`) and can auto-create flood zones from gauge data, but it's off by default and untested against the real API (no key was available while building it). Next: validate real watch points and ship it as the default prediction source instead of relying only on manual/reported risk.
- **Low-network resilience** — the app should stay usable when cellular connectivity drops during a disaster, which is often when it's needed most. Planned: P2P caching so devices near each other can share route and hazard data without a live connection to the server.

This was our first full-stack build, done from scratch as a semester project — feedback, comments, and ideas on what to improve or prioritize next are very welcome.
