import React, { useEffect, useState } from 'react';
import { IconWarning } from '../UI/Icons';
import { useAuth } from '../../context/AuthContext';
import styles from './Overview.module.css';

const damDot = (dam) => {
  if (dam.downstream_alert) return 'crit';
  return dam.risk_ratio >= 0.85 ? 'warn' : 'safe';
};

const sevClass = (n) => (n >= 4 ? 'crit' : n === 3 ? 'warn' : 'watch');
const zoneDot = (severity) => (severity === 'EXTREME' ? 'crit' : severity === 'WARNING' ? 'warn' : 'watch');

const timeAgo = (isoString) => {
  if (!isoString) return '—';
  const diffMs = Date.now() - new Date(isoString).getTime();
  const mins = Math.floor(diffMs / 60000);
  if (mins < 1) return 'just now';
  if (mins < 60) return `${mins} min ago`;
  const hours = Math.floor(mins / 60);
  const rem = mins % 60;
  return `${hours}h ${rem.toString().padStart(2, '0')}m ago`;
};

export const Overview = ({ onTabChange }) => {
  const { api } = useAuth();
  const [pendingReports, setPendingReports] = useState([]);
  const [zones, setZones] = useState([]);
  const [dams, setDams] = useState([]);
  const [loadError, setLoadError] = useState(false);
  const [lastSynced, setLastSynced] = useState(null);

  useEffect(() => {
    let cancelled = false;

    const load = async () => {
      try {
        const [pending, zoneList, damList] = await Promise.all([
          api.getPendingReports(),
          api.getFloodZones(),
          api.getDams(),
        ]);
        if (cancelled) return;
        setPendingReports(pending);
        setZones(zoneList);
        setDams(damList);
        setLoadError(false);
        setLastSynced(new Date());
      } catch (err) {
        // keep the previous numbers, but say they may be out of date
        if (!cancelled && err.status !== 401) setLoadError(true);
      }
    };

    load();
    const interval = setInterval(load, 30000);
    return () => { cancelled = true; clearInterval(interval); };
  }, [api]);

  const worstZone = zones.find((z) => z.severity === 'EXTREME') || zones.find((z) => z.severity === 'WARNING');
  const extremeCount = zones.filter((z) => z.severity === 'EXTREME').length;

  const stats = [
    {
      label: 'Active Flood Zones', value: zones.length, stripe: zones.length ? 'crit' : 'neutral',
      sub: extremeCount ? `${extremeCount} extreme` : 'none extreme',
    },
    {
      label: 'Pending Reports', value: pendingReports.length, stripe: pendingReports.length ? 'warn' : 'neutral',
      sub: 'awaiting review',
    },
    {
      label: 'Dams Under Alert', value: dams.filter((d) => d.downstream_alert).length,
      stripe: dams.some((d) => d.downstream_alert) ? 'crit' : 'neutral', sub: 'downstream risk marked',
    },
    { label: 'Dams Monitored', value: dams.length, stripe: 'safe', sub: 'stations' },
  ];

  return (
    <div className={styles.overview}>
      <div className={styles.pageHeading}>
        <h1>Situational Overview</h1>
        <span className={styles.updated}>
          {loadError ? 'Server unreachable — figures may be out of date' : lastSynced ? `Last synced ${lastSynced.toLocaleTimeString()}` : 'Syncing…'}
        </span>
      </div>

      {worstZone ? (
        <div className={styles.advisory}>
          <IconWarning className={styles.advisoryIcon} />
          <div>
            <div className={styles.advisoryTitle}>FLOOD {worstZone.severity} — {worstZone.gauge_id}</div>
            <div className={styles.advisoryDesc}>
              {zones.length} zone{zones.length === 1 ? '' : 's'} currently active. Review the flood map for full extent.
            </div>
          </div>
        </div>
      ) : (
        <div className={`${styles.advisory} ${styles.calm}`}>
          <IconWarning className={styles.advisoryIcon} />
          <div>
            <div className={styles.advisoryTitle}>No active flood warnings</div>
            <div className={styles.advisoryDesc}>All monitored zones are currently within normal range.</div>
          </div>
        </div>
      )}

      <div className={styles.statGrid}>
        {stats.map((stat) => (
          <div key={stat.label} className={styles.statPanel}>
            <div className={styles.statLabel}>{stat.label}</div>
            <div className={styles.statValueRow}>
              <span className={`${styles.statValue} ${styles[stat.stripe]}`}>{stat.value}</span>
              <span className={styles.statSub}>{stat.sub}</span>
            </div>
            <div className={`${styles.stripe} ${styles[stat.stripe]}`}></div>
          </div>
        ))}
      </div>

      <div className={styles.cols}>
        <div className={styles.panel}>
          <div className={styles.panelHead}>
            <h2>Recent Citizen Reports</h2>
            <button className={styles.link} onClick={() => onTabChange('reports')}>Review all →</button>
          </div>
          <table className={styles.reportsTable}>
            <thead>
              <tr><th>Type</th><th>Severity</th><th>Location</th><th>Submitted</th></tr>
            </thead>
            <tbody>
              {pendingReports.length === 0 ? (
                <tr><td colSpan={4} className={styles.emptyRow}>No pending reports.</td></tr>
              ) : (
                pendingReports.slice(0, 5).map((r) => (
                  <tr key={r.id}>
                    <td className={styles.rtype}>{r.report_type}</td>
                    <td><span className={`${styles.sevChip} ${styles[sevClass(r.severity)]}`}>SEV {r.severity}</span></td>
                    <td className={styles.coord}>{r.location?.latitude?.toFixed(4)}, {r.location?.longitude?.toFixed(4)}</td>
                    <td className={styles.time}>{timeAgo(r.submitted_at)}</td>
                  </tr>
                ))
              )}
            </tbody>
          </table>
        </div>

        <div className={styles.sideCol}>
          <div className={styles.panel}>
            <div className={styles.panelHead}>
              <h2>Flood Risk Zones</h2>
              <button className={styles.link} onClick={() => onTabChange('map')}>View map →</button>
            </div>
            <div className={styles.statusList}>
              {zones.length === 0 ? (
                <div className={styles.emptyState}>No active zones.</div>
              ) : (
                zones.map((z) => (
                  <div key={z.id} className={styles.statusRow}>
                    <div className={`${styles.statusDot} ${styles[zoneDot(z.severity)]}`}></div>
                    <div className={styles.statusName}>{z.gauge_id || z.id}</div>
                    <div className={styles.statusMeta}>{z.severity}</div>
                  </div>
                ))
              )}
            </div>
          </div>

          <div className={styles.panel}>
            <div className={styles.panelHead}>
              <h2>Dam Monitoring</h2>
              <button className={styles.link} onClick={() => onTabChange('dams')}>Details →</button>
            </div>
            <div className={styles.statusList}>
              {dams.length === 0 ? (
                <div className={styles.emptyState}>No dam stations registered.</div>
              ) : (
                dams.map((d) => (
                  <div key={d.id} className={styles.statusRow}>
                    <div className={`${styles.statusDot} ${styles[damDot(d)]}`}></div>
                    <div className={styles.statusName}>{d.name}</div>
                    <div className={styles.statusMeta}>{d.downstream_alert ? 'ALERT' : `${Math.round((d.risk_ratio || 0) * 100)}%`}</div>
                  </div>
                ))
              )}
            </div>
          </div>
        </div>
      </div>

      <div className={styles.legend}>
        <span>Severity key:</span>
        <span className={styles.legendItem}><span className={`${styles.sw} ${styles.crit}`}></span>Critical / Extreme</span>
        <span className={styles.legendItem}><span className={`${styles.sw} ${styles.warn}`}></span>Warning</span>
        <span className={styles.legendItem}><span className={`${styles.sw} ${styles.watch}`}></span>Watch</span>
        <span className={styles.legendItem}><span className={`${styles.sw} ${styles.safe}`}></span>Normal / Resolved</span>
      </div>
    </div>
  );
};
