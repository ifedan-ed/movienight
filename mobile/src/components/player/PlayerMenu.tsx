// The player's menus, as on the website: Subtitles (tracks, those found
// online with their remove button, delay, size, Download subtitles), its
// search (language, results, machine-translated ones on request), Audio
// (tracks) and Settings (chapters, speed, picture, aspect). A panel on the
// right over the picture; tapping outside closes it.
import { memo, type ReactNode } from "react";
import { Pressable, ScrollView, StyleSheet, Text, View } from "react-native";
import { useSafeAreaInsets } from "react-native-safe-area-context";

import { Icon } from "@/components/Icon";
import { tap } from "@/components/ui";
import { ASPECTS, DELAY_STEP, PICTURES, SPEEDS, chapterAt, cleanLabel, clock as fmt, onlineKey, resultLines, signed } from "@/lib/player/logic";
import type { Player } from "@/lib/player/usePlayer";
import { colors } from "@/lib/theme";
import { focusRing, isTV } from "@/lib/tv";
import type { MenuName } from "./PlayerControls";

function Item({ label, extra, on, onPress, icon, disabled, sub, testID }: {
  label: string; extra?: string | null; on: boolean; onPress: () => void; icon?: "download" | "globe" | "left"; disabled?: boolean; sub?: string | null; testID?: string;
}) {
  return (
    <Pressable onPress={() => { tap(); onPress(); }} accessibilityRole="radio" accessibilityState={{ selected: on, disabled }} hasTVPreferredFocus={isTV && on}
      disabled={disabled} testID={testID}
      style={({ pressed, focused }) => [st.item, on && st.itemOn, pressed && { opacity: 0.7 }, focused && focusRing, disabled && { opacity: 0.45 }]}>
      <View style={st.check}>{on ? <Icon name="check" size={18} color={colors.accent} /> : icon ? <Icon name={icon} size={18} color={colors.text2} /> : null}</View>
      <View style={{ flex: 1 }}>
        <Text style={[st.itemText, on && { color: colors.accent }]} numberOfLines={2}>{label}</Text>
        {sub ? <Text style={st.sub} numberOfLines={1}>{sub}</Text> : null}
      </View>
      {extra ? <Text style={st.extra}>{extra}</Text> : null}
    </Pressable>
  );
}

/** The small bin beside a subtitle found online: removes it for everyone. */
function Remove({ label, onPress }: { label: string; onPress: () => void }) {
  return (
    <Pressable onPress={() => { tap(); onPress(); }} accessibilityRole="button" accessibilityLabel={`Remove ${label}`} hitSlop={6}
      style={({ pressed, focused }) => [st.remove, pressed && { opacity: 0.6 }, focused && focusRing]}>
      <Icon name="trash" size={18} color={colors.text2} />
    </Pressable>
  );
}

const Note = ({ children }: { children: ReactNode }) => <Text style={st.note}>{children}</Text>;

function Chip({ label, on, onPress }: { label: string; on: boolean; onPress: () => void }) {
  return (
    <Pressable onPress={() => { tap(); onPress(); }} accessibilityRole="radio" accessibilityState={{ selected: on }}
      style={({ pressed, focused }) => [st.chip, on && st.chipOn, pressed && { opacity: 0.7 }, focused && focusRing]}>
      <Text style={[st.chipText, on && { color: colors.accent }]}>{label}</Text>
    </Pressable>
  );
}

function Stepper({ value, onLess, onMore, lessLabel, moreLabel, onReset }: {
  value: string; onLess: () => void; onMore: () => void; lessLabel: string; moreLabel: string; onReset?: () => void;
}) {
  const btn = (text: string, label: string, fn: () => void) => (
    <Pressable onPress={() => { tap(); fn(); }} accessibilityRole="button" accessibilityLabel={label}
      style={({ pressed, focused }) => [st.stepBtn, pressed && { opacity: 0.7 }, focused && focusRing]}>
      <Text style={st.stepText}>{text}</Text>
    </Pressable>
  );
  return (
    <View style={st.step}>
      {btn("−", lessLabel, onLess)}
      <Text style={st.value}>{value}</Text>
      {btn("+", moreLabel, onMore)}
      {onReset ? <Chip label="Reset" on={false} onPress={onReset} /> : null}
    </View>
  );
}

