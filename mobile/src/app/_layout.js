import {
  Inter_400Regular,
  Inter_500Medium,
  Inter_600SemiBold,
  Inter_700Bold,
  Inter_800ExtraBold,
  useFonts,
} from '@expo-google-fonts/inter';
import { Stack } from 'expo-router';
import { StatusBar } from 'expo-status-bar';
import { useCallback, useEffect, useState } from 'react';
import { AppState, StyleSheet, Text, View } from 'react-native';
import { AuthProvider, useAuth } from '../auth';
import { Spinner } from '../components/ui';
import { getLanguage, LanguageContext, loadLanguage, setLanguage, t, useLanguage } from '../i18n';
import { registerForPush } from '../notifications';
import { colors } from '../theme';
import { loadSavedTimeZone, refreshTimeZone } from '../timezone';

export default function RootLayout() {
  const [fontsLoaded, fontError] = useFonts({
    Inter_400Regular,
    Inter_500Medium,
    Inter_600SemiBold,
    Inter_700Bold,
    Inter_800ExtraBold,
  });

  // The saved language (null until read), held here so changing it redraws the screens
  const [language, setLanguageState] = useState(null);
  useEffect(() => {
    loadLanguage().then(() => setLanguageState(getLanguage()));
  }, []);
  const changeLanguage = useCallback(async (lang) => {
    await setLanguage(lang);
    setLanguageState(lang);
  }, []);

  // The time zone from last time, so the first screen already shows its times
  const [zoneLoaded, setZoneLoaded] = useState(false);
  useEffect(() => {
    loadSavedTimeZone().finally(() => setZoneLoaded(true));
  }, []);

  return (
    <LanguageContext.Provider value={{ language, changeLanguage }}>
      <AuthProvider>
        <Routes ready={(fontsLoaded || !!fontError) && language !== null && zoneLoaded} />
      </AuthProvider>
    </LanguageContext.Provider>
  );
}

function Routes({ ready }) {
  const { isAuth, checking } = useAuth();
  const { language } = useLanguage();

  // Logged in, this phone gets the server's notifications, in the app's language
  useEffect(() => {
    if (isAuth && language) registerForPush(language);
  }, [isAuth, language]);

  // Logged in: times in the zone the IP is in. Asked again whenever the app
  // comes back from the background, as the phone may be somewhere else by then;
  // the server then also writes its notifications' times in the new zone.
  useEffect(() => {
    if (!isAuth) return;
    refreshTimeZone();
    let previous = AppState.currentState;
    const subscription = AppState.addEventListener('change', (next) => {
      if (previous === 'background' && next === 'active') {
        refreshTimeZone();
        if (language) registerForPush(language);
      }
      previous = next;
    });
    return () => subscription.remove();
  }, [isAuth, language]);

  // The web app's "🎀 Checking..." screen while /api/me answers
  if (checking || !ready) {
    return (
      <View style={styles.checking}>
        <StatusBar style="light" />
        <Spinner size="large" />
        <Text style={styles.checkingText}>{t('common.appChecking')}</Text>
      </View>
    );
  }

  // Like the web's ProtectedRoute: logged out, every screen but login sends you
  // to login; logged in, login sends you to the list
  return (
    <>
      <StatusBar style="dark" />
      <Stack screenOptions={{ headerShown: false, contentStyle: { backgroundColor: colors.bg } }}>
        <Stack.Protected guard={isAuth}>
          <Stack.Screen name="index" />
          <Stack.Screen name="add" />
          <Stack.Screen name="history" />
          <Stack.Screen name="settings" />
          <Stack.Screen name="partner/[inviteID]" />
        </Stack.Protected>
        <Stack.Protected guard={!isAuth}>
          <Stack.Screen name="login" />
        </Stack.Protected>
      </Stack>
    </>
  );
}

const styles = StyleSheet.create({
  checking: { flex: 1, backgroundColor: colors.splash, alignItems: 'center', justifyContent: 'center', gap: 16 },
  checkingText: { color: colors.accent2, fontSize: 16 },
});
