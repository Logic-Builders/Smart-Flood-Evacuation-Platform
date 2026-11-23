import React, {
  createContext, useState, useContext, useCallback, useEffect, useMemo, useRef,
} from 'react';
import { BASE_URL } from '../config';
import {
  ApiError, SESSION_EXPIRED_MESSAGE, createApiClient, isTokenValid, tokenExpiryMs,
} from '../shared/api-client';

const AuthContext = createContext();

const TOKEN_KEY = 'floodguard.token';
const USER_KEY = 'floodguard.user';

// sessionStorage keeps an admin signed in across a page refresh but not across closing the
// tab, and never reaches other sites. Every access is guarded because storage can be
// unavailable (private mode, blocked site data).
const readStored = (key) => {
  try { return sessionStorage.getItem(key); } catch { return null; }
};
const writeStored = (key, value) => {
  try {
    if (value) sessionStorage.setItem(key, value); else sessionStorage.removeItem(key);
  } catch { /* storage unavailable: the session just won't survive a refresh */ }
};
const readValidToken = () => {
  const token = readStored(TOKEN_KEY);
  if (token && isTokenValid(token)) return token;
  writeStored(TOKEN_KEY, null);
  return null;
};

export const AuthProvider = ({ children }) => {
  const [token, setToken] = useState(readValidToken);
  const [currentUser, setCurrentUser] = useState(() => (readValidToken() ? readStored(USER_KEY) : null));
  const [error, setError] = useState('');

  // The API client is created once; it reads the current token and sign-out handler through
  // refs so it never has to be rebuilt (and pages can depend on it safely).
  const tokenRef = useRef(token);
  tokenRef.current = token;

  // logout can be used directly as an onClick handler, so ignore anything that is not a
  // message string (React passes the click event).
  const logout = useCallback((message) => {
    writeStored(TOKEN_KEY, null);
    writeStored(USER_KEY, null);
    tokenRef.current = null;
    setToken(null);
    setCurrentUser(null);
    setError(typeof message === 'string' ? message : '');
  }, []);
  const logoutRef = useRef(logout);
  logoutRef.current = logout;

  const api = useMemo(() => createApiClient({
    baseUrl: BASE_URL,
    getToken: () => tokenRef.current,
    // an expired or invalid token signs the admin out, so it can never look like "no data"
    onUnauthorized: () => logoutRef.current(SESSION_EXPIRED_MESSAGE),
  }), []);

  // Sign out when the token expires instead of letting every request fail.
  useEffect(() => {
    if (!token) return undefined;
    const remaining = tokenExpiryMs(token) - Date.now();
    if (remaining <= 0) {
      logout(SESSION_EXPIRED_MESSAGE);
      return undefined;
    }
    const id = setTimeout(() => logout(SESSION_EXPIRED_MESSAGE), Math.min(remaining, 2 ** 31 - 1));
    return () => clearTimeout(id);
  }, [token, logout]);

  // The backend has a single env-configured admin account (username + password).
  const login = useCallback(async (username, password) => {
    setError('');
    try {
      const data = await api.login(username, password);
      if (!data || !data.token) {
        setError('Sign in failed');
        return false;
      }
      writeStored(TOKEN_KEY, data.token);
      writeStored(USER_KEY, username);
      tokenRef.current = data.token;
      setToken(data.token);
      setCurrentUser(username);
      return true;
    } catch (err) {
      setError(
        err instanceof ApiError && err.status === 429
          ? 'Too many attempts. Please wait a minute and try again.'
          : err instanceof ApiError ? err.message : 'Sign in failed',
      );
      return false;
    }
  }, [api]);

  const value = useMemo(() => ({
    isAuthenticated: Boolean(token),
    currentUser,
    token,
    error,
    login,
    logout,
    api,
  }), [token, currentUser, error, login, logout, api]);

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
};

export const useAuth = () => {
  const context = useContext(AuthContext);
  if (!context) {
    throw new Error('useAuth must be used within AuthProvider');
  }
  return context;
};
