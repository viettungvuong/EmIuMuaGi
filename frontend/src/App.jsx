import { useState, useEffect } from 'react';
import { BrowserRouter, Routes, Route, Navigate } from 'react-router-dom';
import { refreshSession } from './api/client';
import { t, useLanguage } from './i18n';
import { loadTimeZone, useTimeZone } from './timezone';
import { refreshWebPush } from './webPush';
import AuthPage from './pages/AuthPage';
import MainPage from './pages/MainPage';
import AddPage from './pages/AddPage';
import HistoryPage from './pages/HistoryPage';
import SearchPage from './pages/SearchPage';
import SettingsPage from './pages/SettingsPage';

import PartnerPage from './pages/PartnerPage';

function ProtectedRoute({ isAuth, loading, children }) {
  if (loading) return (
    <div style={{ display: 'flex', justifyContent: 'center', alignItems: 'center', height: '100vh', backgroundColor: '#0d0f1a' }}>
      <div className="loading-spinner">{t('common.appChecking')}</div>
    </div>
  );
  return isAuth ? children : <Navigate to="/login" replace />;
}

export default function App() {
  const [isAuth, setIsAuth] = useState(false);
  const [loading, setLoading] = useState(true);
  const language = useLanguage();
  // Every page redraws its times when the zone comes in
  useTimeZone();

  // Logged in: times in the zone the IP is in, and this browser's notifications
  // (if on) for whoever is logged in, in the app's language
  useEffect(() => {
    if (isAuth) loadTimeZone();
  }, [isAuth]);
  useEffect(() => {
    if (isAuth) refreshWebPush();
  }, [isAuth, language]);

  useEffect(() => {
    const verifySession = async () => {
      // If we already know the session is expired from the URL, don't ping the backend
      if (window.location.search.includes('expired=true')) {
        setLoading(false);
        return;
      }
      try {
        // Every time the page opens: a new 2-hour access token from the refresh
        // token, which also tells whether the session is still on
        await refreshSession();
        setIsAuth(true);
      } catch {
        setIsAuth(false);
      } finally {
        setLoading(false);
      }
    };
    verifySession();
  }, []);

  return (
    <BrowserRouter basename={import.meta.env.BASE_URL}>
      <Routes>
        <Route 
          path="/login" 
          element={
            loading ? (
              <div style={{ display: 'flex', justifyContent: 'center', alignItems: 'center', height: '100vh', backgroundColor: '#0d0f1a' }}>
                <div className="loading-spinner">{t('common.appChecking')}</div>
              </div>
            ) : isAuth ? (
              <Navigate to="/" replace />
            ) : (
              <AuthPage setIsAuth={setIsAuth} />
            )
          } 
        />
        <Route
          path="/"
          element={
            <ProtectedRoute isAuth={isAuth} loading={loading}>
              <MainPage setIsAuth={setIsAuth} />
            </ProtectedRoute>
          }
        />
        <Route
          path="/add"
          element={
            <ProtectedRoute isAuth={isAuth} loading={loading}>
              <AddPage />
            </ProtectedRoute>
          }
        />
        <Route
          path="/history"
          element={
            <ProtectedRoute isAuth={isAuth} loading={loading}>
              <HistoryPage />
            </ProtectedRoute>
          }
        />
        <Route
          path="/settings"
          element={
            <ProtectedRoute isAuth={isAuth} loading={loading}>
              <SettingsPage />
            </ProtectedRoute>
          }
        />
        <Route
          path="/search"
          element={
            <ProtectedRoute isAuth={isAuth} loading={loading}>
              <SearchPage />
            </ProtectedRoute>
          }
        />
        <Route
          path="/partner/:inviteID"
          element={
            <ProtectedRoute isAuth={isAuth} loading={loading}>
              <PartnerPage setIsAuth={setIsAuth} />
            </ProtectedRoute>
          }
        />
        <Route path="*" element={<Navigate to="/" replace />} />
      </Routes>
    </BrowserRouter>
  );
}
