import { useEffect, useRef, useState } from "react";
import { AppState } from "react-native";
import AsyncStorage from "@react-native-async-storage/async-storage";
import { createAsyncStoragePersister } from "@tanstack/query-async-storage-persister";
import { QueryClient } from "@tanstack/react-query";
import { PersistQueryClientProvider } from "@tanstack/react-query-persist-client";
import { DarkTheme, SplashScreen, Stack, ThemeProvider, usePathname } from "expo-router";
import { StatusBar } from "expo-status-bar";
import { SafeAreaProvider } from "react-native-safe-area-context";

import { SyncBar } from "@/components/SyncBar";
import { ToastHost } from "@/components/ui";
import { signInMethods } from "@/lib/auth";
import { resumeErrorReports, setErrorReports } from "@/lib/errorReports";
import { isBusy } from "@/lib/busy";
import { isOnline, onOnlineChange } from "@/lib/net";
import { flush, onSynced } from "@/lib/outbox";
import { resetProfileGate } from "@/lib/profiles";
import { SessionProvider, useSession } from "@/lib/session";
import { colors } from "@/lib/theme";
import { startOnLatestUpdate, updateOnReturn } from "@/lib/updates";

const WEEK = 7 * 24 * 3600_000;

// What the server said last time stays on the phone (a week), so the app
// opens at once and works without a connection; whenever there is one, the
// screen is refreshed from the server. Offline, requests wait instead of failing.
const queryClient = new QueryClient({
  defaultOptions: {
    queries: { staleTime: 60_000, gcTime: WEEK, retry: 1, networkMode: "offlineFirst", refetchOnReconnect: false, refetchOnWindowFocus: false },
    mutations: { networkMode: "offlineFirst" },
  },
});

const persister = createAsyncStoragePersister({ storage: AsyncStorage, key: "mn:cache", throttleTime: 1000 });

// Signed out: the next person to sign in on this phone sees none of it,
// and "Who's watching?" asks again after their sign-in.
function clearCache() {
  queryClient.clear();
  persister.removeClient();
  resetProfileGate();
}

// Staying in step with the server: send what's waiting on the phone first,
// then refresh what's on screen — when the app comes to the front, when the
// connection comes back, and every minute while it's open.
function resync() {
  if (!isOnline()) return;
  flush().then(() => queryClient.invalidateQueries({ refetchType: "active" }));
}
AppState.addEventListener("change", (s) => { if (s === "active") resync(); });
onOnlineChange(resync);
onSynced(() => queryClient.invalidateQueries({ refetchType: "active" }));
setInterval(() => { if (AppState.currentState === "active") resync(); }, 60_000);

const theme = {
  ...DarkTheme,
  colors: { ...DarkTheme.colors, background: colors.bg, card: colors.bg2, text: colors.text, border: colors.line, primary: colors.accent },
};

// Keep the splash up until the stored sign-in is read, so no screen asks the
// server anything before it has this device's token.
SplashScreen.preventAutoHideAsync().catch(() => {});

const TAB_PAGES = new Set(["/", "/discover", "/search", "/lists", "/profile"]);

function RootNavigator() {
  const { ready, token } = useSession();
  // The splash also waits, briefly, for an update sent over the air (lib/updates).
  const [current, setCurrent] = useState(false);
  useEffect(() => { startOnLatestUpdate().finally(() => setCurrent(true)); }, []);
  // A waiting update goes in on the way back to the app, from a tab's own
  // page only, and never while something is in progress (lib/busy).
  const pathname = usePathname();
  const here = useRef(pathname);
  useEffect(() => { here.current = pathname; }, [pathname]);
  useEffect(() => updateOnReturn(() => TAB_PAGES.has(here.current) && !isBusy()), []);
  useEffect(() => { if (ready && current) SplashScreen.hide(); }, [ready, current]);
  // Not until then: a link the app was opened with (a title, a TV's code)
  // must meet the real sign-in state, not a passing "signed out".
  if (!ready || !current) return null;
  const signedIn = !!token;
  return (
    <Stack screenOptions={{ headerShown: false, contentStyle: { backgroundColor: colors.bg } }}>
      <Stack.Protected guard={signedIn}>
        <Stack.Screen name="(app)" />
      </Stack.Protected>
      <Stack.Protected guard={!signedIn}>
        <Stack.Screen name="signin" options={{ animation: "fade" }} />
      </Stack.Protected>
    </Stack>
  );
}

/** Crash reports while signed in, if the signed-in server takes them (the
 * sign-in screen does the same for the address typed there). On at once
 * when they were on for this server last time, then as the server says. */
function ErrorReports() {
  const { ready, server, token } = useSession();
  useEffect(() => {
    if (!ready || !token) return;
    resumeErrorReports(server);
    const ctrl = new AbortController();
    signInMethods(server, ctrl.signal).then((m) => {
      // No answer (offline): leave reports as they are.
      if (m && !ctrl.signal.aborted) setErrorReports(server, !!m.error_reports?.app);
    });
    return () => ctrl.abort();
  }, [ready, server, token]);
  return null;
}

export default function RootLayout() {
  return (
    <SafeAreaProvider>
      <PersistQueryClientProvider client={queryClient}
        persistOptions={{ persister, maxAge: WEEK, buster: "1", dehydrateOptions: { shouldDehydrateQuery: (q) => q.state.status === "success" } }}>
        <SessionProvider onSignedOut={clearCache}>
          <ThemeProvider value={theme}>
            <ToastHost>
              <StatusBar style="light" />
              <ErrorReports />
              <RootNavigator />
              <SyncBar />
            </ToastHost>
          </ThemeProvider>
        </SessionProvider>
      </PersistQueryClientProvider>
    </SafeAreaProvider>
  );
}
