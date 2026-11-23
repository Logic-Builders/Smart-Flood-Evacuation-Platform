import { useCallback, useEffect, useRef, useState } from 'react';
import L from 'leaflet';
import 'leaflet/dist/leaflet.css';
import {
  getNetwork, getRoute, getActiveReports, submitReport,
  login, getPendingReports, approveReport, rejectReport,
  setUnauthorizedHandler, setAdminToken, errorMessage, isTokenValid,
} from './api';

const CENTER = [7.297, 81.672];

const startIcon = L.icon({
  iconUrl: 'https://raw.githubusercontent.com/pointhi/leaflet-color-markers/master/img/marker-icon-2x-green.png',
  shadowUrl: 'https://cdnjs.cloudflare.com/ajax/libs/leaflet/1.9.4/images/marker-shadow.png',
  iconSize: [25, 41], iconAnchor: [12, 41], popupAnchor: [1, -34], shadowSize: [41, 41],
});
const endIcon = L.icon({
  iconUrl: 'https://raw.githubusercontent.com/pointhi/leaflet-color-markers/master/img/marker-icon-2x-red.png',
  shadowUrl: 'https://cdnjs.cloudflare.com/ajax/libs/leaflet/1.9.4/images/marker-shadow.png',
  iconSize: [25, 41], iconAnchor: [12, 41], popupAnchor: [1, -34], shadowSize: [41, 41],
});

function FloodMap({ network, routeCoords, start, end, activeReports, pickMode, onPick }) {
  const mapRef = useRef(null);
  const mapInstance = useRef(null);
  const layersRef = useRef({ roads: [], route: null, start: null, end: null, hazards: [] });

  useEffect(() => {
    if (!mapRef.current || mapInstance.current) return;
    // There are thousands of road segments; the canvas renderer keeps panning smooth.
    mapInstance.current = L.map(mapRef.current, { preferCanvas: true }).setView(CENTER, 13);
    L.tileLayer('https://{s}.tile.openstreetmap.org/{z}/{x}/{y}.png', {
      attribution: '&copy; OpenStreetMap',
    }).addTo(mapInstance.current);

    return () => {
      mapInstance.current?.remove();
      mapInstance.current = null;
    };
  }, []);

  useEffect(() => {
    const map = mapInstance.current;
    if (!map) return;
    const handler = (e) => {
      if (pickMode) onPick({ lat: e.latlng.lat, lng: e.latlng.lng });
    };
    map.on('click', handler);
    return () => map.off('click', handler);
  }, [pickMode, onPick]);

  useEffect(() => {
    const map = mapInstance.current;
    if (!map) return;
    layersRef.current.roads.forEach((l) => map.removeLayer(l));
    const roadStyle = (condition) => {
      if (condition === 'BLOCKED') return { color: '#dc2626', weight: 5, opacity: 0.9 };
      if (condition === 'HIGH_RISK') return { color: '#f59e0b', weight: 5, opacity: 0.9 };
      return { color: '#64748b', weight: 3, opacity: 0.6 };
    };
    layersRef.current.roads = (network.segments || []).map((s) =>
      L.polyline([s.start, s.end], roadStyle(s.condition)).addTo(map)
    );
  }, [network]);

  useEffect(() => {
    const map = mapInstance.current;
    if (!map) return;
    if (layersRef.current.route) map.removeLayer(layersRef.current.route);
    if (routeCoords.length > 0) {
      layersRef.current.route = L.polyline(routeCoords, { color: '#22c55e', weight: 6 }).addTo(map);
    } else {
      layersRef.current.route = null;
    }
  }, [routeCoords]);

  useEffect(() => {
    const map = mapInstance.current;
    if (!map) return;
    if (layersRef.current.start) map.removeLayer(layersRef.current.start);
    layersRef.current.start = start
      ? L.marker([start.lat, start.lng], { icon: startIcon }).addTo(map).bindPopup('Start')
      : null;
  }, [start]);

  useEffect(() => {
    const map = mapInstance.current;
    if (!map) return;
    if (layersRef.current.end) map.removeLayer(layersRef.current.end);
    layersRef.current.end = end
      ? L.marker([end.lat, end.lng], { icon: endIcon }).addTo(map).bindPopup('End')
      : null;
  }, [end]);

  useEffect(() => {
    const map = mapInstance.current;
    if (!map) return;
    layersRef.current.hazards.forEach((m) => map.removeLayer(m));
    // The API returns each report's position as report.location.{latitude, longitude}.
    layersRef.current.hazards = activeReports
      .filter((r) => r.location && Number.isFinite(r.location.latitude) && Number.isFinite(r.location.longitude))
      .map((r) =>
        L.circleMarker([r.location.latitude, r.location.longitude], {
          radius: 10, color: '#ef4444', fillColor: '#f87171', fillOpacity: 0.8,
        }).addTo(map).bindPopup(`${r.report_type} (sev ${r.severity})`)
      );
  }, [activeReports]);

  return <div ref={mapRef} style={{ height: '100%', width: '100%' }} />;
}

