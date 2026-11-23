// GENERATED FILE - do not edit here.
// Source: packages/api-client/src/http.js
// After changing the source, run: node scripts/sync-api-client.mjs

import { ApiError } from './errors.js';

export const DEFAULT_TIMEOUT_MS = 15000;

/**
 * fetch with a deadline. Without one, a request to an unreachable or stalled server never
 * settles and the screen waits forever. Rejects with an ApiError of kind 'timeout' or 'network'.
 */
export async function fetchWithTimeout(fetchImpl, url, options = {}, timeoutMs = DEFAULT_TIMEOUT_MS) {
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), timeoutMs);
  try {
    return await fetchImpl(url, { ...options, signal: controller.signal });
  } catch (err) {
    if (err && err.name === 'AbortError') {
      throw new ApiError('The server took too long to respond', { kind: 'timeout' });
    }
    throw new ApiError('Cannot reach the server. Check your connection and try again.', { kind: 'network' });
  } finally {
    clearTimeout(timer);
  }
}
