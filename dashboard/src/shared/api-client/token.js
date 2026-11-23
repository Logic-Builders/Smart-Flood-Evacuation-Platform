// GENERATED FILE - do not edit here.
// Source: packages/api-client/src/token.js
// After changing the source, run: node scripts/sync-api-client.mjs

// The admin token is a JWT. Its expiry can be read without the secret, which lets an app
// drop a stale token instead of letting every request fail with 401.

export function tokenExpiryMs(token) {
  try {
    const part = String(token).split('.')[1].replace(/-/g, '+').replace(/_/g, '/');
    const payload = JSON.parse(atob(part));
    return typeof payload.exp === 'number' ? payload.exp * 1000 : 0;
  } catch {
    return 0;
  }
}

export function isTokenValid(token, now = Date.now()) {
  return Boolean(token) && tokenExpiryMs(token) > now;
}