const Head = ({ children }: { children: ReactNode }) => <Text style={st.head}>{children}</Text>;

export const PlayerMenu = memo(function PlayerMenu({ p, name, onGo, onClose }: { p: Player; name: MenuName; onGo: (m: MenuName) => void; onClose: () => void }) {
  const insets = useSafeAreaInsets();
  const { info, controls: c } = p;
  if (!info) return null;
  let body: ReactNode;
  if (name === "subs") {
    body = (
      <>
        <Head>Subtitles</Head>
        <Item label="Off" on={p.sub == null} onPress={() => c.chooseSub(null)} />
        {info.subtitles.map((s) => (
          <Item key={s.index} label={cleanLabel(s.label)} on={p.sub === s.index} onPress={() => c.chooseSub(s.index)}
            extra={s.kind === "image" && info.mode === "hls" ? "burnt in" : s.external ? "file" : null} />
        ))}
        {p.online.map((o) => (
          <View key={`o${o.id}`} style={st.row}>
            <View style={{ flex: 1 }}>
              <Item label={o.label} on={p.sub === onlineKey(o.id)} onPress={() => c.chooseSub(onlineKey(o.id))}
                sub={o.release.split("\n")[0] || null} />
            </View>
            {o.can_remove ? <Remove label={o.label} onPress={() => c.removeOnline(o)} /> : null}
          </View>
        ))}
        {info.subtitle_search ? (
          <Item label="Download subtitles" on={false} icon="download" testID="player-download-subs" onPress={() => { onGo("online"); c.openSearch(); }} />
        ) : null}
        <Head>Delay</Head>
        <Stepper value={signed(p.delay)} lessLabel="Subtitles earlier" moreLabel="Subtitles later"
          onLess={() => c.setDelay(p.delay - DELAY_STEP)} onMore={() => c.setDelay(p.delay + DELAY_STEP)} onReset={() => c.setDelay(0)} />
        <Head>Size</Head>
        <Stepper value={`${Math.round(p.size * 100)}%`} lessLabel="Smaller subtitles" moreLabel="Larger subtitles"
          onLess={() => c.sizeBy(-1)} onMore={() => c.sizeBy(1)} />
      </>
    );
  } else if (name === "online") {
    const f = p.found;
    const langName = p.languages?.languages.find((l) => l.code === p.language)?.name ?? p.language;
    body = (
      <>
        <Item label="Download subtitles" on={false} icon="left" onPress={() => onGo("subs")} />
        <Item label="Language" on={false} icon="globe" extra={langName} onPress={() => onGo("lang")} testID="player-subs-language" />
        {p.searching ? <Note>Searching…</Note> : null}
        {f?.notes.map((n) => <Note key={n}>{n}</Note>)}
        {f && !p.searching && !f.results.length ? <Note>Nothing found</Note> : null}
        {f?.results.map((r, i) => {
          const { name: rn, meta } = resultLines(r);
          const tags = [r.hash_match ? "Match" : null, r.hearing_impaired ? "HI" : null, r.machine_translated ? "MT" : null].filter(Boolean).join(" ");
          return (
            <Item key={`${r.source}:${r.id}`} label={rn} sub={meta} extra={tags || null} on={false} icon="download" testID={`player-result-${i}`}
              disabled={!r.available || p.picking} onPress={async () => { if (await c.pickResult(r)) onClose(); }} />
          );
        })}
        {f && f.hidden > 0 && !p.machine ? <Item label={`Machine translated (${f.hidden})`} on={false} onPress={c.showMachine} /> : null}
      </>
    );
  } else if (name === "lang") {
    body = (
      <>
        <Item label="Language" on={false} icon="left" onPress={() => onGo("online")} />
        {(p.languages?.languages ?? []).map((l) => (
          <Item key={l.code} label={l.name} on={l.code === p.language} onPress={() => { c.chooseLanguage(l.code); onGo("online"); }} />
        ))}
      </>
    );
  } else if (name === "audio") {
    body = (
      <>
        <Head>Audio</Head>
        {info.audio.map((a) => <Item key={a.index} label={a.label} on={p.audio === a.index} onPress={() => c.chooseAudio(a.index)} />)}
      </>
    );
  } else {
    const chapters = info.chapters.length ? info.chapters : p.fileChapters.map((f) => ({ name: f.title, start_s: f.time }));
    const at = chapterAt(chapters, p.clock.get().position);
    body = (
      <>
        {chapters.length ? (
          <>
            <Head>Chapters</Head>
            {chapters.map((ch, i) => (
              <Item key={`${ch.start_s}`} label={ch.name || `Chapter ${i + 1}`} extra={fmt(ch.start_s)} on={i === at}
                onPress={() => { c.seek(ch.start_s); onClose(); }} />
            ))}
          </>
        ) : null}
        <Head>Speed</Head>
        <View style={st.chips}>{SPEEDS.map((s) => <Chip key={s} label={`${s}×`} on={s === p.speed} onPress={() => c.setSpeed(s)} />)}</View>
        <Head>Picture</Head>
        <View style={st.chips}>{PICTURES.map(([id, label]) => <Chip key={id} label={label} on={id === p.picture} onPress={() => c.setPicture(id)} />)}</View>
        <Head>Aspect</Head>
        <View style={st.chips}>{ASPECTS.map(([id, label]) => <Chip key={label} label={label} on={id === p.aspect} onPress={() => c.setAspect(id)} />)}</View>
      </>
    );
  }
  return (
    <View style={StyleSheet.absoluteFill}>
      <Pressable style={StyleSheet.absoluteFill} onPress={onClose} accessibilityLabel="Close" focusable={false} />
      <View style={[st.panel, { paddingRight: Math.max(insets.right, 12), paddingTop: Math.max(insets.top, 8) }]}>
        <ScrollView contentContainerStyle={{ paddingBottom: Math.max(insets.bottom, 12) + 8 }}>{body}</ScrollView>
      </View>
    </View>
  );
});

