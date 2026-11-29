// What the player draws over the picture: the bars with their buttons, the
// Skip and Next episode buttons, the resume prompt and the lock. Every
// action comes from the player (lib/player/usePlayer); this file only lays
// them out. On a TV each button takes the remote's focus and shows a ring.
import type { ReactNode } from "react";
import { ActivityIndicator, Pressable, StyleSheet, Text, View } from "react-native";
import { useSafeAreaInsets } from "react-native-safe-area-context";

import { Icon, type IconName } from "@/components/Icon";
import { tap } from "@/components/ui";
import { SKIP_LABEL, clock as fmt } from "@/lib/player/logic";
import type { Player } from "@/lib/player/usePlayer";
import { colors } from "@/lib/theme";
import { focusRing, isTV } from "@/lib/tv";
import { SeekBar } from "./SeekBar";

/** The menus: subs (tracks, delay, size, Download subtitles), online (its
 * search), lang (the search's language), audio and settings. */
export type MenuName = "subs" | "online" | "lang" | "audio" | "settings";

export function CtlButton({ icon, label, onPress, size = 26, big, preferred }: {
  icon: IconName; label: string; onPress: () => void; size?: number; big?: boolean; preferred?: boolean;
}) {
  return (
    <Pressable onPress={() => { tap(); onPress(); }} accessibilityRole="button" accessibilityLabel={label} hasTVPreferredFocus={preferred}
      style={({ pressed, focused }) => [st.btn, big && st.big, pressed && { opacity: 0.6 }, focused && st.focused]}>
      <Icon name={icon} size={size} color="#fff" />
    </Pressable>
  );
}

function Pill({ label, icon, onPress, preferred, kind = "dark" }: {
  label: string; icon?: IconName; onPress: () => void; preferred?: boolean; kind?: "dark" | "light";
}) {
  return (
    <Pressable onPress={() => { tap(); onPress(); }} accessibilityRole="button" hasTVPreferredFocus={preferred}
      style={({ pressed, focused }) => [st.pill, kind === "light" && st.pillLight, pressed && { opacity: 0.7 }, focused && st.focused]}>
      {icon ? <Icon name={icon} size={20} color={kind === "light" ? "#0b0d12" : "#fff"} /> : null}
      <Text style={[st.pillText, kind === "light" && { color: "#0b0d12" }]}>{label}</Text>
    </Pressable>
  );
}

/** The bars: back and title on top, play and ±10 s in the middle, the seek
 * bar and the menus at the bottom. */
export function Controls({ p, onBack, onMenu, onLock, onActivity }: {
  p: Player; onBack: () => void; onMenu: (m: MenuName) => void; onLock: () => void; onActivity: () => void;
}) {
  const insets = useSafeAreaInsets();
  const { info, controls: c } = p;
  if (!info) return null;
  const side = { paddingLeft: Math.max(insets.left, 16), paddingRight: Math.max(insets.right, 16) };
  const chapters = info.chapters.length ? info.chapters : p.fileChapters.map((f) => ({ name: f.title, start_s: f.time }));
  return (
    <View style={StyleSheet.absoluteFill} pointerEvents="box-none">
      <View style={st.shade} pointerEvents="none" />
      <View style={[st.top, side, { paddingTop: Math.max(insets.top, 10) }]}>
        <CtlButton icon="left" label="Back" onPress={onBack} />
        <Text style={st.title} numberOfLines={1}>{info.title}</Text>
      </View>
      <View style={st.center} pointerEvents="box-none">
        <CtlButton icon="back10" label="Back 10 seconds" onPress={() => c.jump(-10)} size={34} />
        {p.buffering && !p.paused ? (
          <View style={st.big}><ActivityIndicator size="large" color="#fff" /></View>
        ) : (
          <CtlButton icon={p.paused || p.ended ? "play" : "pause"} label={p.paused ? "Play" : "Pause"} onPress={c.toggle} size={40} big preferred={isTV} />
        )}
        <CtlButton icon="fwd10" label="Forward 10 seconds" onPress={() => c.jump(10)} size={34} />
      </View>
      <View style={[st.bottom, side, { paddingBottom: Math.max(insets.bottom, 10) }]}>
        <SeekBar clock={p.clock} chapters={chapters} onSeek={c.seek} onActivity={onActivity} />
        <View style={st.row}>
          {!isTV ? <CtlButton icon="lock" label="Lock" onPress={onLock} size={22} /> : null}
          <View style={{ flex: 1 }} />
          <CtlButton icon="subtitles" label="Subtitles" onPress={() => onMenu("subs")} size={24} />
          {info.audio.length > 1 ? <CtlButton icon="audio" label="Audio" onPress={() => onMenu("audio")} size={24} /> : null}
          <CtlButton icon="gear" label="Settings" onPress={() => onMenu("settings")} size={24} />
        </View>
      </View>
    </View>
  );
}

