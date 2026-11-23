// GENERATED FILE - do not edit here.
// Source: packages/api-client/src/client.js
// After changing the source, run: node scripts/sync-api-client.mjs

import { ApiError, SESSION_EXPIRED_MESSAGE } from './errors.js';
import { fetchWithTimeout, DEFAULT_TIMEOUT_MS } from './http.js';

/**
 * Client for the Flood Evacuation API, shared by the web apps.
 *
 * @param {object}   options
 * @param {string}   [options.baseUrl]        '' means same origin (behind the nginx proxy)
 * @param {() => (string|null|undefined)} [options.getToken]  current admin token, if signed in
 * @param {() => void} [options.onUnauthorized] called when the server rejects the admin token (401)
 * @param {number}   [options.timeoutMs]      per-request deadline
 * @param {typeof fetch} [options.fetchImpl]  override fetch (tests)
 *
 * Methods resolve with the response's `data` payload (login resolves with `{ token, role }`)
 * and reject with an ApiError.
 */
export function createApiClient({
  baseUrl = '',
  getToken = () => null,
  onUnauthorized = () => {},
  timeoutMs = DEFAULT_TIMEOUT_MS,
  fetchImpl = (...args) => fetch(...args),
} = {}) {
  /**
   * @param {string} path
   * @param {{method?: string, body?: unknown, admin?: boolean, raw?: boolean}} [opts]
   *   admin: send the admin token and treat 401 as an expired session
   *   raw:   resolve with the whole JSON body instead of body.data
   */
  async function request(path, { method = 'GET', body, admin = false, raw = false } = {}) {
    const headers = {};
    if (body !== undefined) headers['Content-Type'] = 'application/json';
    const token = admin ? getToken() : null;
    if (token) headers.Authorization = `Bearer ${token}`;

    const response = await fetchWithTimeout(
      fetchImpl,
      `${baseUrl}${path}`,
      { method, headers, body: body === undefined ? undefined : JSON.stringify(body) },
      timeoutMs,
    );

    if (admin && response.status === 401) {
      onUnauthorized();
      throw new ApiError(SESSION_EXPIRED_MESSAGE, { status: 401, kind: 'http' });
    }

    let json = null;
    try {
      json = await response.json();
    } catch {
      /* the body was not JSON (for example a proxy error page) */
    }
    if (!response.ok || (json && json.success === false)) {
      throw new ApiError((json && json.error) || `Request failed (${response.status})`, {
        status: response.status,
        kind: 'http',
        body: json,
      });
    }
    return raw ? json : json ? json.data : null;
  }

  const enc = encodeURIComponent;

  return {
    request,

    // ----- authentication
    /** Resolves with { token, role }. */
    login: (username, password) => request('/auth/login', { method: 'POST', body: { username, password }, raw: true }),

    // ----- public
    getRoute: (start, end) =>
      request('/api/v1/route', {
        method: 'POST',
        body: { start_lat: start.lat, start_lng: start.lng, end_lat: end.lat, end_lng: end.lng },
      }),
    getNetwork: () => request('/api/v1/network'),
    getFloodZones: async () => (await request('/api/v1/flood-zones')).zones || [],
    getActiveReports: async () => (await request('/api/v1/reports/active')).reports || [],
    getDams: async () => (await request('/api/v1/dams')).dams || [],
    getWeather: async () => (await request('/api/v1/weather')).readings || [],
    submitReport: (report) => request('/api/v1/reports', { method: 'POST', body: report }),

    // ----- admin (need the admin token)
    getPendingReports: async () => (await request('/api/v1/admin/reports/pending', { admin: true })).reports || [],
    approveReport: (id) => request(`/api/v1/admin/reports/${enc(id)}/approve`, { method: 'PATCH', admin: true }),
    rejectReport: (id) => request(`/api/v1/admin/reports/${enc(id)}/reject`, { method: 'PATCH', admin: true }),
    archiveReport: (id) => request(`/api/v1/admin/reports/${enc(id)}/archive`, { method: 'PATCH', admin: true }),

    createFloodZone: (zone) => request('/api/v1/admin/flood-zones', { method: 'POST', body: zone, admin: true }),
    deactivateFloodZone: (id) =>
      request(`/api/v1/admin/flood-zones/${enc(id)}/deactivate`, { method: 'PATCH', admin: true }),

    createDam: (dam) => request('/api/v1/admin/dams', { method: 'POST', body: dam, admin: true }),
    updateDam: (id, dam) => request(`/api/v1/admin/dams/${enc(id)}`, { method: 'PATCH', body: dam, admin: true }),
    setDamAlert: (id, radiusKm) =>
      request(`/api/v1/admin/dams/${enc(id)}/alert`, { method: 'POST', body: { radius_km: radiusKm }, admin: true }),
    clearDamAlert: (id) => request(`/api/v1/admin/dams/${enc(id)}/alert`, { method: 'DELETE', admin: true }),

    recordWeather: (reading) => request('/api/v1/admin/weather', { method: 'POST', body: reading, admin: true }),
  };
}
