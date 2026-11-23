import {
  BASE_URL, C, PROXIMITY_M,
} from '../constants/mapConstants';
import type {
  Coord, FloodZone, NavStep, RouteOption, RouteSegment,
} from '../constants/mapConstants';

// ─── AbortSignal polyfill ─────────────────────────────────────────────────────

export function abortAfter(ms: number): AbortSignal {
  const ctrl = new AbortController();
  const id   = setTimeout(() => ctrl.abort(), ms);
  ctrl.signal.addEventListener('abort', () => clearTimeout(id));
  return ctrl.signal;
}

// ─── Geometry helpers ─────────────────────────────────────────────────────────

export function pointInPolygon(pt: Coord, polygon: Coord[]): boolean {
  const { latitude: py, longitude: px } = pt;
  let inside = false;
  for (let i = 0, j = polygon.length - 1; i < polygon.length; j = i++) {
    const { latitude: yi, longitude: xi } = polygon[i];
    const { latitude: yj, longitude: xj } = polygon[j];
    if ((yi > py) !== (yj > py) && px < ((xj - xi) * (py - yi)) / (yj - yi) + xi)
      inside = !inside;
  }
  return inside;
}

export function distM(a: Coord, b: Coord): number {
  const R = 6_371_000;
  const dLat = ((b.latitude  - a.latitude)  * Math.PI) / 180;
  const dLon = ((b.longitude - a.longitude) * Math.PI) / 180;
  const s = Math.sin(dLat / 2) ** 2 +
    Math.cos((a.latitude * Math.PI) / 180) *
    Math.cos((b.latitude * Math.PI) / 180) *
    Math.sin(dLon / 2) ** 2;
  return R * 2 * Math.atan2(Math.sqrt(s), Math.sqrt(1 - s));
}

export function minDistToZone(pt: Coord, zone: FloodZone): number {
  return Math.min(...zone.boundary.coordinates.map(c => distM(pt, c)));
}

export function routeIntersectsZones(coords: Coord[], zones: FloodZone[]): FloodZone[] {
  const hits = new Map<string, FloodZone>();
  for (const pt of coords)
    for (const z of zones)
      if (z.severity !== 'NORMAL' && !hits.has(z.id) && pointInPolygon(pt, z.boundary.coordinates))
        hits.set(z.id, z);
  return Array.from(hits.values());
}

export function colorSegments(coords: Coord[], zones: FloodZone[]): RouteSegment[] {
  if (coords.length < 2) return [];
  const segs: RouteSegment[] = [];
  const riskOrder: Record<string, number> = { safe: 0, watch: 1, warning: 2, extreme: 3 };
  for (let i = 0; i < coords.length - 1; i++) {
    const mid: Coord = {
      latitude:  (coords[i].latitude  + coords[i + 1].latitude)  / 2,
      longitude: (coords[i].longitude + coords[i + 1].longitude) / 2,
    };
    let risk: RouteSegment['risk'] = 'safe';
    for (const z of zones) {
      if (z.severity === 'NORMAL') continue;
      const r = z.severity.toLowerCase() as RouteSegment['risk'];
      if (pointInPolygon(mid, z.boundary.coordinates) || minDistToZone(mid, z) < PROXIMITY_M)
        if (riskOrder[r] > riskOrder[risk]) risk = r;
    }
    if (segs.length && segs[segs.length - 1].risk === risk)
      segs[segs.length - 1].coords.push(coords[i + 1]);
    else
      segs.push({ coords: [coords[i], coords[i + 1]], risk });
  }
  return segs;
}

// ─── Geocoding ────────────────────────────────────────────────────────────────

// Resolves typed text with the same service that supplies the search
// suggestions (OpenStreetMap Nominatim), so a place the user picked from the
// list always resolves to the position they saw. Returns null when not found.
export async function geocodeText(text: string): Promise<Coord | null> {
  try {
    const r = await fetch(
      `https://nominatim.openstreetmap.org/search?format=json&q=${encodeURIComponent(text)}&countrycodes=lk&limit=1`,
      { signal: abortAfter(8000) },
    );
    if (!r.ok) return null;
    const data = await r.json();
    if (Array.isArray(data) && data.length) {
      const lat = parseFloat(data[0].lat), lon = parseFloat(data[0].lon);
      if (Number.isFinite(lat) && Number.isFinite(lon)) return { latitude: lat, longitude: lon };
    }
  } catch { /* fall back to the device geocoder */ }
  return null;
}