/** Skip intro (or credits...) inside a marked stretch, and Next episode in
 * the credits or the last seconds; Next takes the place of Skip credits. */
export function SkipAndNext({ p }: { p: Player }) {
  const insets = useSafeAreaInsets();
  const { info, segment, nextShown, controls: c } = p;
  if (!info) return null;
  const skip = segment && !(nextShown && segment.kind === "credits");
  if (!skip && !nextShown) return null;
  return (
    <View style={[st.corner, { right: Math.max(insets.right, 16) + 8 }]} pointerEvents="box-none">
      {skip ? <Pill label={SKIP_LABEL[segment!.kind]} onPress={c.skip} preferred={isTV} /> : null}
      {nextShown && info.next ? (
        <Pill kind="light" icon="skipNext" label={`S${info.next.season}E${info.next.episode} · ${info.next.title}`} onPress={c.next} preferred={isTV && p.ended} />
      ) : null}
    </View>
  );
}

export function ResumePrompt({ p }: { p: Player }) {
  const at = p.info?.resume_s ?? 0;
  return (
    <View style={st.resume}>
      <Pill kind="light" icon="play" label={`Resume from ${fmt(at)}`} onPress={() => p.controls.begin(at)} preferred />
      <Pill label="Start over" onPress={() => p.controls.begin(0)} />
    </View>
  );
}

/** Locked: touches reach nothing but this button, so a pocket or a child
 * can't pause or seek. */
export function LockedOverlay({ shown, onUnlock, onTouch }: { shown: boolean; onUnlock: () => void; onTouch: () => void }) {
  const insets = useSafeAreaInsets();
  return (
    <Pressable style={StyleSheet.absoluteFill} onPress={onTouch} accessibilityLabel="Locked">
      {shown ? (
        <View style={[st.lockBox, { paddingTop: Math.max(insets.top, 10), paddingLeft: Math.max(insets.left, 16) }]}>
          <CtlButton icon="unlock" label="Unlock" onPress={onUnlock} />
        </View>
      ) : null}
    </Pressable>
  );
}

export function Centered({ children }: { children: ReactNode }) {
  return <View style={st.centerFill}>{children}</View>;
}

const st = StyleSheet.create({
  btn: { width: 48, height: 48, borderRadius: 24, alignItems: "center", justifyContent: "center", borderWidth: 2, borderColor: "transparent" },
  big: { width: 76, height: 76, borderRadius: 38, backgroundColor: "rgba(0,0,0,0.35)", alignItems: "center", justifyContent: "center" },
  focused: { ...focusRing, backgroundColor: "rgba(245,183,59,0.18)" },
  shade: { ...StyleSheet.absoluteFill, backgroundColor: "rgba(0,0,0,0.38)" },
  top: { position: "absolute", top: 0, left: 0, right: 0, flexDirection: "row", alignItems: "center", gap: 6 },
  title: { flex: 1, color: "#fff", fontSize: 17, fontWeight: "700" },
  center: { ...StyleSheet.absoluteFill, flexDirection: "row", alignItems: "center", justifyContent: "center", gap: 44 },
  bottom: { position: "absolute", left: 0, right: 0, bottom: 0, gap: 2 },
  row: { flexDirection: "row", alignItems: "center", gap: 4 },
  corner: { position: "absolute", bottom: 96, alignItems: "flex-end", gap: 10 },
  pill: { flexDirection: "row", alignItems: "center", gap: 8, height: 46, paddingHorizontal: 18, borderRadius: 23, backgroundColor: "rgba(18,21,28,0.88)", borderWidth: 2, borderColor: colors.line2 },
  pillLight: { backgroundColor: "#fff", borderColor: "#fff" },
  pillText: { color: "#fff", fontSize: 15.5, fontWeight: "700", maxWidth: 320 },
  resume: { ...StyleSheet.absoluteFill, alignItems: "center", justifyContent: "center", gap: 12, backgroundColor: "rgba(0,0,0,0.55)" },
  lockBox: { position: "absolute", top: 0, left: 0 },
  centerFill: { ...StyleSheet.absoluteFill, alignItems: "center", justifyContent: "center", gap: 14, padding: 24 },
});
