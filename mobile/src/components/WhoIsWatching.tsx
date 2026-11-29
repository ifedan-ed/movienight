// "Who's watching?": the account's profiles as tiles, and a PIN pad for a
// profile that has a PIN, on phones and TVs alike (the D-pad moves between
// the tiles and the pad's keys). lib/profiles decides when it shows and
// does the switch; the website's picker (web/static/js/profiles.js) is the
// model, so the two behave the same.
import { useState } from "react";
import { ActivityIndicator, Pressable, ScrollView, StyleSheet, Text, View } from "react-native";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { SafeAreaView } from "react-native-safe-area-context";
import * as Haptics from "expo-haptics";

import { Avatar } from "@/components/Avatar";
import { Icon } from "@/components/Icon";
import { Button, ErrorBox, tap } from "@/components/ui";
import { api } from "@/lib/api";
import { closePicker, pinError, selectProfile, type Profile, type ProfilesOut } from "@/lib/profiles";
import { colors } from "@/lib/theme";
import { clearTitleStates } from "@/lib/titleState";
import { focusRing, isTV } from "@/lib/tv";

const PIN_LENGTH = 4;
const TILE = isTV ? 132 : 104;

export function WhoIsWatching({ closable }: { closable: boolean }) {
  const qc = useQueryClient();
  // Always asked afresh (never the cache): a profile added or given a PIN
  // elsewhere must show here.
  const q = useQuery({ queryKey: ["profiles", "picker"], queryFn: () => api.get<ProfilesOut>("/api/v1/profiles"), staleTime: 0, gcTime: 0 });
  const family = q.data ?? null;
  const loadError = q.error ? (q.error as Error).message : null;
  const [chosen, setChosen] = useState<Profile | null>(null);
  const [busy, setBusy] = useState<number | null>(null);
  const [error, setError] = useState<string | null>(null);
  // Each wrong PIN starts the pad again, empty (its key changes).
  const [tries, setTries] = useState(0);

  // Everything the app kept was the profile's before: screens, cached
  // answers, Home badges and title states. The tabs come back fresh.
  const switched = () => {
    qc.clear();
    clearTitleStates();
  };

  const pick = async (p: Profile, pin = "") => {
    if (busy) return;
    if (p.pin && !pin) { setError(null); setChosen(p); return; }
    setBusy(p.id);
    setError(null);
    try {
      await selectProfile(p, pin, switched);
    } catch (e) {
      setError(pinError(e));
      setTries((n) => n + 1);
      Haptics.notificationAsync(Haptics.NotificationFeedbackType.Error).catch(() => {});
      setBusy(null);
    }
  };

  return (
    <SafeAreaView style={st.screen}>
      {closable ? (
        <Pressable onPress={() => { tap(); if (chosen) { setChosen(null); setError(null); } else closePicker(); }}
          accessibilityRole="button" accessibilityLabel="Back" style={({ focused }) => [st.back, focused && focusRing]}>
          <Icon name="left" />
        </Pressable>
      ) : null}
      <ScrollView contentContainerStyle={st.wrap}>
        {loadError ? <ErrorBox message={loadError} onRetry={() => q.refetch()} /> : !family ? (
          <ActivityIndicator color={colors.accent} />
        ) : chosen ? (
          <PinPad key={`${chosen.id}-${tries}`} p={chosen} busy={busy === chosen.id} error={error}
            onEnter={(pin) => pick(chosen, pin)} onBack={() => { setChosen(null); setError(null); }} />
        ) : (
          <>
            <Text style={st.h1}>Who&apos;s watching?</Text>
            <View style={st.tiles}>
              {family.items.map((p) => (
                <Pressable key={p.id} testID={`profile-${p.id}`} onPress={() => { tap(); pick(p); }}
                  hasTVPreferredFocus={p.active}
                  accessibilityRole="button" accessibilityLabel={p.pin ? `${p.name}, PIN` : p.name}
                  style={({ focused, pressed }) => [st.tile, (focused || pressed) && st.tileOn]}>
                  {({ focused }) => (
                    <>
                      <View style={[st.ring, focused && st.ringOn]}>
                        <Avatar name={p.name} avatar={p.avatar} colour={p.colour} size={TILE} />
                        {busy === p.id ? <View style={st.busy}><ActivityIndicator color="#fff" /></View> : null}
                      </View>
                      <View style={st.nameRow}>
                        <Text style={[st.name, focused && { color: colors.text }]} numberOfLines={1}>{p.name}</Text>
                        {p.pin ? <Icon name="lock" size={15} color={colors.text3} /> : null}
                      </View>
                    </>
                  )}
                </Pressable>
              ))}
            </View>
            {error ? <Text style={st.err} accessibilityRole="alert">{error}</Text> : null}
          </>
        )}
      </ScrollView>
    </SafeAreaView>
  );
}