// ─── Backend routing ──────────────────────────────────────────────────────────
//
// The route shown is exactly the one the backend computed (A* over the real,
// hazard-weighted road network). There is no third-party routing service and no
// client-side guessing: if the backend cannot produce a route, the user is told
// why instead of being shown something that was never checked for hazards.

export class RouteError extends Error {}

type BackendRoute = {
  coordinates: [number, number][];   // [lat, lng] polyline following the roads
  distance_m: number;
  eta_s: number;
  crosses_blocked: boolean;
  blocked_segments: number;
  warning?: string;
};

function describeFailure(status: number, serverMessage?: string): string {
  switch (status) {
    case 400: return serverMessage ?? 'The route request was not valid.';
    case 404: return 'No route could be found between these two points.';
    case 422: return serverMessage ?? 'That location is outside the area covered by the routing system.';
    case 429: return 'Too many requests. Please wait a moment and try again.';
    case 503: return 'The routing service is temporarily unavailable. Please try again shortly.';
    default:  return 'The routing service returned an error. Please try again.';
  }
}

export async function fetchBackendRoute(start: Coord, end: Coord): Promise<BackendRoute> {
  let res: Response;
  try {
    res = await fetch(`${BASE_URL}/api/v1/route`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        start_lat: start.latitude, start_lng: start.longitude,
        end_lat: end.latitude, end_lng: end.longitude,
      }),
      signal: abortAfter(15_000),
    });
  } catch {
    throw new RouteError('Cannot reach the routing server. Check your connection and try again.');
  }
  let json: any = null;
  try { json = await res.json(); } catch { /* body was not JSON */ }
  if (!res.ok || !json?.success || !json.data?.coordinates?.length) {
    throw new RouteError(describeFailure(res.status, json?.error));
  }
  return json.data as BackendRoute;
}

const toRad = (d: number) => (d * Math.PI) / 180;

function bearing(a: Coord, b: Coord): number {
  const y = Math.sin(toRad(b.longitude - a.longitude)) * Math.cos(toRad(b.latitude));
  const x = Math.cos(toRad(a.latitude)) * Math.sin(toRad(b.latitude)) -
    Math.sin(toRad(a.latitude)) * Math.cos(toRad(b.latitude)) * Math.cos(toRad(b.longitude - a.longitude));
  return (Math.atan2(y, x) * 180 / Math.PI + 360) % 360;
}

function turnModifier(delta: number): string {
  const side = delta > 0 ? 'right' : 'left';
  const a = Math.abs(delta);
  if (a < 60)  return `slight ${side}`;
  if (a > 135) return `sharp ${side}`;
  return side;
}

const TURN_THRESHOLD_DEG = 40;
const MIN_STEP_M         = 25;

// The backend returns the road geometry but no spoken instructions, so simple
// turn-by-turn steps are derived from the polyline: one step wherever the road
// bends by more than TURN_THRESHOLD_DEG (ignoring bends closer than MIN_STEP_M).
export function buildStepsFromPolyline(coords: Coord[], secondsPerMeter: number): NavStep[] {
  if (coords.length < 2) return [];
  type Mark = { idx: number; type: string; modifier?: string };
  const marks: Mark[] = [{ idx: 0, type: 'depart' }];
  let distSinceMark = 0;

  for (let i = 1; i < coords.length - 1; i++) {
    distSinceMark += distM(coords[i - 1], coords[i]);
    if (distSinceMark < MIN_STEP_M) continue;
    const bIn  = bearing(coords[i - 1], coords[i]);
    const bOut = bearing(coords[i], coords[i + 1]);
    const delta = ((bOut - bIn + 540) % 360) - 180;
    if (Math.abs(delta) >= TURN_THRESHOLD_DEG) {
      marks.push({ idx: i, type: 'turn', modifier: turnModifier(delta) });
      distSinceMark = 0;
    }
  }
  marks.push({ idx: coords.length - 1, type: 'arrive' });

  return marks.map((m, k) => {
    const nextIdx = k + 1 < marks.length ? marks[k + 1].idx : m.idx;
    let dist = 0;
    for (let i = m.idx; i < nextIdx; i++) dist += distM(coords[i], coords[i + 1]);
    const c = coords[m.idx];
    return {
      maneuver: { type: m.type, modifier: m.modifier, location: [c.longitude, c.latitude] as [number, number] },
      name: '',
      distance: dist,
      duration: dist * secondsPerMeter,
    };
  });
}

