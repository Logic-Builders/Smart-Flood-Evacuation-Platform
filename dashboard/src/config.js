// API base URL.
//
// An explicitly EMPTY value means "same origin" (the nginx proxy used by Docker), so we
// use ?? rather than || and only fall back to localhost when the variable is not set at all.
// VITE_API_URL is the Vite name; REACT_APP_API_URL is still honoured because existing
// deployments set it.
const configured = import.meta.env.VITE_API_URL ?? import.meta.env.REACT_APP_API_URL;

export const BASE_URL = configured ?? (import.meta.env.DEV ? 'http://localhost:8080' : '');