export default function App() {
  const [tab, setTab] = useState('route');
  const [network, setNetwork] = useState({ nodes: [], segments: [] });
  const [activeReports, setActiveReports] = useState([]);
  const [pendingReports, setPendingReports] = useState([]);
  const [routeCoords, setRouteCoords] = useState([]);
  const [start, setStart] = useState(null);
  const [end, setEnd] = useState(null);
  const [pickMode, setPickMode] = useState(null);
  const [status, setStatus] = useState('');
  const [token, setToken] = useState(() => {
    try {
      const stored = sessionStorage.getItem('adminToken') || '';
      return stored && isTokenValid(stored) ? stored : '';
    } catch {
      return '';
    }
  });
  const [loginForm, setLoginForm] = useState({ username: '', password: '' });
  const [routeInfo, setRouteInfo] = useState(null);
  const [reportForm, setReportForm] = useState({
    latitude: 7.297, longitude: 81.672, report_type: 'FLOODED_ROAD', severity: 3, description: '',
  });

  const refresh = useCallback(async () => {
    try {
      const [net, reports] = await Promise.all([getNetwork(), getActiveReports()]);
      setNetwork(net);
      setActiveReports(reports);
    } catch {
      setStatus('Cannot reach the API. Is the backend running?');
    }
  }, []);

  useEffect(() => { refresh(); }, [refresh]);

  // the API client reads the current admin token from here
  setAdminToken(token);

  const signOut = useCallback((message = '') => {
    setToken('');
    setPendingReports([]);
    try { sessionStorage.removeItem('adminToken'); } catch { /* ignore */ }
    if (message) setStatus(message);
  }, []);

  useEffect(() => {
    setUnauthorizedHandler(() => signOut('Your session has expired. Please log in again.'));
    return () => setUnauthorizedHandler(null);
  }, [signOut]);

  const handlePick = useCallback((pt) => {
    if (pickMode === 'start') setStart(pt);
    if (pickMode === 'end') setEnd(pt);
    if (pickMode === 'report') setReportForm((f) => ({ ...f, latitude: pt.lat, longitude: pt.lng }));
    setPickMode(null);
    setStatus(pickMode === 'report' ? 'Report location set on map' : `${pickMode} point set`);
  }, [pickMode]);

  const calcRoute = async () => {
    if (!start || !end) { setStatus('Set start and end points first'); return; }
    try {
      const data = await getRoute(start, end);
      setRouteCoords(data.coordinates || []);
      setRouteInfo(data);
      const km = (data.distance_m / 1000).toFixed(1);
      const min = Math.max(1, Math.round(data.eta_s / 60));
      setStatus(data.warning ? data.warning : `Route found: ${km} km, about ${min} min`);
    } catch (e) {
      setStatus(errorMessage(e, 'Route failed'));
      setRouteCoords([]);
      setRouteInfo(null);
    }
  };

  const sendReport = async () => {
    try {
      await submitReport(reportForm);
      setStatus('Report submitted — pending admin approval');
      refresh();
    } catch (e) {
      setStatus(errorMessage(e, 'Submit failed'));
    }
  };

  const doLogin = async () => {
    try {
      const data = await login(loginForm.username, loginForm.password);
      setAdminToken(data.token); // the next call (pending reports) must already carry it
      setToken(data.token);
      try { sessionStorage.setItem('adminToken', data.token); } catch { /* ignore */ }
      setLoginForm({ username: '', password: '' });
      setStatus('Admin logged in');
    } catch (e) {
      setStatus(e.status === 401 ? 'Wrong username or password' : errorMessage(e, 'Login failed'));
      return;
    }
    try {
      setPendingReports(await getPendingReports());
    } catch (e) {
      setStatus(errorMessage(e, 'Could not load pending reports'));
    }
  };

  const loadPending = async () => {
    if (!token) return;
    try {
      setPendingReports(await getPendingReports());
    } catch (e) {
      if (e.status !== 401) setStatus(errorMessage(e, 'Could not load pending reports'));
    }
  };

  const handleApprove = async (id) => {
    try {
      await approveReport(id);
      await loadPending();
      await refresh();
      setStatus('Report approved — affects routing');
    } catch (e) {
      if (e.status !== 401) setStatus(errorMessage(e, 'Approve failed'));
      if (e.status === 409 || e.status === 404) loadPending();
    }
  };

  const handleReject = async (id) => {
    try {
      await rejectReport(id);
      await loadPending();
      setStatus('Report rejected');
    } catch (e) {
      if (e.status !== 401) setStatus(errorMessage(e, 'Reject failed'));
      if (e.status === 409 || e.status === 404) loadPending();
    }
  };

  return (
    <div className="app">
      <aside className="sidebar">
        <h1>Safe Flood Evacuation</h1>
        <p>MVP demo — Ampara District</p>
        <div className="tabs">
          <button className={tab === 'route' ? 'active' : ''} onClick={() => setTab('route')}>Route</button>
          <button className={tab === 'report' ? 'active' : ''} onClick={() => setTab('report')}>Report</button>
          <button className={tab === 'admin' ? 'active' : ''} onClick={() => { setTab('admin'); loadPending(); }}>Admin</button>
        </div>

        {tab === 'route' && (
          <div className="panel">
            <p className="hint">Click button then tap map to set points</p>
            <button className="secondary" onClick={() => setPickMode('start')}>Pick Start (green)</button>
            <button className="secondary" onClick={() => setPickMode('end')}>Pick End (red)</button>
            <div className="status">
              Start: {start ? `${start.lat.toFixed(4)}, ${start.lng.toFixed(4)}` : '—'}<br />
              End: {end ? `${end.lat.toFixed(4)}, ${end.lng.toFixed(4)}` : '—'}
            </div>
            <button className="primary" onClick={calcRoute}>Find Safest Route</button>
            {routeInfo && (
              <div className="status">
                {(routeInfo.distance_m / 1000).toFixed(1)} km · about {Math.max(1, Math.round(routeInfo.eta_s / 60))} min
                {routeInfo.crosses_blocked && <><br />Uses {routeInfo.blocked_segments} closed road segment(s)</>}
              </div>
            )}
          </div>
        )}

        {tab === 'report' && (
          <div className="panel">
            <button className="secondary" onClick={() => setPickMode('report')}>Pick location on map</button>
            <div>
              <label>Type</label>
              <select value={reportForm.report_type} onChange={(e) => setReportForm({ ...reportForm, report_type: e.target.value })}>
                <option value="FLOODED_ROAD">Flooded Road</option>
                <option value="DAMAGED_BRIDGE">Damaged Bridge</option>
                <option value="BLOCKED_ROAD">Blocked Road</option>
              </select>
            </div>
            <div>
              <label>Severity (1-5)</label>
              <input type="number" min="1" max="5" value={reportForm.severity}
                onChange={(e) => setReportForm({ ...reportForm, severity: Number(e.target.value) })} />
            </div>
            <div>
              <label>Description</label>
              <textarea rows={3} value={reportForm.description}
                onChange={(e) => setReportForm({ ...reportForm, description: e.target.value })} />
            </div>
            <button className="primary" onClick={sendReport}>Submit Report</button>
          </div>
        )}

        {tab === 'admin' && (
          <div className="panel">
            {!token ? (
              <>
                <div><label>Username</label>
                  <input value={loginForm.username} onChange={(e) => setLoginForm({ ...loginForm, username: e.target.value })} /></div>
                <div><label>Password</label>
                  <input type="password" value={loginForm.password} onChange={(e) => setLoginForm({ ...loginForm, password: e.target.value })} /></div>
                <button className="primary" onClick={doLogin}>Login</button>
              </>
            ) : (
              <>
                <button className="secondary" onClick={loadPending}>Refresh pending</button>
                <button className="secondary" onClick={() => signOut('Logged out')}>Log out</button>
                {pendingReports.length === 0 && <p>No pending reports</p>}
                {pendingReports.map((r) => (
                  <div key={r.id} className="report-card">
                    <h4>{r.report_type} — severity {r.severity}</h4>
                    <p>{r.description || 'No description'}</p>
                    <div className="report-actions">
                      <button className="success" onClick={() => handleApprove(r.id)}>Approve</button>
                      <button className="danger" onClick={() => handleReject(r.id)}>Reject</button>
                    </div>
                  </div>
                ))}
              </>
            )}
          </div>
        )}

        {status && <p className="status" style={{ marginTop: '1rem' }}>{status}</p>}
      </aside>

      <main className="map-wrap">
        <FloodMap
          network={network}
          routeCoords={routeCoords}
          start={start}
          end={end}
          activeReports={activeReports}
          pickMode={pickMode}
          onPick={handlePick}
        />
      </main>
    </div>
  );
}