const st = StyleSheet.create({
  panel: { position: "absolute", top: 0, right: 0, bottom: 0, width: isTV ? 420 : 340, maxWidth: "62%", backgroundColor: "rgba(13,15,20,0.94)", borderLeftWidth: 1, borderLeftColor: colors.line2, paddingLeft: 12 },
  head: { color: colors.text3, fontSize: 12.5, fontWeight: "800", letterSpacing: 1, textTransform: "uppercase", marginTop: 14, marginBottom: 6 },
  item: { flexDirection: "row", alignItems: "center", gap: 8, minHeight: 46, paddingHorizontal: 8, borderRadius: 12, borderWidth: 2, borderColor: "transparent" },
  itemOn: { backgroundColor: colors.accentSoft },
  check: { width: 20, alignItems: "center" },
  itemText: { color: colors.text, fontSize: 15.5, fontWeight: "600" },
  sub: { color: colors.text3, fontSize: 12.5, marginTop: 1 },
  row: { flexDirection: "row", alignItems: "center", gap: 6 },
  remove: { width: 40, height: 40, borderRadius: 12, alignItems: "center", justifyContent: "center", backgroundColor: "rgba(255,255,255,0.06)", borderWidth: 2, borderColor: "transparent" },
  note: { color: colors.text2, fontSize: 14.5, paddingHorizontal: 10, paddingVertical: 8 },
  extra: { color: colors.text3, fontSize: 13 },
  chips: { flexDirection: "row", flexWrap: "wrap", gap: 8 },
  chip: { height: 38, paddingHorizontal: 14, borderRadius: 19, justifyContent: "center", backgroundColor: "rgba(255,255,255,0.08)", borderWidth: 2, borderColor: "transparent" },
  chipOn: { backgroundColor: colors.accentSoft, borderColor: "rgba(245,183,59,0.45)" },
  chipText: { color: colors.text2, fontSize: 14.5, fontWeight: "700" },
  step: { flexDirection: "row", alignItems: "center", gap: 10 },
  stepBtn: { width: 44, height: 40, borderRadius: 12, alignItems: "center", justifyContent: "center", backgroundColor: "rgba(255,255,255,0.08)", borderWidth: 2, borderColor: "transparent" },
  stepText: { color: colors.text, fontSize: 22, fontWeight: "700" },
  value: { color: colors.text, fontSize: 15.5, fontWeight: "700", minWidth: 70, textAlign: "center", fontVariant: ["tabular-nums"] },
});
