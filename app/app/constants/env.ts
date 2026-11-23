// Expo inlines EXPO_PUBLIC_* variables from app/.env at build time. Keep the
// default local dev URL generic so the app works across machines without a hardcoded LAN IP.
const configuredBaseUrl = process.env.EXPO_PUBLIC_API_URL;
export const BASE_URL = configuredBaseUrl ?? 'http://localhost:8080';
if (__DEV__) console.log('[env] BASE_URL =', BASE_URL);

// Required by Expo Router
export default {};