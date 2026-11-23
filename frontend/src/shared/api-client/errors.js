// GENERATED FILE - do not edit here.
// Source: packages/api-client/src/errors.js
// After changing the source, run: node scripts/sync-api-client.mjs

export const SESSION_EXPIRED_MESSAGE = 'Your session has expired. Please sign in again.';

/**
 * Every failed API call rejects with an ApiError.
 *
 *   kind 'http'    the server answered with an error (status = the HTTP status)
 *   kind 'network' the server could not be reached (status 0)
 *   kind 'timeout' the server did not answer in time (status 0)
 *
 * `message` is always safe to show to a person.
 */
export class ApiError extends Error {
  constructor(message, { status = 0, kind = 'http', body = null } = {}) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
    this.kind = kind;
    this.body = body;
  }
}

/** A message to show for any caught error. */
export function errorMessage(error, fallback = 'Request failed') {
  if (error instanceof ApiError) return error.message;
  return fallback;
}
