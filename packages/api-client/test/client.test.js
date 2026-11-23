import { describe, expect, test, vi } from 'vitest';
import {
  ApiError, createApiClient, errorMessage, isTokenValid, tokenExpiryMs, SESSION_EXPIRED_MESSAGE,
} from '../src/index.js';

const reply = (status, body) => ({ ok: status >= 200 && status < 300, status, json: async () => body });

function fakeFetch(handler) {
  const calls = [];
  const fn = async (url, options = {}) => {
    calls.push({ url, ...options });
    return handler(url, options, calls.length);
  };
  fn.calls = calls;
  return fn;
}

const jwt = (payload) => {
  const b64 = (o) => Buffer.from(JSON.stringify(o)).toString('base64url');
  return `${b64({ alg: 'HS256' })}.${b64(payload)}.signature`;
};

describe('requests', () => {
  test('resolves with the data payload and sends JSON bodies', async () => {
    const f = fakeFetch(() => reply(200, { success: true, data: { id: 'r1' } }));
    const api = createApiClient({ baseUrl: 'http://api', fetchImpl: f });
    const out = await api.submitReport({ latitude: 7, longitude: 81 });
    expect(out).toEqual({ id: 'r1' });
    expect(f.calls[0].url).toBe('http://api/api/v1/reports');
    expect(f.calls[0].headers['Content-Type']).toBe('application/json');
    expect(JSON.parse(f.calls[0].body)).toEqual({ latitude: 7, longitude: 81 });
  });

  test('public calls never send the admin token, admin calls do', async () => {
    const f = fakeFetch(() => reply(200, { success: true, data: { reports: [], zones: [] } }));
    const api = createApiClient({ getToken: () => 'secret-token', fetchImpl: f });
    await api.getFloodZones();
    await api.getPendingReports();
    expect(f.calls[0].headers.Authorization).toBeUndefined();
    expect(f.calls[1].headers.Authorization).toBe('Bearer secret-token');
  });

  test('list endpoints give an empty array when the server returns no list', async () => {
    const api = createApiClient({ fetchImpl: fakeFetch(() => reply(200, { success: true, data: {} })) });
    expect(await api.getFloodZones()).toEqual([]);
    expect(await api.getActiveReports()).toEqual([]);
    expect(await api.getDams()).toEqual([]);
    expect(await api.getWeather()).toEqual([]);
    expect(await api.getPendingReports()).toEqual([]);
  });

  test('login resolves with the raw {token, role} body', async () => {
    const f = fakeFetch(() => reply(200, { success: true, token: 't', role: 'ADMIN' }));
    const api = createApiClient({ fetchImpl: f });
    expect(await api.login('admin', 'pw')).toMatchObject({ token: 't', role: 'ADMIN' });
    expect(JSON.parse(f.calls[0].body)).toEqual({ username: 'admin', password: 'pw' });
  });
});

describe('errors', () => {
  test('uses the server message for HTTP errors', async () => {
    const api = createApiClient({ fetchImpl: fakeFetch(() => reply(422, { success: false, error: 'outside the covered area' })) });
    const err = await api.getRoute({ lat: 1, lng: 2 }, { lat: 3, lng: 4 }).catch((e) => e);
    expect(err).toBeInstanceOf(ApiError);
    expect(err).toMatchObject({ status: 422, kind: 'http', message: 'outside the covered area' });
  });

  test('a non-JSON reply (proxy error page) still gives a readable error', async () => {
    const f = fakeFetch(() => ({ ok: false, status: 502, json: async () => { throw new Error('<html>'); } }));
    const err = await createApiClient({ fetchImpl: f }).getNetwork().catch((e) => e);
    expect(err).toMatchObject({ status: 502, message: 'Request failed (502)' });
  });

  test('success:false is an error even with a 200', async () => {
    const f = fakeFetch(() => reply(200, { success: false, error: 'nope' }));
    await expect(createApiClient({ fetchImpl: f }).getNetwork()).rejects.toThrow('nope');
  });

  test('a network failure is reported as such', async () => {
    const f = async () => { throw new TypeError('Failed to fetch'); };
    const err = await createApiClient({ fetchImpl: f }).getNetwork().catch((e) => e);
    expect(err).toMatchObject({ kind: 'network', status: 0 });
    expect(err.message).toMatch(/Cannot reach the server/);
  });

  test('a stalled server times out instead of hanging forever', async () => {
    const f = (url, { signal }) => new Promise((_, reject) => {
      signal.addEventListener('abort', () => reject(Object.assign(new Error('aborted'), { name: 'AbortError' })));
    });
    const started = Date.now();
    const err = await createApiClient({ fetchImpl: f, timeoutMs: 30 }).getNetwork().catch((e) => e);
    expect(err).toMatchObject({ kind: 'timeout' });
    expect(Date.now() - started).toBeLessThan(2000);
  });

  test('errorMessage only trusts ApiError messages', () => {
    expect(errorMessage(new ApiError('shown'))).toBe('shown');
    expect(errorMessage(new Error('internal detail'), 'fallback')).toBe('fallback');
    expect(errorMessage('weird', 'fallback')).toBe('fallback');
  });
});