export async function buildSafeRoute(
  start: Coord, end: Coord, zones: FloodZone[],
): Promise<{ safest: RouteOption }> {
  const data = await fetchBackendRoute(start, end);
  const coords: Coord[] = data.coordinates.map(([lat, lng]) => ({ latitude: lat, longitude: lng }));
  const hits = routeIntersectsZones(coords, zones);
  const secondsPerMeter = data.distance_m > 0 ? data.eta_s / data.distance_m : 0;

  return {
    safest: {
      label: 'Recommended route',
      tag: 'safest',
      color: data.crosses_blocked ? C.error : C.secondary,
      coords,
      segments: colorSegments(coords, zones),
      steps: buildStepsFromPolyline(coords, secondsPerMeter),
      distance: data.distance_m,
      duration: data.eta_s,
      zonesHit: hits.map(z => z.gauge_id || z.id),
      detoured: false,
      crossesBlocked: data.crosses_blocked,
      warning: data.warning,
    },
  };
}

// ─── Instruction builder ──────────────────────────────────────────────────────

export function buildInstruction(step: NavStep): string {
  if (step.maneuver.instruction) return step.maneuver.instruction;
  const road     = step.name ? `onto ${step.name}` : '';
  const modifier = step.maneuver.modifier ?? '';
  const type     = step.maneuver.type ?? '';
  switch (type) {
    case 'depart':          return step.name ? `Head ${modifier || 'forward'} on ${step.name}` : 'Depart';
    case 'arrive':          return 'You have arrived at your destination';
    case 'turn': {
      const dir = modifier.replace(/-/g, ' ');
      return road ? `Turn ${dir} ${road}` : `Turn ${dir || ''}`;
    }
    case 'new name':
    case 'continue':        return step.name ? `Continue onto ${step.name}` : 'Continue straight';
    case 'merge':           return step.name ? `Merge ${modifier || ''} onto ${step.name}`.trim() : 'Merge';
    case 'on ramp':         return step.name ? `Take the ramp onto ${step.name}` : 'Take the ramp';
    case 'off ramp':        return step.name ? `Take the exit onto ${step.name}` : 'Take the exit';
    case 'fork':            return modifier?.includes('left') ? `Keep left${road ? ' ' + road : ''}` : `Keep right${road ? ' ' + road : ''}`;
    case 'end of road':     return modifier?.includes('left') ? 'Turn left at end of road' : 'Turn right at end of road';
    case 'roundabout':
    case 'rotary': {
      const exit = (step as any).maneuver?.exit;
      return exit ? `At the roundabout, take exit ${exit}${step.name ? ' onto ' + step.name : ''}` : 'Enter the roundabout';
    }
    case 'roundabout turn': return modifier ? `At the roundabout, turn ${modifier}` : 'Continue through roundabout';
    case 'notification':    return step.name ? `Continue on ${step.name}` : 'Continue';
    default:
      if (modifier && step.name) return `${modifier.replace(/-/g, ' ')} onto ${step.name}`;
      if (modifier)  return modifier.replace(/-/g, ' ');
      if (step.name) return `Continue on ${step.name}`;
      return 'Continue straight';
  }
}

// ─── Formatters ───────────────────────────────────────────────────────────────

export const fmtDist = (m: number) => m >= 1000 ? `${(m / 1000).toFixed(1)} km` : `${Math.round(m)} m`;
export const fmtTime = (s: number) => {
  const h = Math.floor(s / 3600), m = Math.floor((s % 3600) / 60);
  return h > 0 ? `${h}h ${m}m` : `${m} min`;
};
export const sevColor = (n: number) => n >= 5 ? C.error : n >= 4 ? C.warning : n >= 3 ? C.tertiary : C.secondary;
