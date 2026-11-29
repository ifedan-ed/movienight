// /watch/{movie|tv}/{id}[?season=&episode=]: the title in the app's own
// player (mpv), landscape and full screen. Leaving the screen stops the play
// (its last report records how far it got); the next episode replaces it.
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { ActivityIndicator, BackHandler, Platform, Pressable, StyleSheet, Text, View, useTVEventHandler } from "react-native";
import { useQueryClient } from "@tanstack/react-query";
import { Image } from "expo-image";
import { router, useLocalSearchParams } from "expo-router";
import * as ScreenOrientation from "expo-screen-orientation";

import { type MpvHandle, MpvView } from "../../../../../modules/mpv-player";
import { Button, useToast } from "@/components/ui";
import { Centered, Controls, LockedOverlay, ResumePrompt, SkipAndNext, type MenuName } from "@/components/player/PlayerControls";
import { PlayerMenu } from "@/components/player/PlayerMenu";
import { usePlayer } from "@/lib/player/usePlayer";
import { absolute, streamHeaders } from "@/lib/player/watchApi";
import { isTV } from "@/lib/tv";

// ms without a touch (or a remote key) before the controls hide.
const IDLE_AFTER = isTV ? 5000 : 3000;

const whole = (v?: string) => (v && /^\d+$/.test(v) ? Number(v) : null);

// Landscape while the player is open; back to the phone's own lock after.
// Android keeps the portrait lock in its manifest, which unlocking would
// drop, so it is put back by name; iOS returns to its Info.plist default.
function useLandscape() {
  useEffect(() => {
    if (isTV) return;
    ScreenOrientation.lockAsync(ScreenOrientation.OrientationLock.LANDSCAPE).catch(() => {});
    return () => {
      (Platform.OS === "android"
        ? ScreenOrientation.lockAsync(ScreenOrientation.OrientationLock.PORTRAIT_UP)
        : ScreenOrientation.unlockAsync()
      ).catch(() => {});
    };
  }, []);
}

export default function Watch() {
  const params = useLocalSearchParams<{ media: string; id: string; season?: string; episode?: string }>();
  useLandscape();
  // Keyed by what plays: the next episode is a new player (a new mpv, new
  // reports), never this one reset, on the same screen.
  return <WatchScreen key={[params.media, params.id, params.season, params.episode].join(":")}
    media={params.media === "tv" ? "tv" : "movie"} tmdbId={Number(params.id)} season={whole(params.season)} episode={whole(params.episode)} />;
}

