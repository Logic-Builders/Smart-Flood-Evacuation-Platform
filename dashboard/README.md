# FloodGuard Dashboard

Admin portal for the Smart Flood Evacuation Platform (React + Vite). Authorities review citizen reports, manage
flood zones, dam alerts and weather data, and watch the live map.

## Scripts

| Command | What it does |
|---|---|
| `npm run dev` (or `npm start`) | dev server on http://localhost:3000 |
| `npm run build` | production build into `build/` |
| `npm test` | unit tests (Vitest + Testing Library) |

## Configuration

The API address comes from `VITE_API_URL` (the old name `REACT_APP_API_URL` is still honoured, so existing
hosting settings keep working).

| Value | Meaning |
|---|---|
| not set (development) | `http://localhost:8080` |
| empty string | same origin: used behind the nginx proxy in Docker |
| a URL | that API |

Put local overrides in `.env.local` (see `.env.example`). Note that a `.env` file with `REACT_APP_API_URL`
pointing at a deployed server makes `npm run dev` talk to that server; set `VITE_API_URL=http://localhost:8080`
to use a local API instead.

## Structure

```
src/
  context/        AuthContext (session + API client), ToastContext
  shared/api-client/   GENERATED copy of packages/api-client (do not edit here)
  components/
    Auth/ Layout/ Pages/ UI/
  config.js       API base URL
```

## The API client

All requests go through the shared client in `src/shared/api-client/` (also used by the web frontend): timeouts,
a clear error for every failure, and automatic sign-out when the server rejects the admin token. Edit the single
source in `packages/api-client/src/`, then run `node scripts/sync-api-client.mjs` from the repository root; its
tests fail if a copy has drifted.