describe('session handling', () => {
  test('a 401 on an admin call signs out once and reports an expired session', async () => {
    const onUnauthorized = vi.fn();
    const f = fakeFetch(() => reply(401, { success: false, error: 'invalid or expired token' }));
    const api = createApiClient({ getToken: () => 'old', onUnauthorized, fetchImpl: f });
    const err = await api.getPendingReports().catch((e) => e);
    expect(onUnauthorized).toHaveBeenCalledTimes(1);
    expect(err).toMatchObject({ status: 401, message: SESSION_EXPIRED_MESSAGE });
  });

  test('a 401 on login (wrong password) is NOT treated as an expired session', async () => {
    const onUnauthorized = vi.fn();
    const f = fakeFetch(() => reply(401, { success: false, error: 'invalid credentials' }));
    const api = createApiClient({ onUnauthorized, fetchImpl: f });
    const err = await api.login('admin', 'wrong').catch((e) => e);
    expect(onUnauthorized).not.toHaveBeenCalled();
    expect(err.message).toBe('invalid credentials');
  });
});

describe('token helpers', () => {
  test('reads the expiry from a JWT', () => {
    const exp = Math.floor(Date.now() / 1000) + 3600;
    expect(tokenExpiryMs(jwt({ exp }))).toBe(exp * 1000);
    expect(isTokenValid(jwt({ exp }))).toBe(true);
  });
  test('rejects expired, malformed and missing tokens', () => {
    expect(isTokenValid(jwt({ exp: Math.floor(Date.now() / 1000) - 5 }))).toBe(false);
    expect(isTokenValid('not-a-jwt')).toBe(false);
    expect(isTokenValid(jwt({ no: 'exp' }))).toBe(false);
    expect(isTokenValid('')).toBe(false);
    expect(isTokenValid(null)).toBe(false);
  });
});

describe('endpoints', () => {
  const id = 'abc-123';
  const cases = [
    ['getRoute', [{ lat: 1, lng: 2 }, { lat: 3, lng: 4 }], 'POST', '/api/v1/route', { start_lat: 1, start_lng: 2, end_lat: 3, end_lng: 4 }],
    ['getNetwork', [], 'GET', '/api/v1/network'],
    ['getFloodZones', [], 'GET', '/api/v1/flood-zones'],
    ['getActiveReports', [], 'GET', '/api/v1/reports/active'],
    ['getDams', [], 'GET', '/api/v1/dams'],
    ['getWeather', [], 'GET', '/api/v1/weather'],
    ['getPendingReports', [], 'GET', '/api/v1/admin/reports/pending'],
    ['approveReport', [id], 'PATCH', `/api/v1/admin/reports/${id}/approve`],
    ['rejectReport', [id], 'PATCH', `/api/v1/admin/reports/${id}/reject`],
    ['archiveReport', [id], 'PATCH', `/api/v1/admin/reports/${id}/archive`],
    ['createFloodZone', [{ severity: 'WARNING' }], 'POST', '/api/v1/admin/flood-zones', { severity: 'WARNING' }],
    ['deactivateFloodZone', [id], 'PATCH', `/api/v1/admin/flood-zones/${id}/deactivate`],
    ['createDam', [{ name: 'D' }], 'POST', '/api/v1/admin/dams', { name: 'D' }],
    ['updateDam', [id, { name: 'D2' }], 'PATCH', `/api/v1/admin/dams/${id}`, { name: 'D2' }],
    ['setDamAlert', [id, 12], 'POST', `/api/v1/admin/dams/${id}/alert`, { radius_km: 12 }],
    ['clearDamAlert', [id], 'DELETE', `/api/v1/admin/dams/${id}/alert`],
    ['recordWeather', [{ rainfall_mm: 5 }], 'POST', '/api/v1/admin/weather', { rainfall_mm: 5 }],
  ];

  test.each(cases)('%s calls the right method and path', async (name, args, method, path, body) => {
    const f = fakeFetch(() => reply(200, { success: true, data: {} }));
    const api = createApiClient({ baseUrl: 'http://x', getToken: () => 'tok', fetchImpl: f });
    await api[name](...args);
    expect(f.calls[0].method).toBe(method);
    expect(f.calls[0].url).toBe(`http://x${path}`);
    if (body) expect(JSON.parse(f.calls[0].body)).toEqual(body);
  });

  test('ids are URL-encoded', async () => {
    const f = fakeFetch(() => reply(200, { success: true, data: {} }));
    await createApiClient({ fetchImpl: f }).approveReport('a/b c');
    expect(f.calls[0].url).toBe('/api/v1/admin/reports/a%2Fb%20c/approve');
  });
});
