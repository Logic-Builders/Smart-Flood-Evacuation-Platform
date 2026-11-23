import React, { useEffect, useState } from 'react';
import {
  IconOverview, IconReports, IconWeather, IconDam, IconMap,
} from '../UI/Icons';
import { useAuth } from '../../context/AuthContext';
import styles from './SectionNav.module.css';

export const SectionNav = ({ activeTab, onTabChange }) => {
  const { api } = useAuth();
  const [pendingCount, setPendingCount] = useState(0);

  useEffect(() => {
    let cancelled = false;
    const fetchPendingCount = async () => {
      try {
        const pending = await api.getPendingReports();
        if (!cancelled) setPendingCount(pending.length);
      } catch {
        // leave count as-is on failure
      }
    };
    fetchPendingCount();
    const interval = setInterval(fetchPendingCount, 30000);
    return () => { cancelled = true; clearInterval(interval); };
  }, [api]);

  const navItems = [
    { id: 'overview', label: 'Overview', Icon: IconOverview },
    { id: 'reports', label: 'Citizen Reports', Icon: IconReports, badge: pendingCount || null },
    { id: 'weather', label: 'Weather Data', Icon: IconWeather },
    { id: 'dams', label: 'Dam Monitoring', Icon: IconDam },
    { id: 'map', label: 'Flood Map', Icon: IconMap },
  ];

  return (
    <nav className={styles.nav}>
      {navItems.map((item) => (
        <button
          key={item.id}
          className={`${styles.tab} ${activeTab === item.id ? styles.active : ''}`}
          onClick={() => onTabChange(item.id)}
        >
          <item.Icon className={styles.tabIcon} />
          <span>{item.label}</span>
          {item.badge && <span className={styles.count}>{item.badge}</span>}
        </button>
      ))}
    </nav>
  );
};
