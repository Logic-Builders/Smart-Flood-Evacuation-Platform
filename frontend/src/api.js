import { createApiClient, errorMessage, isTokenValid } from './shared/api-client';

// Vite only exposes variables that start with VITE_. An explicitly empty value means
// "same origin" (an nginx proxy in front of the API).
const resolveBaseURL = () => {
  const configured = import.meta.env.VITE_API_URL;
  if (configured !== undefined) return configured;
  return import.meta.env.DEV ? 'http://localhost:8080' : '';
};

// The app tells this module which admin token is current and what to do when the server
// rejects it (so an expired session signs the admin out instead of failing silently).
let currentToken = '';
let unauthorizedHandler = null;

export function setAdminToken(token) {
  currentToken = token || '';
}
export function setUnauthorizedHandler(fn) {
  unauthorizedHandler = fn;
}

const client = createApiClient({
  baseUrl: resolveBaseURL(),
  getToken: () => currentToken,
  onUnauthorized: () => unauthorizedHandler && unauthorizedHandler(),
});

export { errorMessage, isTokenValid };

export const getNetwork = () => client.getNetwork();
export const getRoute = (start, end) => client.getRoute(start, end);
export const getActiveReports = () => client.getActiveReports();
export const submitReport = (report) => client.submitReport(report);
export const login = (username, password) => client.login(username, password);
export const getPendingReports = () => client.getPendingReports();
export const approveReport = (id) => client.approveReport(id);
export const rejectReport = (id) => client.rejectReport(id);
