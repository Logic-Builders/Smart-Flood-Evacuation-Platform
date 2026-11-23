import React, { useState } from 'react';
import { useAuth } from '../../context/AuthContext';
import styles from './LoginScreen.module.css';

export const LoginScreen = () => {
  const { login, error } = useAuth();
  const [email, setEmail] = useState('');
  const [password, setPassword] = useState('');
  const [isLoading, setIsLoading] = useState(false);

  const handleLogin = async () => {
    if (isLoading) return;
    setIsLoading(true);
    try {
      await login(email, password);
    } finally {
      setIsLoading(false);
    }
  };

  const handleKeyPress = (e) => {
    if (e.key === 'Enter') {
      handleLogin();
    }
  };

  return (
    <div className={styles.loginScreen}>
      <div className={styles.loginCard}>
        <div className={styles.loginLogo}>
          <div className={styles.icon}>FG</div>
          <div>
            <h1>FloodGuard</h1>
            <span>Evacuation Authority Portal</span>
          </div>
        </div>
        <div className={styles.loginLabel}>Username</div>
        <input
          className={styles.loginInput}
          type="text"
          placeholder="admin"
          value={email}
          onChange={(e) => setEmail(e.target.value)}
          onKeyDown={handleKeyPress}
          autoComplete="off"
        />
        <div className={styles.loginLabel}>Password</div>
        <input
          className={styles.loginInput}
          type="password"
          placeholder="••••••••"
          value={password}
          onChange={(e) => setPassword(e.target.value)}
          onKeyDown={handleKeyPress}
        />
        <button
          className={styles.loginBtn}
          onClick={handleLogin}
          disabled={isLoading}
        >
          {isLoading ? 'Authenticating...' : 'Authenticate →'}
        </button>
        <div className={styles.loginError}>{error}</div>
      </div>
    </div>
  );
};