// The PIN pad: four dots and the digits, as on the website. The fourth
// digit sends it; a wrong PIN starts a fresh pad (the parent's key).
function PinPad({ p, busy, error, onEnter, onBack }: {
  p: Profile; busy: boolean; error: string | null; onEnter: (pin: string) => void; onBack: () => void;
}) {
  const [pin, setPin] = useState("");
  const press = (d: string) => {
    if (busy) return;
    tap();
    const next = (pin + d).slice(0, PIN_LENGTH);
    setPin(next);
    if (next.length === PIN_LENGTH) onEnter(next);
  };
  const key = (label: string, onPress: () => void, opts: { first?: boolean; icon?: "left" | "x" } = {}) => (
    <Pressable key={label} onPress={onPress} hasTVPreferredFocus={opts.first} testID={`pin-${label}`}
      accessibilityRole="button" accessibilityLabel={label}
      style={({ focused, pressed }) => [st.key, (focused || pressed) && st.keyOn]}>
      {opts.icon ? <Icon name={opts.icon} color={colors.text2} /> : <Text style={st.keyText}>{label}</Text>}
    </Pressable>
  );
  return (
    <View style={{ alignItems: "center" }}>
      <Avatar name={p.name} avatar={p.avatar} colour={p.colour} size={isTV ? 88 : 76} />
      <Text style={[st.h1, { fontSize: 24, marginTop: 12, marginBottom: 14 }]}>{p.name}</Text>
      <View style={st.dots} accessibilityLabel={`${pin.length} of ${PIN_LENGTH} digits`}>
        {Array.from({ length: PIN_LENGTH }, (_, i) => <View key={i} style={[st.dot, i < pin.length && st.dotOn]} />)}
      </View>
      {error ? <Text style={st.err} accessibilityRole="alert">{error}</Text> : null}
      {busy ? <ActivityIndicator color={colors.accent} style={{ marginTop: 10 }} /> : null}
      <View style={st.pad}>
        {["1", "2", "3", "4", "5", "6", "7", "8", "9"].map((d) => key(d, () => press(d), { first: d === "1" }))}
        {key("Back", onBack, { icon: "left" })}
        {key("0", () => press("0"))}
        {key("Delete", () => { tap(); setPin(pin.slice(0, -1)); }, { icon: "x" })}
      </View>
      {!isTV ? <Button label="Cancel" kind="ghost" small onPress={onBack} style={{ marginTop: 16 }} /> : null}
    </View>
  );
}

const st = StyleSheet.create({
  screen: { flex: 1, backgroundColor: colors.bg },
  wrap: { flexGrow: 1, justifyContent: "center", alignItems: "center", padding: 24 },
  back: { position: "absolute", top: 50, left: 12, zIndex: 2, width: 48, height: 48, borderRadius: 24, alignItems: "center", justifyContent: "center", borderWidth: 2, borderColor: "transparent" },
  h1: { color: colors.text, fontSize: isTV ? 34 : 28, fontWeight: "800", textAlign: "center", marginBottom: isTV ? 34 : 26 },
  tiles: { flexDirection: "row", flexWrap: "wrap", justifyContent: "center", gap: isTV ? 28 : 18, maxWidth: isTV ? 900 : 380 },
  tile: { alignItems: "center", width: TILE + 16, paddingVertical: 4 },
  tileOn: {},
  ring: { borderRadius: TILE * 0.22 + 4, borderWidth: 3, borderColor: "transparent", padding: 2 },
  ringOn: { borderColor: colors.accent, transform: [{ scale: isTV ? 1.06 : 1 }] },
  busy: { position: "absolute", top: 2, left: 2, right: 2, bottom: 2, borderRadius: TILE * 0.22, backgroundColor: "rgba(0,0,0,0.45)", alignItems: "center", justifyContent: "center" },
  nameRow: { flexDirection: "row", alignItems: "center", gap: 5, marginTop: 8, maxWidth: TILE + 16 },
  name: { color: colors.text2, fontSize: isTV ? 19 : 16, fontWeight: "700", flexShrink: 1 },
  err: { color: "#ffc2c2", fontSize: 15, marginTop: 14, textAlign: "center" },
  dots: { flexDirection: "row", gap: 16, marginBottom: 6 },
  dot: { width: 16, height: 16, borderRadius: 8, borderWidth: 2, borderColor: colors.text3 },
  dotOn: { backgroundColor: colors.accent, borderColor: colors.accent },
  pad: { flexDirection: "row", flexWrap: "wrap", width: (isTV ? 76 : 80) * 3 + 24, gap: 12, marginTop: 18, justifyContent: "center" },
  key: { width: isTV ? 76 : 80, height: isTV ? 56 : 64, borderRadius: 16, backgroundColor: colors.surface, borderWidth: 2, borderColor: colors.line, alignItems: "center", justifyContent: "center" },
  keyOn: { borderColor: colors.accent, backgroundColor: colors.surface2 },
  keyText: { color: colors.text, fontSize: 26, fontWeight: "700" },
});