function WatchScreen({ media, tmdbId, season, episode }: { media: string; tmdbId: number; season: number | null; episode: number | null }) {
  const toast = useToast();
  const mpv = useRef<MpvHandle>(null);
  const target = useMemo(() => ({ media, tmdbId, season, episode }), [media, tmdbId, season, episode]);
  const onNext = useCallback((s: number, e: number) => {
    router.setParams({ season: String(s), episode: String(e) });
  }, []);
  const notify = useCallback((m: string, error?: boolean) => toast(m, { error }), [toast]);
  // After the last report, Home's Up next and the title's resume line
  // show where the play got to.
  const qc = useQueryClient();
  const onStopped = useCallback(() => { qc.invalidateQueries(); }, [qc]);
  const p = usePlayer(target, mpv, { notify, onNext, onStopped });

  const [awake, setAwake] = useState(true);
  const [menu, setMenu] = useState<MenuName | null>(null);
  const [locked, setLocked] = useState(false);
  const [lockHint, setLockHint] = useState(false);
  const idle = useRef<ReturnType<typeof setTimeout> | null>(null);

  // Controls stay while paused, ended or a menu is open; otherwise they go
  // after a moment without a touch or a key.
  const keep = p.paused || p.ended || menu != null || p.phase !== "playing";
  const shown = keep || awake;
  const sleepLater = useCallback(() => {
    if (idle.current) clearTimeout(idle.current);
    idle.current = setTimeout(() => setAwake(false), IDLE_AFTER);
  }, []);
  const wake = useCallback(() => { setAwake(true); sleepLater(); }, [sleepLater]);
  useEffect(() => {
    if (keep) { if (idle.current) clearTimeout(idle.current); }
    else sleepLater();
  }, [keep, sleepLater]);
  useEffect(() => () => { if (idle.current) clearTimeout(idle.current); }, []);

  // The lock's own button shows for a moment after a touch.
  useEffect(() => {
    if (!lockHint) return;
    const t = setTimeout(() => setLockHint(false), 2500);
    return () => clearTimeout(t);
  }, [lockHint]);

  // Back: closes a menu first; on a TV it hides the controls before it
  // leaves; while locked it only shows the unlock button.
  const shownRef = useRef(shown);
  useEffect(() => { shownRef.current = shown; }, [shown]);
  useEffect(() => {
    const sub = BackHandler.addEventListener("hardwareBackPress", () => {
      if (locked) { setLockHint(true); return true; }
      // Download subtitles' pages go back one; the others close.
      if (menu === "lang") { setMenu("online"); return true; }
      if (menu === "online") { setMenu("subs"); return true; }
      if (menu) { setMenu(null); return true; }
      if (isTV && shownRef.current && !keep) { setAwake(false); return true; }
      return false;
    });
    return () => sub.remove();
  }, [locked, menu, keep]);

  // The remote with the controls hidden: left and right jump 10 s, play
  // pauses, anything else brings the controls (and the focus) back.
  const { phase, controls } = p;
  useTVEventHandler((e) => {
    if (!isTV || phase !== "playing" || menu) return;
    if (e.eventKeyAction === 1) return; // key down only: a held key repeats, as scrubbing should
    if (e.eventType === "playPause") { controls.toggle(); wake(); return; }
    if (e.eventType === "fastForward") { controls.jump(10); return; }
    if (e.eventType === "rewind") { controls.jump(-10); return; }
    if (shownRef.current) { wake(); return; }
    if (e.eventType === "left") controls.jump(-10);
    else if (e.eventType === "right") controls.jump(10);
    else wake();
  });

  const back = () => router.back();
  const backdrop = p.info?.backdrop ? { uri: absolute(p.info.backdrop), headers: streamHeaders() } : undefined;

  return (
    <View style={st.wrap}>
      <MpvView ref={mpv} style={StyleSheet.absoluteFill} {...p.events} />

      {p.phase === "starting" || p.phase === "resume" ? (
        backdrop ? <Image source={backdrop} style={[StyleSheet.absoluteFill, { opacity: 0.45 }]} contentFit="cover" /> : null
      ) : null}

      {p.phase === "failed" ? (
        <Centered>
          <Text style={st.fail}>{p.error}</Text>
          <Button small icon="left" label="Back" onPress={back} />
        </Centered>
      ) : p.phase === "resume" ? (
        <ResumePrompt p={p} />
      ) : p.phase === "starting" ? (
        <Centered><ActivityIndicator size="large" color="#fff" /></Centered>
      ) : locked ? (
        <LockedOverlay shown={lockHint} onTouch={() => setLockHint(true)} onUnlock={() => { setLocked(false); setLockHint(false); wake(); }} />
      ) : (
        <>
          {/* A touch on the picture shows or hides the controls. */}
          <Pressable style={StyleSheet.absoluteFill} onPress={() => (shown && !keep ? setAwake(false) : wake())}
            accessibilityLabel={shown ? "Hide controls" : "Show controls"} />
          {shown ? (
            // Any touch on the controls keeps them up a while longer.
            <View style={StyleSheet.absoluteFill} pointerEvents="box-none" onTouchStart={wake}>
              <Controls p={p} onBack={back} onMenu={(m) => { setMenu(m); }} onActivity={wake}
                onLock={() => { setMenu(null); setLocked(true); setLockHint(true); }} />
            </View>
          ) : null}
          <SkipAndNext p={p} />
          {menu ? <PlayerMenu p={p} name={menu} onGo={setMenu} onClose={() => { setMenu(null); wake(); }} /> : null}
        </>
      )}
    </View>
  );
}

const st = StyleSheet.create({
  wrap: { flex: 1, backgroundColor: "#000" },
  fail: { color: "#fff", fontSize: 17, fontWeight: "600", textAlign: "center", maxWidth: 420 },
});
